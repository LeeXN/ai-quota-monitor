package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/model"
)

func TestCommandReceivesConfiguredProxy(t *testing.T) {
	if os.Getenv("AQM_PROXY_HELPER") == "1" {
		fmt.Printf(`{"plan":%q,"windows":[]}`, os.Getenv("HTTPS_PROXY"))
		os.Exit(0)
	}
	cfg := &config.Config{
		ProxyURL: "http://127.0.0.1:1111",
		Providers: []config.ProviderConfig{{
			ID: "command", Type: "command", ProxyURL: "socks5://127.0.0.1:2222",
			Command: &config.CommandProviderConfig{
				Bin: os.Args[0], Args: []string{"-test.run=^TestCommandReceivesConfiguredProxy$"},
				Env: map[string]string{"AQM_PROXY_HELPER": "1"},
			},
		}},
	}
	config.ApplyDefaults(cfg)
	results := NewEngine(cfg, false).RefreshAll(context.Background())
	if len(results) != 1 || results[0].Plan != "socks5://127.0.0.1:2222" {
		t.Fatalf("command did not receive provider proxy: %+v", results)
	}
}

func TestStripJSONCommentsPreservesURLs(t *testing.T) {
	raw := []byte(`{
  // Comment with URL https://example.com
  "listen_addr": "127.0.0.1:18420",
  "providers": [
    {
      "id": "codex",
      "type": "openai_codex",
      "endpoint": "https://chatgpt.com/backend-api/wham/usage", /* trailing */
    },
  ],
}`)
	cfg, err := config.Parse(raw)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(cfg.Providers) != 1 || cfg.Providers[0].Endpoint != "https://chatgpt.com/backend-api/wham/usage" {
		t.Fatalf("unexpected provider endpoint: %+v", cfg.Providers)
	}
}

func TestOpenAICodexProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{
			"plan_type": "plus",
			"rate_limit": {
				"allowed": true,
				"limit_reached": false,
				"primary_window": {
					"used_percent": 32,
					"limit_window_seconds": 604800,
					"reset_after_seconds": 86400
				},
				"secondary_window": null
			}
		}`))
	}))
	defer srv.Close()

	pc := config.ProviderConfig{
		ID:       "codex",
		Name:     "OpenAI Codex",
		Type:     "openai_codex",
		Endpoint: srv.URL,
		Auth:     config.AuthConfig{Token: "test-token"},
	}

	snap := fetchOpenAICodex(context.Background(), srv.Client(), pc, 20)
	if snap.Status != model.StatusOK {
		t.Fatalf("expected StatusOK, got %s (%s)", snap.Status, snap.Message)
	}
	if len(snap.Windows) != 1 {
		t.Fatalf("expected 1 window, got %d", len(snap.Windows))
	}
	if snap.Windows[0].RemainingPct != 68 {
		t.Fatalf("expected 68%% remaining, got %.1f%%", snap.Windows[0].RemainingPct)
	}
}

func TestCodexAccountIDMatchesCredentialSource(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer file-token":
			if r.Header.Get("ChatGPT-Account-Id") != "account-from-file" {
				t.Error("missing account ID from credential file")
			}
		case "Bearer explicit-token":
			if r.Header.Get("ChatGPT-Account-Id") != "" {
				t.Error("file account ID leaked into an independently configured token")
			}
		default:
			t.Error("unexpected authorization")
		}
		fmt.Fprint(w, `{"rate_limit":{"primary_window":{"used_percent":10}}}`)
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(file, []byte(`{"tokens":{"access_token":"file-token","account_id":"account-from-file"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	pc := config.ProviderConfig{Type: "openai_codex", Endpoint: srv.URL, Auth: config.AuthConfig{CredFile: file}}
	if got := fetchOpenAICodex(context.Background(), srv.Client(), pc, 20); got.Status != model.StatusOK {
		t.Fatalf("file credential: %+v", got)
	}
	pc.Auth.Token = "explicit-token"
	if got := fetchOpenAICodex(context.Background(), srv.Client(), pc, 20); got.Status != model.StatusOK {
		t.Fatalf("explicit token: %+v", got)
	}
}

func TestAdditionalAntigravityAccountDoesNotUseGlobalCredentials(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".gemini")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "oauth_creds.json"), []byte(`{"access_token":"global-token"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveAntigravityToken(config.AuthConfig{}, false); err == nil {
		t.Fatal("additional account used the default account's credential")
	}
	if token, err := resolveAntigravityToken(config.AuthConfig{}, true); err != nil || token != "global-token" {
		t.Fatalf("default lookup: %v", err)
	}
}

func TestCodexUsageWithApproximateMessagesArray(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"plan_type": "plus",
			"rate_limit": {
				"primary_window": {"used_percent": 32, "limit_window_seconds": 18000},
				"secondary_window": {"used_percent": 45, "limit_window_seconds": 604800}
			},
			"credits": {
				"has_credits": true,
				"unlimited": false,
				"balance": "12.5",
				"approx_local_messages": [{"model": "example", "remaining": 42}]
			}
		}`))
	}))
	defer srv.Close()

	pc := config.ProviderConfig{
		ID: "codex", Name: "OpenAI Codex", Type: "openai_codex",
		Endpoint: srv.URL, Auth: config.AuthConfig{Token: "test-token"},
	}
	snap := fetchOpenAICodex(context.Background(), srv.Client(), pc, 20)
	if snap.Status != model.StatusOK || len(snap.Windows) != 2 ||
		snap.Windows[0].RemainingPct != 68 || snap.Windows[1].RemainingPct != 55 {
		t.Fatalf("unexpected quota snapshot: %+v", snap)
	}
	if len(snap.Extras) != 1 || snap.Extras[0].Value != "12.5" {
		t.Fatalf("credits balance was not preserved: %+v", snap.Extras)
	}
	raw, ok := snap.RawResponse.(map[string]any)
	if !ok {
		t.Fatalf("raw response missing: %+v", snap.RawResponse)
	}
	credits, ok := raw["credits"].(map[string]any)
	if !ok {
		t.Fatalf("raw credits missing: %+v", raw)
	}
	if messages, ok := credits["approx_local_messages"].([]any); !ok || len(messages) != 1 {
		t.Fatalf("raw approximate messages array missing: %+v", credits)
	}
}

func TestGeminiCodeAssistProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"buckets": [
				{
					"modelId": "gemini-3-pro-preview",
					"tokenType": "REQUESTS",
					"remainingFraction": 0.76175,
					"resetTime": "2026-12-10T22:19:52Z"
				}
			]
		}`))
	}))
	defer srv.Close()

	pc := config.ProviderConfig{
		ID:       "gemini",
		Name:     "Google Gemini",
		Type:     "gemini_code_assist",
		Endpoint: srv.URL,
		Auth:     config.AuthConfig{Token: "test-google-token"},
	}

	snap := fetchGeminiCodeAssist(context.Background(), srv.Client(), pc, 20, "")
	if snap.Status != model.StatusOK || len(snap.Windows) != 1 {
		t.Fatalf("unexpected gemini snapshot: %+v", snap)
	}
	if snap.Windows[0].RemainingPct < 76.1 || snap.Windows[0].RemainingPct > 76.2 {
		t.Fatalf("unexpected remaining pct: %.3f", snap.Windows[0].RemainingPct)
	}
}

func TestAntigravityProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"models": {
				"claude-sonnet": {
					"displayName": "Claude Sonnet",
					"quotaInfo": {
						"remainingFraction": 0.15,
						"resetTime": "2026-12-01T08:00:00Z"
					}
				}
			}
		}`))
	}))
	defer srv.Close()

	pc := config.ProviderConfig{
		ID:               "antigravity",
		Name:             "Antigravity",
		Type:             "antigravity",
		Endpoint:         srv.URL,
		FallbackEndpoint: srv.URL,
		Auth:             config.AuthConfig{Token: "test-ag-token"},
	}

	snap := fetchAntigravity(context.Background(), srv.Client(), pc, 20, "")
	if snap.Status != model.StatusWarning {
		t.Fatalf("expected StatusWarning (15%% <= 20%%), got %s", snap.Status)
	}
}

