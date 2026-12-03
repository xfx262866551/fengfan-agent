package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// ErrPromptTemplateNotFound 表示模板不存在或已被软删。
var ErrPromptTemplateNotFound = errors.New("prompt template not found")

// ErrPromptTemplateDuplicateTitle 表示同租户同作用域下已存在同名模板。
var ErrPromptTemplateDuplicateTitle = errors.New("prompt template duplicate title")

// ErrScenarioCardNotFound 表示场景卡不存在或已被软删。
var ErrScenarioCardNotFound = errors.New("workspace scenario card not found")

// ErrScenarioCardDuplicateTitle 表示同租户下已存在同名场景卡。
var ErrScenarioCardDuplicateTitle = errors.New("workspace scenario card duplicate title")

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint failed") ||
		strings.Contains(msg, "duplicate key value violates unique constraint") ||
		strings.Contains(msg, "sqlstate 23505")
}

// PromptTemplateRepository 读写 prompt_templates_library（迁移 000166，任务154）。
//
// 三级可见性在 SQL 层表达，不在应用层过滤：/ 面板是发消息前的热路径，
// 先把不可见的行读出来再在内存里筛，会把全公司模板都拉一遍。
type PromptTemplateRepository struct {
	db *gorm.DB
}

// NewPromptTemplateRepository creates the repository.
func NewPromptTemplateRepository(db *gorm.DB) *PromptTemplateRepository {
	return &PromptTemplateRepository{db: db}
}

// Create 插入一条模板。
func (r *PromptTemplateRepository) Create(ctx context.Context, row *types.PromptTemplateEntity) error {
	if row.ID == "" {
		row.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	row.CreatedAt = now
	row.UpdatedAt = now
	if err := r.db.WithContext(ctx).Create(row).Error; err != nil {
		if isUniqueViolation(err) {
			return ErrPromptTemplateDuplicateTitle
		}
		return err
	}
	return nil
}

// Update 更新可变字段（标题/分组/正文/变量/排序/启用）。作用域与归属不在此处改：
// 把公司模板改成个人模板会让全公司可见性瞬间改变，必须走「删了重建」。
func (r *PromptTemplateRepository) Update(ctx context.Context, row *types.PromptTemplateEntity) error {
	row.UpdatedAt = time.Now().UTC()
	res := r.db.WithContext(ctx).Model(&types.PromptTemplateEntity{}).
		Where("id = ? AND deleted_at IS NULL", row.ID).
		Updates(map[string]interface{}{
			"title":      row.Title,
			"group_name": row.GroupName,
			"body":       row.Body,
			"variables":  row.Variables,
			"sort_order": row.SortOrder,
			"enabled":    row.Enabled,
			"updated_at": row.UpdatedAt,
		})
	if res.Error != nil {
		if isUniqueViolation(res.Error) {
			return ErrPromptTemplateDuplicateTitle
		}
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrPromptTemplateNotFound
	}
	return nil
}

// SoftDelete 软删一条模板。
func (r *PromptTemplateRepository) SoftDelete(ctx context.Context, id string) error {
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).Model(&types.PromptTemplateEntity{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(map[string]interface{}{"deleted_at": now, "updated_at": now})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrPromptTemplateNotFound
	}
	return nil
}

// GetByID 取一条未删除的模板。
func (r *PromptTemplateRepository) GetByID(ctx context.Context, id string) (*types.PromptTemplateEntity, error) {
	var row types.PromptTemplateEntity
	err := r.db.WithContext(ctx).Where("id = ? AND deleted_at IS NULL", id).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrPromptTemplateNotFound
		}
		return nil, err
	}
	return &row, nil
}

