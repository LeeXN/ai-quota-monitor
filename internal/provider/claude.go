package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/model"
)

const defaultClaudeUsageURL = "https://api.anthropic.com/api/oauth/usage"

type claudeWindow struct {
	Utilization    *float64 `json:"utilization"`
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       any      `json:"resets_at"`
}

func (w claudeWindow) usedPct() (float64, bool) {
	if w.Utilization != nil {
		return model.ClampPct(*w.Utilization), true
	}
	if w.UsedPercentage != nil {
		return model.ClampPct(*w.UsedPercentage), true
	}
	return 0, false
}

func fetchClaudeCode(ctx context.Context, client *http.Client, pc config.ProviderConfig, warnBelowPct float64) model.QuotaSnapshot {
	endpoint := strings.TrimSpace(pc.Endpoint)
	if endpoint == "" {
		endpoint = defaultClaudeUsageURL
	}

	credFile := pc.CredentialFile()
	tokenPaths := pc.Auth.CredJSONPaths
	if len(tokenPaths) == 0 {
		tokenPaths = []string{
			"claudeAiOauth.accessToken",
			"oauth.access_token",
			"access_token",
			"token",
		}
	}

	token, err := pc.Auth.ResolveToken(credFile, tokenPaths...)
	if err != nil {
		return model.QuotaSnapshot{
			Status:   model.StatusUnavailable,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("未找到 Claude Code OAuth 凭证（请先登录 claude 或检查 %s）: %v", credFile, err),
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return model.QuotaSnapshot{Status: model.StatusError, Endpoint: endpoint, Message: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("User-Agent", "ai-quota-monitor/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("请求 Anthropic OAuth Usage 接口失败: %v", err),
		}
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusTooManyRequests {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  "HTTP 429：Anthropic /api/oauth/usage 限流，建议调大 refresh_interval_sec（如 180-300 秒）",
		}
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return model.QuotaSnapshot{
			Status:   model.StatusUnavailable,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("HTTP %d：Claude OAuth Token 已失效或无权限", resp.StatusCode),
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))),
		}
	}

	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(body, &rawMap); err != nil {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("解析 Claude 响应失败: %v", err),
		}
	}
	var rawObj any
	_ = json.Unmarshal(body, &rawObj)

	labelMap := map[string]string{
		"five_hour":        "5 小时会话窗口",
		"seven_day":        "7 天滚动窗口",
		"seven_day_sonnet": "7 天 Sonnet 窗口",
		"seven_day_opus":   "7 天 Opus 窗口",
	}

	var windows []model.QuotaWindow
	var keys []string
	for k := range rawMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, key := range keys {
		var cw claudeWindow
		if err := json.Unmarshal(rawMap[key], &cw); err != nil {
			continue
		}
		used, ok := cw.usedPct()
		if !ok {
			continue
		}
		label := labelMap[key]
		if label == "" {
			label = key
		}
		windows = append(windows, model.QuotaWindow{
			ID:           key,
			Label:        label,
			UsedPct:      used,
			RemainingPct: model.ClampPct(100 - used),
			ResetsAt:     parseTimeFlexible(cw.ResetsAt),
		})
	}

	snap := model.QuotaSnapshot{
		Plan:        "Claude Pro / Max",
		Endpoint:    endpoint,
		Windows:     windows,
		RawResponse: rawObj,
	}
	if len(windows) == 0 {
		snap.Status = model.StatusUnavailable
		snap.Message = "接口返回成功，但未解析到有效配额窗口"
	} else {
		snap.Status = model.DeriveStatus(windows, warnBelowPct)
	}
	return snap
}
