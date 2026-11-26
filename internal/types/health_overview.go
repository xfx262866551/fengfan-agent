package types

import "time"

type HealthComponentStatus string

const (
	HealthStatusHealthy      HealthComponentStatus = "healthy"
	HealthStatusDegraded     HealthComponentStatus = "degraded"
	HealthStatusDown         HealthComponentStatus = "down"
	HealthStatusUnconfigured HealthComponentStatus = "unconfigured"
)

// HealthComponent describes the live health probe outcome of a single subsystem
// with all sensitive secrets redacted (任务160/A86).
type HealthComponent struct {
	Key       string                `json:"key"`
	Name      string                `json:"name"`
	Status    HealthComponentStatus `json:"status"`
	LatencyMs int64                 `json:"latency_ms"`
	Message   string                `json:"message,omitempty"`
	CheckedAt time.Time             `json:"checked_at"`
	Details   map[string]any        `json:"details,omitempty"`
}

// HealthOverview aggregates the overall status and 7 subsystem components.
type HealthOverview struct {
	OverallStatus HealthComponentStatus `json:"overall_status"`
	CheckedAt     time.Time             `json:"checked_at"`
	Components    []HealthComponent     `json:"components"`
}
