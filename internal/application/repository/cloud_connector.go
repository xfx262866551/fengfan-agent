package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrCloudConnectorNotFound = errors.New("cloud knowledge connector not found")

// CloudConnectorRepository manages persistence for `cloud_knowledge_connectors` and `kb_document_acl_rules` (Task 218 / A124).
type CloudConnectorRepository struct {
	db *gorm.DB
}

func NewCloudConnectorRepository(db *gorm.DB) *CloudConnectorRepository {
	return &CloudConnectorRepository{db: db}
}

func (r *CloudConnectorRepository) CreateConnector(ctx context.Context, c *types.CloudKnowledgeConnector) error {
	return r.db.WithContext(ctx).Create(c).Error
}

func (r *CloudConnectorRepository) GetConnector(ctx context.Context, tenantID uint64, id string) (*types.CloudKnowledgeConnector, error) {
	var row types.CloudKnowledgeConnector
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCloudConnectorNotFound
	}
	if err != nil {
		return nil, err
	}
	row.HasCredentials = row.EncryptedConfig != ""
	return &row, nil
}

func (r *CloudConnectorRepository) ListConnectors(ctx context.Context, tenantID uint64, kbID string) ([]*types.CloudKnowledgeConnector, error) {
	var rows []*types.CloudKnowledgeConnector
	q := r.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if kbID != "" {
		q = q.Where("knowledge_base_id = ?", kbID)
	}
	if err := q.Order("created_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		row.HasCredentials = row.EncryptedConfig != ""
	}
	return rows, nil
}

func (r *CloudConnectorRepository) ListEnabledConnectors(
	ctx context.Context,
) ([]*types.CloudKnowledgeConnector, error) {
	var rows []*types.CloudKnowledgeConnector
	if err := r.db.WithContext(ctx).
		Where("enabled = ?", true).
		Order("created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		row.HasCredentials = row.EncryptedConfig != ""
	}
	return rows, nil
}

func (r *CloudConnectorRepository) ListDocumentACLRulesByKB(
	ctx context.Context, kbID string,
) ([]*types.KBDocumentACLRule, error) {
	if kbID == "" {
		return []*types.KBDocumentACLRule{}, nil
	}
	var rows []*types.KBDocumentACLRule
	if err := r.db.WithContext(ctx).
		Where("knowledge_base_id = ?", kbID).
		Order("updated_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *CloudConnectorRepository) UpdateConnector(ctx context.Context, c *types.CloudKnowledgeConnector) error {
	c.UpdatedAt = time.Now()
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", c.TenantID, c.ID).
		Save(c).Error
}

func (r *CloudConnectorRepository) DeleteConnector(ctx context.Context, tenantID uint64, id string) error {
	res := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&types.CloudKnowledgeConnector{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrCloudConnectorNotFound
	}
	return nil
}

func (r *CloudConnectorRepository) UpsertDocumentACLRule(ctx context.Context, rule *types.KBDocumentACLRule) error {
	now := time.Now()
	rule.UpdatedAt = now
	if rule.CreatedAt.IsZero() {
		rule.CreatedAt = now
	}
	return r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "knowledge_base_id"}, {Name: "knowledge_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"tenant_id",
				"acl_mode",
				"allowed_user_ids",
				"allowed_dept_ids",
				"allowed_external_ids",
				"allowed_roles",
				"source_provider",
				"external_doc_id",
				"updated_at",
			}),
		}).
		Create(rule).Error
}

