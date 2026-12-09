package runtime

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"

	"github.com/Tencent/WeKnora/internal/utils"
)

// ProcessRole controls which subsystems a single fengfan-server binary runs.
// Splitting a monolith deployment into stateless api pods, horizontal Asynq
// worker pods, and dedicated scheduler/IM-gateway pods isolates online chat
// latency from heavy document ingestion spikes and periodic DB sweeps while
// preserving 100% single-binary backward compatibility via the default "all".
type ProcessRole string

const (
	// RoleAll runs HTTP API/SSE, Asynq background workers, cron schedulers,
	// and IM gateway connections inside one process (default; Lite & single-node).
	RoleAll ProcessRole = "all"
	// RoleAPI serves online HTTP/SSE APIs, static SPA assets, and lightweight
	// Redis Pub/Sub UI bridges, enqueuing background jobs to Redis/Asynq without
	// executing heavy ingestion pools or periodic cron loops.
	RoleAPI ProcessRole = "api"
	// RoleWorker runs Asynq background ingestion/enrichment/wiki worker pools
	// plus a minimal /health, /health/ready, and /metrics HTTP endpoint.
	RoleWorker ProcessRole = "worker"
	// RoleScheduler runs background cron/retention/expiry/connector/workflow
	// schedulers and IM long-lived gateway connections plus a minimal /health,
	// /health/ready, and /metrics HTTP endpoint.
	RoleScheduler ProcessRole = "scheduler"
)

var activeProcessRole atomic.Value // stores ProcessRole

func init() {
	activeProcessRole.Store(RoleAll)
	utils.RegisterLocalSubprocessPolicy(func() bool {
		return ActiveProcessRole().AllowLocalSubprocess()
	})
}

// ParseProcessRole validates and normalizes a role string ("", "all", "api",
// "worker", "scheduler"). Empty strings default to RoleAll.
func ParseProcessRole(raw string) (ProcessRole, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	switch norm {
	case "", string(RoleAll):
		return RoleAll, nil
	case string(RoleAPI):
		return RoleAPI, nil
	case string(RoleWorker):
		return RoleWorker, nil
	case string(RoleScheduler):
		return RoleScheduler, nil
	default:
		return "", fmt.Errorf("invalid process role %q: must be one of all, api, worker, scheduler", raw)
	}
}

// ResolveProcessRole resolves the effective role with precedence:
// explicit CLI flag > WEKNORA_ROLE env var > default "all".
func ResolveProcessRole(cliFlag string) (ProcessRole, error) {
	if strings.TrimSpace(cliFlag) != "" {
		return ParseProcessRole(cliFlag)
	}
	return ParseProcessRole(os.Getenv("WEKNORA_ROLE"))
}

// SetActiveProcessRole stores the process role globally for container wiring.
func SetActiveProcessRole(role ProcessRole) {
	if role == "" {
		role = RoleAll
	}
	activeProcessRole.Store(role)
}

// ActiveProcessRole returns the currently active process role (defaults to RoleAll).
func ActiveProcessRole() ProcessRole {
	if v := activeProcessRole.Load(); v != nil {
		if r, ok := v.(ProcessRole); ok && r != "" {
			return r
		}
	}
	return RoleAll
}

// RunHTTPAPI reports whether this process serves the full HTTP/SSE/SPA router.
func (r ProcessRole) RunHTTPAPI() bool {
	return r == "" || r == RoleAll || r == RoleAPI
}

// RunWorkers reports whether this process consumes Asynq background worker queues.
func (r ProcessRole) RunWorkers() bool {
	return r == "" || r == RoleAll || r == RoleWorker
}

// RunSchedulers reports whether this process starts background cron/reaper/retention loops.
func (r ProcessRole) RunSchedulers() bool {
	return r == "" || r == RoleAll || r == RoleScheduler
}

// RunIMGateway reports whether this process starts persistent IM channel gateway connections.
func (r ProcessRole) RunIMGateway() bool {
	return r == "" || r == RoleAll || r == RoleScheduler
}

// RunAPIRealtimeBridges reports whether this process subscribes to UI/SSE Redis Pub/Sub bridges.
func (r ProcessRole) RunAPIRealtimeBridges() bool {
	return r == "" || r == RoleAll || r == RoleAPI
}

// AllowInProcessFFIParser reports whether this process may invoke in-process cgo/FFI
// heavy document converters (e.g. Rust anydoc). Stateless RoleAPI pods disable in-process
// FFI parsing by default to isolate online HTTP/SSE availability from malformed-document
// crashes or memory spikes, delegating to the remote DocReader service instead unless
// WEKNORA_API_ALLOW_INPROC_ANYDOC=true is explicitly opted in.
func (r ProcessRole) AllowInProcessFFIParser() bool {
	if r == RoleAPI {
		return strings.EqualFold(strings.TrimSpace(os.Getenv("WEKNORA_API_ALLOW_INPROC_ANYDOC")), "true")
	}
	return true
}

// AllowLocalSubprocess reports whether this process may spawn local child subprocesses
// (such as stdio MCP launchers or a local BrowserSkill daemon). Stateless RoleAPI pods
// deny local subprocess spawning by default to minimize blast radius unless explicitly
// overridden via WEKNORA_API_ALLOW_LOCAL_SUBPROCESS=true.
func (r ProcessRole) AllowLocalSubprocess() bool {
	if r == RoleAPI {
		return strings.EqualFold(strings.TrimSpace(os.Getenv("WEKNORA_API_ALLOW_LOCAL_SUBPROCESS")), "true")
	}
	return true
}
