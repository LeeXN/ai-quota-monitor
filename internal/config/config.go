package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ai-quota-monitor/internal/cred"
)

const DefaultRefreshIntervalSec = 600

// Config is the top-level application configuration (JSON or JSONC with // and /* */ comments).
type Config struct {
	ListenAddr         string           `json:"listen_addr"`          // Default "127.0.0.1:0" (random free port) or e.g. "127.0.0.1:18420"
	RefreshIntervalSec int              `json:"refresh_interval_sec"` // Auto-refresh interval in seconds (default 600)
	TimeoutSec         int              `json:"timeout_sec"`          // Per-provider HTTP/command timeout in seconds (default 15)
	WarnBelowPct       float64          `json:"warn_below_pct"`       // Remaining % threshold for warning badge (default 20)
	ProxyURL           string           `json:"proxy_url,omitempty"`  // Optional HTTP/SOCKS5 proxy, e.g. "http://127.0.0.1:7890"
	OpenBrowser        *bool            `json:"open_browser,omitempty"`
	Theme              string           `json:"theme,omitempty"`    // "dark" | "light" | "system"
	Language           string           `json:"language,omitempty"` // "zh-CN" | "en"
	Providers          []ProviderConfig `json:"providers"`
}

// ProviderConfig defines a single AI subscription or coding plan to monitor.
type ProviderConfig struct {
	ManagedPlan          *PlanDefinition `json:"-"`
	IsAccount            bool            `json:"-"`
	SourceID             string          `json:"-"`
	HiddenBridgeAccounts []string        `json:"-"`
	ID                   string          `json:"id"`
	Name                 string          `json:"name"`
	Type                 string          `json:"type"` // "gemini_code_assist" | "antigravity" | "openai_codex" | "claude_code" | "http_json" | "command"
	Category             string          `json:"category,omitempty"`
	DisplayType          string          `json:"display_type,omitempty"` // "quota" (default) or "balance"
	Enabled              *bool           `json:"enabled,omitempty"`
	LinkURL              string          `json:"link_url,omitempty"`
	ProxyURL             string          `json:"proxy_url,omitempty"` // Optional per-provider proxy override
	BridgeAccount        string          `json:"bridge_account,omitempty"`
	AGYUsageFile         string          `json:"agy_usage_file,omitempty"`
	AccountLabel         string          `json:"account_label,omitempty"`

	// Authentication & local credential discovery
	Auth AuthConfig `json:"auth,omitempty"`

	// Built-in provider optional overrides
	Endpoint             string `json:"endpoint,omitempty"`
	FallbackEndpoint     string `json:"fallback_endpoint,omitempty"`
	ProjectID            string `json:"project_id,omitempty"` // For Gemini Code Assist / Antigravity
	CLIFallback          bool   `json:"cli_fallback,omitempty"`
	CheckResetCredit     bool   `json:"check_reset_credits,omitempty"` // For OpenAI Codex
	ResetCreditsEndpoint string `json:"reset_credits_endpoint,omitempty"`

	// Generic HTTP JSON provider settings (type == "http_json")
	HTTP *HTTPProviderConfig `json:"http,omitempty"`

	// Generic Command provider settings (type == "command")
	Command *CommandProviderConfig `json:"command,omitempty"`
}

// AuthConfig describes how to obtain an API key, OAuth Bearer token, or custom header value.
type AuthConfig struct {
	Mode          string   `json:"mode,omitempty"`            // "bearer" (default) | "header" | "query" | "none"
	HeaderName    string   `json:"header_name,omitempty"`     // Default "Authorization"
	HeaderPrefix  string   `json:"header_prefix,omitempty"`   // Default "Bearer "
	QueryParam    string   `json:"query_param,omitempty"`     // Used when mode == "query"
	Token         string   `json:"token,omitempty"`           // Direct token or "${ENV_VAR}"
	TokenEnv      string   `json:"token_env,omitempty"`       // Env var name, e.g. "VOLC_API_KEY"
	CredFile      string   `json:"cred_file,omitempty"`       // Local JSON file path, e.g. "~/.codex/auth.json"
	CredJSONPaths []string `json:"cred_json_paths,omitempty"` // Candidate JSON dot-paths inside cred_file
	literalToken  bool     // User-entered tokens are not environment-variable templates.
}

func (a AuthConfig) ResolveToken(filePath string, jsonPaths ...string) (string, error) {
	token, _, err := a.ResolveTokenWithSource(filePath, jsonPaths...)
	return token, err
}

