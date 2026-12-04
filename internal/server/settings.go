package server

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/cred"
	"ai-quota-monitor/internal/i18n"
)

type settingsView struct {
	ConfigPath         string                 `json:"config_path"`
	RefreshIntervalSec int                    `json:"refresh_interval_sec"`
	TimeoutSec         int                    `json:"timeout_sec"`
	WarnBelowPct       float64                `json:"warn_below_pct"`
	Theme              string                 `json:"theme"`
	Language           string                 `json:"language"`
	ProxyURL           string                 `json:"proxy_url"`
	ListenAddr         string                 `json:"listen_addr"`
	OpenBrowser        bool                   `json:"open_browser"`
	Providers          []providerSettingsView `json:"providers"`
}

type providerSettingsView struct {
	Key                  string                 `json:"key"`
	ID                   string                 `json:"id"`
	Name                 string                 `json:"name"`
	DisplayName          string                 `json:"display_name"`
	Kind                 string                 `json:"kind"`
	DisplayType          string                 `json:"display_type"`
	Enabled              bool                   `json:"enabled"`
	UseCredentials       bool                   `json:"use_credentials"`
	CredFile             string                 `json:"cred_file"`
	CredFileHint         string                 `json:"cred_file_hint"`
	TokenEnv             string                 `json:"token_env"`
	HasToken             bool                   `json:"has_token"`
	ProxyURL             string                 `json:"proxy_url"`
	ProjectID            string                 `json:"project_id"`
	CLIFallback          bool                   `json:"cli_fallback"`
	CheckResetCredit     bool                   `json:"check_reset_credits"`
	Plan                 *config.PlanDefinition `json:"plan,omitempty"`
	OfficialClient       bool                   `json:"official_client"`
	IsAccount            bool                   `json:"is_account"`
	BridgeAccount        string                 `json:"bridge_account"`
	AGYUsageFile         string                 `json:"agy_usage_file"`
	AccountLabel         string                 `json:"account_label"`
	HiddenBridgeAccounts []string               `json:"hidden_bridge_accounts,omitempty"`
}

func (s *Server) settingsView() settingsView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cfg := s.cfg
	view := settingsView{
		ConfigPath:         s.configPath,
		RefreshIntervalSec: cfg.RefreshIntervalSec,
		TimeoutSec:         cfg.TimeoutSec,
		WarnBelowPct:       cfg.WarnBelowPct,
		Theme:              cfg.Theme,
		Language:           cfg.Language,
		ProxyURL:           cfg.ProxyURL,
		ListenAddr:         cfg.ListenAddr,
		OpenBrowser:        cfg.ShouldOpenBrowser(),
		Providers:          make([]providerSettingsView, 0, len(cfg.Providers)),
	}
	for i, key := range cfg.ProviderKeys() {
		p := cfg.Providers[i]
		kind := p.Kind()
		useCredentials := false
		officialClient := (kind == "antigravity" && (p.Endpoint == "" || p.Endpoint == "https://daily-cloudcode-pa.googleapis.com/v1internal:fetchAvailableModels")) ||
			(kind == "gemini_code_assist" && (p.Endpoint == "" || p.Endpoint == "https://cloudcode-pa.googleapis.com/v1internal:retrieveUserQuota"))
		switch kind {
		case "openai_codex", "gemini_code_assist", "antigravity", "claude_code":
			useCredentials = true
		case "http_json":
			useCredentials = !strings.EqualFold(strings.TrimSpace(p.Auth.Mode), "none")
		}
		if officialClient {
			useCredentials = false
		}
		row := providerSettingsView{
			Key:                  key,
			ID:                   p.ID,
			Name:                 p.Name,
			DisplayName:          i18n.SourceName(cfg.Language, p.Name, kind),
			Kind:                 kind,
			DisplayType:          p.DisplayType,
			Enabled:              p.IsEnabled(),
			UseCredentials:       useCredentials,
			ProxyURL:             p.ProxyURL,
			ProjectID:            p.ProjectID,
			CLIFallback:          p.CLIFallback,
			CheckResetCredit:     p.CheckResetCredit,
			Plan:                 p.ManagedPlan,
			OfficialClient:       officialClient,
			IsAccount:            p.IsAccount,
			BridgeAccount:        p.BridgeAccount,
			AGYUsageFile:         p.AGYUsageFile,
			AccountLabel:         p.AccountLabel,
			HiddenBridgeAccounts: append([]string(nil), p.HiddenBridgeAccounts...),
		}
		if useCredentials {
			row.CredFile = cred.ExpandPath(p.Auth.CredFile)
			row.CredFileHint = p.CredentialFile()
			row.TokenEnv = p.Auth.TokenEnv
			row.HasToken = strings.TrimSpace(p.Auth.Token) != ""
		}
		view.Providers = append(view.Providers, row)
	}
	return view
}

