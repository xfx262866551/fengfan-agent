package service

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/Tencent/WeKnora/internal/agent"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// CheckAgentInputGuardrail executes Phase 1c prompt-injection filtering at the service layer
// so HTTP session chat, S3 OpenAI-compatible API, and S1 workflow LLM/sub_agent nodes share one gate.
func CheckAgentInputGuardrail(
	ctx context.Context,
	settings interfaces.SystemSettingService,
	audit interfaces.AuditLogService,
	query string,
	channel string,
	sessionOrRunID string,
) error {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil
	}

	enabled := readGuardrailBool(ctx, settings, "enterprise.agent_input_filter", "ENTERPRISE_AGENT_INPUT_FILTER", true)
	if !enabled {
		return nil
	}

	rawMode := readGuardrailString(
		ctx, settings, "enterprise.agent_input_filter_mode", "ENTERPRISE_AGENT_INPUT_FILTER_MODE", agent.InputFilterModeBlock,
	)
	if !agent.IsValidInputFilterMode(rawMode) {
		logger.Warnf(ctx, "agent input filter: invalid mode %q, falling back to block (fail-closed)", rawMode)
	}
	mode := agent.ResolveInputFilterMode(rawMode)
	extra := readGuardrailStringList(
		ctx, settings, "enterprise.agent_input_filter_extra_rules", "ENTERPRISE_AGENT_INPUT_FILTER_EXTRA_RULES",
	)

	hit := agent.DetectPromptInjection(trimmed, extra)
	if hit == nil {
		return nil
	}

	emitServiceInputFilteredAudit(ctx, audit, hit, mode, channel, sessionOrRunID)
	if mode == agent.InputFilterModeRecord {
		logger.Warnf(ctx, "agent input filter (record): would block rule=%s channel=%s ref=%s", hit.RuleID, channel, sessionOrRunID)
		return nil
	}
	return apperrors.NewForbiddenError(
		"输入被安全策略拦截（命中规则 " + hit.RuleID + "）。正常提问请换一种说法；如有误判请联系管理员。",
	)
}

// ApplyAgentOutputGuardrail scans generated assistant/node output for sensitive data (ID card, phone,
// API keys, DB credentials), records non-PII audit metadata, and masks findings when mode == "mask".
func ApplyAgentOutputGuardrail(
	ctx context.Context,
	settings interfaces.SystemSettingService,
	audit interfaces.AuditLogService,
	content string,
	sessionOrRunID string,
	messageOrNodeID string,
) (string, bool) {
	if content == "" {
		return content, false
	}
	enabled := readGuardrailBool(ctx, settings, "enterprise.agent_output_guard", "ENTERPRISE_AGENT_OUTPUT_GUARD", true)
	if !enabled {
		return content, false
	}
	findings := agent.ScanSensitiveOutput(content)
	if len(findings) == 0 {
		return content, false
	}

	mode := ResolveAgentOutputGuardMode(ctx, settings)
	kindCount := map[string]int{}
	hits := make([]map[string]string, 0, len(findings))
	for _, f := range findings {
		kindCount[string(f.Kind)]++
		hits = append(hits, map[string]string{
			"kind":   string(f.Kind),
			"length": strconv.Itoa(len(f.Matched)),
		})
	}

	out := content
	masked := false
	if mode == "mask" {
		out = agent.MaskSensitiveOutputWithContext(ctx, content)
		masked = true
	}

	if audit != nil {
		details, err := json.Marshal(map[string]any{
			"kinds":      kindCount,
			"hits":       hits,
			"mode":       mode,
			"masked":     masked,
			"session_id": sessionOrRunID,
			"message_id": messageOrNodeID,
		})
		if err == nil {
			tenantID, actorID := guardrailIdentityFromContext(ctx)
			_ = audit.Log(ctx, &types.AuditLog{
				TenantID:    tenantID,
				ActorUserID: actorID,
				Action:      types.AuditActionAgentOutputGuardHit,
				Outcome:     types.AuditOutcomeSuccess,
				Details:     types.JSON(details),
			})
		}
	}
	return out, masked
}

