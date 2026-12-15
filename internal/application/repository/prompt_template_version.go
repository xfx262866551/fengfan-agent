package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrPromptTemplateVersionConflict indicates a stale save or concurrent writer.
var ErrPromptTemplateVersionConflict = errors.New("prompt template version conflict")

func mapPromptTemplateWriteError(err error) error {
	if isUniqueViolation(err) {
		return ErrPromptTemplateDuplicateTitle
	}
	// SQLite cannot upgrade a stale read snapshot to a writer; this is also a CAS conflict.
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "database is locked") || strings.Contains(msg, "database table is locked") {
			return ErrPromptTemplateVersionConflict
		}
	}
	return err
}

func promptTemplateSnapshot(
	row *types.PromptTemplateEntity, actor, operation string, restored *int,
) *types.PromptTemplateVersionEntity {
	return &types.PromptTemplateVersionEntity{
		ID: uuid.NewString(), TemplateID: row.ID, Version: row.CurrentVersion,
		Title: row.Title, GroupName: row.GroupName, Body: row.Body, Variables: row.Variables,
		SortOrder: row.SortOrder, Enabled: row.Enabled, ActorUserID: actor,
		CreatedAt: row.UpdatedAt, Operation: operation, RestoredFromVersion: restored,
	}
}

func samePromptTemplateBusiness(a, b *types.PromptTemplateEntity) bool {
	return a.Title == b.Title && a.GroupName == b.GroupName && a.Body == b.Body &&
		a.Variables == b.Variables && a.SortOrder == b.SortOrder && a.Enabled == b.Enabled
}

// UpdateVersion atomically compares the current version, updates the head, and appends a snapshot.
// Rollback is always a new version, including when its business snapshot equals the current head.
func (r *PromptTemplateRepository) UpdateVersion(
	ctx context.Context, row *types.PromptTemplateEntity, expected int,
	actor, operation string, restored *int,
) error {
	var committed types.PromptTemplateEntity
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current types.PromptTemplateEntity
		if err := tx.Where("id = ? AND deleted_at IS NULL", row.ID).First(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrPromptTemplateNotFound
			}
			return err
		}
		if current.CurrentVersion != expected {
			return ErrPromptTemplateVersionConflict
		}
		if operation == "update" && samePromptTemplateBusiness(&current, row) {
			committed = current
			return nil
		}
		now := time.Now().UTC()
		res := tx.Model(&types.PromptTemplateEntity{}).
			Where("id = ? AND current_version = ? AND deleted_at IS NULL", row.ID, expected).
			Updates(map[string]interface{}{
				"title": row.Title, "group_name": row.GroupName, "body": row.Body,
				"variables": row.Variables, "sort_order": row.SortOrder, "enabled": row.Enabled,
				"current_version": gorm.Expr("current_version + 1"), "updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrPromptTemplateVersionConflict
		}
		// Keep ownership and original creation metadata from the transaction's head.
		current.Title, current.GroupName, current.Body = row.Title, row.GroupName, row.Body
		current.Variables, current.SortOrder, current.Enabled = row.Variables, row.SortOrder, row.Enabled
		current.CurrentVersion++
		current.UpdatedAt = now
		if err := tx.Create(promptTemplateSnapshot(&current, actor, operation, restored)).Error; err != nil {
			return err
		}
		committed = current
		return nil
	})
	if err != nil {
		return mapPromptTemplateWriteError(err)
	}
	*row = committed
	return nil
}

// GetVersion scopes every lookup by both template and version; history is never mutable.
func (r *PromptTemplateRepository) GetVersion(
	ctx context.Context, templateID string, version int,
) (*types.PromptTemplateVersionEntity, error) {
	var row types.PromptTemplateVersionEntity
	err := r.db.WithContext(ctx).Where("template_id = ? AND version = ?", templateID, version).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPromptTemplateNotFound
	}
	return &row, err
}

// ListVersions uses a stable exclusive version cursor. Missing/deleted users retain the stored actor ID.
func (r *PromptTemplateRepository) ListVersions(
	ctx context.Context, templateID string, before, limit int,
) ([]*types.PromptTemplateVersionEntity, error) {
	q := r.db.WithContext(ctx).Model(&types.PromptTemplateVersionEntity{}).
		Select("prompt_template_versions.*, COALESCE(users.username, '') AS actor_name").
		Joins("LEFT JOIN users ON users.id = prompt_template_versions.actor_user_id").
		Where("prompt_template_versions.template_id = ?", templateID)
	if before > 0 {
		q = q.Where("prompt_template_versions.version < ?", before)
	}
	rows := make([]*types.PromptTemplateVersionEntity, 0)
	err := q.Order("prompt_template_versions.version DESC").Limit(limit).Find(&rows).Error
	return rows, err
}