// ResolveTokenWithSource identifies whether a token came from a specific file.
func (a AuthConfig) ResolveTokenWithSource(filePath string, jsonPaths ...string) (string, string, error) {
	if a.literalToken && strings.TrimSpace(a.Token) != "" {
		return strings.TrimSpace(a.Token), "config", nil
	}
	return cred.ResolveToken(a.Token, a.TokenEnv, filePath, jsonPaths...)
}

// HTTPProviderConfig configures a declarative, zero-code REST JSON quota fetcher.
type HTTPProviderConfig struct {
	Method       string            `json:"method,omitempty"` // Default "GET"
	URL          string            `json:"url"`
	Headers      map[string]string `json:"headers,omitempty"`
	Body         string            `json:"body,omitempty"`          // Optional raw JSON request body
	PlanPath     string            `json:"plan_path,omitempty"`     // JSON path to plan name
	Windows      []WindowMapping   `json:"windows,omitempty"`       // Static list of quota windows to extract
	ArrayWindows *ArrayWindowMap   `json:"array_windows,omitempty"` // Dynamic array/map of quota windows
	Extras       []ExtraMapping    `json:"extras,omitempty"`        // Extra non-percentage metrics
}

// WindowMapping extracts one QuotaWindow from a JSON response.
type WindowMapping struct {
	ID                    string  `json:"id"`
	Label                 string  `json:"label"`
	Model                 string  `json:"model,omitempty"`
	UsedPctPath           string  `json:"used_pct_path,omitempty"`           // Value in 0..100
	RemainingPctPath      string  `json:"remaining_pct_path,omitempty"`      // Value in 0..100
	UsedFractionPath      string  `json:"used_fraction_path,omitempty"`      // Value in 0..1
	RemainingFractionPath string  `json:"remaining_fraction_path,omitempty"` // Value in 0..1
	UsedPath              string  `json:"used_path,omitempty"`               // Absolute used
	RemainingPath         string  `json:"remaining_path,omitempty"`          // Absolute remaining
	LimitPath             string  `json:"limit_path,omitempty"`              // Absolute total limit
	Unit                  string  `json:"unit,omitempty"`
	ResetAtPath           string  `json:"reset_at_path,omitempty"`            // RFC3339 string or Unix timestamp
	ResetAfterSecondsPath string  `json:"reset_after_seconds_path,omitempty"` // Relative seconds
	WindowSeconds         int64   `json:"window_seconds,omitempty"`
	Scale                 float64 `json:"scale,omitempty"` // Optional multiplier (default 1)
}

// ArrayWindowMap extracts multiple windows from a JSON array (e.g. "buckets") or object map (e.g. "models").
type ArrayWindowMap struct {
	Path                  string `json:"path"`                              // Path to array or map
	LabelPath             string `json:"label_path,omitempty"`              // Relative path inside each element
	ModelPath             string `json:"model_path,omitempty"`              // Relative path inside each element
	UsedPctPath           string `json:"used_pct_path,omitempty"`           // 0..100
	RemainingPctPath      string `json:"remaining_pct_path,omitempty"`      // 0..100
	RemainingFractionPath string `json:"remaining_fraction_path,omitempty"` // 0..1
	UsedPath              string `json:"used_path,omitempty"`
	LimitPath             string `json:"limit_path,omitempty"`
	Unit                  string `json:"unit,omitempty"`
	ResetAtPath           string `json:"reset_at_path,omitempty"`
	ResetAfterSecondsPath string `json:"reset_after_seconds_path,omitempty"`
}

// ExtraMapping extracts an additional string/numeric metric for display.
type ExtraMapping struct {
	Label        string `json:"label"`
	Path         string `json:"path"`
	Suffix       string `json:"suffix,omitempty"`
	Currency     string `json:"currency,omitempty"`
	CurrencyPath string `json:"currency_path,omitempty"`
}

// CommandProviderConfig executes a local CLI command or script that prints JSON to stdout.
type CommandProviderConfig struct {
	Bin       string              `json:"bin"`
	Args      []string            `json:"args,omitempty"`
	Env       map[string]string   `json:"env,omitempty"`
	ParseMode string              `json:"parse_mode,omitempty"` // "normalized" (default: outputs QuotaSnapshot-like JSON) | "mapping" (uses HTTP mapping rules)
	Mapping   *HTTPProviderConfig `json:"mapping,omitempty"`
}