// WrapEventBusWithOutputGuardrail intercepts streaming final answers and completion summaries
// at the service layer so all non-Web channels (10 IM adapters, MCP ask, 3D Office AI directives,
// Automations, and normal KnowledgeQA / Embed) enforce Stage 1c sensitive-output masking & audit
// uniformly (Task 230 / PROD-P0-03).
func WrapEventBusWithOutputGuardrail(
	ctx context.Context,
	eventBus *event.EventBus,
	settings interfaces.SystemSettingService,
	audit interfaces.AuditLogService,
	sessionID string,
	messageID string,
) (context.Context, *event.EventBus) {
	if eventBus == nil || types.IsOutputGuardrailAttached(ctx) {
		return ctx, eventBus
	}
	if !readGuardrailBool(ctx, settings, "enterprise.agent_output_guard", "ENTERPRISE_AGENT_OUTPUT_GUARD", true) {
		return ctx, eventBus
	}
	mode := ResolveAgentOutputGuardMode(ctx, settings)
	maskEnabled := mode == "mask"
	locale := types.LanguageFromContextOrDefault(ctx)

	var (
		mu         sync.Mutex
		sanitizers = make(map[string]*StreamingOutputSanitizer)
		rawBuffers = make(map[string]*strings.Builder)
		audited    = false
	)
	auditRawOnce := func(emitCtx context.Context, raw string) {
		if audited || raw == "" {
			return
		}
		_, _ = ApplyAgentOutputGuardrail(emitCtx, settings, audit, raw, sessionID, messageID)
		audited = true
	}

	wrapped := eventBus.WrapWithTransform(func(emitCtx context.Context, evt event.Event) (event.Event, bool) {
		switch evt.Type {
		case event.EventAgentFinalAnswer:
			data, ok := evt.Data.(event.AgentFinalAnswerData)
			if !ok {
				return evt, true
			}
			mu.Lock()
			defer mu.Unlock()
			buf := rawBuffers[evt.ID]
			if buf == nil || data.Replace {
				buf = &strings.Builder{}
				rawBuffers[evt.ID] = buf
			}
			buf.WriteString(data.Content)
			if !maskEnabled {
				if data.Done {
					raw := buf.String()
					delete(rawBuffers, evt.ID)
					auditRawOnce(emitCtx, raw)
				}
				return evt, true
			}
			var out string
			if data.Replace {
				if old := sanitizers[evt.ID]; old != nil {
					old.Reset()
					delete(sanitizers, evt.ID)
				}
				if data.Done {
					out = agent.MaskSensitiveOutputWithContext(emitCtx, data.Content)
				} else {
					san := NewStreamingOutputSanitizerForLocale(true, locale)
					sanitizers[evt.ID] = san
					out = san.Push(data.Content)
				}
			} else {
				san := sanitizers[evt.ID]
				if san == nil {
					san = NewStreamingOutputSanitizerForLocale(true, locale)
					sanitizers[evt.ID] = san
				}
				out = san.Push(data.Content)
				if data.Done {
					out += san.Flush()
					delete(sanitizers, evt.ID)
				}
			}
			if data.Done {
				raw := buf.String()
				delete(rawBuffers, evt.ID)
				auditRawOnce(emitCtx, raw)
			} else if out == "" && !data.Truncated && !data.IsFallback {
				return evt, false
			}
			data.Content = out
			evt.Data = data
			return evt, true

		case event.EventAgentComplete:
			data, ok := evt.Data.(event.AgentCompleteData)
			if !ok || data.FinalAnswer == "" {
				return evt, true
			}
			mu.Lock()
			alreadyAudited := audited
			if !alreadyAudited {
				audited = true
			}
			mu.Unlock()
			if alreadyAudited {
				if maskEnabled {
					data.FinalAnswer = agent.MaskSensitiveOutputWithContext(emitCtx, data.FinalAnswer)
				}
			} else {
				data.FinalAnswer, _ = ApplyAgentOutputGuardrail(emitCtx, settings, audit, data.FinalAnswer, sessionID, messageID)
			}
			evt.Data = data
			return evt, true
		}
		return evt, true
	})
	return types.WithOutputGuardrailAttached(ctx), wrapped
}

