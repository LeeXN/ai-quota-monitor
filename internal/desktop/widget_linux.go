//go:build linux

package desktop

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"ai-quota-monitor/internal/bridge"
	"ai-quota-monitor/internal/i18n"
	"ai-quota-monitor/internal/model"
	"ai-quota-monitor/internal/provider"
)

//go:embed widget_linux.py
var linuxWidgetScript string

var (
	linuxWidgetCheckOnce sync.Once
	linuxWidgetSupported bool
)

func hasGraphicalSession() bool {
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != ""
}

func probeLinuxGTK() bool {
	if !hasGraphicalSession() {
		return false
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, py, "-c", "import sys, gi; gi.require_version('Gtk', '3.0'); from gi.repository import Gtk; sys.exit(0 if Gtk.init_check([])[0] else 1)")
	return cmd.Run() == nil
}

// SupportsWidget reports whether a native GTK3 desktop widget can be launched
// in the current Linux graphical session without relying on a browser.
func SupportsWidget() bool {
	linuxWidgetCheckOnce.Do(func() {
		linuxWidgetSupported = probeLinuxGTK()
	})
	return linuxWidgetSupported
}

type linuxWidgetMessage struct {
	Type         string            `json:"type"`
	AppURL       string            `json:"app_url,omitempty"`
	IconPath     string            `json:"icon_path,omitempty"`
	IconThemeDir string            `json:"icon_theme_dir,omitempty"`
	IconARGB     string            `json:"icon_argb,omitempty"`
	IconSize     int               `json:"icon_size,omitempty"`
	Groups       []widgetGroup     `json:"groups,omitempty"`
	ResetLabels  [][][]string      `json:"reset_labels,omitempty"`
	Language     string            `json:"language,omitempty"`
	Translations map[string]string `json:"translations,omitempty"`
	Settings     widgetSettings    `json:"settings"`
	WarnBelow    float64           `json:"warn_below"`
	Updated      string            `json:"updated,omitempty"`
	Refreshing   bool              `json:"refreshing"`
}

func xdgDataHome() string {
	if v := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share")
}

func stageLinuxTrayIcon() (iconPath, iconThemeDir, iconARGB string, iconSize int) {
	iconSize = 32
	iconARGB = base64.StdEncoding.EncodeToString(trayIconARGB(iconSize))

	// Install hicolor app icons + .desktop entry so Wayland/GNOME Dock, Alt-Tab,
	// and Application Launcher display the app's own icon automatically.
	if dataHome := xdgDataHome(); dataHome != "" {
		for _, sz := range []int{64, 128, 256} {
			dir := filepath.Join(dataHome, "icons", "hicolor", fmt.Sprintf("%dx%d", sz, sz), "apps")
			if os.MkdirAll(dir, 0755) == nil {
				p := filepath.Join(dir, "ai-quota-monitor.png")
				if os.WriteFile(p, trayIconPNG(sz), 0644) == nil && sz == 256 {
					iconPath = p
					iconThemeDir = dir
				}
			}
		}
		if exe, err := os.Executable(); err == nil && exe != "" && !strings.HasSuffix(exe, ".test") {
			if abs, err := filepath.Abs(exe); err == nil {
				exe = abs
			}
			appsDir := filepath.Join(dataHome, "applications")
			if os.MkdirAll(appsDir, 0755) == nil {
				desktopEntry := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=AI 额度监控\nName[en]=AI Quota Monitor\nComment=AI Coding Plan 额度监控\nExec=%q\nIcon=ai-quota-monitor\nTerminal=false\nCategories=Utility;Development;\nStartupWMClass=ai-quota-monitor\n", exe)
				_ = os.WriteFile(filepath.Join(appsDir, "ai-quota-monitor.desktop"), []byte(desktopEntry), 0644)
			}
		}
	}

	if iconPath != "" {
		return iconPath, iconThemeDir, iconARGB, iconSize
	}

	dir := filepath.Join(os.TempDir(), fmt.Sprintf("ai-quota-monitor-icon-%d", os.Getuid()))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", "", iconARGB, iconSize
	}
	path := filepath.Join(dir, "ai-quota-monitor.png")
	if err := os.WriteFile(path, trayIconPNG(64), 0644); err != nil {
		return "", "", iconARGB, iconSize
	}
	return path, dir, iconARGB, iconSize
}