func TestAGYUsageParsesGroupsAndSkipsDisabledBuckets(t *testing.T) {
	response := []byte(`{
		"status":"success",
		"command":{"name":"usage","data":{"groups":[
			{"name":"Gemini Models","buckets":[
				{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.43,"reset_time":"2026-12-04T08:03:10Z"},
				{"id":"gemini-5h","window":"5h","remaining_fraction":1}
			]},
			{"name":"Claude and GPT models","buckets":[
				{"id":"3p-weekly","window":"weekly","remaining_fraction":0},
				{"id":"3p-5h","window":"5h","disabled":true,"remaining_fraction":1}
			]}
		]}}
	}`)
	snap := parseAGYUsage(response, 20)
	if snap.Status != model.StatusExhausted || len(snap.Windows) != 3 {
		t.Fatalf("unexpected AGY snapshot: %+v", snap)
	}
	if snap.Windows[0].RemainingPct != 43 || snap.Windows[0].ResetsAt == nil ||
		snap.Windows[1].WindowSeconds != 18000 || snap.Windows[2].RemainingPct != 0 {
		t.Fatalf("unexpected AGY quota windows: %+v", snap.Windows)
	}
	if invalid := parseAGYUsage([]byte(`{"command":{"name":"usage","data":{"groups":[]}}}`), 20); invalid.Status != model.StatusUnavailable {
		t.Fatalf("empty AGY response should be unavailable: %+v", invalid)
	}
}

func TestGenericHTTPProviderVolcengineStyle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"data": {
				"plan_name": "Ark Coding Pro",
				"five_hour": {"used_percent": 15, "reset_at": "2026-12-01T10:00:00Z"},
				"weekly": {"used_percent": 8, "reset_at": "2026-12-05T00:00:00Z"}
			}
		}`))
	}))
	defer srv.Close()

	pc := config.ProviderConfig{
		ID:   "volc",
		Name: "火山方舟",
		Type: "http_json",
		Auth: config.AuthConfig{Mode: "bearer", Token: "volc-key"},
		HTTP: &config.HTTPProviderConfig{
			Method:   "GET",
			URL:      srv.URL,
			PlanPath: "data.plan_name",
			Windows: []config.WindowMapping{
				{ID: "5h", Label: "5h 窗口", UsedPctPath: "data.five_hour.used_percent", ResetAtPath: "data.five_hour.reset_at"},
				{ID: "wk", Label: "周窗口", UsedPctPath: "data.weekly.used_percent", ResetAtPath: "data.weekly.reset_at"},
			},
		},
	}

	snap := fetchGenericHTTP(context.Background(), srv.Client(), pc, 20)
	if snap.Status != model.StatusOK || snap.Plan != "Ark Coding Pro" || len(snap.Windows) != 2 {
		t.Fatalf("unexpected generic snapshot: %+v", snap)
	}
	if snap.Windows[0].RemainingPct != 85 {
		t.Fatalf("expected 85%% remaining, got %.1f%%", snap.Windows[0].RemainingPct)
	}
}

func TestGenericHTTPPreservesUnixResetTime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"remaining":50,"reset":2000000000.5}`))
	}))
	defer srv.Close()
	pc := config.ProviderConfig{
		Type: "http_json", Auth: config.AuthConfig{Mode: "none"},
		HTTP: &config.HTTPProviderConfig{URL: srv.URL, Windows: []config.WindowMapping{{
			RemainingPctPath: "remaining", ResetAtPath: "reset",
		}}},
	}
	snap := fetchGenericHTTP(context.Background(), srv.Client(), pc, 20)
	if len(snap.Windows) != 1 || snap.Windows[0].ResetsAt == nil || snap.Windows[0].ResetsAt.Unix() != 2000000000 {
		t.Fatalf("numeric reset time not preserved: %+v", snap)
	}
}