// IsEnabled returns true unless explicitly set to false.
func (p ProviderConfig) IsEnabled() bool {
	if p.Enabled == nil {
		return true
	}
	return *p.Enabled
}

// CredentialFile returns the configured or automatically discovered path.
func (p ProviderConfig) CredentialFile() string {
	if strings.TrimSpace(p.Auth.CredFile) != "" {
		return cred.ExpandPath(p.Auth.CredFile)
	}
	if p.IsAccount {
		return ""
	}
	var path string
	switch p.Kind() {
	case "openai_codex":
		if home := strings.TrimSpace(os.Getenv("CODEX_HOME")); home != "" {
			path = filepath.Join(home, "auth.json")
		} else {
			path = "~/.codex/auth.json"
		}
	case "gemini_code_assist":
		if home := strings.TrimSpace(os.Getenv("GEMINI_CLI_HOME")); home != "" {
			path = filepath.Join(home, ".gemini", "oauth_creds.json")
		} else {
			path = "~/.gemini/oauth_creds.json"
		}
	case "antigravity":
		path = "~/.config/opencode/antigravity-accounts.json"
	case "claude_code":
		path = "~/.claude/.credentials.json"
	}
	return cred.ExpandPath(path)
}

// Kind returns the canonical collector type while accepting existing aliases.
func (p ProviderConfig) Kind() string {
	kind := strings.ToLower(strings.TrimSpace(p.Type))
	switch kind {
	case "codex":
		return "openai_codex"
	case "gemini", "gemini_cli":
		return "gemini_code_assist"
	case "google_antigravity":
		return "antigravity"
	case "claude":
		return "claude_code"
	case "http", "generic_http":
		return "http_json"
	case "cmd", "script":
		return "command"
	default:
		return kind
	}
}

// ShouldOpenBrowser returns true unless explicitly disabled in config.
func (c Config) ShouldOpenBrowser() bool {
	if c.OpenBrowser == nil {
		return true
	}
	return *c.OpenBrowser
}

// DefaultConfigPath resolves the preferred config path (next to executable if present, otherwise user config dir).
func DefaultConfigPath() string {
	if exe, err := os.Executable(); err == nil {
		local := filepath.Join(filepath.Dir(exe), "config.jsonc")
		if _, err := os.Stat(local); err == nil {
			return local
		}
		localJSON := filepath.Join(filepath.Dir(exe), "config.json")
		if _, err := os.Stat(localJSON); err == nil {
			return localJSON
		}
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "ai-quota-monitor", "config.jsonc")
	}
	return "config.jsonc"
}

// Load reads and parses a JSON or JSONC config file.
func Load(path string) (*Config, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	cfg, err := Parse(raw)
	if err != nil {
		return nil, string(raw), fmt.Errorf("parse config %s: %w", path, err)
	}
	return cfg, string(raw), nil
}

// Parse decodes raw JSONC bytes into a Config and applies sensible defaults.
func Parse(raw []byte) (*Config, error) {
	cleaned := StripJSONComments(raw)
	var cfg Config
	if err := json.Unmarshal(cleaned, &cfg); err != nil {
		return nil, err
	}
	ApplyDefaults(&cfg)
	return &cfg, nil
}

// ApplyDefaults fills missing global and per-provider defaults.
func ApplyDefaults(cfg *Config) {
	if strings.TrimSpace(cfg.ListenAddr) == "" {
		cfg.ListenAddr = "127.0.0.1:18420"
	}
	if cfg.RefreshIntervalSec <= 0 {
		cfg.RefreshIntervalSec = DefaultRefreshIntervalSec
	}
	if cfg.TimeoutSec <= 0 {
		cfg.TimeoutSec = 15
	}
	if cfg.WarnBelowPct <= 0 {
		cfg.WarnBelowPct = 20
	}
	if cfg.Theme == "" {
		cfg.Theme = "dark"
	}
	if cfg.Language != "en" {
		cfg.Language = "zh-CN"
	}
	for i := range cfg.Providers {
		if cfg.Providers[i].ID == "" {
			cfg.Providers[i].ID = fmt.Sprintf("provider-%d", i+1)
		}
		if cfg.Providers[i].Name == "" {
			cfg.Providers[i].Name = cfg.Providers[i].ID
		}
	}
}