func emitServiceInputFilteredAudit(
	ctx context.Context,
	audit interfaces.AuditLogService,
	hit *agent.InjectionHit,
	mode, channel, sessionOrRunID string,
) {
	if audit == nil || hit == nil {
		return
	}
	detailAction := "blocked"
	outcome := types.AuditOutcomeDenied
	if mode == agent.InputFilterModeRecord {
		detailAction = "would_block"
		outcome = types.AuditOutcomeSuccess
	}
	details, err := json.Marshal(map[string]any{
		"rule_id":    hit.RuleID,
		"matched":    hit.Matched,
		"excerpt":    hit.Excerpt,
		"session_id": sessionOrRunID,
		"channel":    channel,
		"mode":       mode,
		"action":     detailAction,
	})
	if err != nil {
		return
	}
	tenantID, actorID := guardrailIdentityFromContext(ctx)
	_ = audit.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: actorID,
		Action:      types.AuditActionAgentInputFiltered,
		Outcome:     outcome,
		Details:     types.JSON(details),
	})
}

func guardrailIdentityFromContext(ctx context.Context) (uint64, string) {
	var tenantID uint64
	if tid, ok := ctx.Value(types.SessionTenantIDContextKey).(uint64); ok && tid > 0 {
		tenantID = tid
	}
	if tenantID == 0 {
		if tid, ok := types.TenantIDFromContext(ctx); ok && tid > 0 {
			tenantID = tid
		}
	}
	if tenantID == 0 {
		tenantID = types.CallerFromContext(ctx).TenantID
	}

	actorID := types.SessionOwnerIDFromContext(ctx)
	if actorID == "" {
		actorID, _ = types.UserIDFromContext(ctx)
	}
	if actorID == "" {
		actorID = types.CallerFromContext(ctx).UserID
	}
	return tenantID, actorID
}

// ResolveAgentOutputGuardMode resolves enterprise.agent_output_guard_mode.
// When enterprise.agent_output_guard is enabled and _mode is unset/empty (or invalid),
// it defaults fail-closed to "mask"; only an explicit "record" runs in observation-only mode.
func ResolveAgentOutputGuardMode(ctx context.Context, settings interfaces.SystemSettingService) string {
	raw := strings.ToLower(strings.TrimSpace(readGuardrailString(
		ctx, settings, "enterprise.agent_output_guard_mode", "ENTERPRISE_AGENT_OUTPUT_GUARD_MODE", "mask",
	)))
	if raw == "record" {
		return "record"
	}
	return "mask"
}

// IsAgentOutputGuardMaskEnabled reports whether real-time output masking is active.
func IsAgentOutputGuardMaskEnabled(ctx context.Context, settings interfaces.SystemSettingService) bool {
	if !readGuardrailBool(ctx, settings, "enterprise.agent_output_guard", "ENTERPRISE_AGENT_OUTPUT_GUARD", true) {
		return false
	}
	return ResolveAgentOutputGuardMode(ctx, settings) == "mask"
}

// ResolveAgentToolWhitelistMode resolves enterprise.agent_tool_whitelist_mode.
// When enterprise.agent_tool_whitelist is enabled and _mode is unset/empty (or invalid),
// it defaults fail-closed to "enforce"; only an explicit "record" runs in observation-only mode.
func ResolveAgentToolWhitelistMode(ctx context.Context, settings interfaces.SystemSettingService) string {
	raw := strings.ToLower(strings.TrimSpace(readGuardrailString(
		ctx, settings, "enterprise.agent_tool_whitelist_mode", "ENTERPRISE_AGENT_TOOL_WHITELIST_MODE", "enforce",
	)))
	if raw == "record" {
		return "record"
	}
	return "enforce"
}

func readGuardrailBool(ctx context.Context, settings interfaces.SystemSettingService, key, envKey string, def bool) bool {
	if settings != nil {
		return settings.GetBool(ctx, key, envKey, def)
	}
	raw := strings.TrimSpace(os.Getenv(envKey))
	if raw == "" {
		return def
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return def
	}
	return b
}

func readGuardrailString(ctx context.Context, settings interfaces.SystemSettingService, key, envKey, def string) string {
	if settings != nil {
		return settings.GetString(ctx, key, envKey, def)
	}
	if raw := strings.TrimSpace(os.Getenv(envKey)); raw != "" {
		return raw
	}
	return def
}

func readGuardrailStringList(ctx context.Context, settings interfaces.SystemSettingService, key, envKey string) []string {
	if settings != nil {
		return settings.GetStringList(ctx, key, envKey, nil)
	}
	raw := strings.TrimSpace(os.Getenv(envKey))
	if raw == "" {
		return nil
	}
	var arr []string
	if json.Unmarshal([]byte(raw), &arr) == nil {
		return arr
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}
