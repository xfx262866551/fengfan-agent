package types

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"
)

const (
	CloudProviderFeishuDocs   = "feishu_docs"
	CloudProviderDingTalkDocs = "dingtalk_docs"
	CloudProviderWeComDrive   = "wecom_drive"
	CloudProviderConfluence   = "confluence"
)

const (
	DocumentACLModeInherit    = "inherit"
	DocumentACLModeRestricted = "restricted"
)

// StringSliceJSON persists a `[]string` as JSONB on PostgreSQL and TEXT JSON on SQLite.
type StringSliceJSON []string

func (s StringSliceJSON) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	b, err := json.Marshal([]string(s))
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func (s *StringSliceJSON) Scan(value any) error {
	if value == nil {
		*s = []string{}
		return nil
	}
	var raw []byte
	switch v := value.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return fmt.Errorf("unsupported StringSliceJSON scan type %T", value)
	}
	if len(raw) == 0 {
		*s = []string{}
		return nil
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	*s = out
	return nil
}

// Uint64SliceJSON persists a `[]uint64` as JSONB on PostgreSQL and TEXT JSON on SQLite.
type Uint64SliceJSON []uint64

func (s Uint64SliceJSON) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	b, err := json.Marshal([]uint64(s))
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func (s *Uint64SliceJSON) Scan(value any) error {
	if value == nil {
		*s = []uint64{}
		return nil
	}
	var raw []byte
	switch v := value.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return fmt.Errorf("unsupported Uint64SliceJSON scan type %T", value)
	}
	if len(raw) == 0 {
		*s = []uint64{}
		return nil
	}
	var out []uint64
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	*s = out
	return nil
}

// CloudConnectorCredentials holds sensitive API secrets encrypted via AES-GCM in `encrypted_config`.
type CloudConnectorCredentials struct {
	AppID     string `json:"app_id,omitempty"`
	AppSecret string `json:"app_secret,omitempty"`
	APIToken  string `json:"api_token,omitempty"`
	Username  string `json:"username,omitempty"`
}

// CloudKnowledgeConnector configures incremental sync & ACL mirroring from enterprise cloud docs (Task 218 / A124).
type CloudKnowledgeConnector struct {
	ID               string         `json:"id"                 gorm:"type:varchar(36);primaryKey"`
	TenantID         uint64         `json:"tenant_id"          gorm:"not null;index:idx_cloud_connectors_tenant_kb"`
	KnowledgeBaseID  string         `json:"knowledge_base_id"  gorm:"type:varchar(36);not null;index:idx_cloud_connectors_tenant_kb"`
	Provider         string         `json:"provider"           gorm:"type:varchar(32);not null"`
	Name             string         `json:"name"               gorm:"type:varchar(255);not null"`
	BaseURL          string         `json:"base_url"           gorm:"type:varchar(512);not null;default:''"`
	SpaceOrFolderID  string         `json:"space_or_folder_id" gorm:"type:varchar(255);not null;default:''"`
	EncryptedConfig  string         `json:"-"                  gorm:"type:text;not null;default:''"`
	HasCredentials   bool           `json:"has_credentials"    gorm:"-"`
	SyncIntervalMins int            `json:"sync_interval_mins" gorm:"not null;default:60"`
	Enabled          bool           `json:"enabled"            gorm:"not null;default:true"`
	SyncCursor       string         `json:"sync_cursor"        gorm:"type:text;not null;default:''"`
	LastSyncStatus   string         `json:"last_sync_status"   gorm:"type:varchar(32);not null;default:'idle'"`
	LastSyncError    string         `json:"last_sync_error"    gorm:"type:text;not null;default:''"`
	LastSyncedDocs   int            `json:"last_synced_docs"   gorm:"not null;default:0"`
	LastSyncedAt     *time.Time     `json:"last_synced_at,omitempty"`
	CreatedBy        string         `json:"created_by"         gorm:"type:varchar(36);not null;default:''"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
	DeletedAt        gorm.DeletedAt `json:"-"                  gorm:"index"`
}

func (CloudKnowledgeConnector) TableName() string {
	return "cloud_knowledge_connectors"
}

// KBDocumentACLRule mirrors per-document fine-grained permissions inside a knowledge base (Task 218 / A124).
// It acts strictly as an INTERSECTION narrowing filter on top of workspace/KB-level permissions.
type KBDocumentACLRule struct {
	ID                 string          `json:"id"                   gorm:"type:varchar(36);primaryKey"`
	TenantID           uint64          `json:"tenant_id"            gorm:"not null"`
	KnowledgeBaseID    string          `json:"knowledge_base_id"    gorm:"type:varchar(36);not null;uniqueIndex:uq_kb_doc_acl_knowledge;index:idx_kb_doc_acl_mode"`
	KnowledgeID        string          `json:"knowledge_id"         gorm:"type:varchar(36);not null;uniqueIndex:uq_kb_doc_acl_knowledge"`
	ACLMode            string          `json:"acl_mode"             gorm:"type:varchar(24);not null;default:'inherit';index:idx_kb_doc_acl_mode"`
	AllowedUserIDs     StringSliceJSON `json:"allowed_user_ids"     gorm:"type:jsonb;not null;default:'[]'"`
	AllowedDeptIDs     Uint64SliceJSON `json:"allowed_dept_ids"     gorm:"type:jsonb;not null;default:'[]'"`
	AllowedExternalIDs StringSliceJSON `json:"allowed_external_ids" gorm:"type:jsonb;not null;default:'[]'"`
	AllowedRoles       StringSliceJSON `json:"allowed_roles"        gorm:"type:jsonb;not null;default:'[]'"`
	SourceProvider     string          `json:"source_provider"      gorm:"type:varchar(32);not null;default:''"`
	ExternalDocID      string          `json:"external_doc_id"      gorm:"type:varchar(255);not null;default:''"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

func (KBDocumentACLRule) TableName() string {
	return "kb_document_acl_rules"
}
