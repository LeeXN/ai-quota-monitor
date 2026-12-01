package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ai-quota-monitor/internal/bridge"
	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/model"
	"ai-quota-monitor/internal/provider"
)

func TestAccountsKeepSeparateCredentials(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		used := 10
		if r.Header.Get("Authorization") == "Bearer second-token" {
			used = 60
		}
		if r.Header.Get("Authorization") != "Bearer first-token" && used != 60 {
			w.WriteHeader(401)
			return
		}
		fmt.Fprintf(w, `{"rate_limit":{"primary_window":{"used_percent":%d}}}`, used)
	}))
	defer upstream.Close()
	path := filepath.Join(t.TempDir(), "config.jsonc")
	definitions := fmt.Sprintf(`{"providers":[{"id":"codex","name":"Codex","type":"openai_codex","endpoint":%q,"auth":{"token":"first-token"}}]}`, upstream.URL)
	if err := os.WriteFile(path, []byte(definitions), 0600); err != nil {
		t.Fatal(err)
	}
	base, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	engine := provider.NewEngine(base, false)
	handler := New(base, path, false, engine).Handler()
	call := func(method, route, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, route, rec.Code, rec.Body)
		}
		return rec
	}
	var result struct {
		ID string `json:"id"`
	}
	json.Unmarshal(call("POST", "/api/accounts", `{"base_id":"codex"}`, http.StatusOK).Body.Bytes(), &result)
	if result.ID == "" {
		t.Fatal("account ID missing")
	}
	unconfigured := engine.RefreshAll(context.Background())
	if len(unconfigured) != 2 || unconfigured[1].Status != model.StatusUnavailable {
		t.Fatalf("new account reused credentials: %+v", unconfigured)
	}
	call("PUT", "/api/settings", fmt.Sprintf(`{"providers":{%q:{"name":"Second account","token":"second-token"}}}`, result.ID), http.StatusNoContent)
	actual := engine.RefreshAll(context.Background())
	if len(actual) != 2 || actual[0].Windows[0].RemainingPct != 90 || actual[1].Windows[0].RemainingPct != 40 {
		t.Fatalf("wrong account quotas: %+v", actual)
	}
	call("DELETE", "/api/accounts", fmt.Sprintf(`{"id":%q}`, result.ID), http.StatusOK)
	prefs, err := config.LoadSettings(path)
	if err != nil || len(prefs.Accounts) != 0 || len(prefs.Providers) != 0 {
		t.Fatalf("account not deleted: %+v, %v", prefs, err)
	}
}

