package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/cred"
	"ai-quota-monitor/internal/model"
)

const (
	defaultCodexUsageURL        = "https://chatgpt.com/backend-api/wham/usage"
	defaultCodexResetCreditsURL = "https://chatgpt.com/backend-api/wham/rate-limit-reset-credits"
)

type codexUsageResp struct {
	PlanType             string                 `json:"plan_type"`
	RateLimit            *codexRateLimit        `json:"rate_limit"`
	AdditionalRateLimits []codexAdditionalLimit `json:"additional_rate_limits"`
	Credits              *codexCredits          `json:"credits"`
}

type codexRateLimit struct {
	Allowed         bool         `json:"allowed"`
	LimitReached    bool         `json:"limit_reached"`
	PrimaryWindow   *codexWindow `json:"primary_window"`
	SecondaryWindow *codexWindow `json:"secondary_window"`
}

type codexAdditionalLimit struct {
	LimitName      string          `json:"limit_name"`
	MeteredFeature string          `json:"metered_feature"`
	RateLimit      *codexRateLimit `json:"rate_limit"`
}

type codexWindow struct {
	UsedPercent        float64 `json:"used_percent"`
	LimitWindowSeconds int64   `json:"limit_window_seconds"`
	ResetAfterSeconds  int64   `json:"reset_after_seconds"`
	ResetAt            any     `json:"reset_at"`
}

type codexCredits struct {
	HasCredits bool   `json:"has_credits"`
	Unlimited  bool   `json:"unlimited"`
	Balance    string `json:"balance"`
}

func fetchOpenAICodex(ctx context.Context, client *http.Client, pc config.ProviderConfig, warnBelowPct float64) (result model.QuotaSnapshot) {
	accountEmail := ""
	defer func() {
		if result.Account == "" {
			result.Account = accountEmail
		}
	}()
	endpoint := strings.TrimSpace(pc.Endpoint)
	if endpoint == "" {
		endpoint = defaultCodexUsageURL
	}

	credFile := pc.CredentialFile()

	tokenPaths := pc.Auth.CredJSONPaths
	if len(tokenPaths) == 0 {
		tokenPaths = []string{
			"tokens.access_token",
			"access_token",
			"auth.access_token",
			"OPENAI_API_KEY",
		}
	}

	token, source, err := pc.Auth.ResolveTokenWithSource(credFile, tokenPaths...)
	if err != nil {
		return model.QuotaSnapshot{
			Status:   model.StatusUnavailable,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("未找到 Codex OAuth 凭证（请先运行 codex login，或检查 %s）: %v", credFile, err),
		}
	}
	accountID := ""
	if strings.HasPrefix(source, "file:") {
		accountID, _ = cred.ExtractToken(credFile, "tokens.account_id", "account_id")
		idToken, _ := cred.ExtractToken(credFile, "tokens.id_token", "id_token")
		accountEmail = cred.JWTEmail(idToken)
	} else {
		accountEmail = cred.JWTEmail(token)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return model.QuotaSnapshot{Status: model.StatusError, Endpoint: endpoint, Message: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if accountID != "" {
		req.Header.Set("ChatGPT-Account-Id", accountID)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ai-quota-monitor/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("请求 chatgpt.com 失败（请检查网络/代理）: %v", err),
		}
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return model.QuotaSnapshot{
			Status:   model.StatusUnavailable,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("HTTP %d：Codex OAuth Token 已失效或无权限，请重新运行 codex login", resp.StatusCode),
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))),
		}
	}

	var parsed codexUsageResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("解析 Codex 用量响应失败: %v", err),
		}
	}

	var rawObj any
	_ = json.Unmarshal(body, &rawObj)

	var windows []model.QuotaWindow
	if parsed.RateLimit != nil {
		if parsed.RateLimit.PrimaryWindow != nil {
			windows = append(windows, toCodexModelWindow("primary", "主配额窗口", "", parsed.RateLimit.PrimaryWindow))
		}
		if parsed.RateLimit.SecondaryWindow != nil {
			windows = append(windows, toCodexModelWindow("secondary", "次配额窗口", "", parsed.RateLimit.SecondaryWindow))
		}
	}

	for idx, add := range parsed.AdditionalRateLimits {
		if add.RateLimit == nil {
			continue
		}
		name := strings.TrimSpace(add.LimitName)
		if name == "" {
			name = strings.TrimSpace(add.MeteredFeature)
		}
		if name == "" {
			name = fmt.Sprintf("Model-%d", idx+1)
		}
		if add.RateLimit.PrimaryWindow != nil {
			windows = append(windows, toCodexModelWindow(fmt.Sprintf("add-%d-p", idx), name, name, add.RateLimit.PrimaryWindow))
		}
		if add.RateLimit.SecondaryWindow != nil {
			windows = append(windows, toCodexModelWindow(fmt.Sprintf("add-%d-s", idx), name, name, add.RateLimit.SecondaryWindow))
		}
	}

	var extras []model.ExtraMetric
	if parsed.Credits != nil {
		if parsed.Credits.Unlimited {
			extras = append(extras, model.ExtraMetric{Label: "Credits", Value: "Unlimited"})
		} else if parsed.Credits.Balance != "" {
			extras = append(extras, model.ExtraMetric{Label: "Credits 余额", Value: parsed.Credits.Balance})
		}
	}

	if pc.CheckResetCredit {
		resetEndpoint := strings.TrimSpace(pc.ResetCreditsEndpoint)
		if resetEndpoint == "" {
			resetEndpoint = defaultCodexResetCreditsURL
		}
		if creditCount, ok := fetchCodexResetCredits(ctx, client, resetEndpoint, token, accountID); ok {
			extras = append(extras, model.ExtraMetric{
				Label: "手动重置次数",
				Value: fmt.Sprintf("%d 次可用", creditCount),
			})
		}
	}

	plan := strings.TrimSpace(parsed.PlanType)
	if plan == "" {
		plan = "ChatGPT Codex"
	}

	snap := model.QuotaSnapshot{
		Account:     accountEmail,
		Plan:        plan,
		Endpoint:    endpoint,
		Windows:     windows,
		Extras:      extras,
		RawResponse: rawObj,
	}

	if len(windows) == 0 {
		snap.Status = model.StatusUnavailable
		snap.Message = "接口返回成功，但当前账号未上报活跃的配额窗口"
	} else {
		snap.Status = model.DeriveStatus(windows, warnBelowPct)
	}
	return snap
}

