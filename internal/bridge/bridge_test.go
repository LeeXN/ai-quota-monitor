package bridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNativeMessagesAreAccountIsolatedAndContainOnlyQuota(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	reading := Reading{Version: 1, Profile: strings.Repeat("a", 32), Slot: "0", ObservedAt: time.Now().Unix(),
		Windows: []Window{{Kind: 1, Ratio: .75, Reset: time.Now().Add(time.Hour).Unix()}}}
	raw, _ := json.Marshal(reading)
	raw = bytes.Replace(raw, []byte(`"version":1`), []byte(`"cookie":"must-not-be-saved","version":1`), 1)
	var in, out bytes.Buffer
	_ = binary.Write(&in, binary.LittleEndian, uint32(len(raw)))
	in.Write(raw)
	if err := ServeNative(&in, &out); err != nil {
		t.Fatal(err)
	}
	var size uint32
	if err := binary.Read(&out, binary.LittleEndian, &size); err != nil {
		t.Fatal(err)
	}
	answer := make([]byte, size)
	_, _ = out.Read(answer)
	if string(answer) != `{"ok":true}` {
		t.Fatalf("native reply = %s", answer)
	}
	reading.Slot = "1"
	reading.Windows[0].Ratio = .42
	if err := save(reading); err != nil {
		t.Fatal(err)
	}
	readings, err := Readings()
	if err != nil || len(readings) != 2 || readings[0].ID() == readings[1].ID() {
		t.Fatalf("accounts = %+v, err = %v", readings, err)
	}
	dir, _ := dataDir()
	files, err := os.ReadDir(filepath.Join(dir, "readings"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, _ := os.ReadFile(filepath.Join(dir, "readings", file.Name()))
		if bytes.Contains(data, []byte("must-not-be-saved")) {
			t.Fatal("cache contains browser credential")
		}
	}
	reading.Windows[0].Ratio = 1.6
	if err := save(reading); err == nil {
		t.Fatal("invalid ratio was accepted")
	}
}

func TestDiscoveryIncludesAccountsWithoutQuotaAndDropsOldSlots(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	makeAccount := func(slot, email string) DiscoveredAccount {
		sum := sha256.Sum256([]byte(email))
		return DiscoveredAccount{Slot: slot, Email: email, AccountHash: hex.EncodeToString(sum[:])}
	}
	first := makeAccount("0", "first@example.com")
	second := makeAccount("1", "second@example.com")
	discovery := Discovery{Type: "accounts", Version: 1, Profile: strings.Repeat("c", 32), Accounts: []DiscoveredAccount{first, second}, ObservedAt: time.Now().Unix()}
	if err := saveDiscovery(discovery); err != nil {
		t.Fatal(err)
	}
	accounts, err := Accounts()
	if err != nil || len(accounts) != 2 || accounts[0].Email != first.Email || accounts[1].Email != second.Email {
		t.Fatalf("accounts = %+v, %v", accounts, err)
	}
	reading := Reading{Version: 1, Profile: discovery.Profile, Slot: "0", AccountHash: first.AccountHash, AccountEmail: first.Email, ObservedAt: time.Now().Unix(), Windows: []Window{{Kind: 1, Ratio: .25}}}
	if err := save(reading); err != nil {
		t.Fatal(err)
	}
	discovery.Accounts = []DiscoveredAccount{second}
	if err := saveDiscovery(discovery); err != nil {
		t.Fatal(err)
	}
	accounts, err = Accounts()
	if err != nil || len(accounts) != 1 || accounts[0].Email != second.Email {
		t.Fatalf("signed-out account remains discoverable: %+v, %v", accounts, err)
	}
	reading.AccountEmail = second.Email
	if err := save(reading); err == nil {
		t.Fatal("accepted an email which does not match the account hash")
	}
}

func TestResolveAccountIDOnlyUsesUnambiguousSlot(t *testing.T) {
	profile := strings.Repeat("d", 32)
	old := profile + "-u0"
	first := profile + "-a" + strings.Repeat("a", 64)
	second := profile + "-a" + strings.Repeat("b", 64)
	accounts := []Account{{ID: first, Profile: profile, Slot: "0"}}
	if got := ResolveAccountID(old, accounts); got != first {
		t.Fatalf("slot did not resolve: %q", got)
	}
	accounts = append(accounts, Account{ID: second, Profile: profile, Slot: "0"})
	if got := ResolveAccountID(old, accounts); got != old {
		t.Fatalf("ambiguous slot resolved to %q", got)
	}
	if got := ResolveAccountID(first, accounts); got != first {
		t.Fatalf("identified account changed to %q", got)
	}
}
