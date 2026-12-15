package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
)

func (f *fakePromptTemplateRepo) appendVersion(row *types.PromptTemplateEntity, actor, operation string, restored *int) {
	if f.versions == nil {
		f.versions = make(map[string][]*types.PromptTemplateVersionEntity)
	}
	snapshot := &types.PromptTemplateVersionEntity{
		TemplateID: row.ID, Version: row.CurrentVersion, Title: row.Title, GroupName: row.GroupName,
		Body: row.Body, Variables: row.Variables, SortOrder: row.SortOrder, Enabled: row.Enabled,
		ActorUserID: actor, Operation: operation, RestoredFromVersion: restored,
	}
	f.versions[row.ID] = append(f.versions[row.ID], snapshot)
}

func (f *fakePromptTemplateRepo) UpdateVersion(
	ctx context.Context, row *types.PromptTemplateEntity, expected int, actor, operation string, restored *int,
) error {
	current, ok := f.rows[row.ID]
	if !ok {
		return repository.ErrPromptTemplateNotFound
	}
	if current.CurrentVersion != expected {
		return repository.ErrPromptTemplateVersionConflict
	}
	if operation == "update" && current.Title == row.Title && current.GroupName == row.GroupName &&
		current.Body == row.Body && current.Variables == row.Variables && current.SortOrder == row.SortOrder &&
		current.Enabled == row.Enabled {
		return nil
	}
	if f.hasDuplicate(row) {
		return repository.ErrPromptTemplateDuplicateTitle
	}
	row.CurrentVersion++
	if err := f.Update(ctx, row); err != nil {
		return err
	}
	f.appendVersion(row, actor, operation, restored)
	return nil
}

func (f *fakePromptTemplateRepo) GetVersion(
	_ context.Context, id string, version int,
) (*types.PromptTemplateVersionEntity, error) {
	for _, v := range f.versions[id] {
		if v.Version == version {
			copy := *v
			return &copy, nil
		}
	}
	return nil, repository.ErrPromptTemplateNotFound
}

func (f *fakePromptTemplateRepo) ListVersions(
	_ context.Context, id string, before, limit int,
) ([]*types.PromptTemplateVersionEntity, error) {
	out := []*types.PromptTemplateVersionEntity{}
	versions := f.versions[id]
	for i := len(versions) - 1; i >= 0 && len(out) < limit; i-- {
		if before == 0 || versions[i].Version < before {
			copy := *versions[i]
			out = append(out, &copy)
		}
	}
	return out, nil
}
