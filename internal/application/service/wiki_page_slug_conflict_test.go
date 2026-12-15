package service

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type slugPrecheckRepository struct {
	interfaces.WikiPageRepository
	lookupErr error
	found     *types.WikiPage
	createErr error
	creates   int
}

func (r *slugPrecheckRepository) GetBySlug(context.Context, string, string) (*types.WikiPage, error) {
	return r.found, r.lookupErr
}
func (r *slugPrecheckRepository) Create(context.Context, *types.WikiPage) error {
	r.creates++
	return r.createErr
}

func TestWikiPageSlugPrecheckAndRaceFallback(t *testing.T) {
	queryErr := errors.New("database unavailable")
	for _, tc := range []struct {
		name   string
		lookup error
		found  *types.WikiPage
		create error
		want   error
		writes int
	}{
		{name: "exists", found: &types.WikiPage{}, want: repository.ErrWikiPageSlugConflict},
		{name: "query error", lookup: queryErr, want: queryErr},
		{name: "not found", lookup: fmt.Errorf("wrapped: %w", repository.ErrWikiPageNotFound), writes: 1},
		{name: "race", lookup: repository.ErrWikiPageNotFound, create: repository.ErrWikiPageSlugConflict, want: repository.ErrWikiPageSlugConflict, writes: 1},
		{name: "non slug write error", lookup: repository.ErrWikiPageNotFound, create: queryErr, want: queryErr, writes: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &slugPrecheckRepository{lookupErr: tc.lookup, found: tc.found, createErr: tc.create}
			svc := NewWikiPageService(repo, nil, nil, nil, nil, nil)
			page, err := svc.CreatePage(context.Background(), &types.WikiPage{TenantID: 1, KnowledgeBaseID: "kb", Slug: "concept/shared", Content: "original body"})
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)
				require.Nil(t, page)
			} else {
				require.NoError(t, err)
				require.Equal(t, 1, page.Version)
			}
			require.Equal(t, tc.writes, repo.creates)
			require.NotErrorIs(t, err, repository.ErrWikiPageConflict)
		})
	}
}
