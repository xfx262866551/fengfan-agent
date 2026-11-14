package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

// 账号系统 P0：连续失败达到阈值后锁定；成功一次即清零。
func TestLoginGuardLocksAfterThreshold(t *testing.T) {
	g := NewLoginGuard(nil)
	ctx := context.Background()
	const id = "user@example.com"

	assert.False(t, g.Locked(ctx, id), "初始未锁")

	// 前 4 次不锁
	for i := 1; i < loginLockThreshold; i++ {
		locked := g.RecordFailure(ctx, id)
		assert.False(t, locked, "第 %d 次失败不应锁定", i)
		assert.False(t, g.Locked(ctx, id))
	}

	// 第 5 次触发锁定
	assert.True(t, g.RecordFailure(ctx, id), "第 5 次失败应触发锁定")
	assert.True(t, g.Locked(ctx, id), "锁定后 Locked 应为 true")

	// 成功登录清零
	g.Reset(ctx, id)
	assert.False(t, g.Locked(ctx, id), "Reset 后应解除锁定")
}

// 关键防枚举设计：不存在的账号同样被计数并锁定，
// 使"是否被锁"无法用于判断账号是否存在。
func TestLoginGuardTreatsUnknownIdentitySame(t *testing.T) {
	g := NewLoginGuard(nil)
	ctx := context.Background()

	existing := "real@example.com"
	unknown := "nobody@example.com"

	for i := 0; i < loginLockThreshold; i++ {
		g.RecordFailure(ctx, existing)
		g.RecordFailure(ctx, unknown)
	}
	assert.True(t, g.Locked(ctx, existing))
	assert.True(t, g.Locked(ctx, unknown),
		"不存在的账号也必须被锁，否则可据此枚举账号")
}

// 不同标识互不影响（避免一个人被锁拖累其他人）。
func TestLoginGuardIsPerIdentity(t *testing.T) {
	g := NewLoginGuard(nil)
	ctx := context.Background()

	for i := 0; i < loginLockThreshold; i++ {
		g.RecordFailure(ctx, "victim@example.com")
	}
	assert.True(t, g.Locked(ctx, "victim@example.com"))
	assert.False(t, g.Locked(ctx, "other@example.com"), "其他账号不应受影响")
}

// 标识大小写/空白差异应归一到同一计数（邮箱大小写不敏感）。
func TestLoginGuardNormalizesCase(t *testing.T) {
	g := NewLoginGuard(nil)
	ctx := context.Background()
	for i := 0; i < loginLockThreshold; i++ {
		g.RecordFailure(ctx, "User@Example.COM")
	}
	// 大小写与首尾空白归一到同一计数：否则攻击者可用变体拆分 5 次预算。
	assert.True(t, g.Locked(ctx, "user@example.com"), "大小写变体必须命中同一计数")
	assert.True(t, g.Locked(ctx, "  User@Example.COM  "), "首尾空白同样归一")
	assert.False(t, g.Locked(ctx, "user2@example.com"))
}

// 错误信息不泄露账号是否存在，只说明"稍后再试"。
func TestLoginLockedErrorMessage(t *testing.T) {
	msg := ErrLoginLocked.Error()
	assert.Contains(t, msg, "too many failed login attempts")
	assert.Contains(t, msg, "15", "应告知等待时长")
	// 不得包含任何账号相关字段
	assert.NotContains(t, msg, "@")
}
