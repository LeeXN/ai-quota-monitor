package provider

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ai-quota-monitor/internal/bridge"
	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/model"
)

func TestAntigravityBrowserAccountsAndUnavailableWindow(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	profile := strings.Repeat("b", 32)
	value := func(n float64) *float64 { return &n }
	push := func(slot, email string, observed time.Time) {
		t.Helper()
		hash := sha256.Sum256([]byte(email))
		r := bridge.AntigravityReading{Type: "antigravity", Version: 1, Profile: profile, Slot: slot, AccountEmail: email, AccountHash: hex.EncodeToString(hash[:]), Plan: "Google AI Pro", ObservedAt: observed.Unix(), Windows: []bridge.AntigravityWindow{
			{Group: "Gemini Models", Period: "weekly", Remaining: value(100)},
			{Group: "Claude and GPT models", Period: "weekly", Remaining: value(0)},
			{Group: "Claude and GPT models", Period: "five_hour", NotApplicable: true},
		}}
		data, _ := json.Marshal(r)
		var in, out bytes.Buffer
		_ = binary.Write(&in, binary.LittleEndian, uint32(len(data)))
		_, _ = in.Write(data)
		if err := bridge.ServeNative(&in, &out); err != nil {
			t.Fatal(err)
		}
		var size uint32
		_ = binary.Read(&out, binary.LittleEndian, &size)
		answer := make([]byte, size)
		_, _ = out.Read(answer)
		if string(answer) != `{"ok":true}` {
			t.Fatalf("native response: %s", answer)
		}
	}
	push("0", "first@example.test", time.Now())
	push("1", "second@example.test", time.Now().Add(-11*time.Minute))
	cfg := &config.Config{Providers: []config.ProviderConfig{{ID: "agy", Name: "Antigravity", Type: "antigravity"}}}
	config.ApplyDefaults(cfg)
	providers := enabledProviders(cfg)
	if len(providers) != 3 {
		t.Fatalf("expected CLI and two browser accounts: %+v", providers)
	}
	byAccount := map[string]model.QuotaSnapshot{}
	for _, p := range providers {
		if p.BridgeAccount != "" {
			snap := fetchAntigravityWeb(p, 20)
			byAccount[snap.Account] = snap
		}
	}
	first, second := byAccount["first@example.test"], byAccount["second@example.test"]
	if first.Status != model.StatusExhausted || len(first.Windows) != 2 || first.Windows[1].RemainingPct != 0 || len(first.Extras) != 1 || first.Extras[0].Value != "暂不适用" {
		t.Fatalf("incorrect values: %+v", first)
	}
	if second.Status != model.StatusUnavailable || len(second.Windows) != 2 {
		t.Fatalf("stale account was not marked stale: %+v", second)
	}
}
