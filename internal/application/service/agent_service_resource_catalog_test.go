package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type stubAgentFileService struct{}

func (stubAgentFileService) CheckConnectivity(context.Context) error { return nil }
func (stubAgentFileService) SaveFile(context.Context, *multipart.FileHeader, uint64, string) (string, error) {
	return "", fmt.Errorf("not implemented")
}

func (stubAgentFileService) SaveBytes(
	_ context.Context, _ []byte, tenantID uint64, fileName string, _ bool,
) (string, error) {
	return fmt.Sprintf("local://%d/%s", tenantID, fileName), nil
}

func (stubAgentFileService) GetFile(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(nil)), nil
}

func (stubAgentFileService) DeleteFile(context.Context, string) error { return nil }
func (stubAgentFileService) GetFileURL(_ context.Context, path string) (string, error) {
	return path, nil
}

func (stubAgentFileService) CopyFile(_ context.Context, src string, _ uint64, _ string) (string, error) {
	return src, nil
}

type stubAgentResourceCatalog struct {
	interfaces.ResourceCatalog
	boundOwner map[string]string
	boundRel   map[string]string
}

func (c *stubAgentResourceCatalog) Register(
	_ context.Context, _ uint64, _ string, _ interfaces.ResourceRegistration,
) (string, error) {
	return types.BuildResourcePath(strings.Repeat("r", types.ResourceHandleLength)), nil
}

func (c *stubAgentResourceCatalog) Bind(
	_ context.Context, ref, ownerType, ownerID, relation string,
) error {
	if c.boundOwner == nil {
		c.boundOwner = make(map[string]string)
	}
	if c.boundRel == nil {
		c.boundRel = make(map[string]string)
	}
	c.boundOwner[ref] = ownerType + ":" + ownerID
	c.boundRel[ref] = relation
	return nil
}

func TestWireAgentResourceCatalogPropagatesToToolArtifactPersister(t *testing.T) {
	svc := &agentService{
		fileService: stubAgentFileService{},
	}
	catalog := &stubAgentResourceCatalog{}
	WireAgentResourceCatalog(svc, catalog)

	persister := svc.toolArtifactPersister()
	require.NotNil(t, persister)

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
	art, err := persister.PersistArtifact(ctx, tools.ToolArtifactPersistInput{
		SessionID:          "sess-wire-1",
		AssistantMessageID: "msg-wire-1",
		FileName:           "draft.md",
		FileType:           ".md",
		Data:               []byte("# hello"),
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(art.URL, "resource://"))
	require.Equal(t, types.ResourceOwnerMessage+":msg-wire-1", catalog.boundOwner[art.URL])
	require.Equal(t, types.ResourceRelationArtifact, catalog.boundRel[art.URL])
}
