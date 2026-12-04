package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Settings contains the personal overrides saved by the desktop form. A nil
// field inherits the value in the collector definition, including legacy values.
type Settings struct {
	RefreshIntervalSec   *int                        `json:"refresh_interval_sec,omitempty"`
	TimeoutSec           *int                        `json:"timeout_sec,omitempty"`
	WarnBelowPct         *float64                    `json:"warn_below_pct,omitempty"`
	Theme                *string                     `json:"theme,omitempty"`
	Language             *string                     `json:"language,omitempty"`
	ProxyURL             *string                     `json:"proxy_url,omitempty"`
	ListenAddr           *string                     `json:"listen_addr,omitempty"`
	OpenBrowser          *bool                       `json:"open_browser,omitempty"`
	Providers            map[string]ProviderSettings `json:"providers,omitempty"`
	CustomPlans          []PlanDefinition            `json:"custom_plans,omitempty"`
	Accounts             []AccountDefinition         `json:"accounts,omitempty"`
	HiddenBridgeAccounts map[string][]string         `json:"hidden_bridge_accounts,omitempty"`
}

// AccountDefinition reuses a collector definition with independent credentials.
type AccountDefinition struct {
	ID     string `json:"id"`
	BaseID string `json:"base_id"`
}

type ProviderSettings struct {
	Name             *string `json:"name,omitempty"`
	Enabled          *bool   `json:"enabled,omitempty"`
	CredFile         *string `json:"cred_file,omitempty"`
	TokenEnv         *string `json:"token_env,omitempty"`
	Token            *string `json:"token,omitempty"`
	ProxyURL         *string `json:"proxy_url,omitempty"`
	ProjectID        *string `json:"project_id,omitempty"`
	CLIFallback      *bool   `json:"cli_fallback,omitempty"`
	CheckResetCredit *bool   `json:"check_reset_credits,omitempty"`
	BridgeAccount    *string `json:"bridge_account,omitempty"`
	AGYUsageFile     *string `json:"agy_usage_file,omitempty"`
	AccountLabel     *string `json:"account_label,omitempty"`
}

func SettingsPath(configPath string) string {
	return configPath + ".settings.json"
}

func LoadSettings(configPath string) (Settings, error) {
	var settings Settings
	path := SettingsPath(configPath)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return settings, fmt.Errorf("读取设置 %s: %w", path, err)
	}
	return settings, nil
}

