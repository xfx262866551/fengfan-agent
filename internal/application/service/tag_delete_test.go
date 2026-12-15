package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type tagMutationRepo struct {
	interfaces.KnowledgeTagRepository
	tag                           *types.KnowledgeTag
	lookupErr, countErr, writeErr error
	knowledgeCount, chunkCount    int64
	lookups, counts, writes       int
}

func (r *tagMutationRepo) GetByID(_ context.Context, tenantID uint64, id string) (*types.KnowledgeTag, error) {
	r.lookups++
	if r.lookupErr != nil {
		return nil, r.lookupErr
	}
	if r.tag == nil || r.tag.ID != id || r.tag.TenantID != tenantID {
		return nil, gorm.ErrRecordNotFound
	}
	return r.tag, nil
}

func (r *tagMutationRepo) CountReferences(context.Context, uint64, string, string) (int64, int64, error) {
	r.counts++
	return r.knowledgeCount, r.chunkCount, r.countErr
}

func (r *tagMutationRepo) Delete(context.Context, uint64, string) error {
	r.writes++
	if r.writeErr == nil {
		r.tag = nil
	}
	return r.writeErr
}

func (r *tagMutationRepo) Update(context.Context, *types.KnowledgeTag) error {
	r.writes++
	return r.writeErr
}

type tagMutationKBService struct {
	interfaces.KnowledgeBaseService
	kb *types.KnowledgeBase
}

func (s *tagMutationKBService) GetKnowledgeBaseByIDTrusted(
	context.Context, string, string,
) (*types.KnowledgeBase, error) {
	return s.kb, nil
}

func newTagMutationService(t *testing.T, repo *tagMutationRepo) (*knowledgeTagService, context.Context) {
	t.Helper()
	kb := &types.KnowledgeBase{ID: "kb", TenantID: 7, Type: types.KnowledgeBaseTypeDocument}
	ctx, err := access.WithKBTaskWrite(context.Background(), kb, kb.TenantID)
	require.NoError(t, err)
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, &types.Tenant{ID: kb.TenantID})
	// Other dependencies stay nil: any content deletion or task enqueue on a
	// rejected request fails the test instead of silently accepting a side effect.
	return &knowledgeTagService{repo: repo, kbService: &tagMutationKBService{kb: kb}}, ctx
}

func requireTagMutationError(t *testing.T, err error, status int, code werrors.ErrorCode) {
	t.Helper()
	var appErr *werrors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, status, appErr.HTTPCode)
	require.Equal(t, code, appErr.Code)
}

func TestTagMutationLookupErrors(t *testing.T) {
	dbErr := errors.New("SQLSTATE 08006: SELECT * FROM knowledge_tags: connection lost")
	for _, operation := range []string{"delete", "update"} {
		for _, tt := range []struct {
			name string
			err  error
		}{
			{name: "missing", err: gorm.ErrRecordNotFound},
			{name: "wrapped missing", err: fmt.Errorf("lookup: %w", gorm.ErrRecordNotFound)},
			{name: "database failure", err: dbErr},
		} {
			t.Run(operation+"/"+tt.name, func(t *testing.T) {
				repo := &tagMutationRepo{lookupErr: tt.err}
				svc, ctx := newTagMutationService(t, repo)
				var err error
				if operation == "delete" {
					err = svc.DeleteTag(ctx, "missing", false, false, nil)
				} else {
					var tag *types.KnowledgeTag
					tag, err = svc.UpdateTag(ctx, "missing", nil, nil, nil)
					require.Nil(t, tag)
				}
				if errors.Is(tt.err, gorm.ErrRecordNotFound) {
					requireTagMutationError(t, err, http.StatusNotFound, werrors.ErrNotFound)
					var appErr *werrors.AppError
					require.ErrorAs(t, err, &appErr)
					require.Equal(t, "标签不存在", appErr.Message)
				} else {
					require.Same(t, dbErr, err)
					var appErr *werrors.AppError
					require.False(t, errors.As(err, &appErr))
				}
				require.Equal(t, 1, repo.lookups)
				require.Zero(t, repo.counts)
				require.Zero(t, repo.writes)
			})
		}
	}
}

