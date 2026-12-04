package desktop

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"ai-quota-monitor/internal/i18n"
	"ai-quota-monitor/internal/model"
)

// widgetResetText formats the reset deadline using the snapshot's observation
// time when a provider supplies only a relative duration.
func widgetResetText(window model.QuotaWindow, checkedAt, now time.Time, language string) string {
	var reset time.Time
	if window.ResetsAt != nil && !window.ResetsAt.IsZero() {
		reset = *window.ResetsAt
	} else if window.ResetAfterSec > 0 && window.ResetAfterSec <= math.MaxInt64/int64(time.Second) && !checkedAt.IsZero() {
		reset = checkedAt.Add(time.Duration(window.ResetAfterSec) * time.Second)
	} else {
		return ""
	}

	remaining := reset.Sub(now)
	if remaining <= 0 {
		return i18n.Text(language, "已到重置时间")
	}
	minutes := int64(remaining / time.Minute)
	if remaining%time.Minute != 0 {
		minutes++
	}
	if minutes >= 24*60 {
		hours := (minutes + 59) / 60
		if hours%24 == 0 {
			return i18n.Format(language, "%d天后重置", hours/24)
		}
		return i18n.Format(language, "%d天%d小时后重置", hours/24, hours%24)
	}
	if minutes >= 60 {
		if minutes%60 == 0 {
			return i18n.Format(language, "%d小时后重置", minutes/60)
		}
		return i18n.Format(language, "%d小时%d分后重置", minutes/60, minutes%60)
	}
	return i18n.Format(language, "%d分钟后重置", minutes)
}

type widgetSettings struct {
	X          int32             `json:"x"`
	Y          int32             `json:"y"`
	Positioned bool              `json:"positioned"`
	Light      bool              `json:"light,omitempty"`
	Opacity    int               `json:"opacity"`
	Hidden     bool              `json:"hidden"`
	Selected   string            `json:"selected"`
	Accounts   map[string]string `json:"accounts,omitempty"`
}

type widgetGroup struct {
	ID       string
	Name     string
	Accounts []model.QuotaSnapshot
}

// A source is one card; its accounts are choices within that card.
func widgetGroups(snapshots []model.QuotaSnapshot) []widgetGroup {
	groups := []widgetGroup{}
	positions := map[string]int{}
	for _, snapshot := range snapshots {
		key := snapshot.SourceID
		if key == "" {
			key = snapshot.ID
		}
		index, ok := positions[key]
		if !ok {
			index = len(groups)
			positions[key] = index
			groups = append(groups, widgetGroup{ID: key, Name: snapshot.Name})
		}
		groups[index].Accounts = append(groups[index].Accounts, snapshot)
	}
	return groups
}

func selectedAccount(group widgetGroup, selections map[string]string) model.QuotaSnapshot {
	for _, account := range group.Accounts {
		if account.ID == selections[group.ID] {
			return account
		}
	}
	if len(group.Accounts) > 0 {
		return group.Accounts[0]
	}
	return model.QuotaSnapshot{}
}

type widgetItem struct {
	Key      string
	Snapshot model.QuotaSnapshot
	Window   *model.QuotaWindow
	Extra    *model.ExtraMetric
}

func widgetItems(snapshots []model.QuotaSnapshot) []widgetItem {
	var items []widgetItem
	for _, snapshot := range snapshots {
		if len(snapshot.Windows) == 0 && len(snapshot.Extras) == 0 {
			items = append(items, widgetItem{Key: snapshot.ID + "|status", Snapshot: snapshot})
			continue
		}
		for i := range snapshot.Windows {
			w := snapshot.Windows[i]
			items = append(items, widgetItem{Key: fmt.Sprintf("%s|window|%s|%s", snapshot.ID, w.Model, w.ID), Snapshot: snapshot, Window: &w})
		}
		for i := range snapshot.Extras {
			extra := snapshot.Extras[i]
			items = append(items, widgetItem{Key: fmt.Sprintf("%s|extra|%d|%s", snapshot.ID, i, extra.Label), Snapshot: snapshot, Extra: &extra})
		}
	}
	return items
}

func readWidgetSettings(configPath string) widgetSettings {
	settings := widgetSettings{Opacity: 80}
	data, err := os.ReadFile(configPath + ".widget.json")
	if err == nil {
		_ = json.Unmarshal(data, &settings)
	}
	if settings.Opacity < 40 || settings.Opacity > 100 {
		settings.Opacity = 100
	}
	return settings
}

func (s widgetSettings) save(configPath string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	path := configPath + ".widget.json"
	file, err := os.CreateTemp(filepath.Dir(path), ".widget-*")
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
	return os.Rename(file.Name(), path)
}
