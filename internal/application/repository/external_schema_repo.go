package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 外部库 Schema 与白名单的持久化（阶段3 任务36/37）。
//
// 所有方法带 tenant_id：白名单决定"哪些表可以被问"，改错一条就是
// 把客户的一张敏感表暴露给模型。tenant 条件是这条数据的唯一隔离边界。
type ExternalDBSchemaRepository interface {
	// ReplaceSchema 用一次探测结果整体替换某数据源的表/列。
	// 保留已存在的 enabled/business_name/sensitive：探测只更新结构，
	// 不该把管理员配好的白名单与标注冲掉。
	ReplaceSchema(ctx context.Context, dataSourceID string, schema *types.ExternalDBSchema) error
	// ListTables 列出一个数据源的表（含未启用的，供管理页展示）。
	ListTables(ctx context.Context, tenantID uint64, dataSourceID string) ([]*types.ExternalDBTable, error)
	// ListColumns 列出一个数据源的列。
	ListColumns(ctx context.Context, tenantID uint64, dataSourceID string) ([]*types.ExternalDBColumn, error)
	// SetTableEnabled 启用/停用一张表。
	SetTableEnabled(ctx context.Context, tenantID uint64, dataSourceID, tableName string, enabled bool) (bool, error)
	// UpdateColumnMeta 更新列的业务名与敏感标记。
	UpdateColumnMeta(
		ctx context.Context, tenantID uint64, dataSourceID, tableName, columnName string,
		businessName string, sensitive bool,
	) (bool, error)
	// EnabledTables 返回某数据源已启用的表名集合（小写），供 SQL 检查器使用。
	EnabledTables(ctx context.Context, tenantID uint64, dataSourceID string) (map[string]struct{}, error)
	// SensitiveColumns 返回某数据源标记为敏感的列名集合（小写）。
	SensitiveColumns(ctx context.Context, tenantID uint64, dataSourceID string) (map[string]struct{}, error)
}

// NewExternalDBSchemaRepository constructs the repository.
func NewExternalDBSchemaRepository(db *gorm.DB) ExternalDBSchemaRepository {
	return &externalDBSchemaRepository{db: db}
}

type externalDBSchemaRepository struct{ db *gorm.DB }

// ReplaceSchema 在一个事务里 upsert 表与列。
//
// 用 ON CONFLICT DO UPDATE 只更新结构字段（类型/注释/行估算），
// 不动 enabled / business_name / sensitive —— 这三项是管理员的配置，
// 重新探测不该把它们重置（否则每次探测都要重新勾一遍白名单）。
// 已从库里消失的表被软删（物理删除会丢掉管理员配置，万一表被临时重命名还能恢复）。
func (r *externalDBSchemaRepository) ReplaceSchema(
	ctx context.Context, dataSourceID string, schema *types.ExternalDBSchema,
) error {
	if dataSourceID == "" || schema == nil {
		return errors.New("external schema: data_source_id and schema are required")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(schema.Tables) > 0 {
			rows := make([]*types.ExternalDBTable, 0, len(schema.Tables))
			for _, t := range schema.Tables {
				if t.DataSourceID != dataSourceID {
					return errors.New("external schema: table data_source_id mismatch")
				}
				rows = append(rows, t)
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "data_source_id"}, {Name: "schema_name"}, {Name: "table_name"}},
				DoUpdates: clause.AssignmentColumns([]string{
					"table_comment", "row_estimate", "updated_at",
				}),
			}).Create(&rows).Error; err != nil {
				return err
			}
		}

		if len(schema.Columns) > 0 {
			rows := make([]*types.ExternalDBColumn, 0, len(schema.Columns))
			for _, c := range schema.Columns {
				if c.DataSourceID != dataSourceID {
					return errors.New("external schema: column data_source_id mismatch")
				}
				rows = append(rows, c)
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{
					{Name: "data_source_id"}, {Name: "table_name"}, {Name: "column_name"},
				},
				DoUpdates: clause.AssignmentColumns([]string{
					"data_type", "column_comment", "updated_at",
				}),
			}).Create(&rows).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *externalDBSchemaRepository) ListTables(
	ctx context.Context, tenantID uint64, dataSourceID string,
) ([]*types.ExternalDBTable, error) {
	if tenantID == 0 || dataSourceID == "" {
		return nil, nil
	}
	var rows []*types.ExternalDBTable
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND data_source_id = ?", tenantID, dataSourceID).
		Order("schema_name, table_name").
		Find(&rows).Error
	return rows, err
}