// Save writes a temporary sibling file first so a failed save keeps the previous settings.
func (s Settings) Save(configPath string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	path := SettingsPath(configPath)
	file, err := os.CreateTemp(filepath.Dir(path), ".quota-settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(append(data, '\n'))
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

// ProviderKeys preserves separate settings for legacy files with duplicate IDs.
func (c *Config) ProviderKeys() []string {
	reserved := make(map[string]bool, len(c.Providers))
	for _, p := range c.Providers {
		reserved[p.ID] = true
	}
	seen := make(map[string]int, len(c.Providers))
	keys := make([]string, 0, len(c.Providers))
	for _, p := range c.Providers {
		key := p.ID
		if seen[p.ID] > 0 {
			for reserved[key] {
				seen[p.ID]++
				key = fmt.Sprintf("%s#%d", p.ID, seen[p.ID])
			}
		} else {
			seen[p.ID] = 1
		}
		reserved[key] = true
		keys = append(keys, key)
	}
	return keys
}

// Apply creates the effective configuration without mutating the definitions.
func (s Settings) Apply(base *Config) *Config {
	cfg := *base
	cfg.RefreshIntervalSec = valueOr(s.RefreshIntervalSec, base.RefreshIntervalSec)
	cfg.TimeoutSec = valueOr(s.TimeoutSec, base.TimeoutSec)
	cfg.WarnBelowPct = valueOr(s.WarnBelowPct, base.WarnBelowPct)
	cfg.Theme = valueOr(s.Theme, base.Theme)
	cfg.Language = valueOr(s.Language, base.Language)
	if cfg.Language != "en" {
		cfg.Language = "zh-CN"
	}
	cfg.ProxyURL = valueOr(s.ProxyURL, base.ProxyURL)
	cfg.ListenAddr = valueOr(s.ListenAddr, base.ListenAddr)
	cfg.OpenBrowser = prefer(s.OpenBrowser, base.OpenBrowser)

	cfg.Providers = append([]ProviderConfig(nil), base.Providers...)
	for _, plan := range s.CustomPlans {
		cfg.Providers = append(cfg.Providers, plan.Provider())
	}
	definitions := append([]ProviderConfig(nil), cfg.Providers...)
	for _, account := range s.Accounts {
		for _, definition := range definitions {
			if definition.ID != account.BaseID {
				continue
			}
			p := definition
			p.ID, p.Name, p.IsAccount, p.SourceID = account.ID, definition.Name+" · 新账号", true, definition.ID
			p.ManagedPlan = nil
			p.Auth.Token, p.Auth.TokenEnv, p.Auth.CredFile = "", "", ""
			p.BridgeAccount, p.AGYUsageFile = "", ""
			p.AccountLabel = ""
			p.CLIFallback = false
			cfg.Providers = append(cfg.Providers, p)
			break
		}
	}
	keys := cfg.ProviderKeys()
	var visible []ProviderConfig
	for i, key := range keys {
		p := &cfg.Providers[i]
		baseID := p.SourceID
		if baseID == "" {
			baseID = p.ID
		}
		p.HiddenBridgeAccounts = append([]string(nil), s.HiddenBridgeAccounts[baseID]...)
		opts := s.Providers[key]
		if _, configured := s.Providers[key]; !configured && isLegacyExample(*p) {
			continue
		}
		if (p.ID == "google-gemini" || p.SourceID == "google-gemini") && p.Kind() == "gemini_code_assist" &&
			(p.Endpoint == "" || p.Endpoint == "https://cloudcode-pa.googleapis.com/v1internal:retrieveUserQuota") {
			p.Type = "gemini_desktop"
			if strings.HasPrefix(p.Name, "Google Gemini (Code Assist / CLI)") {
				p.Name = strings.Replace(p.Name, "Google Gemini (Code Assist / CLI)", "Google Gemini 桌面版", 1)
			}
			if p.LinkURL == "" || p.LinkURL == "https://aistudio.google.com/" {
				p.LinkURL = "https://gemini.google.com/usage"
			}
		}
		p.Name = valueOr(opts.Name, p.Name)
		if (p.ID == "volcengine-coding-plan" || p.ID == "opencode-go") && strings.HasSuffix(p.Name, " (示例模板)") {
			p.Name = strings.TrimSuffix(p.Name, " (示例模板)")
		}
		if opts.Enabled != nil {
			p.Enabled = opts.Enabled
		}
		p.Auth.CredFile = valueOr(opts.CredFile, p.Auth.CredFile)
		p.Auth.TokenEnv = valueOr(opts.TokenEnv, p.Auth.TokenEnv)
		if opts.Token != nil {
			p.Auth.Token = *opts.Token
			p.Auth.literalToken = true
		}
		p.ProxyURL = valueOr(opts.ProxyURL, p.ProxyURL)
		p.ProjectID = valueOr(opts.ProjectID, p.ProjectID)
		p.CLIFallback = valueOr(opts.CLIFallback, p.CLIFallback)
		p.CheckResetCredit = valueOr(opts.CheckResetCredit, p.CheckResetCredit)
		p.BridgeAccount = valueOr(opts.BridgeAccount, p.BridgeAccount)
		p.AGYUsageFile = valueOr(opts.AGYUsageFile, p.AGYUsageFile)
		p.AccountLabel = valueOr(opts.AccountLabel, p.AccountLabel)
		visible = append(visible, *p)
	}
	cfg.Providers = visible
	return &cfg
}

// Merge applies only fields submitted by the form, keeping the other overrides.
func (s *Settings) Merge(patch Settings) {
	s.RefreshIntervalSec = prefer(patch.RefreshIntervalSec, s.RefreshIntervalSec)
	s.TimeoutSec = prefer(patch.TimeoutSec, s.TimeoutSec)
	s.WarnBelowPct = prefer(patch.WarnBelowPct, s.WarnBelowPct)
	s.Theme = prefer(patch.Theme, s.Theme)
	s.Language = prefer(patch.Language, s.Language)
	s.ProxyURL = prefer(patch.ProxyURL, s.ProxyURL)
	s.ListenAddr = prefer(patch.ListenAddr, s.ListenAddr)
	s.OpenBrowser = prefer(patch.OpenBrowser, s.OpenBrowser)

	if len(patch.Providers) == 0 {
		return
	}
	if s.Providers == nil {
		s.Providers = make(map[string]ProviderSettings)
	}
	for key, p := range patch.Providers {
		current := s.Providers[key]
		current.Name = prefer(p.Name, current.Name)
		current.Enabled = prefer(p.Enabled, current.Enabled)
		current.CredFile = prefer(p.CredFile, current.CredFile)
		current.TokenEnv = prefer(p.TokenEnv, current.TokenEnv)
		current.Token = prefer(p.Token, current.Token)
		current.ProxyURL = prefer(p.ProxyURL, current.ProxyURL)
		current.ProjectID = prefer(p.ProjectID, current.ProjectID)
		current.CLIFallback = prefer(p.CLIFallback, current.CLIFallback)
		current.CheckResetCredit = prefer(p.CheckResetCredit, current.CheckResetCredit)
		current.BridgeAccount = prefer(p.BridgeAccount, current.BridgeAccount)
		current.AGYUsageFile = prefer(p.AGYUsageFile, current.AGYUsageFile)
		current.AccountLabel = prefer(p.AccountLabel, current.AccountLabel)
		s.Providers[key] = current
	}
}

func (s Settings) Validate(base *Config) error {
	if s.RefreshIntervalSec != nil && *s.RefreshIntervalSec < 1 {
		return errors.New("刷新间隔至少为 1 秒")
	}
	if s.TimeoutSec != nil && *s.TimeoutSec < 1 {
		return errors.New("请求超时至少为 1 秒")
	}
	if s.WarnBelowPct != nil && (*s.WarnBelowPct <= 0 || *s.WarnBelowPct > 100) {
		return errors.New("低额度提醒须大于 0 且不超过 100%")
	}
	if s.Theme != nil && *s.Theme != "dark" && *s.Theme != "light" && *s.Theme != "system" {
		return errors.New("请选择有效的界面主题")
	}
	if s.Language != nil && *s.Language != "zh-CN" && *s.Language != "en" {
		return errors.New("请选择有效的界面语言")
	}
	if s.ListenAddr != nil {
		_, port, err := net.SplitHostPort(*s.ListenAddr)
		if err != nil || port == "" {
			return errors.New("请填写监听地址和端口，例如 127.0.0.1:18420")
		}
		if _, err := net.LookupPort("tcp", port); err != nil {
			return errors.New("监听端口无效")
		}
	}
	if !validProxy(s.ProxyURL) {
		return errors.New("请填写有效的全局代理地址")
	}
	names := make(map[string]string, len(base.Providers))
	for i, key := range base.ProviderKeys() {
		names[key] = base.Providers[i].Name
	}
	for key, p := range s.Providers {
		name, ok := names[key]
		if !ok {
			return fmt.Errorf("采集源 %q 已不存在，请重新读取采集定义", key)
		}
		if p.Name != nil && strings.TrimSpace(*p.Name) == "" {
			return fmt.Errorf("%s 的显示名称不能为空", name)
		}
		if !validProxy(p.ProxyURL) {
			return fmt.Errorf("%s 的代理地址无效", name)
		}
	}
	return nil
}

// NormalizeProxy accepts a host:port as a convenient HTTP proxy shorthand.
func NormalizeProxy(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, "://") {
		return value
	}
	if _, _, err := net.SplitHostPort(value); err == nil {
		return "http://" + value
	}
	return value
}

func (s *Settings) NormalizeProxies() {
	if s.ProxyURL != nil {
		v := NormalizeProxy(*s.ProxyURL)
		s.ProxyURL = &v
	}
	for key, p := range s.Providers {
		if p.ProxyURL != nil {
			v := NormalizeProxy(*p.ProxyURL)
			p.ProxyURL = &v
			s.Providers[key] = p
		}
	}
}

func validProxy(value *string) bool {
	if value == nil || *value == "" {
		return true
	}
	u, err := url.Parse(*value)
	if err != nil || u.Hostname() == "" {
		return false
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
		return true
	default:
		return false
	}
}

func valueOr[T any](value *T, fallback T) T {
	if value != nil {
		return *value
	}
	return fallback
}

func prefer[T any](value, fallback *T) *T {
	if value != nil {
		return value
	}
	return fallback
}
