package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// EphemeralFileStore 实现 service.EphemeralFileStore（A20 生产存储）。
// 导出类型供容器做接口适配（dig 按精确类型解析）。
// schema: migrations/versioned/000140_ephemeral_files.up.sql（ephemeral_session_files）。
type EphemeralFileStore struct {
	db *gorm.DB
}

// NewEphemeralFileStore constructs the GORM-backed store.
func NewEphemeralFileStore(db *gorm.DB) *EphemeralFileStore {
	return &EphemeralFileStore{db: db}
}

// Create inserts one ephemeral file row.
func (s *EphemeralFileStore) Create(ctx context.Context, file *types.EphemeralSessionFile) error {
	if file == nil {
		return errors.New("ephemeral_files: nil file")
	}
	if file.TenantID == 0 || file.SessionID == "" {
		return errors.New("ephemeral_files: tenant_id and session_id are required")
	}
	return s.db.WithContext(ctx).Create(file).Error
}

// ListBySession returns one session's files, newest first. Rows stay scoped by
// session; callers additionally enforce tenant/user scoping where required.
func (s *EphemeralFileStore) ListBySession(
	ctx context.Context, sessionID string,
) ([]*types.EphemeralSessionFile, error) {
	var rows []*types.EphemeralSessionFile
	err := s.db.WithContext(ctx).
		Where("session_id = ?", sessionID).
		Order("created_at DESC").
		Find(&rows).Error
	return rows, err
}

// MarkParsed writes the parsed text and flips the status to parsed.
func (s *EphemeralFileStore) MarkParsed(ctx context.Context, id, contentText string) error {
	res := s.db.WithContext(ctx).Model(&types.EphemeralSessionFile{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"content_text": contentText,
			"parse_status": types.EphemeralParseParsed,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("ephemeral_files: file not found")
	}
	return nil
}

// SweepExpired hard-deletes every row whose expiry has passed (TTL cleanup).
func (s *EphemeralFileStore) SweepExpired(ctx context.Context, now time.Time) (int64, error) {
	res := s.db.WithContext(ctx).
		Where("expires_at <= ?", now).
		Delete(&types.EphemeralSessionFile{})
	return res.RowsAffected, res.Error
}