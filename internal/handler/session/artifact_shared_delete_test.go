package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	filesvc "github.com/Tencent/WeKnora/internal/application/service/file"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestDeleteSharedArtifactReclaimsLastReference(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		forkFirst, bindFork, keepOther bool
	}{
		{name: "parent_first"},
		{name: "fork_first", forkFirst: true},
		{name: "both_bound", bindFork: true},
		{name: "other_relations", bindFork: true, keepOther: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			require.NoError(t, err)
			raw, err := db.DB()
			require.NoError(t, err)
			raw.SetMaxOpenConns(1)
			t.Cleanup(func() { _ = raw.Close() })
			require.NoError(t, db.AutoMigrate(&types.Session{}, &types.Message{}, &types.MessageArtifactRecord{},
				&types.StoredResource{}, &types.ResourceBinding{}))

			root := t.TempDir()
			resources := repository.NewResourceRepository(db)
			catalog := service.NewResourceCatalog(resources)
			files := filesvc.NewResourceCatalogFileService(filesvc.NewLocalFileService(root, ""), catalog)
			const body = "shared draft"
			ref, err := files.SaveBytes(ctx, []byte(body), 42, "shared.md", false)
			require.NoError(t, err)
			physical, resource, err := catalog.ResolvePath(ctx, ref)
			require.NoError(t, err)
			require.NotNil(t, resource)
			path := filepath.Join(root, strings.TrimPrefix(physical, "local://"))
			require.FileExists(t, path)

			sessions := repository.NewSessionRepository(db)
			messages := repository.NewMessageRepository(db)
			parent, err := sessions.Create(ctx, &types.Session{TenantID: 42})
			require.NoError(t, err)
			msg, err := messages.CreateMessage(ctx, &types.Message{
				SessionID: parent.ID, Role: "assistant",
				Artifacts: types.MessageArtifacts{{URL: ref, FileName: "shared.md", FileSize: int64(len(body))}},
			})
			require.NoError(t, err)
			bind := func(ownerType, id, relation string) {
				require.NoError(t, catalog.Bind(ctx, ref, ownerType, id, relation))
			}
			bind(types.ResourceOwnerMessage, msg.ID, types.ResourceRelationArtifact)
			fork := &types.Session{ID: "fork", TenantID: 42}
			copyMsg := *msg
			copyMsg.ID, copyMsg.SessionID = "copy", fork.ID
			require.NoError(t, sessions.CreateForked(ctx, fork, []*types.Message{&copyMsg}))
			if tc.bindFork {
				bind(types.ResourceOwnerMessage, copyMsg.ID, types.ResourceRelationArtifact)
			}
			if tc.keepOther {
				bind(types.ResourceOwnerKnowledge, "doc", types.ResourceRelationAttachment)
				bind(types.ResourceOwnerMessage, msg.ID, "web_page")
			}

			h := &Handler{
				messageService: service.NewMessageService(messages, sessions, nil, nil, nil, nil, nil, nil),
				sessionService: &stubSessionServiceForArtifacts{
					getSession: func(ctx context.Context, id string) (*types.Session, error) {
						return sessions.Get(ctx, 42, "", id)
					},
				},
				resourceCatalog: catalog, fileService: files,
			}
			router := newArtifactDeleteRouter(h)
			router.GET("/sessions/:id/messages/:message_id/artifacts/:index/download", h.DownloadMessageArtifact)
			request := func(method, url string) string {
				w := httptest.NewRecorder()
				router.ServeHTTP(w, httptest.NewRequest(method, url, nil))
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				return w.Body.String()
			}
			first := "/sessions/" + parent.ID + "/messages/" + msg.ID + "/artifacts/0"
			last := "/sessions/fork/messages/copy/artifacts/0"
			if tc.forkFirst {
				first, last = last, first
			}
			request(http.MethodDelete, first)
			require.FileExists(t, path)
			require.Equal(t, body, request(http.MethodGet, last+"/download"))
			live, err := messages.CountLiveArtifactsByURL(ctx, ref)
			require.NoError(t, err)
			require.EqualValues(t, 1, live)

			request(http.MethodDelete, last)
			live, err = messages.CountLiveArtifactsByURL(ctx, ref)
			require.NoError(t, err)
			require.Zero(t, live)
			var stored types.StoredResource
			require.NoError(t, db.Unscoped().First(&stored, "id = ?", resource.ID).Error)
			count, err := resources.CountBindings(ctx, resource.ID)
			require.NoError(t, err)
			if tc.keepOther {
				require.EqualValues(t, 2, count)
				require.Equal(t, types.ResourceStateActive, stored.State)
				require.FileExists(t, path)
				return
			}
			require.Zero(t, count)
			require.Equal(t, types.ResourceStateDeleted, stored.State)
			require.NoFileExists(t, path)
		})
	}
}
