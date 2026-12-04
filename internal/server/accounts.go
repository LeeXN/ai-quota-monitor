package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"ai-quota-monitor/internal/bridge"
	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/cred"
	"ai-quota-monitor/internal/i18n"
	"ai-quota-monitor/internal/provider"
)

type accountRequest struct {
	BaseID        string `json:"base_id"`
	ID            string `json:"id"`
	BridgeAccount string `json:"bridge_account,omitempty"`
	IdentityKey   string `json:"identity_key,omitempty"`
}

func (s *Server) handleAGYCapture(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !allowSettingsWrite(w, r) {
		return
	}
	var req accountRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || dec.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "账号格式无效"})
		return
	}
	s.mu.RLock()
	var target *config.ProviderConfig
	for _, p := range s.cfg.Providers {
		if p.ID == req.ID && p.IsAccount && p.Kind() == "antigravity" {
			candidate := p
			target = &candidate
			break
		}
	}
	globalProxy, timeout := s.cfg.ProxyURL, s.cfg.TimeoutSec
	s.mu.RUnlock()
	if target == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Antigravity 账号不存在"})
		return
	}
	proxy := target.ProxyURL
	if proxy == "" {
		proxy = globalProxy
	}
	if timeout < 1 {
		timeout = 15
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(timeout+5)*time.Second)
	defer cancel()
	data, err := provider.CaptureAGYUsage(ctx, proxy)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	base, _, err := config.Load(s.configPath)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	prefs, err := config.LoadSettings(s.configPath)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	valid := false
	for _, p := range prefs.Apply(base).Providers {
		if p.ID == req.ID && p.IsAccount && p.Kind() == "antigravity" {
			valid = true
			break
		}
	}
	if !valid {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "账号已被删除"})
		return
	}
	dir := s.configPath + ".agy"
	if err := os.MkdirAll(dir, 0700); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	digest := sha256.Sum256([]byte(req.ID))
	path := filepath.Join(dir, hex.EncodeToString(digest[:])+".json")
	file, err := os.CreateTemp(dir, ".agy-*")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr == nil {
		writeErr = os.Rename(file.Name(), path)
	}
	if writeErr != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": writeErr.Error()})
		return
	}
	if prefs.Providers == nil {
		prefs.Providers = make(map[string]config.ProviderSettings)
	}
	opts := prefs.Providers[req.ID]
	opts.AGYUsageFile = &path
	prefs.Providers[req.ID] = opts
	if err := prefs.Save(s.configPath); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	cfg := prefs.Apply(base)
	s.cfg = cfg
	s.engine.UpdateConfig(cfg)
	writeJSON(w, http.StatusOK, map[string]string{"id": req.ID})
}

func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !allowSettingsWrite(w, r) {
		return
	}
	var request accountRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "账号设置格式无效"})
		return
	}
	status, err := s.changeAccount(r.Method, &request)
	if err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": request.ID})
}

func validateAccountSource(cfg *config.Config, baseID string) (int, error) {
	var source *config.ProviderConfig
	for _, candidate := range cfg.Providers {
		if candidate.ID == baseID && !candidate.IsAccount {
			p := candidate
			source = &p
			break
		}
	}
	if source == nil {
		return http.StatusNotFound, fmt.Errorf("采集源不存在")
	}
	switch source.Kind() {
	case "openai_codex", "gemini_desktop", "antigravity", "claude_code", "gemini_code_assist":
	case "http_json":
		if source.Auth.Mode == "none" {
			return http.StatusBadRequest, fmt.Errorf("此采集源未使用账号凭证")
		}
	default:
		return http.StatusBadRequest, fmt.Errorf("此采集源不支持添加账号")
	}
	return http.StatusOK, nil
}

