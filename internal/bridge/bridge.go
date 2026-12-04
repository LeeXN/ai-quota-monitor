// Package bridge receives quota-only snapshots from the local Gemini browser extension.
package bridge

import (
	"crypto/sha256"
	"embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const ExtensionID = "gfajbkpabipcjlppmhakedfgbnkggkgf"
const HostName = "local.ai_quota_monitor.gemini"

//go:embed all:extension
var extension embed.FS

type Window struct {
	Kind  int     `json:"kind"`
	Ratio float64 `json:"ratio"`
	Reset int64   `json:"reset"`
}

type Reading struct {
	Version      int      `json:"version"`
	Profile      string   `json:"profile"`
	Slot         string   `json:"slot"`
	AccountHash  string   `json:"account_hash,omitempty"`
	AccountEmail string   `json:"account_email,omitempty"`
	Tier         int      `json:"tier,omitempty"`
	Windows      []Window `json:"windows"`
	ObservedAt   int64    `json:"observed_at"`
}

type Account struct {
	ID          string `json:"id"`
	IdentityKey string `json:"identity_key"`
	Label       string `json:"label"`
	Email       string `json:"email,omitempty"`
	Profile     string `json:"profile,omitempty"`
	Slot        string `json:"slot,omitempty"`
	ObservedAt  int64  `json:"observed_at"`
}

// IdentityKey keeps a verified Google account hidden across browser profiles.
// Unidentified legacy slots remain scoped to the original browser profile.
func IdentityKey(id string) string {
	if len(id) == 98 && id[32:34] == "-a" {
		if _, err := hex.DecodeString(id[:32]); err == nil {
			if _, err := hex.DecodeString(id[34:]); err == nil {
				return "account:" + strings.ToLower(id[34:])
			}
		}
	}
	return "binding:" + id
}

// ResolveAccountID upgrades an old browser-slot binding when the current
// discovery identifies exactly one account in that slot.
func ResolveAccountID(id string, accounts []Account) string {
	if strings.HasPrefix(IdentityKey(id), "account:") {
		return id
	}
	resolved := ""
	for _, account := range accounts {
		if account.Profile == "" || account.Slot == "" || id != account.Profile+"-u"+account.Slot || !strings.HasPrefix(IdentityKey(account.ID), "account:") {
			continue
		}
		if resolved != "" && resolved != account.ID {
			return id
		}
		resolved = account.ID
	}
	if resolved != "" {
		return resolved
	}
	return id
}

type DiscoveredAccount struct {
	Slot        string `json:"slot"`
	Email       string `json:"email"`
	AccountHash string `json:"account_hash"`
}

type Discovery struct {
	Type       string              `json:"type"`
	Version    int                 `json:"version"`
	Profile    string              `json:"profile"`
	Accounts   []DiscoveredAccount `json:"accounts"`
	ObservedAt int64               `json:"observed_at"`
}

func validEmail(email, hash string) bool {
	if email == "" || len(email) > 254 || email != strings.ToLower(strings.TrimSpace(email)) || strings.Count(email, "@") != 1 || strings.ContainsAny(email, "\r\n \t") {
		return false
	}
	parts := strings.Split(email, "@")
	if parts[0] == "" || !strings.Contains(parts[1], ".") {
		return false
	}
	sum := sha256.Sum256([]byte(email))
	return hash == hex.EncodeToString(sum[:])
}

func (r Reading) ID() string {
	if r.AccountHash != "" {
		return r.Profile + "-a" + r.AccountHash
	}
	return r.Profile + "-u" + r.Slot
}

func (d Discovery) Validate(now time.Time) error {
	if d.Type != "accounts" || d.Version != 1 || len(d.Profile) != 32 || len(d.Accounts) == 0 || len(d.Accounts) > 20 || d.ObservedAt > now.Unix()+60 || d.ObservedAt < now.Add(-7*24*time.Hour).Unix() {
		return errors.New("invalid discovery")
	}
	if _, err := hex.DecodeString(d.Profile); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, a := range d.Accounts {
		if len(a.Slot) < 1 || len(a.Slot) > 3 || strings.Trim(a.Slot, "0123456789") != "" || !validEmail(a.Email, a.AccountHash) || seen[a.AccountHash] {
			return errors.New("invalid discovered account")
		}
		seen[a.AccountHash] = true
	}
	return nil
}

func (r Reading) Validate(now time.Time) error {
	if r.Version != 1 || len(r.Profile) != 32 || len(r.Slot) < 1 || len(r.Slot) > 3 {
		return errors.New("invalid account")
	}
	if _, err := hex.DecodeString(r.Profile); err != nil || strings.Trim(r.Slot, "0123456789") != "" {
		return errors.New("invalid account")
	}
	if r.AccountHash != "" {
		if len(r.AccountHash) != 64 || r.AccountHash != strings.ToLower(r.AccountHash) {
			return errors.New("invalid account hash")
		}
		if _, err := hex.DecodeString(r.AccountHash); err != nil {
			return errors.New("invalid account hash")
		}
	}
	if r.AccountEmail != "" && !validEmail(r.AccountEmail, r.AccountHash) {
		return errors.New("invalid account email")
	}
	if r.ObservedAt > now.Unix()+60 || r.ObservedAt < now.Add(-7*24*time.Hour).Unix() {
		return errors.New("invalid observation time")
	}
	if len(r.Windows) == 0 || len(r.Windows) > 2 {
		return errors.New("invalid windows")
	}
	seen := map[int]bool{}
	for _, w := range r.Windows {
		if (w.Kind != 1 && w.Kind != 2) || seen[w.Kind] || math.IsNaN(w.Ratio) || math.IsInf(w.Ratio, 0) || w.Ratio < 0 || w.Ratio > 1.5 || w.Reset < 0 {
			return errors.New("invalid window")
		}
		seen[w.Kind] = true
	}
	return nil
}

func dataDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		var err error
		base, err = os.UserConfigDir()
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(base, "ai-quota-monitor", "gemini-bridge"), nil
}