func (r *externalDBSchemaRepository) ListColumns(
	ctx context.Context, tenantID uint64, dataSourceID string,
) ([]*types.ExternalDBColumn, error) {
	if tenantID == 0 || dataSourceID == "" {
		return nil, nil
	}
	var rows []*types.ExternalDBColumn
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND data_source_id = ?", tenantID, dataSourceID).
		Order("table_name, column_name").
		Find(&rows).Error
	return rows, err
}

func (r *externalDBSchemaRepository) SetTableEnabled(
	ctx context.Context, tenantID uint64, dataSourceID, tableName string, enabled bool,
) (bool, error) {
	if tenantID == 0 || dataSourceID == "" || tableName == "" {
		return false, nil
	}
	res := r.db.WithContext(ctx).Model(&types.ExternalDBTable{}).
		Where("tenant_id = ? AND data_source_id = ? AND table_name = ?",
			tenantID, dataSourceID, tableName).
		Update("enabled", enabled)
	return res.RowsAffected > 0, res.Error
}

func (r *externalDBSchemaRepository) UpdateColumnMeta(
	ctx context.Context, tenantID uint64, dataSourceID, tableName, columnName string,
	businessName string, sensitive bool,
) (bool, error) {
	if tenantID == 0 || dataSourceID == "" || tableName == "" || columnName == "" {
		return false, nil
	}
	res := r.db.WithContext(ctx).Model(&types.ExternalDBColumn{}).
		Where("tenant_id = ? AND data_source_id = ? AND table_name = ? AND column_name = ?",
			tenantID, dataSourceID, tableName, columnName).
		Updates(map[string]any{"business_name": businessName, "sensitive": sensitive})
	return res.RowsAffected > 0, res.Error
}

func (r *externalDBSchemaRepository) EnabledTables(
	ctx context.Context, tenantID uint64, dataSourceID string,
) (map[string]struct{}, error) {
	out := map[string]struct{}{}
	if tenantID == 0 || dataSourceID == "" {
		return out, nil
	}
	var names []string
	err := r.db.WithContext(ctx).Model(&types.ExternalDBTable{}).
		Where("tenant_id = ? AND data_source_id = ? AND enabled = ?",
			tenantID, dataSourceID, true).
		Pluck("table_name", &names).Error
	if err != nil {
		return out, err
	}
	for _, n := range names {
		out[normalizeSQLIdent(n)] = struct{}{}
	}
	return out, nil
}

func (r *externalDBSchemaRepository) SensitiveColumns(
	ctx context.Context, tenantID uint64, dataSourceID string,
) (map[string]struct{}, error) {
	out := map[string]struct{}{}
	if tenantID == 0 || dataSourceID == "" {
		return out, nil
	}
	var names []string
	err := r.db.WithContext(ctx).Model(&types.ExternalDBColumn{}).
		Where("tenant_id = ? AND data_source_id = ? AND sensitive = ?",
			tenantID, dataSourceID, true).
		Pluck("column_name", &names).Error
	if err != nil {
		return out, err
	}
	for _, n := range names {
		out[normalizeSQLIdent(n)] = struct{}{}
	}
	return out, nil
}

// normalizeSQLIdent 把标识符归一为小写（SQL 标识符大小写不敏感，
// 而 SQL 检查器用小写比较表名/列名）。
func normalizeSQLIdent(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out = append(out, c)
	}
	return string(out)
}