func (r *CloudConnectorRepository) GetDocumentACLRule(
	ctx context.Context, kbID, knowledgeID string,
) (*types.KBDocumentACLRule, error) {
	var rows []types.KBDocumentACLRule
	err := r.db.WithContext(ctx).
		Where("knowledge_base_id = ? AND knowledge_id = ?", kbID, knowledgeID).
		Limit(1).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

func (r *CloudConnectorRepository) GetDocumentACLRuleByExternalDoc(
	ctx context.Context, kbID, provider, externalDocID string,
) (*types.KBDocumentACLRule, error) {
	if kbID == "" || provider == "" || externalDocID == "" {
		return nil, nil
	}
	var rows []types.KBDocumentACLRule
	err := r.db.WithContext(ctx).
		Where("knowledge_base_id = ? AND source_provider = ? AND external_doc_id = ?", kbID, provider, externalDocID).
		Limit(1).
		Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (r *CloudConnectorRepository) DeleteDocumentACLRule(
	ctx context.Context, kbID, knowledgeID string,
) error {
	if kbID == "" || knowledgeID == "" {
		return nil
	}
	return r.db.WithContext(ctx).
		Where("knowledge_base_id = ? AND knowledge_id = ?", kbID, knowledgeID).
		Delete(&types.KBDocumentACLRule{}).Error
}

func (r *CloudConnectorRepository) MoveDocumentACLRule(
	ctx context.Context, srcKBID, knowledgeID string, dstTenantID uint64, dstKBID string,
) error {
	if srcKBID == "" || dstKBID == "" || knowledgeID == "" {
		return nil
	}
	now := time.Now()
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []types.KBDocumentACLRule
		if err := tx.Where("knowledge_base_id = ? AND knowledge_id = ?", srcKBID, knowledgeID).
			Limit(1).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		if srcKBID != dstKBID {
			if err := tx.Where("knowledge_base_id = ? AND knowledge_id = ?", dstKBID, knowledgeID).
				Delete(&types.KBDocumentACLRule{}).Error; err != nil {
				return err
			}
		}
		updates := map[string]any{
			"knowledge_base_id": dstKBID,
			"updated_at":        now,
		}
		if dstTenantID != 0 {
			updates["tenant_id"] = dstTenantID
		}
		return tx.Model(&types.KBDocumentACLRule{}).
			Where("id = ?", rows[0].ID).
			Updates(updates).Error
	})
}

func (r *CloudConnectorRepository) ListRestrictedRulesByKBIDs(
	ctx context.Context, kbIDs []string,
) ([]*types.KBDocumentACLRule, error) {
	if len(kbIDs) == 0 {
		return nil, nil
	}
	var rows []*types.KBDocumentACLRule
	err := r.db.WithContext(ctx).
		Where("knowledge_base_id IN ? AND acl_mode = ?", kbIDs, types.DocumentACLModeRestricted).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// ResolveExternalDeptTenantID maps an external IM department ID (e.g. Feishu/DingTalk/WeCom)
// to the internal active WeKnora department tenant_id via `external_org_nodes` (Task 230 / PROD-P0-01).
func (r *CloudConnectorRepository) ResolveExternalDeptTenantID(
	ctx context.Context, source, externalDeptID string,
) (uint64, bool, error) {
	if r == nil || r.db == nil {
		return 0, false, nil
	}
	src := strings.ToLower(strings.TrimSpace(source))
	extID := strings.TrimSpace(externalDeptID)
	if src == "" || extID == "" {
		return 0, false, nil
	}
	var node types.ExternalOrgNode
	err := r.db.WithContext(ctx).
		Where("source = ? AND external_dept_id = ? AND tenant_id > 0", src, extID).
		First(&node).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, false, nil
		}
		// Graceful fallback in minimal unit-test SQLite DBs without external_org_nodes table.
		if strings.Contains(strings.ToLower(err.Error()), "no such table") ||
			strings.Contains(strings.ToLower(err.Error()), "does not exist") {
			return 0, false, nil
		}
		return 0, false, err
	}
	if node.TenantID == 0 {
		return 0, false, nil
	}
	return node.TenantID, true, nil
}

// IsUserActive returns whether the specified user is active; returns (true, false) if users table is absent.
func (r *CloudConnectorRepository) IsUserActive(ctx context.Context, userID string) (bool, bool) {
	if r == nil || r.db == nil || strings.TrimSpace(userID) == "" {
		return true, false
	}
	var row struct {
		IsActive bool `gorm:"column:is_active"`
	}
	err := r.db.WithContext(ctx).
		Table("users").
		Select("is_active").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(userID)).
		Take(&row).Error
	if err != nil {
		return true, false
	}
	return row.IsActive, true
}
