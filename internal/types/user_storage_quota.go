package types

import "time"

// DefaultUserStorageQuotaBytes is the per-user storage allowance for content
// uploaded into the user's personal knowledge bases (PRD 7.2-38: 3 GiB).
const DefaultUserStorageQuotaBytes int64 = 3 * 1024 * 1024 * 1024

// UserStorageQuota is the per-user storage ledger for personal-tier KBs.
// Department/enterprise KBs keep using tenants.storage_quota/storage_used;
// this row only accounts files owned by one user in their personal space.
//
// quota_bytes is an admin-controlled cap. 0 means "no uploads allowed"
// (the explicit way to freeze an account); it does not mean unlimited, so a
// reduced quota can never be mistaken for removing the limit.
type UserStorageQuota struct {
	UserID string `json:"user_id" gorm:"type:varchar(36);primaryKey"`
	// TenantID records the personal workspace the usage belongs to. The
	// primary key is user_id because one user has one personal workspace;
	// the column is informational and lets the admin console show where
	// the usage lives.
	TenantID   uint64    `json:"tenant_id"   gorm:"not null;default:0;index"`
	QuotaBytes int64     `json:"quota_bytes" gorm:"not null"`
	UsedBytes  int64     `json:"used_bytes"  gorm:"not null"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// TableName pins the GORM table name to the migration-defined table.
func (UserStorageQuota) TableName() string { return "user_storage_quotas" }