func (s *Server) changeAccount(method string, request *accountRequest) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	base, _, err := config.Load(s.configPath)
	if err != nil {
		return http.StatusConflict, err
	}
	prefs, err := config.LoadSettings(s.configPath)
	if err != nil {
		return http.StatusConflict, err
	}
	var managedSnapshot string
	if method == http.MethodPost {
		if status, err := validateAccountSource(prefs.Apply(base), request.BaseID); err != nil {
			return status, err
		}
		var id [12]byte
		if _, err := rand.Read(id[:]); err != nil {
			return http.StatusInternalServerError, err
		}
		request.ID = "account-" + hex.EncodeToString(id[:])
		prefs.Accounts = append(prefs.Accounts, config.AccountDefinition{ID: request.ID, BaseID: request.BaseID})
	} else if request.BaseID != "" && request.BridgeAccount != "" && request.ID == "" {
		if status, err := hideBridgeAccount(base, &prefs, request.BaseID, request.BridgeAccount); err != nil {
			return status, err
		}
	} else {
		index := -1
		for i, account := range prefs.Accounts {
			if account.ID == request.ID {
				index = i
				break
			}
		}
		if index < 0 {
			return http.StatusNotFound, fmt.Errorf("账号不存在")
		}
		entry := prefs.Accounts[index]
		var selected *config.ProviderConfig
		for _, p := range prefs.Apply(base).Providers {
			if p.ID == request.ID && p.IsAccount {
				value := p
				selected = &value
				break
			}
		}
		if selected != nil && (selected.Kind() == "gemini_desktop" || selected.Kind() == "antigravity") && selected.BridgeAccount != "" {
			if status, err := hideBridgeAccount(base, &prefs, entry.BaseID, selected.BridgeAccount); err != nil && status != http.StatusConflict {
				return status, err
			}
		} else if selected != nil && selected.Kind() == "antigravity" && selected.AGYUsageFile != "" {
			digest := sha256.Sum256([]byte(request.ID))
			path := filepath.Join(s.configPath+".agy", hex.EncodeToString(digest[:])+".json")
			if filepath.Clean(selected.AGYUsageFile) == filepath.Clean(path) {
				managedSnapshot = path
			}
		}
		prefs.Accounts = append(prefs.Accounts[:index], prefs.Accounts[index+1:]...)
		delete(prefs.Providers, request.ID)
	}
	if err := prefs.Save(s.configPath); err != nil {
		return http.StatusInternalServerError, err
	}
	cfg := prefs.Apply(base)
	s.cfg = cfg
	s.engine.UpdateConfig(cfg)
	if managedSnapshot != "" {
		used := false
		owned, _ := os.Stat(managedSnapshot)
		for _, p := range cfg.Providers {
			if p.AGYUsageFile == "" {
				continue
			}
			other := cred.ExpandPath(p.AGYUsageFile)
			otherInfo, _ := os.Stat(other)
			if filepath.Clean(other) == filepath.Clean(managedSnapshot) || (owned != nil && otherInfo != nil && os.SameFile(owned, otherInfo)) {
				used = true
				break
			}
		}
		if !used {
			_ = os.Remove(managedSnapshot)
		}
	}
	return http.StatusOK, nil
}

