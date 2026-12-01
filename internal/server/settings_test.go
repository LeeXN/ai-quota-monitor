package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/model"
	"ai-quota-monitor/internal/provider"
)

func TestSettingsPreserveDefinitionsAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collectors.jsonc")
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Query().Get("key") != "new-$literal-test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"usage": {"used": 30, "weekly": 40}}`)
	}))
	defer source.Close()

	definitions := []byte(fmt.Sprintf(`{
  // Retain this comment and the collector-specific fields.
  "refresh_interval_sec": 120,
  "future_key": {"anything": true},
  "providers": [{
    "id": "test-http",
    "name": "Test quotas",
    "type": "http_json",
    "enabled": false,
    "auth": {"mode": "query", "token": "legacy-test-token", "query_param": "key"},
    "http": {"method": "POST", "url": %q, "body": "{}", "windows": [
      {"id": "quota", "used_pct_path": "usage.used"},
    ]},
  }],
}`, source.URL))
	if err := os.WriteFile(path, definitions, 0o600); err != nil {
		t.Fatal(err)
	}
	base, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	handler := New(base, path, false, provider.NewEngine(base, false)).Handler()
	call := func(method, route, body, origin string, wantStatus int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != wantStatus {
			t.Fatalf("%s %s returned %d, want %d: %s", method, route, rec.Code, wantStatus, rec.Body)
		}
		return rec
	}
	readRemaining := func(want float64) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			rec := call("GET", "/api/status", "", "", http.StatusOK)
			var dashboard model.DashboardResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &dashboard); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(rec.Body.String(), "literal-test-token") {
				t.Fatal("dashboard exposed the query credential")
			}
			if !dashboard.Refreshing {
				snapshots := dashboard.Snapshots
				if len(snapshots) != 1 || len(snapshots[0].Windows) != 1 || snapshots[0].Windows[0].RemainingPct != want {
					t.Fatalf("expected a single window with %.0f%% remaining, got %+v", want, snapshots)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("refresh did not complete")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	readForm := func(wantToken, wantEnabled bool) {
		t.Helper()
		rec := call("GET", "/api/settings", "", "", http.StatusOK)
		var view settingsView
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		if len(view.Providers) != 1 || view.Providers[0].HasToken != wantToken || view.Providers[0].Enabled != wantEnabled {
			t.Fatalf("unexpected provider settings: %+v", view.Providers)
		}
		if strings.Contains(rec.Body.String(), "test-token") {
			t.Fatal("settings form returned a credential")
		}
	}
	readForm(true, false)
	call("PUT", "/api/settings", `{"refresh_interval_sec":45}`, "https://different.example", http.StatusForbidden)
	call("PUT", "/api/settings", `{"providers":{"test-http":{"endpoint":"https://different.example"}}}`, "", http.StatusBadRequest)

	call("PUT", "/api/settings", `{"refresh_interval_sec":45,"providers":{"test-http":{"enabled":true,"token":"new-$literal-test-token"}}}`, "", http.StatusNoContent)
	call("PUT", "/api/settings", `{"theme":"light","providers":{"test-http":{"name":"Renamed quota"}}}`, "", http.StatusNoContent)
	readForm(true, true)
	readRemaining(70)

	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(definitions, after) {
		t.Fatalf("settings save modified the definition file: %v", err)
	}
	prefs, err := config.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	effective := prefs.Apply(base)
	if effective.RefreshIntervalSec != 45 || effective.Theme != "light" ||
		effective.Providers[0].Name != "Renamed quota" || !effective.Providers[0].IsEnabled() {
		t.Fatalf("unexpected settings after reopening: %+v", effective)
	}

	if err := os.WriteFile(path, bytes.ReplaceAll(definitions, []byte("usage.used"), []byte("usage.weekly")), 0o600); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/settings/reload", "{}", "", http.StatusNoContent)
	readRemaining(60)

	call("PUT", "/api/settings", `{"providers":{"test-http":{"token":""}}}`, "", http.StatusNoContent)
	readForm(false, true)
}
