package provider

import (
	"time"

	"ai-quota-monitor/internal/model"
)

func ptrT(t time.Time) *time.Time {
	u := t.UTC()
	return &u
}

// DemoSnapshots returns realistic mock snapshots so users can preview the desktop UI with `--demo`.
func DemoSnapshots() []model.QuotaSnapshot {
	now := time.Now().UTC()
	return []model.QuotaSnapshot{
		{
			ID:        "google-gemini",
			SourceID:  "google-gemini",
			Account:   "alex@example.com",
			Name:      "Google Gemini 桌面版",
			Type:      "gemini_desktop",
			Category:  "Google",
			Status:    model.StatusOK,
			LinkURL:   "https://gemini.google.com/usage",
			CheckedAt: now,
			Windows: []model.QuotaWindow{
				{ID: "five-hour", Label: "5 小时额度", RemainingPct: 76, UsedPct: 24, ResetsAt: ptrT(now.Add(2 * time.Hour))},
				{ID: "weekly", Label: "每周额度", RemainingPct: 62, UsedPct: 38, ResetsAt: ptrT(now.Add(5 * 24 * time.Hour))},
			},
		},
		{
			ID: "google-gemini-work", SourceID: "google-gemini", Name: "Google Gemini 桌面版", Account: "work@example.com", Type: "gemini_desktop", Category: "Google", Status: model.StatusOK,
			Windows: []model.QuotaWindow{
				{ID: "five-hour", Label: "5 小时额度", RemainingPct: 94, UsedPct: 6},
				{ID: "weekly", Label: "每周额度", RemainingPct: 81, UsedPct: 19},
			},
		},
		{
			ID:        "google-antigravity",
			Name:      "Google Antigravity",
			Account:   "alex@example.com",
			Type:      "antigravity",
			Category:  "Google",
			Plan:      "Google AI Pro",
			Status:    model.StatusWarning,
			Endpoint:  "https://daily-cloudcode-pa.googleapis.com/v1internal:fetchAvailableModels",
			LinkURL:   "https://antigravity.google/",
			CheckedAt: now,
			LatencyMs: 289,
			Windows: []model.QuotaWindow{
				{
					ID:           "ag-gemini-pro",
					Label:        "Gemini Pro (5h 刷新)",
					Model:        "gemini-pro",
					RemainingPct: 64.0,
					UsedPct:      36.0,
					ResetsAt:     ptrT(now.Add(2*time.Hour + 18*time.Minute)),
				},
				{
					ID:           "ag-claude-sonnet",
					Label:        "Claude Sonnet (5h 刷新)",
					Model:        "claude-sonnet",
					RemainingPct: 16.5,
					UsedPct:      83.5,
					ResetsAt:     ptrT(now.Add(2*time.Hour + 18*time.Minute)),
				},
			},
		},
		{
			ID:        "openai-codex",
			Name:      "OpenAI GPT Codex",
			Account:   "alex@example.com",
			Type:      "openai_codex",
			Category:  "OpenAI",
			Plan:      "ChatGPT Plus",
			Status:    model.StatusOK,
			Endpoint:  "https://chatgpt.com/backend-api/wham/usage",
			LinkURL:   "https://chatgpt.com/codex/settings/usage",
			CheckedAt: now,
			LatencyMs: 342,
			Windows: []model.QuotaWindow{
				{
					ID:            "primary",
					Label:         "会话窗口 (5h)",
					RemainingPct:  58.0,
					UsedPct:       42.0,
					WindowSeconds: 18000,
					ResetsAt:      ptrT(now.Add(3*time.Hour + 5*time.Minute)),
				},
				{
					ID:            "secondary",
					Label:         "每周额度 (7d)",
					RemainingPct:  71.0,
					UsedPct:       29.0,
					WindowSeconds: 604800,
					ResetsAt:      ptrT(now.Add(4*24*time.Hour + 6*time.Hour)),
				},
			},
			Extras: []model.ExtraMetric{
				{Label: "手动重置次数", Value: "2 次可用"},
			},
		},
		{
			ID:        "claude-code",
			Name:      "Anthropic Claude Code",
			Account:   "work@example.com",
			Type:      "claude_code",
			Category:  "Anthropic",
			Plan:      "Claude Max",
			Status:    model.StatusOK,
			Endpoint:  "https://api.anthropic.com/api/oauth/usage",
			LinkURL:   "https://claude.ai/settings/usage",
			CheckedAt: now,
			LatencyMs: 267,
			Windows: []model.QuotaWindow{
				{
					ID:           "five_hour",
					Label:        "5 小时会话窗口",
					RemainingPct: 67.0,
					UsedPct:      33.0,
					ResetsAt:     ptrT(now.Add(1*time.Hour + 47*time.Minute)),
				},
				{
					ID:           "seven_day",
					Label:        "7 天滚动窗口",
					RemainingPct: 82.0,
					UsedPct:      18.0,
					ResetsAt:     ptrT(now.Add(5*24*time.Hour + 2*time.Hour)),
				},
			},
		},
	}
}
