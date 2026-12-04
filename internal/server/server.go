package server

import (
	"embed"
	"encoding/json"
	"net/http"
	"sync"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/i18n"
	"ai-quota-monitor/internal/model"
	"ai-quota-monitor/internal/provider"
)

//go:embed web/index.html web/style.css web/app.js web/favicon.svg
var webFS embed.FS

// Server serves the embedded desktop dashboard and local JSON API.
type Server struct {
	mu         sync.RWMutex
	cfg        *config.Config
	configPath string
	demoMode   bool
	engine     *provider.Engine
}

// New creates a new desktop HTTP server.
func New(cfg *config.Config, configPath string, demoMode bool, engine *provider.Engine) *Server {
	return &Server{
		cfg:        cfg,
		configPath: configPath,
		demoMode:   demoMode,
		engine:     engine,
	}
}

// Handler returns the configured http.Handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", serveDashboard)
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/refresh", s.handleRefresh)
	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/settings/reload", s.handleReload)
	mux.HandleFunc("/api/plans", s.handlePlans)
	mux.HandleFunc("/api/accounts", s.handleAccounts)
	mux.HandleFunc("/api/accounts/restore", s.handleRestoreAccount)
	mux.HandleFunc("/api/accounts/agy-capture", s.handleAGYCapture)
	mux.HandleFunc("/api/bridge", s.handleBridge)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		language := s.cfg.Language
		s.mu.RUnlock()
		mux.ServeHTTP(languageWriter{ResponseWriter: w, language: language}, r)
	})
}

type languageWriter struct {
	http.ResponseWriter
	language string
}

func serveDashboard(w http.ResponseWriter, r *http.Request) {
	var file, contentType string
	switch r.URL.Path {
	case "/":
		file, contentType = "index.html", "text/html"
	case "/style.css":
		file, contentType = "style.css", "text/css"
	case "/app.js":
		file, contentType = "app.js", "text/javascript"
	case "/locale.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("globalThis.quotaTranslations = "))
		_, _ = w.Write(i18n.CatalogJSON())
		return
	case "/favicon.svg":
		file, contentType = "favicon.svg", "image/svg+xml"
	default:
		http.NotFound(w, r)
		return
	}
	data, err := webFS.ReadFile("web/" + file)
	if err != nil {
		http.Error(w, "embedded UI not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType+"; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; frame-ancestors 'none'")
	_, _ = w.Write(data)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.engine.RefreshIfDue()
	writeJSON(w, http.StatusOK, s.dashboard())
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.engine.StartRefresh()
	writeJSON(w, http.StatusOK, s.dashboard())
}

func (s *Server) dashboard() model.DashboardResponse {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snaps, updated, refreshing := s.engine.Snapshot()
	return model.DashboardResponse{
		UpdatedAt:       updated,
		RefreshInterval: s.cfg.RefreshIntervalSec,
		WarnBelowPct:    s.cfg.WarnBelowPct,
		Theme:           s.cfg.Theme,
		Language:        s.cfg.Language,
		ConfigPath:      s.configPath,
		DemoMode:        s.demoMode,
		Refreshing:      refreshing,
		Snapshots:       snaps,
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	if writer, ok := w.(languageWriter); ok && code >= 400 {
		if message, ok := v.(map[string]string); ok {
			if value, exists := message["error"]; exists {
				v = map[string]string{"error": i18n.Message(writer.language, value)}
			}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
