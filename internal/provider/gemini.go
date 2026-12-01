package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/cred"
	"ai-quota-monitor/internal/jsonpath"
	"ai-quota-monitor/internal/model"
)

const defaultGeminiQuotaURL = "https://cloudcode-pa.googleapis.com/v1internal:retrieveUserQuota"

type geminiQuotaResp struct {
	Buckets []geminiQuotaBucket `json:"buckets"`
}

type geminiQuotaBucket struct {
	ModelID           string  `json:"modelId"`
	TokenType         string  `json:"tokenType"`
	RemainingFraction float64 `json:"remainingFraction"`
	RemainingAmount   string  `json:"remainingAmount"`
	ResetTime         string  `json:"resetTime"`
}

func fetchGeminiCodeAssist(ctx context.Context, client *http.Client, pc config.ProviderConfig, warnBelowPct float64, proxy string) model.QuotaSnapshot {
	endpoint := strings.TrimSpace(pc.Endpoint)
	if endpoint == "" {
		endpoint = defaultGeminiQuotaURL
	}
	if endpoint == defaultGeminiQuotaURL {
		return model.QuotaSnapshot{
			Status:  model.StatusUnavailable,
			Message: "暂未接入 Gemini CLI 的自动额度查询。请在 Gemini CLI 的 /stats 中查看用量。",
		}
	}

	credFile := pc.CredentialFile()

	tokenPaths := pc.Auth.CredJSONPaths
	if len(tokenPaths) == 0 {
		tokenPaths = []string{"access_token", "token", "oauth.access_token"}
	}

	token, err := pc.Auth.ResolveToken(credFile, tokenPaths...)
	if err != nil {
		if pc.CLIFallback && !pc.IsAccount {
			if snap, ok := tryGeminiCLIFallback(ctx, warnBelowPct, proxy); ok {
				return snap
			}
		}
		return model.QuotaSnapshot{
			Status:   model.StatusUnavailable,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("未找到 Gemini OAuth 凭证（%s）。注：个人 AI Pro/Ultra 账号配额请通过 Antigravity 监控；Code Assist 订阅请先登录 gemini CLI", credFile),
		}
	}

	projectID := resolveGeminiProjectID(pc.ProjectID)
	reqPayload := map[string]any{}
	if projectID != "" {
		reqPayload["project"] = projectID
	}
	reqBytes, _ := json.Marshal(reqPayload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
	if err != nil {
		return model.QuotaSnapshot{Status: model.StatusError, Endpoint: endpoint, Message: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ai-quota-monitor/1.0")

	resp, err := client.Do(req)
	if err != nil {
		if pc.CLIFallback && !pc.IsAccount {
			if snap, ok := tryGeminiCLIFallback(ctx, warnBelowPct, proxy); ok {
				return snap
			}
		}
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("请求 Google Cloud Code API 失败: %v", err),
		}
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		if pc.CLIFallback && !pc.IsAccount {
			if snap, ok := tryGeminiCLIFallback(ctx, warnBelowPct, proxy); ok {
				return snap
			}
		}
		return model.QuotaSnapshot{
			Status:   model.StatusUnavailable,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("HTTP %d：Gemini OAuth Token 已过期或账号非 Code Assist 订阅（请重新运行 gemini 登录或改用 Antigravity 卡片）", resp.StatusCode),
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))),
		}
	}

	return parseGeminiBuckets(body, endpoint, "Gemini Code Assist", warnBelowPct)
}

func parseGeminiBuckets(body []byte, endpoint, plan string, warnBelowPct float64) model.QuotaSnapshot {
	var parsed geminiQuotaResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("解析 Gemini 配额响应失败: %v", err),
		}
	}
	var rawObj any
	_ = json.Unmarshal(body, &rawObj)

	var windows []model.QuotaWindow
	for idx, b := range parsed.Buckets {
		remPct := model.ClampPct(b.RemainingFraction * 100)
		usedPct := model.ClampPct(100 - remPct)
		label := b.ModelID
		if label == "" {
			label = fmt.Sprintf("bucket-%d", idx+1)
		}
		if b.TokenType != "" && !strings.EqualFold(b.TokenType, "REQUESTS") {
			label = fmt.Sprintf("%s (%s)", label, b.TokenType)
		}
		windows = append(windows, model.QuotaWindow{
			ID:           fmt.Sprintf("%s-%d", b.ModelID, idx),
			Label:        label,
			Model:        b.ModelID,
			TokenType:    b.TokenType,
			RemainingPct: remPct,
			UsedPct:      usedPct,
			ResetsAt:     parseTimeFlexible(b.ResetTime),
		})
	}

	sort.Slice(windows, func(i, j int) bool {
		return windows[i].Label < windows[j].Label
	})

	snap := model.QuotaSnapshot{
		Plan:        plan,
		Endpoint:    endpoint,
		Windows:     windows,
		RawResponse: rawObj,
	}
	if len(windows) == 0 {
		snap.Status = model.StatusUnavailable
		snap.Message = "接口返回成功，但 buckets 为空（请确认是否需在配置中填写 project_id）"
	} else {
		snap.Status = model.DeriveStatus(windows, warnBelowPct)
	}
	return snap
}

func resolveGeminiProjectID(explicit string) string {
	if s := strings.TrimSpace(explicit); s != "" {
		return s
	}
	for _, envName := range []string{"GOOGLE_CLOUD_PROJECT", "DEVSHELL_PROJECT_ID", "GCLOUD_PROJECT"} {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			return v
		}
	}
	if doc, err := cred.ReadJSONFile("~/.gemini/settings.json"); err == nil {
		for _, p := range []string{"project", "projectId", "codeAssist.project"} {
			if s, ok := jsonpath.GetString(doc, p); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func tryGeminiCLIFallback(ctx context.Context, warnBelowPct float64, proxy string) (model.QuotaSnapshot, bool) {
	bin, err := exec.LookPath("gemini")
	if err != nil {
		return model.QuotaSnapshot{}, false
	}
	cmd := exec.CommandContext(ctx, bin, "-o", "json", "-y", "/stats", "model")
	cmd.Env = withProxyEnvironment(os.Environ(), proxy)
	out, err := cmd.Output()
	if err != nil || len(bytes.TrimSpace(out)) == 0 {
		return model.QuotaSnapshot{}, false
	}
	snap := parseGeminiBuckets(out, "cli:gemini /stats model", "Gemini CLI", warnBelowPct)
	if len(snap.Windows) > 0 {
		return snap, true
	}
	return model.QuotaSnapshot{}, false
}
