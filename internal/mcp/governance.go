package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/redis/go-redis/v9"
)

var (
	// ErrMCPGovernanceForbidden is returned when the caller's department or role violates MCP governance policy (403).
	ErrMCPGovernanceForbidden = errors.New("MCP service access denied by workspace governance policy")
	// ErrMCPSchemaDrift is returned when remote MCP tool names, descriptions, or JSON schemas diverge from pinned hashes (Tool Poisoning / Rug-Pull guard).
	ErrMCPSchemaDrift = errors.New("MCP tool schema drift blocked: remote server tool definitions differ from pinned SHA-256 baseline")
	// ErrMCPGovernanceRateLimited is returned when per-service RPM exceeds MaxRPM (429).
	ErrMCPGovernanceRateLimited = errors.New("MCP service rate limit exceeded (max_rpm)")
	// ErrMCPInvalidGovernance is returned when governance config input has invalid role or negative RPM (400).
	ErrMCPInvalidGovernance = errors.New("invalid MCP governance configuration")
)

// GovernanceAuditSink persists security & invocation audit events without creating circular imports.
type GovernanceAuditSink interface {
	Log(ctx context.Context, entry *types.AuditLog) error
}

var (
	govAuditMu     sync.RWMutex
	govAuditSink   GovernanceAuditSink
	govRedisClient *redis.Client

	govRateMu      sync.Mutex
	govRateWindows = make(map[string][]time.Time)
)

// SetGovernanceAuditSink wires the audit sink used by MCP governance checks.
func SetGovernanceAuditSink(sink GovernanceAuditSink) {
	govAuditMu.Lock()
	govAuditSink = sink
	govAuditMu.Unlock()
}

// SetGovernanceRedisClient wires an optional Redis client so MCP `max_rpm` limits apply globally across K8s pods.
func SetGovernanceRedisClient(rdb *redis.Client) {
	govAuditMu.Lock()
	govRedisClient = rdb
	govAuditMu.Unlock()
}

func emitGovernanceAudit(
	ctx context.Context,
	svc *types.MCPService,
	action string,
	outcome types.AuditOutcome,
	details map[string]any,
) {
	govAuditMu.RLock()
	sink := govAuditSink
	govAuditMu.RUnlock()
	if sink == nil || svc == nil {
		return
	}
	caller := types.CallerFromContext(ctx)
	actorID := caller.UserID
	if actorID == "" {
		if uid, ok := types.UserIDFromContext(ctx); ok {
			actorID = uid
		} else if u, ok := ctx.Value(types.UserContextKey).(*types.User); ok && u != nil {
			actorID = u.ID
		}
	}
	tenantID := svc.TenantID
	if caller.TenantID != 0 {
		tenantID = caller.TenantID
	}
	raw, _ := json.Marshal(details)
	_ = sink.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: actorID,
		ActorRole:   string(caller.Role),
		Action:      types.AuditAction(action),
		ScopeType:   "mcp_service",
		TargetType:  "mcp_service",
		TargetID:    svc.ID,
		Outcome:     outcome,
		Details:     types.JSON(raw),
	})
}

func canonicalizeJSONSchema(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "{}"
	}
	var parsed any
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return string(trimmed)
	}
	canonical, err := json.Marshal(parsed)
	if err != nil {
		return string(trimmed)
	}
	return string(canonical)
}

// ComputeCanonicalToolHash computes a deterministic SHA-256 digest over a tool's name,
// description, and canonicalized JSON input schema to prevent Rug-Pull / Tool Poisoning attacks.
func ComputeCanonicalToolHash(tool *types.MCPTool) string {
	if tool == nil {
		return ""
	}
	payload := strings.TrimSpace(tool.Name) + "\x00" +
		strings.TrimSpace(tool.Description) + "\x00" +
		canonicalizeJSONSchema(tool.InputSchema)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// ComputeCatalogFingerprint computes per-tool SHA-256 hashes and an aggregate catalog SHA-256 hash.
func ComputeCatalogFingerprint(tools []*types.MCPTool) (catalogHash string, perTool map[string]string) {
	perTool = make(map[string]string, len(tools))
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		if t == nil || strings.TrimSpace(t.Name) == "" {
			continue
		}
		if _, dup := perTool[t.Name]; !dup {
			names = append(names, t.Name)
		}
		perTool[t.Name] = ComputeCanonicalToolHash(t)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		b.WriteString(n)
		b.WriteByte('=')
		b.WriteString(perTool[n])
		b.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:]), perTool
}

// ValidateGovernanceConfig validates admin-supplied governance configuration before saving.
func ValidateGovernanceConfig(cfg *types.MCPGovernanceConfig) error {
	if cfg == nil {
		return nil
	}
	if cfg.MaxRPM < 0 || cfg.MaxRPM > 100000 {
		return fmt.Errorf("%w: max_rpm must be between 0 and 100000", ErrMCPInvalidGovernance)
	}
	role := strings.ToLower(strings.TrimSpace(cfg.MinRole))
	switch role {
	case "", "viewer", "contributor", "admin", "owner":
		cfg.MinRole = role
	default:
		return fmt.Errorf("%w: min_role must be viewer, contributor, admin, or owner", ErrMCPInvalidGovernance)
	}
	return nil
}

func governanceRoleRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 4
	case "admin":
		return 3
	case "contributor", "editor", "member":
		return 2
	case "viewer":
		return 1
	case "":
		return 0
	default:
		return -1
	}
}

// CheckCallerAuthorization enforces department allowlists (`allowed_dept_ids`) and minimum role (`min_role`).
func CheckCallerAuthorization(ctx context.Context, svc *types.MCPService) error {
	if svc == nil || svc.GovernanceConfig == nil {
		return nil
	}
	cfg := svc.GovernanceConfig
	if len(cfg.AllowedDeptIDs) == 0 && strings.TrimSpace(cfg.MinRole) == "" {
		return nil
	}

	if types.IsSystemAdminFromContext(ctx) {
		return nil
	}
	if u, ok := ctx.Value(types.UserContextKey).(*types.User); ok && u != nil && (u.IsSystemAdmin || u.CanAccessAllTenants) {
		return nil
	}

	caller := types.CallerFromContext(ctx)
	callerTenant := caller.TenantID
	if callerTenant == 0 {
		callerTenant, _ = types.TenantIDFromContext(ctx)
	}
	callerRole := string(caller.Role)
	if callerRole == "" {
		callerRole = string(types.TenantRoleFromContext(ctx))
	}

	if len(cfg.AllowedDeptIDs) > 0 {
		matchedDept := false
		for _, allowedID := range cfg.AllowedDeptIDs {
			if callerTenant != 0 && allowedID == callerTenant {
				matchedDept = true
				break
			}
		}
		if !matchedDept {
			emitGovernanceAudit(ctx, svc, "mcp.access_denied", types.AuditOutcomeDenied, map[string]any{
				"reason":        "dept_not_allowed",
				"caller_tenant": callerTenant,
			})
			return ErrMCPGovernanceForbidden
		}
	}

	if strings.TrimSpace(cfg.MinRole) != "" {
		minRank := governanceRoleRank(cfg.MinRole)
		if minRank <= 0 || governanceRoleRank(callerRole) < minRank {
			emitGovernanceAudit(ctx, svc, "mcp.access_denied", types.AuditOutcomeDenied, map[string]any{
				"reason":      "insufficient_role",
				"caller_role": callerRole,
				"min_role":    cfg.MinRole,
			})
			return ErrMCPGovernanceForbidden
		}
	}
	return nil
}

// VerifyPinnedTools verifies that every live tool matches the admin-pinned SHA-256 fingerprint map.
func VerifyPinnedTools(ctx context.Context, svc *types.MCPService, liveTools []*types.MCPTool) error {
	if svc == nil || svc.GovernanceConfig == nil || !svc.GovernanceConfig.PinToolSchemas {
		return nil
	}
	pinned := svc.GovernanceConfig.PinnedToolHashes
	if len(pinned) == 0 {
		emitGovernanceAudit(ctx, svc, "mcp.schema_drift_blocked", types.AuditOutcomeDenied, map[string]any{
			"reason": "pin_enabled_without_baseline",
		})
		return ErrMCPSchemaDrift
	}
	liveCatHash, livePerTool := ComputeCatalogFingerprint(liveTools)
	if len(livePerTool) != len(pinned) {
		emitGovernanceAudit(ctx, svc, "mcp.schema_drift_blocked", types.AuditOutcomeDenied, map[string]any{
			"reason":       "tool_count_mismatch",
			"pinned_count": len(pinned),
			"live_count":   len(livePerTool),
		})
		return ErrMCPSchemaDrift
	}
	for name, liveHash := range livePerTool {
		expected, exists := pinned[name]
		if !exists || subtle.ConstantTimeCompare([]byte(expected), []byte(liveHash)) != 1 {
			emitGovernanceAudit(ctx, svc, "mcp.schema_drift_blocked", types.AuditOutcomeDenied, map[string]any{
				"reason":    "tool_hash_mismatch",
				"tool_name": name,
			})
			return fmt.Errorf("%w (tool=%s)", ErrMCPSchemaDrift, name)
		}
	}
	if svc.GovernanceConfig.PinnedSchemaHash != "" &&
		subtle.ConstantTimeCompare([]byte(svc.GovernanceConfig.PinnedSchemaHash), []byte(liveCatHash)) != 1 {
		emitGovernanceAudit(ctx, svc, "mcp.schema_drift_blocked", types.AuditOutcomeDenied, map[string]any{
			"reason": "catalog_hash_mismatch",
		})
		return ErrMCPSchemaDrift
	}
	return nil
}