type linuxWidgetCommand struct {
	Cmd       string `json:"cmd"`
	GroupID   string `json:"group_id,omitempty"`
	AccountID string `json:"account_id,omitempty"`
	Light     bool   `json:"light,omitempty"`
	Opacity   int    `json:"opacity,omitempty"`
	Hidden    bool   `json:"hidden,omitempty"`
	X         int32  `json:"x,omitempty"`
	Y         int32  `json:"y,omitempty"`
	URL       string `json:"url,omitempty"`
}

func RunWidget(ctx context.Context, appURL, configPath string, engine *provider.Engine, initiallyHidden bool) error {
	py, err := exec.LookPath("python3")
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.Text(engine.Language(), "未找到 python3"), err)
	}
	settings := readWidgetSettings(configPath)
	if settings.Accounts == nil {
		settings.Accounts = map[string]string{}
	}
	if initiallyHidden {
		settings.Hidden = true
	}

	cmd := exec.Command(py, "-u", "-c", linuxWidgetScript)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.Text(engine.Language(), "创建挂件输入管道失败"), err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.Text(engine.Language(), "创建挂件输出管道失败"), err)
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s: %w", i18n.Text(engine.Language(), "启动 Linux 桌面挂件失败"), err)
	}

	var writeMu sync.Mutex
	sendMsg := func(msg any) error {
		data, err := json.Marshal(msg)
		if err != nil {
			return err
		}
		data = append(data, '\n')
		writeMu.Lock()
		defer writeMu.Unlock()
		_, err = stdin.Write(data)
		return err
	}

	iconPath, iconThemeDir, iconARGB, iconSize := stageLinuxTrayIcon()
	var iconSent bool

	var (
		stateMu         sync.Mutex
		lastGroups      []widgetGroup
		lastResetLabels [][][]string
		lastLanguage    string
		lastUpdated     time.Time
		lastRefreshing  bool
		bridgeRevision  time.Time
		bridgeDirty     bool
	)

	pushState := func(force bool) {
		engine.RefreshIfDue()
		rev := bridge.Revision()
		stateMu.Lock()
		if !rev.IsZero() && rev.After(bridgeRevision) {
			bridgeDirty = true
		}
		bridgeRevision = rev
		dirty := bridgeDirty
		stateMu.Unlock()
		if dirty && engine.SyncBrowserReadings() {
			stateMu.Lock()
			bridgeDirty = false
			stateMu.Unlock()
		}

		snaps, updated, refreshing := engine.Snapshot()
		groups := widgetGroups(snaps)
		warnBelow := engine.WarningThreshold()
		language := engine.Language()
		resetLabels := linuxResetLabels(groups, time.Now(), language)

		stateMu.Lock()
		changed := force || !reflect.DeepEqual(groups, lastGroups) || lastUpdated != updated || lastRefreshing != refreshing || lastLanguage != language
		resetsChanged := !reflect.DeepEqual(resetLabels, lastResetLabels)
		if changed {
			lastGroups = groups
			lastUpdated = updated
			lastRefreshing = refreshing
			lastLanguage = language
		}
		if changed || resetsChanged {
			lastResetLabels = resetLabels
		}
		settingsCopy := settings
		settingsCopy.Accounts = cloneMap(settings.Accounts)
		stateMu.Unlock()

		if !changed && resetsChanged {
			_ = sendMsg(map[string]any{"type": "countdowns", "reset_labels": resetLabels})
		}
		if !changed {
			return
		}
		stamp := ""
		if !updated.IsZero() {
			stamp = i18n.Format(language, "%s 更新", updated.Local().Format("15:04"))
		}
		msg := linuxWidgetMessage{
			Type:        "state",
			AppURL:      appURL,
			Groups:      stripRawResponses(groups),
			ResetLabels: resetLabels,
			Language:    language,
			Settings:    settingsCopy,
			WarnBelow:   warnBelow,
			Updated:     stamp,
			Refreshing:  refreshing,
		}
		if language == "en" {
			msg.Translations = i18n.Catalog()
		}
		if !iconSent {
			msg.IconPath = iconPath
			msg.IconThemeDir = iconThemeDir
			msg.IconARGB = iconARGB
			msg.IconSize = iconSize
			iconSent = true
		}
		_ = sendMsg(msg)
	}

	pushState(true)

	procDone := make(chan error, 1)
	go func() {
		procDone <- cmd.Wait()
	}()

	cmdCh := make(chan linuxWidgetCommand, 16)
	go func() {
		defer close(cmdCh)
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var c linuxWidgetCommand
			if json.Unmarshal([]byte(line), &c) == nil && c.Cmd != "" {
				cmdCh <- c
			}
		}
	}()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			_ = sendMsg(map[string]string{"type": "quit"})
			_ = stdin.Close()
			select {
			case <-procDone:
			case <-time.After(2 * time.Second):
				_ = cmd.Process.Kill()
				<-procDone
			}
			return nil

		case waitErr := <-procDone:
			_ = stdin.Close()
			if waitErr != nil {
				detail := strings.TrimSpace(stderrBuf.String())
				if detail != "" {
					return fmt.Errorf("%s: %v (%s)", i18n.Text(engine.Language(), "Linux 桌面挂件异常退出"), waitErr, detail)
				}
				return fmt.Errorf("%s: %w", i18n.Text(engine.Language(), "Linux 桌面挂件异常退出"), waitErr)
			}
			return nil

		case <-ticker.C:
			pushState(false)

		case c, ok := <-cmdCh:
			if !ok {
				continue
			}
			switch c.Cmd {
			case "refresh":
				engine.StartRefresh()
				pushState(true)
			case "select_account":
				if c.GroupID != "" && c.AccountID != "" {
					stateMu.Lock()
					settings.Accounts[c.GroupID] = c.AccountID
					_ = settings.save(configPath)
					stateMu.Unlock()
					pushState(true)
				}
			case "set_light":
				stateMu.Lock()
				settings.Light = c.Light
				_ = settings.save(configPath)
				stateMu.Unlock()
				pushState(true)
			case "set_opacity":
				op := c.Opacity
				if op < 40 {
					op = 40
				}
				if op > 100 {
					op = 100
				}
				stateMu.Lock()
				settings.Opacity = op
				_ = settings.save(configPath)
				stateMu.Unlock()
				pushState(true)
			case "set_hidden":
				stateMu.Lock()
				settings.Hidden = c.Hidden
				_ = settings.save(configPath)
				stateMu.Unlock()
			case "set_position":
				stateMu.Lock()
				settings.X = c.X
				settings.Y = c.Y
				settings.Positioned = true
				_ = settings.save(configPath)
				stateMu.Unlock()
			case "open_url":
				if c.URL != "" {
					go OpenAppWindow(c.URL)
				}
			case "quit":
				_ = sendMsg(map[string]string{"type": "quit"})
				_ = stdin.Close()
			}
		}
	}
}

func cloneMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func stripRawResponses(groups []widgetGroup) []widgetGroup {
	out := make([]widgetGroup, len(groups))
	for i, g := range groups {
		accounts := make([]model.QuotaSnapshot, len(g.Accounts))
		for j, acc := range g.Accounts {
			acc.RawResponse = nil
			accounts[j] = acc
		}
		out[i] = widgetGroup{ID: g.ID, Name: g.Name, Accounts: accounts}
	}
	return out
}

func linuxResetLabels(groups []widgetGroup, now time.Time, language string) [][][]string {
	labels := make([][][]string, len(groups))
	for i, group := range groups {
		labels[i] = make([][]string, len(group.Accounts))
		for j, account := range group.Accounts {
			for k, window := range account.Windows {
				if k == 4 {
					break
				}
				labels[i][j] = append(labels[i][j], widgetResetText(window, account.CheckedAt, now, language))
			}
		}
	}
	return labels
}
