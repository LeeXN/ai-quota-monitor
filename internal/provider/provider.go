package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"ai-quota-monitor/internal/bridge"
	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/i18n"
	"ai-quota-monitor/internal/model"
)

// Engine coordinates concurrent quota polling across all enabled providers.
type Engine struct {
	mu         sync.RWMutex
	cfg        *config.Config
	demoMode   bool
	last       []model.QuotaSnapshot
	updated    time.Time
	refreshing bool
	generation uint64
	cancel     context.CancelFunc
}

// NewEngine creates a polling engine from a loaded Config.
func NewEngine(cfg *config.Config, demoMode bool) *Engine {
	return &Engine{
		cfg:      cfg,
		demoMode: demoMode,
	}
}

// UpdateConfig hot-reloads the configuration.
func (e *Engine) UpdateConfig(cfg *config.Config) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg = cfg
	e.generation++
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	e.refreshing = false
	e.last = nil
	e.updated = time.Time{}
}

// Snapshot returns the most recently cached snapshots without blocking on network I/O.
func (e *Engine) Snapshot() ([]model.QuotaSnapshot, time.Time, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]model.QuotaSnapshot, len(e.last))
	for i, snapshot := range e.last {
		out[i] = i18n.Snapshot(e.cfg.Language, snapshot)
	}
	return out, e.updated, e.refreshing
}

func (e *Engine) Language() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cfg.Language
}

func (e *Engine) WarningThreshold() float64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cfg.WarnBelowPct
}

// StartRefresh is an explicit refresh. Automatic callers share one deadline.
func (e *Engine) StartRefresh() { e.startRefresh(true) }
func (e *Engine) RefreshIfDue() { e.startRefresh(false) }

func (e *Engine) startRefresh(force bool) {
	e.mu.Lock()
	seconds := e.cfg.RefreshIntervalSec
	if seconds < 1 {
		seconds = config.DefaultRefreshIntervalSec
	}
	if e.refreshing || (!force && !e.updated.IsZero() && int64(time.Since(e.updated)/time.Second) < int64(seconds)) {
		e.mu.Unlock()
		return
	}
	cfg, demo := e.cfg, e.demoMode
	enabled := enabledProviders(cfg)
	e.generation++
	generation := e.generation
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	e.refreshing = true
	if e.updated.IsZero() && !demo {
		e.last = make([]model.QuotaSnapshot, 0, len(enabled))
		for _, p := range enabled {
			e.last = append(e.last, model.QuotaSnapshot{
				ID: p.ID, SourceID: sourceID(p), Account: p.AccountLabel, Name: p.Name, Type: p.Type, Category: p.Category, DisplayType: p.DisplayType,
				LinkURL: p.LinkURL, Status: model.StatusLoading,
				Windows: []model.QuotaWindow{},
			})
		}
	}
	e.mu.Unlock()

	go func() {
		defer cancel()
		results := collectAll(ctx, cfg, enabled, demo, func(index int, snap model.QuotaSnapshot) {
			e.mu.Lock()
			defer e.mu.Unlock()
			if e.generation == generation && index < len(e.last) {
				e.last[index] = snap
			}
		})
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.generation == generation {
			e.last = results
			e.updated = time.Now().UTC()
			e.refreshing = false
			e.cancel = nil
		}
	}()
}

// RefreshAll is the synchronous one-shot path used by CLI callers.
func (e *Engine) RefreshAll(ctx context.Context) []model.QuotaSnapshot {
	e.mu.RLock()
	cfg := e.cfg
	demo := e.demoMode
	e.mu.RUnlock()

	results := collectAll(ctx, cfg, enabledProviders(cfg), demo, nil)
	e.storeSnapshot(cfg, results)
	out := make([]model.QuotaSnapshot, len(results))
	for i, snapshot := range results {
		out[i] = i18n.Snapshot(cfg.Language, snapshot)
	}
	return out
}

func sourceID(p config.ProviderConfig) string {
	if p.SourceID != "" {
		return p.SourceID
	}
	return p.ID
}

