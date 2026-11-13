package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// fixture：AutoMigrate 从 GORM 模型建表（列与 migrations/versioned/000137 一致；
// 仓库内不再出现字符串 DDL——静态夹具也走模型建表，避免动态执行 SQL 文本）。
func newKBAccessRequestRepo(t *testing.T) *kbAccessRequestRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.KBAccessRequest{}))
	return NewKBAccessRequestRepository(db).(*kbAccessRequestRepository)
}

func seedRequest(t *testing.T, r *kbAccessRequestRepository, id, kb string, requesterTenant, ownerTenant uint64, user string) *types.KBAccessRequest {
	t.Helper()
	req := &types.KBAccessRequest{
		ID: id, KnowledgeBaseID: kb, RequesterUserID: user,
		RequesterTenantID: requesterTenant, OwnerTenantID: ownerTenant,
		Permission: "viewer", Reason: "跨部门协作需要",
	}
	require.NoError(t, r.Create(context.Background(), req))
	return req
}

// A3 正例：pending → approved，记录审批人与过期时间
func TestApproveRecordsReviewerAndExpiry(t *testing.T) {
	r := newKBAccessRequestRepo(t)
	seedRequest(t, r, "req-1", "kb-1", 200, 100, "user-1")
	expiry := time.Now().Add(72 * time.Hour)
	got, err := r.Approve(context.Background(), "req-1", "admin-1", "同意协作", &expiry)
	require.NoError(t, err)
	assert.Equal(t, string(types.KBAccessRequestApproved), got.Status)
	assert.Equal(t, "admin-1", got.ReviewedBy)
	require.NotNil(t, got.ReviewedAt)
	require.NotNil(t, got.ExpiresAt)
	grant, err := r.HasApprovedGrant(context.Background(), "user-1", "kb-1")
	require.NoError(t, err)
	assert.True(t, grant)
}

// 状态机负对照：非 pending 行不能再审批/再拒绝（双审防护）
func TestApproveNonPendingRejected(t *testing.T) {
	r := newKBAccessRequestRepo(t)
	seedRequest(t, r, "req-1", "kb-1", 200, 100, "user-1")
	_, err := r.Approve(context.Background(), "req-1", "admin-1", "", nil)
	require.NoError(t, err)
	_, err = r.Approve(context.Background(), "req-1", "admin-2", "再批一次", nil)
	require.ErrorIs(t, err, ErrRequestNotPending)
	_, err = r.Reject(context.Background(), "req-1", "admin-2", "")
	require.ErrorIs(t, err, ErrRequestNotPending)
}

// 拒绝后授权判定为否
func TestRejectKillsGrant(t *testing.T) {
	r := newKBAccessRequestRepo(t)
	seedRequest(t, r, "req-1", "kb-1", 200, 100, "user-1")
	_, err := r.Reject(context.Background(), "req-1", "admin-1", "范围不符")
	require.NoError(t, err)
	grant, err := r.HasApprovedGrant(context.Background(), "user-1", "kb-1")
	require.NoError(t, err)
	assert.False(t, grant)
}

// 过期清扫：approved → expired，授权判定随之失效
func TestExpireSweepInvalidatesGrant(t *testing.T) {
	r := newKBAccessRequestRepo(t)
	seedRequest(t, r, "req-1", "kb-1", 200, 100, "user-1")
	past := time.Now().Add(-1 * time.Hour)
	_, err := r.Approve(context.Background(), "req-1", "admin-1", "", &past)
	require.NoError(t, err)
	swept, err := r.ExpireSweep(context.Background(), time.Now())
	require.NoError(t, err)
	assert.Equal(t, int64(1), swept)
	grant, err := r.HasApprovedGrant(context.Background(), "user-1", "kb-1")
	require.NoError(t, err)
	assert.False(t, grant)
}

// 无过期时间的批准长期有效（sweep 不动它）
func TestApproveWithoutExpirySurvivesSweep(t *testing.T) {
	r := newKBAccessRequestRepo(t)
	seedRequest(t, r, "req-1", "kb-1", 200, 100, "user-1")
	_, err := r.Approve(context.Background(), "req-1", "admin-1", "", nil)
	require.NoError(t, err)
	swept, err := r.ExpireSweep(context.Background(), time.Now())
	require.NoError(t, err)
	assert.Equal(t, int64(0), swept)
	grant, err := r.HasApprovedGrant(context.Background(), "user-1", "kb-1")
	require.NoError(t, err)
	assert.True(t, grant)
}

// 待审清单按库主租户隔离且只含 pending；已审不出现
func TestListPendingForOwnerTenant(t *testing.T) {
	r := newKBAccessRequestRepo(t)
	seedRequest(t, r, "req-1", "kb-1", 200, 100, "user-1")
	seedRequest(t, r, "req-2", "kb-2", 300, 300, "user-2")
	seedRequest(t, r, "req-3", "kb-3", 200, 100, "user-3")
	_, err := r.Approve(context.Background(), "req-3", "admin-1", "", nil)
	require.NoError(t, err)
	rows, err := r.ListPendingForOwnerTenant(context.Background(), 100)
	require.NoError(t, err)
	assert.Len(t, rows, 1)
	assert.Equal(t, "req-1", rows[0].ID)
}

// Create 强制 pending 起点：调用方无法预填审批字段自我批准（A3 防线）
func TestCreateForcesPendingAndClearsReview(t *testing.T) {
	r := newKBAccessRequestRepo(t)
	req := &types.KBAccessRequest{
		ID: "req-1", KnowledgeBaseID: "kb-1", RequesterUserID: "user-1",
		RequesterTenantID: 200, OwnerTenantID: 100,
		Status: "approved", ReviewedBy: "admin-1",
	}
	require.NoError(t, r.Create(context.Background(), req))
	got, err := r.GetByID(context.Background(), "req-1")
	require.NoError(t, err)
	assert.Equal(t, "pending", got.Status)
	assert.Empty(t, got.ReviewedBy)
}

// 申请按人查询
func TestListByRequester(t *testing.T) {
	r := newKBAccessRequestRepo(t)
	seedRequest(t, r, "req-1", "kb-1", 200, 100, "user-1")
	seedRequest(t, r, "req-2", "kb-2", 200, 100, "user-1")
	rows, err := r.ListByRequester(context.Background(), "user-1")
	require.NoError(t, err)
	assert.Len(t, rows, 2)
}
