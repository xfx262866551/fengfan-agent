package types

import "time"

// 外部库 Schema 探测结果（阶段3 任务36）。
//
// 安全默认：探测到的表与列一律 enabled=false / sensitive=false，
// 必须由管理员显式启用。理由：客户的 OA 库里通常有几十到几百张表，
// 其中大部分与业务问题无关（日志、临时表、历史归档），全开会让模型
// 面对一个巨大的 schema，既降低准确率也扩大误查敏感数据的风险。

// ExternalDBTable 是一张被探测到的表。
type ExternalDBTable struct {
	ID           string `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID     uint64 `json:"tenant_id" gorm:"not null;index"`
	DataSourceID string `json:"data_source_id" gorm:"type:varchar(36);not null;uniqueIndex:uq_ext_table"`
	Name         string `json:"table_name" gorm:"column:table_name;type:varchar(255);not null;uniqueIndex:uq_ext_table" extensions:"x-agent"`
	// SchemaName 是 PG 的 schema / MySQL 的库名；空表示默认 schema。
	SchemaName   string `json:"schema_name" gorm:"type:varchar(128);not null;default:'';uniqueIndex:uq_ext_table" extensions:"x-agent"`
	TableComment string `json:"table_comment" gorm:"type:text;not null;default:''" extensions:"x-agent"`
	// Enabled=false 表示"不允许问"。管理员在白名单页勾选后置 true。
	Enabled bool `json:"enabled" gorm:"not null;default:false" extensions:"x-agent"`
	// RowEstimate 是优化器估算的行数（用于提示"这是张大表"）。
	RowEstimate int64     `json:"row_estimate" gorm:"not null;default:0" extensions:"x-agent"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (ExternalDBTable) TableName() string { return "external_db_tables" }

// ExternalDBColumn 是一列。
type ExternalDBColumn struct {
	ID            string `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID      uint64 `json:"tenant_id" gorm:"not null;index"`
	DataSourceID  string `json:"data_source_id" gorm:"type:varchar(36);not null;uniqueIndex:uq_ext_column"`
	Table         string `json:"table_name" gorm:"column:table_name;type:varchar(255);not null;uniqueIndex:uq_ext_column"`
	ColumnName    string `json:"column_name" gorm:"type:varchar(255);not null;uniqueIndex:uq_ext_column"`
	DataType      string `json:"data_type" gorm:"type:varchar(64);not null;default:''"`
	ColumnComment string `json:"column_comment" gorm:"type:text;not null;default:''"`
	// BusinessName 是管理员填的业务含义（如 "审批状态"），注入 NL2SQL prompt。
	// 客户库的列名常是缩写（st_aprv / apv_dt），没有这层映射模型几乎猜不对。
	BusinessName string `json:"business_name" gorm:"type:varchar(128);not null;default:''"`
	// Sensitive=true 的列：不进 prompt、生成的 SQL 里出现即拒。
	Sensitive bool      `json:"sensitive" gorm:"not null;default:false"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (ExternalDBColumn) TableName() string { return "external_db_columns" }

// ExternalDBSchema 是一次探测的完整结果（不落库，供服务层写库）。
type ExternalDBSchema struct {
	Tables  []*ExternalDBTable
	Columns []*ExternalDBColumn
}