type visibilityChange struct {
	BaseID      string `json:"base_id"`
	Binding     string `json:"binding"`
	IdentityKey string `json:"identity_key"`
	Visible     bool   `json:"visible"`
}

type settingsPatch struct {
	config.Settings
	NewAccounts []config.AccountDefinition `json:"new_accounts"`
	Visibility  []visibilityChange         `json:"visibility"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.settingsView())
	case http.MethodPut:
		if !allowSettingsWrite(w, r) {
			return
		}
		var patch settingsPatch
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&patch); err != nil || dec.Decode(new(any)) != io.EOF {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "设置格式错误或包含不支持的字段"})
			return
		}
		s.updateSettings(w, &patch)
	default:
		w.Header().Set("Allow", "GET, PUT")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if allowSettingsWrite(w, r) {
		s.updateSettings(w, nil)
	}
}

func allowSettingsWrite(w http.ResponseWriter, r *http.Request) bool {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	origin := r.Header.Get("Origin")
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" || (origin != "" && !strings.EqualFold(origin, scheme+"://"+r.Host)) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "请在额度监控窗口内修改设置"})
		return false
	}
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "请使用 JSON 提交设置"})
		return false
	}
	return true
}

func (s *Server) updateSettings(w http.ResponseWriter, patch *settingsPatch) {
	status, err := s.applySettings(patch)
	if err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// A nil patch reloads the collector definitions and existing settings from disk.
func (s *Server) applySettings(patch *settingsPatch) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	base, _, err := config.Load(s.configPath)
	if err != nil {
		return http.StatusConflict, fmt.Errorf("无法读取采集定义: %w", err)
	}
	prefs, err := config.LoadSettings(s.configPath)
	if err != nil {
		return http.StatusConflict, err
	}
	if patch != nil {
		patch.NormalizeProxies()
		if patch.CustomPlans != nil || patch.Accounts != nil || patch.HiddenBridgeAccounts != nil {
			return http.StatusBadRequest, fmt.Errorf("请在采集源设置中修改自定义接口")
		}
		// Validate drafts against the current definitions before a single atomic save.
		for _, acc := range patch.NewAccounts {
			suffix, ok := strings.CutPrefix(acc.ID, "account-")
			if _, err := hex.DecodeString(suffix); err != nil || !ok || len(suffix) != 32 {
				return http.StatusBadRequest, fmt.Errorf("新增账号标识无效")
			}
			cfg := prefs.Apply(base)
			for _, p := range cfg.Providers {
				if p.ID == acc.ID {
					return http.StatusConflict, fmt.Errorf("账号已存在，请重新打开设置")
				}
			}
			if status, err := validateAccountSource(cfg, acc.BaseID); err != nil {
				return status, err
			}
			prefs.Accounts = append(prefs.Accounts, acc)
		}
		if err := patch.Validate(prefs.Apply(base)); err != nil {
			return http.StatusBadRequest, err
		}
		for _, change := range patch.Visibility {
			hidden := prefs.HiddenBridgeAccounts[change.BaseID]
			if change.Visible {
				if i := slices.Index(hidden, change.IdentityKey); i >= 0 {
					prefs.HiddenBridgeAccounts[change.BaseID] = slices.Delete(hidden, i, i+1)
				}
			} else {
				status, err := hideBridgeAccount(base, &prefs, change.BaseID, change.Binding)
				if err != nil && status != http.StatusConflict {
					return status, err
				}
			}
		}
		prefs.Merge(patch.Settings)
		if err := prefs.Save(s.configPath); err != nil {
			return http.StatusInternalServerError, fmt.Errorf("无法保存设置: %w", err)
		}
	}
	cfg := prefs.Apply(base)
	s.cfg = cfg
	s.engine.UpdateConfig(cfg)
	return http.StatusNoContent, nil
}
