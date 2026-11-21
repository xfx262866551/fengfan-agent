package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// KBAccessRequestRepository persists cross-department/level KB read requests
// (PRD 7.2-14: visible-not-readable until approved; acceptance A3/A19).
// State machine: pending → approved | rejected; approved rows expire via
// ExpireSweep → expired. Transitions are guarded so two racing reviews cannot
// both take effect.
type KBAccessRequestRepository interface {
	// Create inserts a pending request. Caller sets KnowledgeBaseID /
	// OrganizationID / RequesterUserID / TenantID / Permission / Reason.
	Create(ctx context.Context, req *types.KBAccessRequest) error

	// GetByID loads one request by id; not found returns gorm.ErrRecordNotFound.
	GetByID(ctx context.Context, id string) (*types.KBAccessRequest, error)

	// ListByRequester returns the requester's own requests, newest first.
	ListByRequester(ctx context.Context, userID string) ([]*types.KBAccessRequest, error)

	// ListPendingForOwnerTenant returns pending requests against KBs owned by
	// the given tenant — the queue the owner-tenant admin reviews.
	ListPendingForOwnerTenant(ctx context.Context, ownerTenantID uint64) ([]*types.KBAccessRequest, error)

	// Approve transitions pending → approved and records the reviewer and
	// grant expiry (nil expiry = follow admin policy). A non-pending row is
	// rejected with ErrRequestNotPending.
	Approve(ctx context.Context, id string, reviewedBy string, reviewMessage string, expiresAt *time.Time) (*types.KBAccessRequest, error)

	// Reject transitions pending → rejected with the reviewer recorded.
	Reject(ctx context.Context, id string, reviewedBy string, reviewMessage string) (*types.KBAccessRequest, error)

	// HasApprovedGrant reports whether the user currently holds an approved,
	// non-expired grant for the KB — the read-path gate consults this.
	HasApprovedGrant(ctx context.Context, userID string, kbID string) (bool, error)

	// ExpireSweep transitions approved grants whose expires_at has passed to
	// expired, returning how many rows were swept.
	ExpireSweep(ctx context.Context, now time.Time) (int64, error)

	// ListPendingForReminder returns pending requests needing a 24h reminder
	// or a 72h escalation push (the two stages are tracked on the row so a
	// sweep never double-sends; tasks.md 任务5).
	ListPendingForReminder(ctx context.Context, now time.Time, remindAfter time.Duration, escalateAfter time.Duration) ([]*types.KBAccessRequest, error)

	// MarkReminder records one reminder stage ("remind_24h" / "escalate_72h")
	// with a guarded update; a second mark on the same stage errors.
	MarkReminder(ctx context.Context, id string, level string, at time.Time) error
}

// KBAccssNotifier pushes one reminder to the reviewers of the request's
// organization. Level is "remind_24h" or "escalate_72h"; the channel wiring
// (M2) maps it to 钉钉/飞书/企微 pushes, tests stub it.
type KBAccssNotifier interface {
	NotifyKBAccssReminder(ctx context.Context, req *types.KBAccessRequest, level string) error
}

// KBAccssReminderStore is the narrow slice of KBAccessRequestRepository the
// reminder runner depends on (single responsibility for the sweep job).
type KBAccssReminderStore interface {
	ListPendingForReminder(ctx context.Context, now time.Time, remindAfter time.Duration, escalateAfter time.Duration) ([]*types.KBAccessRequest, error)
	MarkReminder(ctx context.Context, id string, level string, at time.Time) error
}

// ExternalIdentityRepository persists dingtalk/feishu/wecom→user identity
// mappings (shared by the directory sync engine, the SSO resolver and the
// channel identity bridge).
type ExternalIdentityRepository interface {
	FindByID(ctx context.Context, id string) (*types.ExternalIdentity, error)
	FindByExternalUserID(ctx context.Context, source, externalUserID string) (*types.ExternalIdentity, error)
	FindByUnionID(ctx context.Context, source, unionID string) (*types.ExternalIdentity, error)
	FindByUserAndSource(ctx context.Context, userID, source string) (*types.ExternalIdentity, error)
	ListByUser(ctx context.Context, userID string) ([]*types.ExternalIdentity, error)
	Create(ctx context.Context, identity *types.ExternalIdentity) error
	// Upsert creates or updates the mapping for (source, external_user_id) for the same user.
	Upsert(ctx context.Context, identity *types.ExternalIdentity) error
	// ListBySource lists mappings of one source, newest first.
	ListBySource(ctx context.Context, source string, limit int) ([]*types.ExternalIdentity, error)
	DeleteByID(ctx context.Context, id string) error
	DeleteByUserAndSource(ctx context.Context, userID, source string) (int64, error)
}

// NoAnswerRecordRepository persists「查不到就说查不到」的登记记录
// (A8 反馈闭环的数据源；运营报表按 reason 聚合)。
type NoAnswerRecordRepository interface {
	Create(ctx context.Context, rec *types.NoAnswerRecord) error
	ListByTenant(ctx context.Context, tenantID uint64, since time.Time, limit int) ([]*types.NoAnswerRecord, error)
	CountByReason(ctx context.Context, tenantID uint64, since time.Time) (map[string]int64, error)
}