// VerifySinglePinnedTool verifies one tool definition against its pinned SHA-256 digest.
func VerifySinglePinnedTool(ctx context.Context, svc *types.MCPService, tool *types.MCPTool) error {
	if svc == nil || svc.GovernanceConfig == nil || !svc.GovernanceConfig.PinToolSchemas {
		return nil
	}
	if tool == nil {
		return ErrMCPSchemaDrift
	}
	pinned := svc.GovernanceConfig.PinnedToolHashes
	expected, exists := pinned[tool.Name]
	actual := ComputeCanonicalToolHash(tool)
	if !exists || subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) != 1 {
		emitGovernanceAudit(ctx, svc, "mcp.schema_drift_blocked", types.AuditOutcomeDenied, map[string]any{
			"reason":    "single_tool_hash_mismatch",
			"tool_name": tool.Name,
		})
		return fmt.Errorf("%w (tool=%s)", ErrMCPSchemaDrift, tool.Name)
	}
	return nil
}

// CheckRateLimit enforces sliding-window per-minute rate limiting (`max_rpm`) per MCP service.
func CheckRateLimit(ctx context.Context, svc *types.MCPService, now time.Time) error {
	if svc == nil || svc.GovernanceConfig == nil || svc.GovernanceConfig.MaxRPM <= 0 {
		return nil
	}
	maxRPM := svc.GovernanceConfig.MaxRPM

	govAuditMu.RLock()
	rdb := govRedisClient
	govAuditMu.RUnlock()
	if rdb != nil {
		bucketKey := fmt.Sprintf("weknora:mcp:rpm:%s:%d", svc.ID, now.Unix()/60)
		rctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		cnt, rErr := rdb.Incr(rctx, bucketKey).Result()
		if rErr == nil {
			if cnt == 1 {
				_ = rdb.Expire(rctx, bucketKey, 65*time.Second).Err()
			}
			cancel()
			if int(cnt) > maxRPM {
				emitGovernanceAudit(ctx, svc, "mcp.access_denied", types.AuditOutcomeDenied, map[string]any{
					"reason":  "rate_limited",
					"max_rpm": maxRPM,
				})
				return ErrMCPGovernanceRateLimited
			}
			return nil
		}
		cancel()
	}

	cutoff := now.Add(-time.Minute)

	govRateMu.Lock()
	if len(govRateWindows) > 1024 {
		for k, ts := range govRateWindows {
			idx := 0
			for idx < len(ts) && !ts[idx].After(cutoff) {
				idx++
			}
			if idx >= len(ts) {
				delete(govRateWindows, k)
			} else if idx > 0 {
				govRateWindows[k] = ts[idx:]
			}
		}
	}
	window := govRateWindows[svc.ID]
	keepIdx := 0
	for keepIdx < len(window) && !window[keepIdx].After(cutoff) {
		keepIdx++
	}
	if keepIdx > 0 {
		window = window[keepIdx:]
	}
	if len(window) >= maxRPM {
		govRateWindows[svc.ID] = window
		govRateMu.Unlock()
		emitGovernanceAudit(ctx, svc, "mcp.access_denied", types.AuditOutcomeDenied, map[string]any{
			"reason":  "rate_limited",
			"max_rpm": maxRPM,
		})
		return ErrMCPGovernanceRateLimited
	}
	govRateWindows[svc.ID] = append(window, now)
	govRateMu.Unlock()
	return nil
}

// EnforceDiscoveryGovernance validates caller authorization and pinned schema integrity during tool listing.
func EnforceDiscoveryGovernance(ctx context.Context, svc *types.MCPService, tools []*types.MCPTool) error {
	if err := CheckCallerAuthorization(ctx, svc); err != nil {
		return err
	}
	return VerifyPinnedTools(ctx, svc, tools)
}

// EnforcePreApprovalGovernance validates caller authorization and single-tool schema pinning BEFORE human approval.
func EnforcePreApprovalGovernance(ctx context.Context, svc *types.MCPService, tool *types.MCPTool) error {
	if err := CheckCallerAuthorization(ctx, svc); err != nil {
		return err
	}
	return VerifySinglePinnedTool(ctx, svc, tool)
}

// EnforceCallGovernance validates caller authorization, single-tool schema pinning, and RPM rate limit before CallTool.
func EnforceCallGovernance(ctx context.Context, svc *types.MCPService, tool *types.MCPTool) error {
	if err := CheckCallerAuthorization(ctx, svc); err != nil {
		return err
	}
	if err := VerifySinglePinnedTool(ctx, svc, tool); err != nil {
		return err
	}
	return CheckRateLimit(ctx, svc, time.Now())
}

// RecordToolInvokedAudit writes a sanitized audit log entry after an MCP tool call completes.
func RecordToolInvokedAudit(ctx context.Context, svc *types.MCPService, toolName string, success bool) {
	outcome := types.AuditOutcomeSuccess
	if !success {
		outcome = types.AuditOutcomeFailed
	}
	emitGovernanceAudit(ctx, svc, "mcp.tool_invoked", outcome, map[string]any{
		"tool_name": toolName,
		"success":   success,
	})
}
