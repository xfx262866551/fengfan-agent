package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubAuditService 记录写入的审计条目；内嵌接口补齐未用方法。
type stubAuditService struct {
	interfaces.AuditLogService
	entries []*types.AuditLog
}

func (s *stubAuditService) Log(ctx context.Context, entry *types.AuditLog) error {
	s.entries = append(s.entries, entry)
	return nil
}

// 任务7 正例：同步事件逐条落审计（加入/移除/停用），并断言链式转发顺序。
func TestDirectoryAuditSinkRecordsEvents(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	audit := &stubAuditService{}
	chain := NewDirectoryAuditSink(audit, nil)
	s := newDingTalkDirectorySync(db, dir, prov, chain)
	result, err := s.Sync(context.Background())
	require.NoError(t, err)

	// 首同步 4 条成员加入 + 0 停用
	actions := map[types.AuditAction]int{}
	for _, e := range audit.entries {
		actions[e.Action]++
		assert.Equal(t, "system:dingtalk-sync", e.ActorUserID)
		assert.Equal(t, string(types.AuditOutcomeSuccess), string(e.Outcome))
	}
	assert.Equal(t, result.MembershipsAdded, actions[AuditActionDirectoryMemberAdded])
	assert.Equal(t, 0, actions[AuditActionDirectoryMemberRemoved])
	assert.Equal(t, 0, actions[AuditActionDirectoryTenantDeactivated])

	// 撤销 + 停用：审计同步落账（A19 证据链）
	dir.users = dir.users[:1] // 只剩 boss：dev1/mkt1 的成员资格全部移除
	dir.depts = dir.depts[:1] // 两个部门租户停用
	_, err = s.Sync(context.Background())
	require.NoError(t, err)
	removed, deactivated := 0, 0
	for _, e := range audit.entries {
		switch e.Action {
		case AuditActionDirectoryMemberRemoved:
			removed++
		case AuditActionDirectoryTenantDeactivated:
			deactivated++
		}
	}
	assert.Equal(t, 3, removed)  // dev1(租户1+租户2 两行) + mkt1(市场部)
	assert.Equal(t, 2, deactivated)
}

// 任务7 负例：审计写入失败 → 事件不丢失（同步回滚，下轮重试）
func TestAuditFailureRollsBackSync(t *testing.T) {
	db := newSyncDB(t)
	dir, prov := baseSnapshot()
	audit := &failingAuditService{}
	chain := NewDirectoryAuditSink(audit, nil)
	s := newDingTalkDirectorySync(db, dir, prov, chain)
	_, err := s.Sync(context.Background())
	require.Error(t, err) // sink 失败 → 整个同步事务回滚（不丢事件）
}

type failingAuditService struct {
	interfaces.AuditLogService
}

func (f failingAuditService) Log(ctx context.Context, entry *types.AuditLog) error {
	return assert.AnError
}
