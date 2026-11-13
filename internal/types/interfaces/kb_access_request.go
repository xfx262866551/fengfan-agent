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

	// ListPendingByOrganization returns pending requests against KBs owned by
	// the given organization — the queue a department admin reviews.
	ListPendingByOrganization(ctx context.Context, organizationID string) ([]*types.KBAccessRequest, error)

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
}