// DefaultConfigTemplate returns a richly commented starter JSONC configuration.
func DefaultConfigTemplate() string {
	return `{
  // 这里定义采集源、接口地址和响应映射。桌面端“设置”会在同目录保存个人选项。
  // 本地桌面服务监听地址（端口设为 0 表示自动分配空闲端口）
  "listen_addr": "127.0.0.1:18420",
  // 自动刷新周期（秒）
  "refresh_interval_sec": 600,
  // 单个订阅源请求超时（秒）
  "timeout_sec": 15,
  // 剩余额度低于该百分比时显示橙色预警
  "warn_below_pct": 20,
  // 可选全局代理，如 "http://127.0.0.1:7890" 或 "socks5://127.0.0.1:1080"；留空则自动读取系统环境变量 HTTP_PROXY/HTTPS_PROXY
  "proxy_url": "",
  "theme": "dark",
  // 界面语言 / Interface language: "zh-CN" or "en"
  "language": "zh-CN",

  "providers": [
    {
      "id": "google-gemini",
      "name": "Google Gemini 桌面版",
      "type": "gemini_desktop",
      "category": "Google",
      "enabled": true,
      "link_url": "https://gemini.google.com/usage"
    },
    {
      "id": "google-antigravity",
      "name": "Google Antigravity",
      "type": "antigravity",
      "category": "Google",
      "enabled": true,
      "link_url": "https://antigravity.google/",
      // 由已登录的 agy CLI 查询，不需要手动指定凭证文件
    },
    {
      "id": "openai-codex",
      "name": "OpenAI GPT Codex",
      "type": "openai_codex",
      "endpoint": "https://chatgpt.com/backend-api/wham/usage",
      "reset_credits_endpoint": "https://chatgpt.com/backend-api/wham/rate-limit-reset-credits",
      "category": "OpenAI",
      "enabled": true,
      "link_url": "https://chatgpt.com/codex/settings/usage",
      // 自动读取 ${CODEX_HOME:-~/.codex}/auth.json（由 codex login 生成）
      "auth": {
        "token_env": "CODEX_ACCESS_TOKEN"
      },
      // 同时查询手动重置额度（rate-limit-reset-credits）
      "check_reset_credits": true
    },

    {
      "id": "claude-code",
      "name": "Anthropic Claude Code",
      "type": "claude_code",
      "endpoint": "https://api.anthropic.com/api/oauth/usage",
      "category": "Anthropic",
      "enabled": false,
      "link_url": "https://claude.ai/settings/usage",
      "auth": {
        "cred_file": "~/.claude/.credentials.json",
        "token_env": "CLAUDE_OAUTH_TOKEN"
      }
    }

  ]
}
`
}

// EnsureConfigFile writes DefaultConfigTemplate if the file does not exist yet.
func EnsureConfigFile(path string) (bool, error) {
	if _, err := os.Stat(path); err == nil {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(path, []byte(DefaultConfigTemplate()), 0o600); err != nil {
		return false, err
	}
	return true, nil
}

// StripJSONComments removes // line comments, /* */ block comments, and trailing commas
// while preserving string literals (including URLs like "https://...").
func StripJSONComments(src []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(src))

	n := len(src)
	inString := false
	escaped := false

	for i := 0; i < n; i++ {
		ch := src[i]
		if inString {
			out.WriteByte(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}

		if ch == '"' {
			inString = true
			out.WriteByte(ch)
			continue
		}

		// Line comment //
		if ch == '/' && i+1 < n && src[i+1] == '/' {
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			if i < n && src[i] == '\n' {
				out.WriteByte('\n')
			}
			continue
		}

		// Block comment /* ... */
		if ch == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				if src[i] == '\n' {
					out.WriteByte('\n')
				}
				i++
			}
			i++ // skip '/'
			continue
		}

		out.WriteByte(ch)
	}

	return stripTrailingCommas(out.Bytes())
}

func stripTrailingCommas(src []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(src))

	n := len(src)
	inString := false
	escaped := false

	for i := 0; i < n; i++ {
		ch := src[i]
		if inString {
			out.WriteByte(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			out.WriteByte(ch)
			continue
		}
		if ch == ',' {
			// Look ahead past whitespace for '}' or ']'
			j := i + 1
			for j < n && (src[j] == ' ' || src[j] == '\t' || src[j] == '\r' || src[j] == '\n') {
				j++
			}
			if j < n && (src[j] == '}' || src[j] == ']') {
				continue // skip trailing comma
			}
		}
		out.WriteByte(ch)
	}
	return out.Bytes()
}