func toCodexModelWindow(id, fallbackLabel, modelName string, w *codexWindow) model.QuotaWindow {
	used := model.ClampPct(w.UsedPercent)
	rem := model.ClampPct(100 - used)

	label := classifyWindowLabel(w.LimitWindowSeconds, fallbackLabel)
	if modelName != "" {
		label = fmt.Sprintf("%s · %s", modelName, label)
	}

	resetAt := parseTimeFlexible(w.ResetAt)
	if resetAt == nil && w.ResetAfterSeconds > 0 {
		t := time.Now().UTC().Add(time.Duration(w.ResetAfterSeconds) * time.Second)
		resetAt = &t
	}

	return model.QuotaWindow{
		ID:            id,
		Label:         label,
		Model:         modelName,
		UsedPct:       used,
		RemainingPct:  rem,
		WindowSeconds: w.LimitWindowSeconds,
		ResetAfterSec: w.ResetAfterSeconds,
		ResetsAt:      resetAt,
	}
}

func fetchCodexResetCredits(ctx context.Context, client *http.Client, endpoint, token, accountID string) (int, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if accountID != "" {
		req.Header.Set("ChatGPT-Account-Id", accountID)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, false
	}
	var payload map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&payload); err != nil {
		return 0, false
	}
	for _, key := range []string{"available_credits", "remaining_credits", "count"} {
		if v, ok := payload[key].(float64); ok {
			return int(v), true
		}
	}
	if arr, ok := payload["credits"].([]any); ok {
		return len(arr), true
	}
	return 0, false
}