// enabledProviders expands newly discovered Gemini browser accounts without
// modifying the user's collector definition or duplicating explicit accounts.
func enabledProviders(cfg *config.Config) []config.ProviderConfig {
	accounts, _ := bridge.Accounts()
	agyAccounts, _ := bridge.AntigravityAccounts()
	bound := map[string]map[string]bool{}
	hidden := map[string]map[string]bool{}
	for _, p := range cfg.Providers {
		if p.Kind() != "gemini_desktop" && p.Kind() != "antigravity" {
			continue
		}
		base := sourceID(p)
		if hidden[base] == nil {
			hidden[base] = map[string]bool{}
		}
		for _, key := range p.HiddenBridgeAccounts {
			hidden[base][key] = true
		}
	}
	for _, p := range cfg.Providers {
		if p.Kind() != "gemini_desktop" || p.BridgeAccount == "" {
			continue
		}
		base := sourceID(p)
		if bound[base] == nil {
			bound[base] = map[string]bool{}
		}
		bound[base][bridge.IdentityKey(bridge.ResolveAccountID(p.BridgeAccount, accounts))] = true
	}
	var enabled []config.ProviderConfig
	for _, p := range cfg.Providers {
		if !p.IsEnabled() {
			continue
		}
		if p.Kind() == "antigravity" {
			enabled = append(enabled, p)
			if p.IsAccount || (p.Endpoint != "" && p.Endpoint != defaultAntigravityDailyURL) {
				continue
			}
			seen := map[string]bool{}
			for _, account := range agyAccounts {
				if hidden[p.ID][account.IdentityKey] || seen[account.IdentityKey] {
					continue
				}
				seen[account.IdentityKey] = true
				clone := p
				clone.ID, clone.SourceID, clone.IsAccount = p.ID+"@"+account.ID, p.ID, true
				clone.BridgeAccount = account.ID
				clone.AccountLabel = account.Email
				if clone.AccountLabel == "" {
					clone.AccountLabel = account.Label
				}
				enabled = append(enabled, clone)
			}
			continue
		}
		if p.Kind() != "gemini_desktop" {
			enabled = append(enabled, p)
			continue
		}
		p.BridgeAccount = bridge.ResolveAccountID(p.BridgeAccount, accounts)
		if p.IsAccount {
			if p.BridgeAccount == "" || !hidden[sourceID(p)][bridge.IdentityKey(p.BridgeAccount)] {
				enabled = append(enabled, p)
			}
			continue
		}
		if (p.BridgeAccount != "" && !hidden[p.ID][bridge.IdentityKey(p.BridgeAccount)]) || (p.BridgeAccount == "" && len(accounts) == 0) {
			enabled = append(enabled, p)
		}
		seenAuto := map[string]bool{}
		for _, account := range accounts {
			if bound[p.ID][account.IdentityKey] || hidden[p.ID][account.IdentityKey] || seenAuto[account.IdentityKey] {
				continue
			}
			seenAuto[account.IdentityKey] = true
			clone := p
			clone.ID, clone.SourceID, clone.IsAccount = p.ID+"@"+account.ID, p.ID, true
			clone.BridgeAccount = account.ID
			clone.AccountLabel = account.Email
			if clone.AccountLabel == "" {
				clone.AccountLabel = account.Label
			}
			enabled = append(enabled, clone)
		}
	}
	return enabled
}

func collectAll(ctx context.Context, cfg *config.Config, enabled []config.ProviderConfig, demo bool, progress func(int, model.QuotaSnapshot)) []model.QuotaSnapshot {
	if demo {
		return DemoSnapshots()
	}

	results := make([]model.QuotaSnapshot, len(enabled))
	var wg sync.WaitGroup

	timeout := time.Duration(cfg.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	for i, pcfg := range enabled {
		wg.Add(1)
		go func(idx int, pc config.ProviderConfig) {
			defer wg.Done()
			pctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			start := time.Now()
			client := buildHTTPClient(pc.ProxyURL, cfg.ProxyURL, timeout)
			snap := fetchOne(pctx, client, pc, cfg.WarnBelowPct, cfg.ProxyURL)
			snap = sourceSnapshot(pc, snap, start)
			results[idx] = snap
			if progress != nil {
				progress(idx, snap)
			}
		}(i, pcfg)
	}

	wg.Wait()

	return results
}

func sourceSnapshot(pc config.ProviderConfig, snap model.QuotaSnapshot, start time.Time) model.QuotaSnapshot {
	snap.ID = pc.ID
	snap.SourceID = sourceID(pc)
	if snap.Account == "" {
		snap.Account = pc.AccountLabel
	}
	snap.Name = pc.Name
	snap.Type = pc.Type
	snap.Category = pc.Category
	snap.DisplayType = pc.DisplayType
	if snap.LinkURL == "" {
		snap.LinkURL = pc.LinkURL
	}
	snap.CheckedAt = time.Now().UTC()
	snap.LatencyMs = time.Since(start).Milliseconds()
	if snap.Windows == nil {
		snap.Windows = []model.QuotaWindow{}
	}
	return snap
}

// Apply a browser push without polling unrelated APIs or moving their deadline.
func (e *Engine) SyncBrowserReadings() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.refreshing || e.updated.IsZero() {
		return false
	}
	if e.demoMode {
		return true
	}
	type sourceKey struct{ id, providerType string }
	previous := make(map[sourceKey][]model.QuotaSnapshot)
	for _, snap := range e.last {
		key := sourceKey{snap.ID, snap.Type}
		previous[key] = append(previous[key], snap)
	}
	var next []model.QuotaSnapshot
	for _, pc := range enabledProviders(e.cfg) {
		start := time.Now()
		switch {
		case pc.Kind() == "gemini_desktop":
			next = append(next, sourceSnapshot(pc, fetchGeminiDesktop(pc, e.cfg.WarnBelowPct), start))
		case pc.Kind() == "antigravity" && pc.BridgeAccount != "":
			next = append(next, sourceSnapshot(pc, fetchAntigravityWeb(pc, e.cfg.WarnBelowPct), start))
		default:
			key := sourceKey{pc.ID, pc.Type}
			if saved := previous[key]; len(saved) > 0 {
				next = append(next, saved[0])
				previous[key] = saved[1:]
			}
		}
	}
	e.last = next
	return true
}

