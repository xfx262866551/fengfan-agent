package service

import (
	"context"
	"sync"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ModelAccessRequest describes a single model invocation entering ModelGateway.
type ModelAccessRequest struct {
	Scene                string
	ModelType            types.ModelType
	ModelID              string
	AllowDowngrade       bool
	RespectDirectPinning bool
}

// ModelAccessDecision is returned by ModelGateway.PreFlight on allowed calls.
// Callers MUST invoke Release() (idempotent) if the model invocation fails or completes
// without passing Release ownership to a streaming wrapper.
type ModelAccessDecision struct {
	EffectiveModelID string
	BudgetDecision   *types.BudgetDecision
	OwnedInflight    bool

	releaseOnce sync.Once
	releaseFn   func()
}

// Release releases any inflight FinOps budget reservation acquired by this PreFlight call.
// Safe to call multiple times or on a nil receiver.
func (d *ModelAccessDecision) Release() {
	if d == nil {
		return
	}
	d.releaseOnce.Do(func() {
		if d.releaseFn != nil {
			d.releaseFn()
		}
	})
}

// ModelGateway is the unified single-point pre-flight governance & guardrail gateway
// for Chat, ImageGen, Embedding, and Rerank model calls. It centralizes:
//   - Caller identity extraction (CallerFromContext with tenant/user fallback);
//   - FinOps BudgetQuotaService evaluation, 429 block enforcement, downgrade-pool rewrite,
//     and idempotent inflight prededuction release;
//   - Optional input/output guardrail hooks via SystemSettingService.
type ModelGateway struct {
	mu       sync.RWMutex
	budget   *BudgetQuotaService
	settings interfaces.SystemSettingService
	audit    interfaces.AuditLogService
}

// NewModelGateway builds a ModelGateway with optional budget & settings dependencies.
func NewModelGateway(budget *BudgetQuotaService, settings interfaces.SystemSettingService) *ModelGateway {
	return &ModelGateway{
		budget:   budget,
		settings: settings,
	}
}

// SetAuditService attaches AuditLogService for output guardrail auditing.
func (g *ModelGateway) SetAuditService(a interfaces.AuditLogService) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.audit = a
	g.mu.Unlock()
}

// SetBudgetService updates the attached BudgetQuotaService safely at runtime/wiring time.
func (g *ModelGateway) SetBudgetService(b *BudgetQuotaService) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.budget = b
	g.mu.Unlock()
}

// BudgetService returns the currently attached BudgetQuotaService.
func (g *ModelGateway) BudgetService() *BudgetQuotaService {
	if g == nil {
		return nil
	}
	g.mu.RLock()
	b := g.budget
	g.mu.RUnlock()
	return b
}

// SetSettingsService attaches SystemSettingService for guardrail evaluation hooks.
func (g *ModelGateway) SetSettingsService(s interfaces.SystemSettingService) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.settings = s
	g.mu.Unlock()
}

// PreFlight evaluates FinOps budget quotas and returns the updated context plus effective model ID.
// When blocked by a 100% block quota, PreFlight returns a 429 AppError (*apperrors.AppError).
func (g *ModelGateway) PreFlight(
	ctx context.Context, req ModelAccessRequest,
) (context.Context, *ModelAccessDecision, error) {
	decision := &ModelAccessDecision{
		EffectiveModelID: req.ModelID,
	}
	if g == nil {
		return ctx, decision, nil
	}
	b := g.BudgetService()
	if b == nil {
		return ctx, decision, nil
	}

	if req.Scene != "" && types.SceneFromContext(ctx) == "" {
		ctx = types.WithUsageScene(ctx, req.Scene)
	}
	if req.RespectDirectPinning && types.DirectModelPinningFromContext(ctx) {
		return ctx, decision, nil
	}

	existing := types.BudgetDecisionFromContext(ctx)
	if existing != nil {
		decision.BudgetDecision = existing
		if existing.Blocked {
			return ctx, nil, apperrors.NewTooManyRequestsError(existing.Message)
		}
		if req.AllowDowngrade && existing.DowngradePoolID != "" && !types.IsPoolRef(req.ModelID) {
			decision.EffectiveModelID = types.PoolRefPrefix + existing.DowngradePoolID
		}
		return ctx, decision, nil
	}

	caller := resolveModelGatewayCaller(ctx)
	if caller.UserID == "" || caller.TenantID == 0 {
		return ctx, decision, nil
	}

	evalDec, evalErr := b.Evaluate(ctx, caller)
	if evalErr != nil || evalDec == nil {
		return ctx, decision, nil
	}
	ctx = types.WithBudgetDecision(ctx, evalDec)
	decision.BudgetDecision = evalDec
	if evalDec.Blocked {
		return ctx, nil, apperrors.NewTooManyRequestsError(evalDec.Message)
	}
	decision.OwnedInflight = evalDec.Release != nil
	decision.releaseFn = evalDec.ReleaseInflight
	if req.AllowDowngrade && evalDec.DowngradePoolID != "" && !types.IsPoolRef(req.ModelID) {
		decision.EffectiveModelID = types.PoolRefPrefix + evalDec.DowngradePoolID
	}
	return ctx, decision, nil
}

// CheckOutputGuardrail runs the enterprise output guardrail when settings are wired.
func (g *ModelGateway) CheckOutputGuardrail(
	ctx context.Context, text string, sessionID, messageID string,
) (string, bool) {
	if g == nil {
		return text, false
	}
	g.mu.RLock()
	settings := g.settings
	audit := g.audit
	g.mu.RUnlock()
	if settings == nil {
		return text, false
	}
	return ApplyAgentOutputGuardrail(ctx, settings, audit, text, sessionID, messageID)
}

func resolveModelGatewayCaller(ctx context.Context) types.Caller {
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 {
		if tid, ok := types.TenantIDFromContext(ctx); ok {
			caller.TenantID = tid
		}
	}
	if caller.UserID == "" {
		if uid, ok := types.UserIDFromContext(ctx); ok {
			caller.UserID = uid
		}
	}
	return caller
}
