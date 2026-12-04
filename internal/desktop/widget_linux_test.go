//go:build linux

package desktop

import (
	"os/exec"
	"testing"
	"time"

	"ai-quota-monitor/internal/model"
)

func TestLinuxResetLabelsKeepAccountsAndWindowsSeparate(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	reset := now.Add(90 * time.Minute)
	groups := []widgetGroup{{ID: "gemini", Accounts: []model.QuotaSnapshot{
		{Windows: []model.QuotaWindow{{ResetsAt: &reset}, {}}},
		{CheckedAt: now, Windows: []model.QuotaWindow{{ResetAfterSec: 60}}},
	}}}
	labels := linuxResetLabels(groups, now, "zh-CN")
	if labels[0][0][0] != "1小时30分后重置" || labels[0][0][1] != "" || labels[0][1][0] != "1分钟后重置" {
		t.Fatalf("unexpected labels: %#v", labels)
	}
	updated := linuxResetLabels(groups, now.Add(time.Minute), "zh-CN")
	if updated[0][0][0] != "1小时29分后重置" || updated[0][1][0] != "已到重置时间" {
		t.Fatalf("countdowns did not advance: %#v", updated)
	}
	english := linuxResetLabels(groups, now, "en")
	if english[0][0][0] != "Resets in 1h 30m" || english[0][1][0] != "Resets in 1m" {
		t.Fatalf("English countdowns: %#v", english)
	}
}

func TestStripRawResponsesRemovesRawPayload(t *testing.T) {
	groups := []widgetGroup{
		{
			ID:   "gemini",
			Name: "Google Gemini 桌面版",
			Accounts: []model.QuotaSnapshot{
				{
					ID:          "gemini-1",
					Name:        "Google Gemini 桌面版",
					Account:     "user@example.com",
					RawResponse: map[string]any{"huge": "payload"},
				},
			},
		},
	}
	stripped := stripRawResponses(groups)
	if len(stripped) != 1 || len(stripped[0].Accounts) != 1 {
		t.Fatalf("unexpected stripped groups: %+v", stripped)
	}
	if stripped[0].Accounts[0].RawResponse != nil {
		t.Fatalf("expected RawResponse to be nil, got %+v", stripped[0].Accounts[0].RawResponse)
	}
	if groups[0].Accounts[0].RawResponse == nil {
		t.Fatalf("original slice should not be mutated")
	}
}

func TestHasGraphicalSession(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	if hasGraphicalSession() {
		t.Fatal("expected false when neither DISPLAY nor WAYLAND_DISPLAY is set")
	}
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if !hasGraphicalSession() {
		t.Fatal("expected true when WAYLAND_DISPLAY is set")
	}
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", ":0")
	if !hasGraphicalSession() {
		t.Fatal("expected true when DISPLAY is set")
	}
}

func TestEmbeddedLinuxWidgetPythonSyntax(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}
	cmd := exec.Command(py, "-c", "import sys; compile(sys.stdin.read(), 'widget_linux.py', 'exec')")
	cmd.Stdin = nil
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_, _ = in.Write([]byte(linuxWidgetScript))
	_ = in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("widget_linux.py syntax check failed: %v", err)
	}
}
