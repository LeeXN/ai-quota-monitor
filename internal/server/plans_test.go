package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/provider"
)

func TestCustomPlanPersistsAndUsesConfiguredProxy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.jsonc")
	definitions := []byte(`{"providers":[]}`)
	if err := os.WriteFile(path, definitions, 0o600); err != nil {
		t.Fatal(err)
	}
	proxyRequests := make(chan string, 4)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyRequests <- r.URL.Host
		if r.Header.Get("Authorization") != "Bearer plan-test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"data":{"used":25,"limit":100}}`)
	}))
	defer proxy.Close()
	base, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	handler := New(base, path, false, provider.NewEngine(base, false)).Handler()
	call := func(method, route, body string, code int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != code {
			t.Fatalf("%s %s returned %d: %s", method, route, rec.Code, rec.Body)
		}
		return rec
	}
	hostPort := strings.TrimPrefix(proxy.URL, "http://")
	if _, _, err := net.SplitHostPort(hostPort); err != nil {
		t.Fatal(err)
	}
	call("PUT", "/api/settings", fmt.Sprintf(`{"proxy_url":%q}`, hostPort), http.StatusNoContent)
	plan := `{"plan":{"name":"My plan","url":"http://quota.example.test/usage","method":"GET","auth_mode":"bearer","windows":[{"label":"额度","value_type":"used","value_path":"data.used","limit_path":"data.limit"}]},"token":"plan-test-token"}`
	rec := call("POST", "/api/plans", plan, http.StatusOK)
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("missing plan id: %s (%v)", rec.Body, err)
	}
	settingsResponse := call("GET", "/api/settings", "", http.StatusOK)
	if strings.Contains(settingsResponse.Body.String(), "plan-test-token") {
		t.Fatal("settings response exposed a plan token")
	}
	prefs, err := config.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := prefs.Apply(base)
	if cfg.ProxyURL != proxy.URL || len(cfg.Providers) != 1 || cfg.Providers[0].Name != "My plan" {
		t.Fatalf("settings did not persist: %+v", cfg)
	}
	snaps := provider.NewEngine(cfg, false).RefreshAll(context.Background())
	if len(snaps) != 1 || len(snaps[0].Windows) != 1 || snaps[0].Windows[0].RemainingPct != 75 {
		t.Fatalf("custom plan did not collect quota: %+v", snaps)
	}
	if host := <-proxyRequests; host != "quota.example.test" {
		t.Fatalf("request did not use configured proxy: %q", host)
	}
	updated := strings.Replace(plan, "My plan", "Renamed plan", 1)
	updated = strings.Replace(updated, `"name":`, fmt.Sprintf(`"id":%q,"name":`, created.ID), 1)
	updated = strings.Replace(updated, `,"token":"plan-test-token"`, "", 1)
	call("PUT", "/api/plans", updated, http.StatusOK)
	prefs, err = config.LoadSettings(path)
	if err != nil || prefs.Apply(base).Providers[0].Name != "Renamed plan" || *prefs.Providers[created.ID].Token != "plan-test-token" {
		t.Fatalf("editing the plan did not preserve its token: %v", err)
	}
	call("DELETE", "/api/plans", fmt.Sprintf(`{"plan":{"id":%q}}`, created.ID), http.StatusOK)
	prefs, err = config.LoadSettings(path)
	if err != nil || len(prefs.CustomPlans) != 0 || len(prefs.Providers) != 0 {
		t.Fatalf("deleting the plan did not remove its settings: %+v, %v", prefs, err)
	}
	if actual, err := os.ReadFile(path); err != nil || string(actual) != string(definitions) {
		t.Fatal("plan editor modified the original definitions")
	}
}

func TestAPIBalanceCollectorPersistsAndDisplaysExactMoney(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.jsonc")
	if err := os.WriteFile(path, []byte(`{"providers":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"balance":12.3400000000000000000001,"currency":"USD"}}`)
	}))
	defer remote.Close()
	base, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	handler := New(base, path, false, provider.NewEngine(base, false)).Handler()
	body := fmt.Sprintf(`{"plan":{"name":"API 账户","url":%q,"method":"GET","auth_mode":"none","display_type":"balance","balances":[{"label":"可用余额","value_path":"data.balance","currency":"CNY","currency_path":"data.currency"}]}}`, remote.URL)
	req := httptest.NewRequest("POST", "/api/plans", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("adding API balance source failed: %d %s", rec.Code, rec.Body)
	}
	prefs, err := config.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := prefs.Apply(base)
	snaps := provider.NewEngine(cfg, false).RefreshAll(context.Background())
	if len(snaps) != 1 || snaps[0].DisplayType != "balance" || len(snaps[0].Windows) != 0 || len(snaps[0].Extras) != 1 {
		t.Fatalf("incorrect balance snapshot: %+v", snaps)
	}
	if got := snaps[0].Extras[0].Value; got != "12.3400000000000000000001 USD" {
		t.Fatalf("balance or currency lost precision: %q", got)
	}
}
