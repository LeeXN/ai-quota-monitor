package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultCredentialDirectories(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	t.Setenv("GEMINI_CLI_HOME", root)
	if got, want := (ProviderConfig{Type: "openai_codex"}).CredentialFile(), filepath.Join(root, "auth.json"); got != want {
		t.Fatalf("Codex credential path = %q, want %q", got, want)
	}
	if got, want := (ProviderConfig{Type: "gemini_code_assist"}).CredentialFile(), filepath.Join(root, ".gemini", "oauth_creds.json"); got != want {
		t.Fatalf("Gemini credential path = %q, want %q", got, want)
	}
}

func TestLegacyGeminiDefaultTargetsDesktop(t *testing.T) {
	base, err := Parse([]byte(`{"providers":[{"id":"google-gemini","name":"Google Gemini (Code Assist / CLI)","type":"gemini_code_assist","endpoint":"https://cloudcode-pa.googleapis.com/v1internal:retrieveUserQuota"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	updated := (Settings{}).Apply(base)
	if got := updated.Providers[0]; got.Kind() != "gemini_desktop" || got.Name != "Google Gemini 桌面版" || got.LinkURL != "https://gemini.google.com/usage" {
		t.Fatalf("legacy Gemini source was not migrated to desktop: %+v", got)
	}
	withAccount := (Settings{Accounts: []AccountDefinition{{ID: "second", BaseID: "google-gemini"}}}).Apply(base)
	if len(withAccount.Providers) != 2 || withAccount.Providers[1].Kind() != "gemini_desktop" || !withAccount.Providers[1].IsAccount {
		t.Fatalf("legacy Gemini account was not migrated to desktop: %+v", withAccount.Providers)
	}
	base.Providers[0].Endpoint = "https://custom.example/usage"
	if got := (Settings{}).Apply(base).Providers[0]; got.Kind() != "gemini_code_assist" {
		t.Fatalf("custom Gemini source should be preserved: %+v", got)
	}
}

func TestDefaultAndLegacyExamples(t *testing.T) {
	cfg, err := Parse([]byte(DefaultConfigTemplate()))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range cfg.Providers {
		if strings.Contains(p.Name, "示例") || p.Kind() == "http_json" || p.Kind() == "command" {
			t.Fatalf("unexpected default example: %+v", p)
		}
	}
	legacy := &Config{Providers: append([]ProviderConfig(nil), legacyExamples...)}
	if got := (Settings{}).Apply(legacy).Providers; len(got) != 0 {
		t.Fatalf("untouched legacy examples are still visible: %+v", got)
	}
	legacy.Providers[0].HTTP = &HTTPProviderConfig{URL: "https://custom.example/usage"}
	if got := (Settings{}).Apply(legacy).Providers; len(got) != 1 {
		t.Fatalf("customized legacy provider was hidden: %+v", got)
	}
	options := Settings{Providers: map[string]ProviderSettings{"opencode-go": {}}}
	if got := options.Apply(legacy).Providers; len(got) != 2 || strings.Contains(got[1].Name, "示例模板") {
		t.Fatalf("configured legacy provider was hidden or mislabeled: %+v", got)
	}
}
