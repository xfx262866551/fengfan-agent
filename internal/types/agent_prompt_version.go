package types

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"hash/fnv"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AgentPromptVersion 是 Agent 系统提示词的一个不可变版本。
// 创建后不可编辑，只能创建新版本。
type AgentPromptVersion struct {
	ID            string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	AgentID       string    `json:"agent_id" gorm:"type:varchar(36);not null"`
	TenantID      uint64    `json:"tenant_id" gorm:"not null"`
	VersionNumber int       `json:"version_number" gorm:"not null"`
	Content       string    `json:"content" gorm:"type:text;not null"`
	Description   string    `json:"description,omitempty" gorm:"type:varchar(500);default:''"`
	CreatedBy     string    `json:"created_by" gorm:"type:varchar(36);not null"`
	CreatedAt     time.Time `json:"created_at"`
}

func (AgentPromptVersion) TableName() string { return "agent_prompt_versions" }

// BeforeCreate ensures a UUID is populated before insert so both PostgreSQL
// (UUID column) and SQLite (VARCHAR(36) without gen_random_uuid()) work identically.
func (v *AgentPromptVersion) BeforeCreate(*gorm.DB) error {
	if v.ID == "" {
		v.ID = uuid.NewString()
	}
	return nil
}

// ABTestConfig 是 Agent 的 A/B 测试配置。
// Control 和 Variant 分别指向 agent_prompt_versions 的 version_number。
// Split 是 variant 的流量比例（0.0-1.0），control 获得 1-Split。
type ABTestConfig struct {
	Control int     `json:"control"` // control 版本号
	Variant int     `json:"variant"` // variant 版本号
	Split   float64 `json:"split"`   // variant 流量比例 (0.0-1.0)
}

// Value implements driver.Valuer so ABTestConfig round-trips safely on both
// PostgreSQL JSONB and SQLite TEXT columns.
func (ab ABTestConfig) Value() (driver.Value, error) {
	b, err := json.Marshal(ab)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// Scan implements sql.Scanner for both PostgreSQL ([]byte) and SQLite (string).
func (ab *ABTestConfig) Scan(src any) error {
	if src == nil {
		*ab = ABTestConfig{}
		return nil
	}
	var raw []byte
	switch v := src.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return errors.New("ABTestConfig.Scan: unsupported source type")
	}
	if len(raw) == 0 {
		*ab = ABTestConfig{}
		return nil
	}
	return json.Unmarshal(raw, ab)
}

// ResolvePromptVariant 根据 sessionID 确定使用哪个 prompt 版本。
// 使用 FNV hash 确保同一会话始终使用同一版本（可复现）。
// 返回选中的 version_number 和 variant 标签（"control"/"variant"）。
func (ab *ABTestConfig) ResolvePromptVariant(sessionID string) (versionNumber int, label string) {
	if ab == nil || ab.Control == 0 || ab.Variant == 0 || ab.Split <= 0 {
		if ab == nil {
			return 0, "control"
		}
		return ab.Control, "control"
	}
	if ab.Split >= 1.0 {
		return ab.Variant, "variant"
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(sessionID))
	bucket := float64(h.Sum32()%1000) / 1000.0
	if bucket < ab.Split {
		return ab.Variant, "variant"
	}
	return ab.Control, "control"
}