func ExtensionDir() (string, error) {
	dir, err := dataDir()
	return filepath.Join(dir, "extension"), err
}

func dataDirs() ([]string, error) {
	primary, err := dataDir()
	if err != nil {
		return nil, err
	}
	dirs := []string{primary}
	if runtime.GOOS != "linux" || os.Getenv("LOCALAPPDATA") != "" {
		return dirs, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return dirs, nil
	}
	matches, _ := filepath.Glob(filepath.Join(home, "snap", "*", "current", ".config", "ai-quota-monitor", "gemini-bridge"))
	for _, m := range matches {
		if m == primary {
			continue
		}
		if info, err := os.Stat(m); err == nil && info.IsDir() {
			dirs = append(dirs, m)
		}
	}
	return dirs, nil
}

// Revision changes when the native host atomically updates account data.
func Revision() time.Time {
	dirs, err := dataDirs()
	if err != nil {
		return time.Time{}
	}
	var latest time.Time
	for _, dir := range dirs {
		for _, name := range []string{"readings", "profiles", "antigravity-readings"} {
			if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.ModTime().After(latest) {
				latest = info.ModTime()
			}
		}
	}
	return latest
}

// Install stages the extension and registers a per-user native messaging host.
func Install(executable string) (string, error) {
	if abs, err := filepath.Abs(executable); err == nil {
		executable = abs
	}
	dir, err := dataDir()
	if err != nil {
		return "", err
	}
	extDir := filepath.Join(dir, "extension")
	if err := os.MkdirAll(extDir, 0700); err != nil {
		return "", err
	}
	err = fs.WalkDir(extension, "extension", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative := strings.TrimPrefix(name, "extension")
		target := filepath.Join(extDir, filepath.FromSlash(strings.TrimPrefix(relative, "/")))
		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		data, err := extension.ReadFile(name)
		if err != nil {
			return err
		}
		return replaceFile(target, data)
	})
	if err != nil {
		return "", err
	}
	manifest := map[string]any{
		"name": HostName, "description": "AI quota monitor local Gemini bridge", "path": executable,
		"type": "stdio", "allowed_origins": []string{"chrome-extension://" + ExtensionID + "/"},
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", err
	}
	manifestPath := filepath.Join(dir, "native-host.json")
	if err := replaceFile(manifestPath, data); err != nil {
		return "", err
	}
	if err := registerHost(manifestPath); err != nil {
		return "", err
	}
	return extDir, replaceFile(filepath.Join(dir, "installed-version"), []byte(bundledVersion()))
}

// UpgradeIfInstalled updates only an already installed connector and its host.
func UpgradeIfInstalled(executable string) (bool, error) {
	dir, err := dataDir()
	if err != nil {
		return false, err
	}
	if _, err := os.Stat(filepath.Join(dir, "native-host.json")); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if _, err := os.Stat(filepath.Join(dir, "extension", "manifest.json")); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	_, err = Install(executable)
	return true, err
}

func save(r Reading) error {
	if err := r.Validate(time.Now()); err != nil {
		return err
	}
	dir, err := dataDir()
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "readings")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(r.ID()))
	path := filepath.Join(dir, hex.EncodeToString(sum[:])+".json")
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".reading-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	if r.AccountHash != "" {
		fallback := sha256.Sum256([]byte(r.Profile + "-u" + r.Slot))
		_ = os.Remove(filepath.Join(dir, hex.EncodeToString(fallback[:])+".json"))
	}
	return nil
}

func saveDiscovery(d Discovery) error {
	if err := d.Validate(time.Now()); err != nil {
		return err
	}
	dir, err := dataDir()
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "profiles")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".profile-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filepath.Join(dir, d.Profile+".json"))
}

