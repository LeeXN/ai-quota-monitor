package desktop

import (
	"ai-quota-monitor/internal/model"
	"math"
	"testing"
	"time"
)

func TestWidgetGroupsSourcesAndKeepsAccountSelection(t *testing.T) {
	snaps := []model.QuotaSnapshot{{ID: "a", SourceID: "gemini", Name: "Gemini", Account: "one@example.com"},
		{ID: "b", SourceID: "codex", Name: "Codex"}, {ID: "c", SourceID: "gemini", Name: "Gemini", Account: "two@example.com"}}
	groups := widgetGroups(snaps)
	if len(groups) != 2 || len(groups[0].Accounts) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
	if got := selectedAccount(groups[0], map[string]string{"gemini": "c"}); got.ID != "c" {
		t.Fatalf("selected account = %+v", got)
	}
	if got := selectedAccount(groups[0], map[string]string{"gemini": "missing"}); got.ID != "a" {
		t.Fatalf("fallback account = %+v", got)
	}
}

func TestWidgetResetText(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	checked := now.Add(-time.Hour)
	absolute := now.Add(2*time.Hour + 18*time.Minute)
	zero := time.Time{}
	tests := []struct {
		name    string
		window  model.QuotaWindow
		checked time.Time
		now     time.Time
		want    string
	}{
		{"missing", model.QuotaWindow{}, now, now, ""},
		{"absolute", model.QuotaWindow{ResetsAt: &absolute}, checked, now, "2小时18分后重置"},
		{"counts down", model.QuotaWindow{ResetsAt: &absolute}, checked, now.Add(time.Minute), "2小时17分后重置"},
		{"expired", model.QuotaWindow{ResetsAt: &absolute}, checked, absolute, "已到重置时间"},
		{"relative", model.QuotaWindow{ResetAfterSec: 7200}, checked, now, "1小时后重置"},
		{"relative without observation", model.QuotaWindow{ResetAfterSec: 7200}, zero, now, ""},
		{"relative duration overflow", model.QuotaWindow{ResetAfterSec: math.MaxInt64}, checked, now, ""},
		{"absolute takes precedence", model.QuotaWindow{ResetsAt: &absolute, ResetAfterSec: 10}, checked, now, "2小时18分后重置"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := widgetResetText(test.window, test.checked, test.now, "zh-CN"); got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
	for _, test := range []struct {
		remaining time.Duration
		want      string
	}{
		{time.Second, "1分钟后重置"},
		{time.Minute + time.Second, "2分钟后重置"},
		{24 * time.Hour, "1天后重置"},
		{24*time.Hour + time.Minute, "1天1小时后重置"},
		{3*24*time.Hour + 20*time.Hour, "3天20小时后重置"},
	} {
		reset := now.Add(test.remaining)
		if got := widgetResetText(model.QuotaWindow{ResetsAt: &reset}, now, now, "zh-CN"); got != test.want {
			t.Errorf("remaining %v: got %q, want %q", test.remaining, got, test.want)
		}
	}
	reset := now.Add(2*time.Hour + 18*time.Minute)
	if got := widgetResetText(model.QuotaWindow{ResetsAt: &reset}, now, now, "en"); got != "Resets in 2h 18m" {
		t.Fatalf("English countdown: %q", got)
	}
}
