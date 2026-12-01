package provider

import (
	"bytes"
	"context"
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

func TestGeminiAccountSelectionAndFreshness(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	send := func(slot string, ratio float64, observed time.Time) {
		t.Helper()
		r := bridge.Reading{Version: 1, Profile: strings.Repeat("b", 32), Slot: slot, ObservedAt: observed.Unix(), Windows: []bridge.Window{{Kind: 1, Ratio: ratio}}}
		data, _ := json.Marshal(r)
		var input, output bytes.Buffer
		_ = binary.Write(&input, binary.LittleEndian, uint32(len(data)))
		input.Write(data)
		if err := bridge.ServeNative(&input, &output); err != nil {
			t.Fatal(err)
		}
	}
	send("0", .75, time.Now())
	send("1", .15, time.Now().Add(-11*time.Minute))
	if got := fetchGeminiDesktop(config.ProviderConfig{}, 20); got.Status != model.StatusUnavailable {
		t.Fatal("ambiguous default account accepted")
	}
	first := fetchGeminiDesktop(config.ProviderConfig{BridgeAccount: strings.Repeat("b", 32) + "-u0"}, 20)
	if first.Status != model.StatusOK || len(first.Windows) != 1 || first.Windows[0].RemainingPct != 25 || first.Windows[0].UsedPct != 75 {
		t.Fatalf("first = %+v", first)
	}
	second := fetchGeminiDesktop(config.ProviderConfig{IsAccount: true, BridgeAccount: strings.Repeat("b", 32) + "-u1"}, 20)
	if second.Status != model.StatusUnavailable || len(second.Windows) != 1 || second.Windows[0].RemainingPct != 85 || second.Windows[0].UsedPct != 15 || second.Message == "" {
		t.Fatalf("stale second = %+v", second)
	}
	if got := fetchGeminiDesktop(config.ProviderConfig{IsAccount: true}, 20); got.Status != model.StatusUnavailable {
		t.Fatal("unconfigured account accepted")
	}
}

func TestGeminiUsedFractionConvertsToRemaining(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	for _, tc := range []struct{ ratio, remaining float64 }{{0, 100}, {.33, 67}, {1, 0}, {1.25, 0}} {
		r := bridge.Reading{Version: 1, Profile: strings.Repeat("e", 32), Slot: "0", ObservedAt: time.Now().Unix(), Windows: []bridge.Window{{Kind: 1, Ratio: tc.ratio}}}
		data, _ := json.Marshal(r)
		var input, output bytes.Buffer
		_ = binary.Write(&input, binary.LittleEndian, uint32(len(data)))
		input.Write(data)
		if err := bridge.ServeNative(&input, &output); err != nil {
			t.Fatal(err)
		}
		snap := fetchGeminiDesktop(config.ProviderConfig{}, 20)
		if len(snap.Windows) != 1 || snap.Windows[0].RemainingPct != tc.remaining {
			t.Fatalf("ratio %v: %+v", tc.ratio, snap)
		}
	}
}

func TestEngineDiscoversGeminiAccountsWithoutManualConfiguration(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	profile := strings.Repeat("d", 32)
	hash := func(email string) string { sum := sha256.Sum256([]byte(email)); return hex.EncodeToString(sum[:]) }
	first, second := "first@example.com", "second@example.com"
	discovery := bridge.Discovery{Type: "accounts", Version: 1, Profile: profile, ObservedAt: time.Now().Unix(), Accounts: []bridge.DiscoveredAccount{
		{Slot: "0", Email: first, AccountHash: hash(first)}, {Slot: "1", Email: second, AccountHash: hash(second)},
	}}
	push := func(v any) {
		t.Helper()
		data, _ := json.Marshal(v)
		var input, output bytes.Buffer
		_ = binary.Write(&input, binary.LittleEndian, uint32(len(data)))
		input.Write(data)
		if err := bridge.ServeNative(&input, &output); err != nil {
			t.Fatal(err)
		}
	}
	push(discovery)
	push(bridge.Reading{Version: 1, Profile: profile, Slot: "0", AccountHash: hash(first), AccountEmail: first, ObservedAt: time.Now().Unix(), Windows: []bridge.Window{{Kind: 1, Ratio: .33}}})
	cfg := &config.Config{Providers: []config.ProviderConfig{{ID: "gemini", Name: "Gemini", Type: "gemini_desktop"}}}
	config.ApplyDefaults(cfg)
	snaps := NewEngine(cfg, false).RefreshAll(context.Background())
	if len(snaps) != 2 || snaps[0].Account != first || snaps[0].SourceID != "gemini" || snaps[0].Windows[0].RemainingPct != 67 || snaps[1].Account != second || snaps[1].Status != model.StatusUnavailable {
		t.Fatalf("discovered snapshots = %+v", snaps)
	}
	// An explicitly configured account replaces its automatic copy rather than duplicating it.
	cfg.Providers = append(cfg.Providers, config.ProviderConfig{ID: "explicit", SourceID: "gemini", IsAccount: true, Name: "Work", Type: "gemini_desktop", BridgeAccount: profile + "-a" + hash(second)})
	snaps = NewEngine(cfg, false).RefreshAll(context.Background())
	if len(snaps) != 2 || snaps[1].ID != "explicit" {
		t.Fatalf("duplicated explicit account: %+v", snaps)
	}
}

func TestAGYVersionGate(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    bool
	}{{"agy 1.1.10", false}, {"1.1.11", true}, {"1.5.20", true}, {"2.0.0", true}, {"unknown", false}} {
		if got := supportsAGYUsage(tc.version); got != tc.want {
			t.Errorf("supportsAGYUsage(%q) = %v", tc.version, got)
		}
	}
}

func TestBrowserPushKeepsRemoteSnapshotAndPollingDeadline(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	cfg := &config.Config{Providers: []config.ProviderConfig{{ID: "remote", Type: "http_json"}, {ID: "gemini", Type: "gemini_desktop"}}}
	config.ApplyDefaults(cfg)
	if cfg.RefreshIntervalSec != 600 {
		t.Fatalf("default interval: %d", cfg.RefreshIntervalSec)
	}
	e := NewEngine(cfg, false)
	checked := time.Now().Add(-time.Minute)
	e.updated = checked
	e.last = []model.QuotaSnapshot{{ID: "remote", Type: "http_json", Plan: "cached", CheckedAt: checked}}
	r := bridge.Reading{Version: 1, Profile: strings.Repeat("a", 32), Slot: "0", ObservedAt: time.Now().Unix(), Windows: []bridge.Window{{Kind: 1, Ratio: .25}}}
	data, _ := json.Marshal(r)
	var in, out bytes.Buffer
	_ = binary.Write(&in, binary.LittleEndian, uint32(len(data)))
	in.Write(data)
	if err := bridge.ServeNative(&in, &out); err != nil {
		t.Fatal(err)
	}
	if !e.SyncBrowserReadings() {
		t.Fatal("browser push deferred on idle engine")
	}
	e.RefreshIfDue()
	snapshots, updated, busy := e.Snapshot()
	if busy || !updated.Equal(checked) || len(snapshots) != 2 || snapshots[0].Plan != "cached" || !snapshots[0].CheckedAt.Equal(checked) || len(snapshots[1].Windows) != 1 || snapshots[1].Windows[0].RemainingPct != 75 {
		t.Fatalf("browser sync: %v %v %+v", updated, busy, snapshots)
	}
}