func discoveries() ([]Discovery, error) {
	dirs, err := dataDirs()
	if err != nil {
		return nil, err
	}
	byProfile := map[string]Discovery{}
	for _, base := range dirs {
		dir := filepath.Join(base, "profiles")
		files, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			continue
		}
		for _, file := range files {
			if file.IsDir() || !strings.HasSuffix(file.Name(), ".json") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, file.Name()))
			if err != nil || len(data) > 16384 {
				continue
			}
			var d Discovery
			if json.Unmarshal(data, &d) == nil && d.Validate(time.Now()) == nil && file.Name() == d.Profile+".json" {
				if prev, ok := byProfile[d.Profile]; !ok || d.ObservedAt > prev.ObservedAt {
					byProfile[d.Profile] = d
				}
			}
		}
	}
	result := make([]Discovery, 0, len(byProfile))
	for _, d := range byProfile {
		result = append(result, d)
	}
	return result, nil
}

// Readings omits invalid and expired data rather than fabricating a quota.
func Readings() ([]Reading, error) {
	dirs, err := dataDirs()
	if err != nil {
		return nil, err
	}
	byID := map[string]Reading{}
	for _, base := range dirs {
		dir := filepath.Join(base, "readings")
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil || len(data) > 8192 {
				continue
			}
			var reading Reading
			if json.Unmarshal(data, &reading) == nil && reading.Validate(time.Now()) == nil {
				id := reading.ID()
				if prev, ok := byID[id]; !ok || reading.ObservedAt > prev.ObservedAt {
					byID[id] = reading
				}
			}
		}
	}
	result := make([]Reading, 0, len(byID))
	for _, r := range byID {
		result = append(result, r)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ObservedAt > result[j].ObservedAt })
	return result, nil
}

func Accounts() ([]Account, error) {
	discovered, err := discoveries()
	if err != nil {
		return nil, err
	}
	readings, err := Readings()
	if err != nil {
		return nil, err
	}
	accounts := make([]Account, 0, len(readings))
	seen := map[string]bool{}
	profiles := map[string]bool{}
	for _, d := range discovered {
		profiles[d.Profile] = true
		for _, a := range d.Accounts {
			id := d.Profile + "-a" + a.AccountHash
			seen[id] = true
			accounts = append(accounts, Account{ID: id, IdentityKey: IdentityKey(id), Label: a.Email + " · 浏览器 " + d.Profile[:6], Email: a.Email, Profile: d.Profile, Slot: a.Slot, ObservedAt: d.ObservedAt})
		}
	}
	for _, r := range readings {
		if seen[r.ID()] || profiles[r.Profile] {
			continue
		}
		label := fmt.Sprintf("浏览器 %s · 账号槽位 %s（切换登录后请重新确认）", r.Profile[:6], r.Slot)
		if r.AccountHash != "" {
			label = fmt.Sprintf("浏览器 %s · 账号 %s（槽位 %s）", r.Profile[:6], r.AccountHash[:6], r.Slot)
		}
		if r.AccountEmail != "" {
			label = r.AccountEmail + " · 浏览器 " + r.Profile[:6]
		}
		accounts = append(accounts, Account{ID: r.ID(), IdentityKey: IdentityKey(r.ID()), Label: label, Email: r.AccountEmail, Profile: r.Profile, Slot: r.Slot, ObservedAt: r.ObservedAt})
	}
	sort.SliceStable(accounts, func(i, j int) bool {
		if accounts[i].Profile != accounts[j].Profile {
			return accounts[i].Profile < accounts[j].Profile
		}
		left, _ := strconv.Atoi(accounts[i].Slot)
		right, _ := strconv.Atoi(accounts[j].Slot)
		return left < right
	})
	return accounts, nil
}

// ServeNative uses the Chromium native messaging protocol over stdin/stdout.
// Only normalized quota numbers are accepted; browser cookies never cross it.
func ServeNative(in io.Reader, out io.Writer) error {
	for {
		var size uint32
		if err := binary.Read(in, binary.LittleEndian, &size); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if size == 0 || size > 65536 {
			return errors.New("invalid message size")
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(in, data); err != nil {
			return err
		}
		var envelope struct {
			Type string `json:"type"`
		}
		err := json.Unmarshal(data, &envelope)
		answer := []byte(`{"ok":true}`)
		if err == nil && envelope.Type == "connector-check" {
			answer, err = checkConnector(data)
		} else if err == nil && envelope.Type == "accounts" {
			var d Discovery
			err = json.Unmarshal(data, &d)
			if err == nil {
				err = saveDiscovery(d)
			}
		} else if err == nil && envelope.Type == "antigravity" {
			var r AntigravityReading
			err = json.Unmarshal(data, &r)
			if err == nil {
				err = saveAntigravity(r)
			}
		} else if err == nil && envelope.Type == "" {
			var r Reading
			err = json.Unmarshal(data, &r)
			if err == nil {
				err = save(r)
			}
		} else if err == nil {
			err = errors.New("unknown message type")
		}
		if err != nil {
			answer = []byte(`{"ok":false}`)
		}
		if err := binary.Write(out, binary.LittleEndian, uint32(len(answer))); err != nil {
			return err
		}
		if _, err := out.Write(answer); err != nil {
			return err
		}
	}
}