// ListVisible 取某用户在给定部门下可见的全部启用模板：
//   - 公司级：tenant_id = companyTenantID
//   - 部门级：department_tenant_id = departmentTenantID（无部门时该支不查）
//   - 个人级：owner_user_id = userID
//
// 三支用 OR 合成一条 SQL，并按 (scope 优先级, sort_order, created_at) 排序，
// 让公司模板排在部门模板之前、部门在个人之前——员工先看到组织沉淀的问法。
func (r *PromptTemplateRepository) ListVisible(
	ctx context.Context, companyTenantID uint64, departmentTenantID uint64, userID string,
) ([]*types.PromptTemplateEntity, error) {
	q := r.db.WithContext(ctx).Model(&types.PromptTemplateEntity{}).
		Where("deleted_at IS NULL AND enabled = ?", true)

	scopeCond := "scope = ? AND tenant_id = ?"
	args := []interface{}{types.PromptTemplateScopeCompany, companyTenantID}
	if departmentTenantID != 0 {
		scopeCond += " OR (scope = ? AND department_tenant_id = ?)"
		args = append(args, types.PromptTemplateScopeDepartment, departmentTenantID)
	}
	if userID != "" {
		scopeCond += " OR (scope = ? AND owner_user_id = ?)"
		args = append(args, types.PromptTemplateScopePersonal, userID)
	}
	q = q.Where("("+scopeCond+")", args...)

	var rows []*types.PromptTemplateEntity
	orderSQL := "CASE scope WHEN 'company' THEN 0 WHEN 'department' THEN 1 ELSE 2 END ASC, sort_order ASC, created_at ASC"
	if err := q.Order(orderSQL).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListManageable 返回管理后台视角可见的模板：
//   - 有权限管理公司/部门级时包含该级的停用模板，否则仅返回启用中；
//   - 本人个人级模板始终包含停用模板；
//   - 严禁返回其他部门或他人个人模板。
func (r *PromptTemplateRepository) ListManageable(
	ctx context.Context,
	companyTenantID uint64,
	departmentTenantID uint64,
	userID string,
	includeDisabledCompany bool,
	includeDisabledDepartment bool,
) ([]*types.PromptTemplateEntity, error) {
	q := r.db.WithContext(ctx).Model(&types.PromptTemplateEntity{}).
		Where("deleted_at IS NULL")

	var conds []string
	var args []interface{}

	if includeDisabledCompany {
		conds = append(conds, "(scope = ? AND tenant_id = ?)")
		args = append(args, types.PromptTemplateScopeCompany, companyTenantID)
	} else {
		conds = append(conds, "(scope = ? AND tenant_id = ? AND enabled = ?)")
		args = append(args, types.PromptTemplateScopeCompany, companyTenantID, true)
	}

	if departmentTenantID != 0 {
		if includeDisabledDepartment {
			conds = append(conds, "(scope = ? AND department_tenant_id = ?)")
			args = append(args, types.PromptTemplateScopeDepartment, departmentTenantID)
		} else {
			conds = append(conds, "(scope = ? AND department_tenant_id = ? AND enabled = ?)")
			args = append(args, types.PromptTemplateScopeDepartment, departmentTenantID, true)
		}
	}

	if userID != "" {
		conds = append(conds, "(scope = ? AND owner_user_id = ?)")
		args = append(args, types.PromptTemplateScopePersonal, userID)
	}

	q = q.Where("("+strings.Join(conds, " OR ")+")", args...)

	var rows []*types.PromptTemplateEntity
	orderSQL := "CASE scope WHEN 'company' THEN 0 WHEN 'department' THEN 1 ELSE 2 END ASC, sort_order ASC, created_at ASC"
	if err := q.Order(orderSQL).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListByScope 取某一作用域下的全部模板（管理界面用），不分页——模板量级小，
// 分页反而让管理员看不到全貌。
func (r *PromptTemplateRepository) ListByScope(
	ctx context.Context,
	scope types.PromptTemplateScope,
	tenantID uint64,
	departmentTenantID uint64,
	ownerUserID string,
) ([]*types.PromptTemplateEntity, error) {
	q := r.db.WithContext(ctx).Model(&types.PromptTemplateEntity{}).
		Where("deleted_at IS NULL AND scope = ?", scope)
	switch scope {
	case types.PromptTemplateScopeCompany:
		q = q.Where("tenant_id = ?", tenantID)
	case types.PromptTemplateScopeDepartment:
		q = q.Where("department_tenant_id = ?", departmentTenantID)
	case types.PromptTemplateScopePersonal:
		if ownerUserID == "" {
			return []*types.PromptTemplateEntity{}, nil
		}
		q = q.Where("owner_user_id = ?", ownerUserID)
	}
	var rows []*types.PromptTemplateEntity
	if err := q.Order("sort_order ASC, created_at ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// WorkspaceScenarioCardRepository 读写 workspace_scenario_cards（迁移 000166）。
type WorkspaceScenarioCardRepository struct {
	db *gorm.DB
}

// NewWorkspaceScenarioCardRepository creates the repository.
func NewWorkspaceScenarioCardRepository(db *gorm.DB) *WorkspaceScenarioCardRepository {
	return &WorkspaceScenarioCardRepository{db: db}
}

// Create 插入一张卡片。
func (r *WorkspaceScenarioCardRepository) Create(
	ctx context.Context, row *types.WorkspaceScenarioCardEntity,
) error {
	if row.ID == "" {
		row.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	row.CreatedAt = now
	row.UpdatedAt = now
	if err := r.db.WithContext(ctx).Create(row).Error; err != nil {
		if isUniqueViolation(err) {
			return ErrScenarioCardDuplicateTitle
		}
		return err
	}
	return nil
}

// Update 更新可变字段。
func (r *WorkspaceScenarioCardRepository) Update(
	ctx context.Context, row *types.WorkspaceScenarioCardEntity,
) error {
	row.UpdatedAt = time.Now().UTC()
	res := r.db.WithContext(ctx).Model(&types.WorkspaceScenarioCardEntity{}).
		Where("id = ? AND deleted_at IS NULL", row.ID).
		Updates(map[string]interface{}{
			"prompt":      row.Prompt,
			"emoji":       row.Emoji,
			"title":       row.Title,
			"description": row.Description,
			"sort_order":  row.SortOrder,
			"enabled":     row.Enabled,
			"updated_at":  row.UpdatedAt,
		})
	if res.Error != nil {
		if isUniqueViolation(res.Error) {
			return ErrScenarioCardDuplicateTitle
		}
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrScenarioCardNotFound
	}
	return nil
}

// SoftDelete 软删一张卡片。
func (r *WorkspaceScenarioCardRepository) SoftDelete(ctx context.Context, id string) error {
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).Model(&types.WorkspaceScenarioCardEntity{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(map[string]interface{}{"deleted_at": now, "updated_at": now})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrScenarioCardNotFound
	}
	return nil
}

// GetByID 取一张未删除的卡片。
func (r *WorkspaceScenarioCardRepository) GetByID(
	ctx context.Context, id string,
) (*types.WorkspaceScenarioCardEntity, error) {
	var row types.WorkspaceScenarioCardEntity
	err := r.db.WithContext(ctx).Where("id = ? AND deleted_at IS NULL", id).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrScenarioCardNotFound
		}
		return nil, err
	}
	return &row, nil
}

// ListEnabled 取某租户启用中的卡片，按顺序排。
func (r *WorkspaceScenarioCardRepository) ListEnabled(
	ctx context.Context, tenantID uint64,
) ([]*types.WorkspaceScenarioCardEntity, error) {
	var rows []*types.WorkspaceScenarioCardEntity
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND deleted_at IS NULL AND enabled = ?", tenantID, true).
		Order("sort_order ASC, created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListByTenant 取某租户全部卡片（含停用，管理界面用）。
func (r *WorkspaceScenarioCardRepository) ListByTenant(
	ctx context.Context, tenantID uint64,
) ([]*types.WorkspaceScenarioCardEntity, error) {
	var rows []*types.WorkspaceScenarioCardEntity
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND deleted_at IS NULL", tenantID).
		Order("sort_order ASC, created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}
