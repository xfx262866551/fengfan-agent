package service

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 记忆冲突仲裁（design D8；A14 判定面）：
//   - 会话内新事实与长期记忆冲突时，会话内新事实优先生效（不阻塞问答）；
//   - 写入长期记忆前需用户确认（渠道内一条确认消息）；
//   - 记忆条目带时间戳与来源，用户可查可删。

var (
	ErrMemoryNotFound = errors.New("memory_arbitration: memory entry not found")
	ErrMemoryDenied   = errors.New("memory_arbitration: confirmation denied")
)

// MemoryConflict 表示一条新事实与既有记忆的冲突。
type MemoryConflict struct {
	ExistingContent string    `json:"existing_content"`
	NewContent      string    `json:"new_content"`
	ExistingSource  string    `json:"existing_source"`
	ExistingAt      time.Time `json:"existing_at"`
}

// MemoryArbitrationService 处理记忆冲突确认与生命周期。
type MemoryArbitrationService struct {
	db *gorm.DB
}

// NewMemoryArbitrationService constructs the service.
func NewMemoryArbitrationService(db *gorm.DB) *MemoryArbitrationService {
	return &MemoryArbitrationService{db: db}
}

// memoryEntry 是 external_identities 之外的扩展记忆条目（000145 迁移建表）。
// Key 是记忆的主题（如 "department"），Value 是内容。
type memoryEntry struct {
	ID        string         `json:"id" gorm:"type:varchar(36);primaryKey"`
	UserID    string         `json:"user_id" gorm:"type:varchar(36);index;not null"`
	Key       string         `json:"key" gorm:"type:varchar(128);not null"`
	Value     string         `json:"value" gorm:"type:text;not null"`
	Source    string         `json:"source" gorm:"type:varchar(32);not null;default:'conversation'"`
	Confirmed bool           `json:"confirmed" gorm:"not null;default:false"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"deleted_at" gorm:"index"`
}

func (memoryEntry) TableName() string { return "user_memory_entries" }

// DetectConflict 检查新事实是否与既有已确认记忆冲突。
// 返回冲突时非 nil；无冲突或无既有记忆返回 nil。
func (s *MemoryArbitrationService) DetectConflict(
	ctx context.Context, userID, key, newValue string,
) (*MemoryConflict, error) {
	var existing memoryEntry
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND key = ? AND confirmed = ? AND deleted_at IS NULL", userID, key, true).
		Order("updated_at DESC").First(&existing).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil // 无既有记忆 = 无冲突
		}
		return nil, err
	}
	if existing.Value == newValue {
		return nil, nil // 值相同 = 无冲突
	}
	return &MemoryConflict{
		ExistingContent: existing.Value,
		NewContent:      newValue,
		ExistingSource:  existing.Source,
		ExistingAt:      existing.UpdatedAt,
	}, nil
}

// ConfirmWrite 用户确认后写入/更新记忆条目（confirmed=true）。
func (s *MemoryArbitrationService) ConfirmWrite(
	ctx context.Context, userID, key, value, source string,
) error {
	var existing memoryEntry
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND key = ? AND deleted_at IS NULL", userID, key).
		Order("updated_at DESC").First(&existing).Error
	if err == nil {
		existing.Value = value
		existing.Source = source
		existing.Confirmed = true
		existing.UpdatedAt = time.Now()
		return s.db.WithContext(ctx).Save(&existing).Error
	}
	if err != gorm.ErrRecordNotFound {
		return err
	}
	entry := memoryEntry{
		ID: uuid.NewString(), UserID: userID, Key: key,
		Value: value, Source: source, Confirmed: true,
	}
	return s.db.WithContext(ctx).Create(&entry).Error
}

// ListMemories 返回用户已确认的记忆条目（可查）。
func (s *MemoryArbitrationService) ListMemories(
	ctx context.Context, userID string,
) ([]map[string]interface{}, error) {
	var entries []memoryEntry
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND confirmed = ? AND deleted_at IS NULL", userID, true).
		Order("updated_at DESC").Find(&entries).Error
	if err != nil {
		return nil, err
	}
	out := make([]map[string]interface{}, len(entries))
	for i, e := range entries {
		out[i] = map[string]interface{}{
			"key": e.Key, "value": e.Value, "source": e.Source,
			"updated_at": e.UpdatedAt.Format(time.RFC3339),
		}
	}
	return out, nil
}

// DeleteMemory 用户删除一条记忆（软删，可恢复）。
func (s *MemoryArbitrationService) DeleteMemory(ctx context.Context, userID, key string) error {
	return s.db.WithContext(ctx).
		Where("user_id = ? AND key = ? AND deleted_at IS NULL", userID, key).
		Delete(&memoryEntry{}).Error
}
