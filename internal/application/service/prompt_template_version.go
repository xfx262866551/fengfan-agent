package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// PromptTemplateVersionResult is the authorized, cursor-paginated history of one mutable template.
type PromptTemplateVersionResult struct {
	TemplateID        string                               `json:"template_id"`
	CurrentVersion    int                                  `json:"current_version"`
	CanRollback       bool                                 `json:"can_rollback"`
	HasMore           bool                                 `json:"has_more"`
	NextBeforeVersion *int                                 `json:"next_before_version"`
	Versions          []*types.PromptTemplateVersionEntity `json:"-"`
}

func (s *PromptTemplateService) ListVersions(
	ctx context.Context, caller types.Caller, id string, before, limit int,
) (*PromptTemplateVersionResult, error) {
	row, err := s.loadMutable(ctx, caller, id, "查看历史")
	if err != nil {
		return nil, err
	}
	if before < 0 || limit < 0 || limit > 100 {
		return nil, werrors.NewBadRequestError("版本分页参数无效")
	}
	if limit == 0 {
		limit = 20
	}
	versions, err := s.repo.ListVersions(ctx, id, before, limit+1)
	if err != nil {
		return nil, mapPromptTemplateRepoErr(err)
	}
	result := &PromptTemplateVersionResult{
		TemplateID: id, CurrentVersion: row.CurrentVersion, CanRollback: true,
		HasMore: len(versions) > limit,
	}
	if result.HasMore {
		versions = versions[:limit]
		cursor := versions[len(versions)-1].Version
		result.NextBeforeVersion = &cursor
	}
	result.Versions = versions
	return result, nil
}

// Rollback restores only business fields and appends a new, monotonically increasing version.
func (s *PromptTemplateService) Rollback(
	ctx context.Context, caller types.Caller, id string, version int, expected *int,
) (*types.PromptTemplateEntity, error) {
	row, err := s.loadMutable(ctx, caller, id, "回滚")
	if err != nil {
		return nil, err
	}
	if expected == nil || *expected <= 0 || version <= 0 {
		return nil, werrors.NewBadRequestError("回滚必须提供有效的 expected_version 和目标版本")
	}
	if row.CurrentVersion != *expected {
		return nil, mapPromptTemplateRepoErr(repository.ErrPromptTemplateVersionConflict)
	}
	if version == row.CurrentVersion {
		return nil, werrors.NewBadRequestError("不能回滚到当前版本")
	}
	snapshot, err := s.repo.GetVersion(ctx, id, version)
	if err != nil {
		return nil, mapPromptTemplateRepoErr(err)
	}
	restored := *row
	restored.Title, restored.GroupName, restored.Body = snapshot.Title, snapshot.GroupName, snapshot.Body
	restored.SortOrder, restored.Enabled = snapshot.SortOrder, snapshot.Enabled
	restored.Variables = EncodePromptTemplateVariables(ExtractPromptTemplateVariables(restored.Body))
	if err := s.repo.UpdateVersion(ctx, &restored, *expected, caller.UserID, "rollback", &version); err != nil {
		return nil, mapPromptTemplateRepoErr(err)
	}
	return &restored, nil
}
