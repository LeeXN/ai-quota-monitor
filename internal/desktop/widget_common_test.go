package desktop

import (
	"ai-quota-monitor/internal/model"
	"testing"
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