func TestTagDeleteRejectsReferencesWithoutSideEffects(t *testing.T) {
	for _, tt := range []struct {
		name                   string
		kbType                 string
		knowledgeCount, chunks int64
	}{
		{name: "knowledge reference", kbType: types.KnowledgeBaseTypeDocument, knowledgeCount: 1},
		{name: "FAQ chunk reference", kbType: types.KnowledgeBaseTypeFAQ, chunks: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tag := &types.KnowledgeTag{ID: "tag", TenantID: 7, KnowledgeBaseID: "kb", Name: "keep"}
			repo := &tagMutationRepo{tag: tag, knowledgeCount: tt.knowledgeCount, chunkCount: tt.chunks}
			svc, ctx := newTagMutationService(t, repo)
			svc.kbService.(*tagMutationKBService).kb.Type = tt.kbType
			before := *tag
			err := svc.DeleteTag(ctx, tag.ID, false, false, nil)
			requireTagMutationError(t, err, http.StatusBadRequest, werrors.ErrBadRequest)
			require.Equal(t, 1, repo.counts)
			require.Zero(t, repo.writes)
			require.Equal(t, before, *repo.tag)
		})
	}
}

func TestTagDeleteFirstSuccessThenNotFound(t *testing.T) {
	repo := &tagMutationRepo{tag: &types.KnowledgeTag{ID: "tag", TenantID: 7, KnowledgeBaseID: "kb"}}
	svc, ctx := newTagMutationService(t, repo)
	require.NoError(t, svc.DeleteTag(ctx, "tag", false, false, nil))
	requireTagMutationError(t, svc.DeleteTag(ctx, "tag", false, false, nil), http.StatusNotFound, werrors.ErrNotFound)
	require.Equal(t, 1, repo.writes)
	require.Equal(t, 1, repo.counts)
}

func TestTagMutationLaterDatabaseErrorsPassThrough(t *testing.T) {
	dbErr := errors.New("SQLSTATE 08006: database unavailable")
	for _, operation := range []string{"delete count", "delete write", "update write"} {
		t.Run(operation, func(t *testing.T) {
			repo := &tagMutationRepo{tag: &types.KnowledgeTag{ID: "tag", TenantID: 7, KnowledgeBaseID: "kb"}}
			svc, ctx := newTagMutationService(t, repo)
			if operation == "delete count" {
				repo.countErr = dbErr
			} else {
				repo.writeErr = dbErr
			}
			var err error
			if operation == "update write" {
				_, err = svc.UpdateTag(ctx, "tag", nil, nil, nil)
			} else {
				err = svc.DeleteTag(ctx, "tag", false, false, nil)
			}
			require.Same(t, dbErr, err)
			if operation == "delete count" {
				require.Zero(t, repo.writes)
			} else {
				require.Equal(t, 1, repo.writes)
			}
		})
	}
}

func TestTagMutationStillRequiresWriteGrant(t *testing.T) {
	for _, operation := range []string{"delete", "update"} {
		t.Run(operation, func(t *testing.T) {
			repo := &tagMutationRepo{tag: &types.KnowledgeTag{ID: "tag", TenantID: 7, KnowledgeBaseID: "kb"}}
			svc, _ := newTagMutationService(t, repo)
			ctx := types.WithExecutionTenant(context.Background(), 7)
			var err error
			if operation == "delete" {
				err = svc.DeleteTag(ctx, "tag", false, false, nil)
			} else {
				_, err = svc.UpdateTag(ctx, "tag", nil, nil, nil)
			}
			requireTagMutationError(t, err, http.StatusForbidden, werrors.ErrForbidden)
			require.Zero(t, repo.counts)
			require.Zero(t, repo.writes)
		})
	}
}
