package model

import "time"

// Status represents the health/availability of a provider quota query.
type Status string

const (
	StatusLoading     Status = "loading"
	StatusOK          Status = "ok"
	StatusWarning     Status = "warning"     // Remaining quota is low (<= warning threshold)
	StatusExhausted   Status = "exhausted"   // Remaining quota is 0%
	StatusUnavailable Status = "unavailable" // Credentials missing or plan does not expose quota
	StatusError       Status = "error"       // Network/HTTP/parse error
)

// QuotaWindow represents a single rolling or fixed quota window (e.g. 5h, Weekly, Monthly, per-model).
type QuotaWindow struct {
	ID            string     `json:"id"`
	Label         string     `json:"label"`
	Model         string     `json:"model,omitempty"`
	RemainingPct  float64    `json:"remaining_pct"`             // 0..100
	UsedPct       float64    `json:"used_pct"`                  // 0..100
	Used          *float64   `json:"used,omitempty"`            // Optional absolute used count
	Limit         *float64   `json:"limit,omitempty"`           // Optional absolute limit
	Unit          string     `json:"unit,omitempty"`            // e.g. "req", "tokens", "credits", "USD"
	WindowSeconds int64      `json:"window_seconds,omitempty"`  // e.g. 18000 (5h), 604800 (7d)
	ResetsAt      *time.Time `json:"resets_at,omitempty"`       // UTC timestamp when window resets
	ResetAfterSec int64      `json:"reset_after_sec,omitempty"` // Relative seconds until reset
	TokenType     string     `json:"token_type,omitempty"`      // e.g. "REQUESTS", "TOKENS"
}

// ExtraMetric represents supplementary non-percentage metrics (e.g., reset credits, prepaid balance).
type ExtraMetric struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// QuotaSnapshot is the normalized output for a single configured subscription/provider.
type QuotaSnapshot struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	SourceID    string        `json:"source_id,omitempty"`
	Account     string        `json:"account,omitempty"`
	Type        string        `json:"type"`
	Category    string        `json:"category,omitempty"`
	DisplayType string        `json:"display_type,omitempty"`
	Plan        string        `json:"plan,omitempty"`
	Status      Status        `json:"status"`
	Message     string        `json:"message,omitempty"`
	Windows     []QuotaWindow `json:"windows"`
	Extras      []ExtraMetric `json:"extras,omitempty"`
	Endpoint    string        `json:"endpoint,omitempty"`
	CheckedAt   time.Time     `json:"checked_at"`
	LatencyMs   int64         `json:"latency_ms"`
	RawResponse any           `json:"raw_response,omitempty"`
	LinkURL     string        `json:"link_url,omitempty"`
}

// DashboardResponse is returned by GET /api/status.
type DashboardResponse struct {
	UpdatedAt       time.Time       `json:"updated_at"`
	RefreshInterval int             `json:"refresh_interval_sec"`
	WarnBelowPct    float64         `json:"warn_below_pct"`
	Theme           string          `json:"theme"`
	Language        string          `json:"language"`
	ConfigPath      string          `json:"config_path"`
	DemoMode        bool            `json:"demo_mode"`
	Refreshing      bool            `json:"refreshing"`
	Snapshots       []QuotaSnapshot `json:"snapshots"`
}

// ClampPct clamps a percentage into [0, 100].
func ClampPct(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// DeriveStatus computes StatusOK / StatusWarning / StatusExhausted from windows.
func DeriveStatus(windows []QuotaWindow, warnBelowPct float64) Status {
	if len(windows) == 0 {
		return StatusOK
	}
	if warnBelowPct <= 0 {
		warnBelowPct = 20
	}
	minRem := 100.0
	for _, w := range windows {
		if w.RemainingPct < minRem {
			minRem = w.RemainingPct
		}
	}
	if minRem <= 0.01 {
		return StatusExhausted
	}
	if minRem <= warnBelowPct {
		return StatusWarning
	}
	return StatusOK
}
