package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// echoParserForTest 解析器打桩。
type echoParserForTest struct{}

func (echoParserForTest) ParseText(_ context.Context, _ string, raw []byte) (string, error) {
	return string(raw), nil
}

// TestEnterpriseRetentionRunOnce 单轮 sweep：超期消息删除、临时文件过期行删除。
func TestEnterpriseRetentionRunOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`
		CREATE TABLE IF NOT EXISTS messages (
			id VARCHAR(64) PRIMARY KEY, session_id VARCHAR(64), role VARCHAR(16),
			content TEXT, created_at DATETIME, deleted_at DATETIME
		);
	`).Error)
	require.NoError(t, db.AutoMigrate(&types.EphemeralSessionFile{}))

	require.NoError(t, db.Exec(
		`INSERT INTO messages (id, session_id, role, content, created_at)
		 VALUES ('old', 's1', 'user', '旧', datetime('now', '-200 days'))`).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO messages (id, session_id, role, content, created_at)
		 VALUES ('new', 's1', 'user', '新', datetime('now'))`).Error)
	require.NoError(t, db.Create(&types.EphemeralSessionFile{
		ID: "expired", TenantID: 1, UserID: "u", SessionID: "s1",
		ExpiresAt: time.Now().Add(-time.Minute),
	}).Error)

	sessions := NewSessionHistoryService(db)
	ephemeral := NewEphemeralFileService(repository.NewEphemeralFileStore(db), echoParserForTest{})
	runner := NewEnterpriseRetentionRunner(sessions, ephemeral, nil)
	runner.runOnce()

	var msgIDs []string
	require.NoError(t, db.Table("messages").Pluck("id", &msgIDs).Error)
	assert.Equal(t, []string{"new"}, msgIDs)
	var fileCount int64
	require.NoError(t, db.Model(&types.EphemeralSessionFile{}).Count(&fileCount).Error)
	assert.Zero(t, fileCount)
}

// Stop 幂等；未 Start 的 runner 直接 Stop 不阻塞。
func TestEnterpriseRetentionStopWithoutStart(t *testing.T) {
	runner := NewEnterpriseRetentionRunner(&SessionHistoryService{}, nil, nil)
	assert.NotPanics(t, func() { runner.Stop() })
}
