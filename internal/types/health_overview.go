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
	Key       string                `json:"key" extensions:"x-agent"`
	Name      string                `json:"name" extensions:"x-agent"`
	Status    HealthComponentStatus `json:"status" extensions:"x-agent"`
	LatencyMs int64                 `json:"latency_ms" extensions:"x-agent"`
	Message   string                `json:"message,omitempty"`
	CheckedAt time.Time             `json:"checked_at" extensions:"x-agent"`
	Details   map[string]any        `json:"details,omitempty"`
}

// HealthOverview aggregates the overall status and 7 subsystem components.
type HealthOverview struct {
	OverallStatus HealthComponentStatus `json:"overall_status" extensions:"x-agent"`
	CheckedAt     time.Time             `json:"checked_at" extensions:"x-agent"`
	Components    []HealthComponent     `json:"components" extensions:"x-agent"`
}