// Hiding is reversible. Preserve explicit bindings and per-account preferences.
func hideBridgeAccount(base *config.Config, prefs *config.Settings, baseID, binding string) (int, error) {
	effective := prefs.Apply(base)
	kind := ""
	for _, p := range effective.Providers {
		if p.ID == baseID && !p.IsAccount && (p.Kind() == "gemini_desktop" || p.Kind() == "antigravity") {
			kind = p.Kind()
			break
		}
	}
	if kind == "" {
		return http.StatusNotFound, fmt.Errorf("浏览器采集源不存在")
	}
	var accounts []bridge.Account
	var err error
	if kind == "gemini_desktop" {
		accounts, err = bridge.Accounts()
	} else {
		accounts, err = bridge.AntigravityAccounts()
	}
	if err != nil {
		return http.StatusInternalServerError, fmt.Errorf("无法读取浏览器账号: %w", err)
	}
	key := bridge.IdentityKey(bridge.ResolveAccountID(binding, accounts))
	identityOf := func(id string) string { return bridge.IdentityKey(bridge.ResolveAccountID(id, accounts)) }
	foundSource, knownAccount := false, false
	for _, p := range effective.Providers {
		if p.ID == baseID && !p.IsAccount && p.Kind() == kind {
			foundSource = true
		}
		if (p.ID == baseID || p.SourceID == baseID) && p.Kind() == kind && p.BridgeAccount != "" && identityOf(p.BridgeAccount) == key {
			knownAccount = true
		}
	}
	if !foundSource {
		return http.StatusNotFound, fmt.Errorf("浏览器采集源不存在")
	}
	for _, account := range accounts {
		if account.IdentityKey == key {
			knownAccount = true
			break
		}
	}
	if !knownAccount {
		return http.StatusNotFound, fmt.Errorf("浏览器账号不存在，请重新读取设置")
	}
	if prefs.HiddenBridgeAccounts == nil {
		prefs.HiddenBridgeAccounts = map[string][]string{}
	}
	for _, hidden := range prefs.HiddenBridgeAccounts[baseID] {
		if hidden == key {
			return http.StatusConflict, fmt.Errorf("该账号已移除")
		}
	}
	prefs.HiddenBridgeAccounts[baseID] = append(prefs.HiddenBridgeAccounts[baseID], key)
	return http.StatusOK, nil
}

func (s *Server) handleRestoreAccount(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !allowSettingsWrite(w, r) {
		return
	}
	var req accountRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || dec.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "账号设置格式无效"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	base, _, err := config.Load(s.configPath)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	prefs, err := config.LoadSettings(s.configPath)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	foundSource := false
	for _, p := range prefs.Apply(base).Providers {
		if p.ID == req.BaseID && !p.IsAccount && (p.Kind() == "gemini_desktop" || p.Kind() == "antigravity") {
			foundSource = true
			break
		}
	}
	if !foundSource {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "浏览器采集源不存在"})
		return
	}
	hidden := prefs.HiddenBridgeAccounts[req.BaseID]
	index := -1
	for i, key := range hidden {
		if key == req.IdentityKey {
			index = i
			break
		}
	}
	if index < 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "未找到已移除的账号"})
		return
	}
	hidden = append(hidden[:index], hidden[index+1:]...)
	if len(hidden) == 0 {
		delete(prefs.HiddenBridgeAccounts, req.BaseID)
	} else {
		prefs.HiddenBridgeAccounts[req.BaseID] = hidden
	}
	if err := prefs.Save(s.configPath); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	cfg := prefs.Apply(base)
	s.cfg = cfg
	s.engine.UpdateConfig(cfg)
	writeJSON(w, http.StatusOK, map[string]string{"base_id": req.BaseID})
}

func (s *Server) handleBridge(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		if !allowSettingsWrite(w, r) {
			return
		}
		exe, err := os.Executable()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		path, err := bridge.Install(exe)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"path": path, "connector": bridge.Status()})
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	accounts, err := bridge.Accounts()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if accounts == nil {
		accounts = []bridge.Account{}
	}
	agyAccounts, err := bridge.AntigravityAccounts()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if agyAccounts == nil {
		agyAccounts = []bridge.Account{}
	}
	s.mu.RLock()
	language := s.cfg.Language
	s.mu.RUnlock()
	for i := range accounts {
		accounts[i].Label = i18n.BrowserAccount(language, accounts[i].Label)
	}
	for i := range agyAccounts {
		agyAccounts[i].Label = i18n.BrowserAccount(language, agyAccounts[i].Label)
	}
	path, _ := bridge.ExtensionDir()
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "connector": bridge.Status(), "accounts": accounts, "antigravity_accounts": agyAccounts})
}
