package types

import "time"

// ExternalDBDriver 外部数据源驱动类型（阶段3 任务31）。
type ExternalDBDriver string

const (
	ExternalDBMySQL     ExternalDBDriver = "mysql"
	ExternalDBPostgres  ExternalDBDriver = "postgres"
	ExternalDBSQLServer ExternalDBDriver = "sqlserver"
)

// Valid 报告驱动名是否受支持。
func (d ExternalDBDriver) Valid() bool {
	switch d {
	case ExternalDBMySQL, ExternalDBPostgres, ExternalDBSQLServer:
		return true
	}
	return false
}

// ExternalDataSource 是一个客户 OA 库的只读接入点。
//
// 安全约束（贯穿实体与接口）：
//   - PasswordCipher 只存 AES-256 密文；明文既不落库也不回显，更不写日志。
//     密码明文只在「恰好要建连接」的那一刻在内存里存在。
//   - Enabled 默认 false：新数据源必须通过只读校验后由管理员显式开启，
//     避免"接上就能查"。
type ExternalDataSource struct {
	ID       string           `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID uint64           `json:"tenant_id" gorm:"not null;index"`
	Name     string           `json:"name" gorm:"type:varchar(128);not null"`
	Driver   ExternalDBDriver `json:"driver" gorm:"column:driver;type:varchar(16);not null"`
	Host     string           `json:"host" gorm:"type:varchar(255);not null"`
	Port     int              `json:"port" gorm:"not null"`
	Database string           `json:"database_name" gorm:"column:database_name;type:varchar(128);not null"`
	Username string           `json:"username" gorm:"type:varchar(128);not null"`
	// PasswordCipher 是密文。json:"-" 保证它永远不会出现在任何 API 响应里，
	// 比在每个 handler 里记得删字段更可靠。
	PasswordCipher string `json:"-" gorm:"column:password_cipher;type:text;not null;default:''"`
	TLSMode        string `json:"tls_mode" gorm:"column:tls_mode;type:varchar(32);not null;default:''"`

	SchemaScannedAt *time.Time `json:"schema_scanned_at,omitempty"`
	Enabled         bool       `json:"enabled" gorm:"not null;default:false"`
	LastTestAt      *time.Time `json:"last_test_at,omitempty"`
	LastTestOK      *bool      `json:"last_test_ok,omitempty"`
	LastTestError   string     `json:"last_test_error" gorm:"column:last_test_error;type:text;not null;default:''"`

	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	DeletedAt *time.Time `json:"-" gorm:"index"`
}

// TableName pins the table name.
func (ExternalDataSource) TableName() string { return "external_data_sources" }

// HasPassword 报告是否已设置密码（接口用它决定回显 "***" 还是空）。
func (s *ExternalDataSource) HasPassword() bool {
	return s != nil && s.PasswordCipher != ""
}

// ExternalDataSourceView 是对外可见的投影：显式不含密码字段。
// 与其在 handler 里逐字段挑选，不如让"该看到什么"由类型决定。
type ExternalDataSourceView struct {
	ID              string           `json:"id" extensions:"x-agent"`
	Name            string           `json:"name" extensions:"x-agent"`
	Driver          ExternalDBDriver `json:"driver" extensions:"x-agent"`
	Host            string           `json:"host"`
	Port            int              `json:"port"`
	Database        string           `json:"database_name"`
	Username        string           `json:"username"`
	TLSMode         string           `json:"tls_mode"`
	SchemaScannedAt *time.Time       `json:"schema_scanned_at,omitempty" extensions:"x-agent"`
	Enabled         bool             `json:"enabled" extensions:"x-agent"`
	LastTestAt      *time.Time       `json:"last_test_at,omitempty" extensions:"x-agent"`
	LastTestOK      *bool            `json:"last_test_ok,omitempty" extensions:"x-agent"`
	LastTestError   string           `json:"last_test_error"`
	CreatedAt       time.Time        `json:"created_at" extensions:"x-agent"`
	UpdatedAt       time.Time        `json:"updated_at" extensions:"x-agent"`
	// PasswordSet 表示"已配置密码"，值本身永不返回。
	PasswordSet bool `json:"password_set"`
}

// View 生成对外投影（唯一允许跨出服务层的形态）。
func (s *ExternalDataSource) View() ExternalDataSourceView {
	if s == nil {
		return ExternalDataSourceView{}
	}
	return ExternalDataSourceView{
		ID: s.ID, Name: s.Name, Driver: s.Driver,
		Host: s.Host, Port: s.Port, Database: s.Database, Username: s.Username,
		TLSMode: s.TLSMode, SchemaScannedAt: s.SchemaScannedAt,
		Enabled: s.Enabled, LastTestAt: s.LastTestAt, LastTestOK: s.LastTestOK,
		LastTestError: s.LastTestError,
		CreatedAt:     s.CreatedAt, UpdatedAt: s.UpdatedAt,
		PasswordSet: s.HasPassword(),
	}
}