func (e *Engine) storeSnapshot(cfg *config.Config, results []model.QuotaSnapshot) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cfg == cfg {
		e.last = results
		e.updated = time.Now().UTC()
	}
}

func fetchOne(ctx context.Context, client *http.Client, pc config.ProviderConfig, warnBelowPct float64, globalProxy string) model.QuotaSnapshot {
	switch pc.Kind() {
	case "openai_codex":
		return fetchOpenAICodex(ctx, client, pc, warnBelowPct)
	case "gemini_desktop":
		return fetchGeminiDesktop(pc, warnBelowPct)
	case "gemini_code_assist":
		return fetchGeminiCodeAssist(ctx, client, pc, warnBelowPct, effectiveProxy(pc.ProxyURL, globalProxy))
	case "antigravity":
		return fetchAntigravity(ctx, client, pc, warnBelowPct, effectiveProxy(pc.ProxyURL, globalProxy))
	case "claude_code":
		return fetchClaudeCode(ctx, client, pc, warnBelowPct)
	case "http_json":
		return fetchGenericHTTP(ctx, client, pc, warnBelowPct)
	case "command":
		return fetchCommand(ctx, pc, warnBelowPct, effectiveProxy(pc.ProxyURL, globalProxy))
	default:
		return model.QuotaSnapshot{
			Status:  model.StatusError,
			Message: fmt.Sprintf("unsupported provider type %q", pc.Type),
		}
	}
}

func effectiveProxy(providerProxy, globalProxy string) string {
	proxyStr := config.NormalizeProxy(providerProxy)
	if proxyStr == "" {
		proxyStr = config.NormalizeProxy(globalProxy)
	}
	return proxyStr
}

func buildHTTPClient(providerProxy, globalProxy string, timeout time.Duration) *http.Client {
	proxyStr := effectiveProxy(providerProxy, globalProxy)
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
	}
	if proxyStr != "" {
		if u, err := url.Parse(proxyStr); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}

func withProxyEnvironment(env []string, proxy string) []string {
	if proxy == "" {
		return env
	}
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		env = append(env, key+"="+proxy)
	}
	return env
}

// parseTimeFlexible parses RFC3339, RFC3339Nano, or Unix seconds/milliseconds timestamps.
func parseTimeFlexible(v any) *time.Time {
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return nil
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05Z"} {
			if parsed, err := time.Parse(layout, s); err == nil {
				u := parsed.UTC()
				return &u
			}
		}
		if num, err := strconv.ParseInt(s, 10, 64); err == nil {
			return unixToTime(num)
		}
	case float64:
		if t > 0 {
			return unixToTime(int64(t))
		}
	case json.Number:
		if n, err := t.Int64(); err == nil && n > 0 {
			return unixToTime(n)
		}
		if n, err := t.Float64(); err == nil && n > 0 {
			return unixToTime(int64(n))
		}
	case int64:
		if t > 0 {
			return unixToTime(t)
		}
	}
	return nil
}

func unixToTime(n int64) *time.Time {
	if n <= 0 {
		return nil
	}
	// Heuristic: values > 1e12 are milliseconds
	if n > 1_000_000_000_000 {
		tm := time.UnixMilli(n).UTC()
		return &tm
	}
	tm := time.Unix(n, 0).UTC()
	return &tm
}

func classifyWindowLabel(windowSeconds int64, fallback string) string {
	switch {
	case windowSeconds >= 25*86400:
		return "月度额度 (30d)"
	case windowSeconds >= 2*86400:
		days := windowSeconds / 86400
		return fmt.Sprintf("每周额度 (%dd)", days)
	case windowSeconds >= 3600:
		hours := windowSeconds / 3600
		return fmt.Sprintf("会话窗口 (%dh)", hours)
	case windowSeconds > 0:
		mins := windowSeconds / 60
		return fmt.Sprintf("短周期窗口 (%dm)", mins)
	default:
		return fallback
	}
}