func TestDeletedGeminiAccountDoesNotReturnAfterRediscovery(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	profile := strings.Repeat("a", 32)
	makeAccount := func(slot, email string) bridge.DiscoveredAccount {
		sum := sha256.Sum256([]byte(email))
		return bridge.DiscoveredAccount{Slot: slot, Email: email, AccountHash: hex.EncodeToString(sum[:])}
	}
	one, two := makeAccount("0", "first@example.test"), makeAccount("1", "second@example.test")
	discovery := bridge.Discovery{Type: "accounts", Version: 1, Profile: profile, ObservedAt: time.Now().Unix(), Accounts: []bridge.DiscoveredAccount{one, two}}
	push := func(value any) {
		t.Helper()
		data, _ := json.Marshal(value)
		var in, out bytes.Buffer
		_ = binary.Write(&in, binary.LittleEndian, uint32(len(data)))
		_, _ = in.Write(data)
		if err := bridge.ServeNative(&in, &out); err != nil {
			t.Fatal(err)
		}
	}
	push(discovery)
	path := filepath.Join(t.TempDir(), "config.jsonc")
	if err := os.WriteFile(path, []byte(`{"providers":[{"id":"gemini","name":"Gemini","type":"gemini_desktop"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	base, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	engine := provider.NewEngine(base, false)
	handler := New(base, path, false, engine).Handler()
	call := func(method, route, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, route, rec.Code, rec.Body)
		}
		return rec
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(call("POST", "/api/accounts", `{"base_id":"gemini"}`, 200).Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	binding := profile + "-a" + two.AccountHash
	call("PUT", "/api/settings", fmt.Sprintf(`{"providers":{%q:{"bridge_account":%q}}}`, created.ID, binding), 204)
	if got := engine.RefreshAll(context.Background()); len(got) != 2 {
		t.Fatalf("before deletion: %+v", got)
	}
	call("DELETE", "/api/accounts", fmt.Sprintf(`{"id":%q}`, created.ID), 200)
	push(discovery)
	if got := engine.RefreshAll(context.Background()); len(got) != 1 || got[0].Account != one.Email {
		t.Fatalf("deleted account returned after discovery: %+v", got)
	}
	// Deletion is scoped to the Google identity, even in a new browser profile.
	discovery.Profile = strings.Repeat("b", 32)
	push(discovery)
	prefs, err := config.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	restarted := provider.NewEngine(prefs.Apply(base), false)
	if got := restarted.RefreshAll(context.Background()); len(got) != 1 || got[0].Account != one.Email {
		t.Fatalf("deleted identity returned after restart: %+v", got)
	}
	identity := bridge.IdentityKey(binding)
	call("POST", "/api/accounts/restore", fmt.Sprintf(`{"base_id":"gemini","identity_key":%q}`, identity), 200)
	if got := engine.RefreshAll(context.Background()); len(got) != 2 {
		t.Fatalf("restored identity missing or duplicated: %+v", got)
	}
	call("POST", "/api/accounts/restore", fmt.Sprintf(`{"base_id":"gemini","identity_key":%q}`, identity), 404)
}

func TestRemoveAutomaticallyDiscoveredGeminiAccountAndRestore(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	profile := strings.Repeat("c", 32)
	email := "detected@example.test"
	sum := sha256.Sum256([]byte(email))
	account := bridge.DiscoveredAccount{Slot: "0", Email: email, AccountHash: hex.EncodeToString(sum[:])}
	discovery := bridge.Discovery{Type: "accounts", Version: 1, Profile: profile, ObservedAt: time.Now().Unix(), Accounts: []bridge.DiscoveredAccount{account}}
	data, _ := json.Marshal(discovery)
	var in, out bytes.Buffer
	_ = binary.Write(&in, binary.LittleEndian, uint32(len(data)))
	_, _ = in.Write(data)
	if err := bridge.ServeNative(&in, &out); err != nil {
		t.Fatal(err)
	}
	binding := profile + "-a" + account.AccountHash
	path := filepath.Join(t.TempDir(), "config.jsonc")
	// Exercise a base source already pinned by an older version.
	definitions := fmt.Sprintf(`{"providers":[{"id":"gemini","name":"Gemini","type":"gemini_desktop","bridge_account":%q}]}`, binding)
	if err := os.WriteFile(path, []byte(definitions), 0600); err != nil {
		t.Fatal(err)
	}
	base, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	engine := provider.NewEngine(base, false)
	handler := New(base, path, false, engine).Handler()
	call := func(method, route, body string, want int) {
		t.Helper()
		req := httptest.NewRequest(method, route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, route, rec.Code, rec.Body)
		}
	}
	call("DELETE", "/api/accounts", fmt.Sprintf(`{"base_id":"gemini","bridge_account":%q}`, binding), 200)
	if got := engine.RefreshAll(context.Background()); len(got) != 0 {
		t.Fatalf("removed last account still shown: %+v", got)
	}
	prefs, err := config.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := prefs.Apply(base).Providers[0].BridgeAccount; got != binding {
		t.Fatalf("base binding lost while hidden: %q", got)
	}
	call("POST", "/api/accounts/restore", fmt.Sprintf(`{"base_id":"gemini","identity_key":%q}`, bridge.IdentityKey(binding)), 200)
	if got := engine.RefreshAll(context.Background()); len(got) != 1 || got[0].Account != email {
		t.Fatalf("restored account not shown: %+v", got)
	}
	call("DELETE", "/api/accounts", `{"base_id":"gemini","bridge_account":"not-known"}`, 404)
}

func TestDeletingLegacyGeminiSlotHidesIdentifiedAccount(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	profile := strings.Repeat("d", 32)
	email := "legacy@example.test"
	sum := sha256.Sum256([]byte(email))
	account := bridge.DiscoveredAccount{Slot: "0", Email: email, AccountHash: hex.EncodeToString(sum[:])}
	discovery := bridge.Discovery{Type: "accounts", Version: 1, Profile: profile, ObservedAt: time.Now().Unix(), Accounts: []bridge.DiscoveredAccount{account}}
	var in, out bytes.Buffer
	reading := bridge.Reading{Version: 1, Profile: profile, Slot: "0", AccountHash: account.AccountHash, AccountEmail: email, ObservedAt: time.Now().Unix(), Windows: []bridge.Window{{Kind: 1, Ratio: .4}}}
	for _, value := range []any{discovery, reading} {
		data, _ := json.Marshal(value)
		_ = binary.Write(&in, binary.LittleEndian, uint32(len(data)))
		_, _ = in.Write(data)
	}
	if err := bridge.ServeNative(&in, &out); err != nil {
		t.Fatal(err)
	}
	legacy := profile + "-u0"
	path := filepath.Join(t.TempDir(), "config.jsonc")
	definitions := fmt.Sprintf(`{"providers":[{"id":"gemini","name":"Gemini","type":"gemini_desktop","bridge_account":%q}]}`, legacy)
	if err := os.WriteFile(path, []byte(definitions), 0600); err != nil {
		t.Fatal(err)
	}
	base, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	engine := provider.NewEngine(base, false)
	handler := New(base, path, false, engine).Handler()
	if got := engine.RefreshAll(context.Background()); len(got) != 1 || got[0].Account != email || len(got[0].Windows) != 1 || got[0].Windows[0].RemainingPct != 60 {
		t.Fatalf("legacy slot did not resolve to the identified account: %+v", got)
	}
	req := httptest.NewRequest("DELETE", "/api/accounts", strings.NewReader(fmt.Sprintf(`{"base_id":"gemini","bridge_account":%q}`, legacy)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if got := engine.RefreshAll(context.Background()); len(got) != 0 {
		t.Fatalf("identified account returned after deleting legacy slot: %+v", got)
	}
	prefs, err := config.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	key := bridge.IdentityKey(profile + "-a" + account.AccountHash)
	if len(prefs.HiddenBridgeAccounts["gemini"]) != 1 || prefs.HiddenBridgeAccounts["gemini"][0] != key {
		t.Fatalf("stable identity was not saved: %+v", prefs.HiddenBridgeAccounts)
	}
}

func TestDeletingAGYAccountPreservesUserAndSharedFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.jsonc")
	if err := os.WriteFile(path, []byte(`{"providers":[{"id":"agy","name":"Antigravity","type":"antigravity"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	base, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	engine := provider.NewEngine(base, false)
	handler := New(base, path, false, engine).Handler()
	call := func(method, route, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, route, rec.Code, rec.Body)
		}
		return rec
	}
	add := func() string {
		t.Helper()
		var created struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(call("POST", "/api/accounts", `{"base_id":"agy"}`, 200).Body.Bytes(), &created); err != nil || created.ID == "" {
			t.Fatalf("add account: %+v, %v", created, err)
		}
		return created.ID
	}
	bind := func(id, file string) {
		t.Helper()
		call("PUT", "/api/settings", fmt.Sprintf(`{"providers":{%q:{"agy_usage_file":%q}}}`, id, file), 204)
	}
	remove := func(id string) {
		t.Helper()
		call("DELETE", "/api/accounts", fmt.Sprintf(`{"id":%q}`, id), 200)
	}
	managedPath := func(id string) string {
		digest := sha256.Sum256([]byte(id))
		return filepath.Join(path+".agy", hex.EncodeToString(digest[:])+".json")
	}
	write := func(file string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(`{"synthetic":true}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	first, second := add(), add()
	shared := managedPath(first)
	write(shared)
	bind(first, shared)
	bind(second, shared)
	remove(first)
	if _, err := os.Stat(shared); err != nil {
		t.Fatalf("shared snapshot was deleted: %v", err)
	}
	unsharedID := add()
	unshared := managedPath(unsharedID)
	write(unshared)
	bind(unsharedID, unshared)
	remove(unsharedID)
	if _, err := os.Stat(unshared); !os.IsNotExist(err) {
		t.Fatalf("unused managed snapshot was not deleted: %v", err)
	}
	externalID := add()
	external := filepath.Join(t.TempDir(), "user-usage.json")
	write(external)
	bind(externalID, external)
	remove(externalID)
	if _, err := os.Stat(external); err != nil {
		t.Fatalf("user file was deleted: %v", err)
	}
	prefs, err := config.LoadSettings(path)
	if err != nil || len(prefs.Accounts) != 1 || prefs.Accounts[0].ID != second {
		t.Fatalf("other account changed: %+v, %v", prefs.Accounts, err)
	}
}

func TestDeleteAndRestoreAntigravityBrowserAccount(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	profile := strings.Repeat("e", 32)
	email := "browser@example.test"
	sum := sha256.Sum256([]byte(email))
	remaining := 42.0
	reading := bridge.AntigravityReading{Type: "antigravity", Version: 1, Profile: profile, Slot: "0", AccountEmail: email, AccountHash: hex.EncodeToString(sum[:]), ObservedAt: time.Now().Unix(), Windows: []bridge.AntigravityWindow{{Group: "Gemini Models", Period: "weekly", Remaining: &remaining}}}
	data, _ := json.Marshal(reading)
	var in, out bytes.Buffer
	_ = binary.Write(&in, binary.LittleEndian, uint32(len(data)))
	_, _ = in.Write(data)
	if err := bridge.ServeNative(&in, &out); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.jsonc")
	if err := os.WriteFile(path, []byte(`{"providers":[{"id":"agy","name":"Antigravity","type":"antigravity"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	base, _, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	engine := provider.NewEngine(base, false)
	handler := New(base, path, false, engine).Handler()
	call := func(method, route, body string, want int) {
		t.Helper()
		req := httptest.NewRequest(method, route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, route, rec.Code, rec.Body)
		}
	}
	accounts, err := bridge.AntigravityAccounts()
	if err != nil || len(accounts) != 1 {
		t.Fatalf("browser account missing: %+v, %v", accounts, err)
	}
	call("DELETE", "/api/accounts", fmt.Sprintf(`{"base_id":"agy","bridge_account":%q}`, accounts[0].ID), 200)
	prefs, err := config.LoadSettings(path)
	if err != nil || len(prefs.HiddenBridgeAccounts["agy"]) != 1 || prefs.HiddenBridgeAccounts["agy"][0] != accounts[0].IdentityKey {
		t.Fatalf("account not hidden: %+v, %v", prefs, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := provider.NewEngine(prefs.Apply(base), false).RefreshAll(ctx); len(got) != 1 {
		t.Fatalf("hidden browser account returned: %+v", got)
	}
	call("POST", "/api/accounts/restore", fmt.Sprintf(`{"base_id":"agy","identity_key":%q}`, accounts[0].IdentityKey), 200)
	if got := engine.RefreshAll(ctx); len(got) != 2 {
		t.Fatalf("browser account not restored: %+v", got)
	}
}
