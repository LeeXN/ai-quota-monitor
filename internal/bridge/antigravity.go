package bridge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// AntigravityWindow contains only an explicitly displayed quota value.
// A nil Remaining means the page reports that this window does not apply.
type AntigravityWindow struct {
	Group         string   `json:"group"`
	Period        string   `json:"period"`
	Remaining     *float64 `json:"remaining_pct,omitempty"`
	NotApplicable bool     `json:"not_applicable,omitempty"`
	Reset         int64    `json:"reset,omitempty"`
}

type AntigravityReading struct {
	Type         string              `json:"type"`
	Version      int                 `json:"version"`
	Profile      string              `json:"profile"`
	Slot         string              `json:"slot"`
	AccountHash  string              `json:"account_hash,omitempty"`
	AccountEmail string              `json:"account_email,omitempty"`
	Plan         string              `json:"plan,omitempty"`
	Windows      []AntigravityWindow `json:"windows"`
	ObservedAt   int64               `json:"observed_at"`
}

func (r AntigravityReading) ID() string {
	if r.AccountHash != "" {
		return r.Profile + "-a" + r.AccountHash
	}
	return r.Profile + "-u" + r.Slot
}

func (r AntigravityReading) Validate(now time.Time) error {
	if r.Type != "antigravity" || r.Version != 1 || len(r.Profile) != 32 || len(r.Slot) < 1 || len(r.Slot) > 3 || strings.Trim(r.Slot, "0123456789") != "" {
		return errors.New("invalid browser account")
	}
	if _, err := hex.DecodeString(r.Profile); err != nil {
		return errors.New("invalid profile")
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
		return errors.New("invalid email")
	}
	if r.ObservedAt > now.Unix()+60 || r.ObservedAt < now.Add(-7*24*time.Hour).Unix() || len(r.Plan) > 80 || strings.ContainsAny(r.Plan, "\r\n\t") {
		return errors.New("invalid observation")
	}
	if len(r.Windows) == 0 || len(r.Windows) > 40 {
		return errors.New("invalid windows")
	}
	seen, displayed := map[string]bool{}, false
	for _, w := range r.Windows {
		group := strings.TrimSpace(w.Group)
		if group == "" || group != w.Group || len(group) > 96 || strings.ContainsAny(group, "\r\n\t") || (w.Period != "weekly" && w.Period != "five_hour") || w.Reset < 0 {
			return errors.New("invalid window")
		}
		key := group + "|" + w.Period
		if seen[key] || (w.NotApplicable && w.Remaining != nil) || (!w.NotApplicable && w.Remaining == nil) {
			return errors.New("ambiguous window")
		}
		seen[key] = true
		if w.Remaining != nil {
			if math.IsNaN(*w.Remaining) || math.IsInf(*w.Remaining, 0) || *w.Remaining < 0 || *w.Remaining > 100 {
				return errors.New("invalid percentage")
			}
			displayed = true
		}
	}
	if !displayed {
		return errors.New("no quota shown")
	}
	return nil
}

func saveAntigravity(r AntigravityReading) error {
	if err := r.Validate(time.Now()); err != nil {
		return err
	}
	dir, err := dataDir()
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "antigravity-readings")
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
	if closeErr := file.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		return writeErr
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	if r.AccountHash != "" {
		old := sha256.Sum256([]byte(r.Profile + "-u" + r.Slot))
		_ = os.Remove(filepath.Join(dir, hex.EncodeToString(old[:])+".json"))
	}
	return nil
}

func AntigravityReadings() ([]AntigravityReading, error) {
	dirs, err := dataDirs()
	if err != nil {
		return nil, err
	}
	byID := map[string]AntigravityReading{}
	for _, base := range dirs {
		dir := filepath.Join(base, "antigravity-readings")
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
			if err != nil || len(data) > 16384 {
				continue
			}
			var r AntigravityReading
			if json.Unmarshal(data, &r) == nil && r.Validate(time.Now()) == nil {
				id := r.ID()
				if prev, ok := byID[id]; !ok || r.ObservedAt > prev.ObservedAt {
					byID[id] = r
				}
			}
		}
	}
	result := make([]AntigravityReading, 0, len(byID))
	for _, r := range byID {
		result = append(result, r)
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].ObservedAt > result[j].ObservedAt })
	return result, nil
}

func AntigravityAccounts() ([]Account, error) {
	readings, err := AntigravityReadings()
	if err != nil {
		return nil, err
	}
	result := make([]Account, 0, len(readings))
	for _, r := range readings {
		label := fmt.Sprintf("浏览器 %s · 账号槽位 %s（切换登录后请重新确认）", r.Profile[:6], r.Slot)
		if r.AccountEmail != "" {
			label = r.AccountEmail + " · 浏览器 " + r.Profile[:6]
		}
		result = append(result, Account{ID: r.ID(), IdentityKey: IdentityKey(r.ID()), Label: label, Email: r.AccountEmail, Profile: r.Profile, Slot: r.Slot, ObservedAt: r.ObservedAt})
	}
	return result, nil
}
