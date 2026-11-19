package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubReminderStore：内存版提醒候选存储，时间字段由用例直接造。
type stubReminderStore struct {
	rows []*types.KBAccessRequest
	mark map[string][]string // id → 已标记级别序列
}

func (s *stubReminderStore) ListPendingForReminder(
	ctx context.Context, now time.Time, remindAfter, escalateAfter time.Duration,
) ([]*types.KBAccessRequest, error) {
	var out []*types.KBAccessRequest
	for _, r := range s.rows {
		if r.Status != string(types.KBAccessRequestPending) {
			continue
		}
		needRemind := r.Remind24hSentAt == nil && now.Sub(r.CreatedAt) >= remindAfter
		needEscalate := r.Escalate72hSentAt == nil && now.Sub(r.CreatedAt) >= escalateAfter
		if needRemind || needEscalate {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *stubReminderStore) MarkReminder(ctx context.Context, id string, level string, at time.Time) error {
	if s.mark == nil {
		s.mark = make(map[string][]string)
	}
	s.mark[id] = append(s.mark[id], level)
	for _, r := range s.rows {
		if r.ID != id {
			continue
		}
		if level == ReminderLevelRemind {
			r.Remind24hSentAt = &at
		} else {
			r.Escalate72hSentAt = &at
		}
	}
	return nil
}

type stubNotifier struct {
	calls []struct {
		reqID string
		level string
	}
	failFor map[string]error // id → 注入失败
}

func (n *stubNotifier) NotifyKBAccssReminder(ctx context.Context, req *types.KBAccessRequest, level string) error {
	if err, ok := n.failFor[req.ID]; ok {
		return err
	}
	n.calls = append(n.calls, struct {
		reqID string
		level string
	}{req.ID, level})
	return nil
}

func pendingRequest(id string, createdAt time.Time, reminded24, escalated72 bool) *types.KBAccessRequest {
	req := &types.KBAccessRequest{
		ID: id, KnowledgeBaseID: "kb-1", RequesterUserID: "user-" + id,
		RequesterTenantID: 200, OwnerTenantID: 100, Status: "pending", CreatedAt: createdAt,
	}
	if reminded24 {
		t := createdAt.Add(24 * time.Hour)
		req.Remind24hSentAt = &t
	}
	if escalated72 {
		t := createdAt.Add(72 * time.Hour)
		req.Escalate72hSentAt = &t
	}
	return req
}

// 任务5 正例：25h 未处理 → 24h 提醒一次
func TestSweepRemindsAt24h(t *testing.T) {
	now := time.Now()
	store := &stubReminderStore{rows: []*types.KBAccessRequest{pendingRequest("req-1", now.Add(-25*time.Hour), false, false)}}
	notify := &stubNotifier{}
	r := NewKBAccssReminderRunner(store, notify).WithClock(func() time.Time { return now })
	reminded, escalated := r.Sweep(context.Background())
	assert.Equal(t, 1, reminded)
	assert.Equal(t, 0, escalated)
	require.Len(t, notify.calls, 1)
	assert.Equal(t, ReminderLevelRemind, notify.calls[0].level)
}

// 任务5 正例：73h 未处理且已发过 24h 提醒 → 只发升级
func TestSweepEscalatesAt72h(t *testing.T) {
	now := time.Now()
	store := &stubReminderStore{rows: []*types.KBAccessRequest{pendingRequest("req-1", now.Add(-73*time.Hour), true, false)}}
	notify := &stubNotifier{}
	r := NewKBAccssReminderRunner(store, notify).WithClock(func() time.Time { return now })
	reminded, escalated := r.Sweep(context.Background())
	assert.Equal(t, 0, reminded)
	assert.Equal(t, 1, escalated)
	require.Len(t, notify.calls, 1)
	assert.Equal(t, ReminderLevelEscalate, notify.calls[0].level)
}

// 负对照：10h 未到阈值 → 不推送
func TestSweepSkipsYoungRequests(t *testing.T) {
	now := time.Now()
	store := &stubReminderStore{rows: []*types.KBAccessRequest{pendingRequest("req-1", now.Add(-10*time.Hour), false, false)}}
	notify := &stubNotifier{}
	r := NewKBAccssReminderRunner(store, notify).WithClock(func() time.Time { return now })
	reminded, escalated := r.Sweep(context.Background())
	assert.Equal(t, 0, reminded)
	assert.Equal(t, 0, escalated)
	assert.Empty(t, notify.calls)
}

// 负对照：两级都已发 → 不再推（防轰炸）
func TestSweepSkipsFullyNotified(t *testing.T) {
	now := time.Now()
	store := &stubReminderStore{rows: []*types.KBAccessRequest{pendingRequest("req-1", now.Add(-80*time.Hour), true, true)}}
	notify := &stubNotifier{}
	r := NewKBAccssReminderRunner(store, notify).WithClock(func() time.Time { return now })
	r.Sweep(context.Background())
	assert.Empty(t, notify.calls)
}

// 通知失败 → 不标记，下一轮重试
func TestNotifyFailureNotMarked(t *testing.T) {
	now := time.Now()
	store := &stubReminderStore{rows: []*types.KBAccessRequest{pendingRequest("req-1", now.Add(-25*time.Hour), false, false)}}
	notify := &stubNotifier{failFor: map[string]error{"req-1": assert.AnError}}
	r := NewKBAccssReminderRunner(store, notify).WithClock(func() time.Time { return now })
	r.Sweep(context.Background())
	assert.Empty(t, store.mark) // 未标记 → 下一轮 sweep 会再推
}

// 混合批次：一条 25h、一条 73h 未提醒、一条 80h 全发过
func TestSweepMixedBatch(t *testing.T) {
	now := time.Now()
	store := &stubReminderStore{rows: []*types.KBAccessRequest{
		pendingRequest("req-young", now.Add(-25*time.Hour), false, false),
		pendingRequest("req-stale", now.Add(-73*time.Hour), false, false),
		pendingRequest("req-done", now.Add(-80*time.Hour), true, true),
	}}
	notify := &stubNotifier{}
	r := NewKBAccssReminderRunner(store, notify).WithClock(func() time.Time { return now })
	reminded, escalated := r.Sweep(context.Background())
	assert.Equal(t, 1, reminded)
	assert.Equal(t, 1, escalated)
	require.Len(t, notify.calls, 2)
}

// Start/Stop 生命周期（对齐 retention runner 契约）
func TestRunnerStartStopLifecycle(t *testing.T) {
	store := &stubReminderStore{rows: []*types.KBAccessRequest{pendingRequest("req-1", time.Now().Add(-25*time.Hour), false, false)}}
	notify := &stubNotifier{}
	r := NewKBAccssReminderRunner(store, notify)
	r.Start()
	r.Stop()                      // 首次 Stop 正常返回
	r.Stop()                      // 重复 Stop 不死锁
	r.Start()                     // Stop 后再 Start 不复活（startOnce 已消费）
	assert.Empty(t, notify.calls) // interval 30min，测试窗口内不该触发
}
