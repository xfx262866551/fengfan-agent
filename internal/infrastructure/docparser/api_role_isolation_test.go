package docparser

import (
	"context"
	"testing"

	appruntime "github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubRemoteDocReader struct {
	called   bool
	lastReq  *types.ReadRequest
	response *types.ReadResult
	err      error
}

func (s *stubRemoteDocReader) Read(_ context.Context, req *types.ReadRequest) (*types.ReadResult, error) {
	s.called = true
	cp := *req
	s.lastReq = &cp
	return s.response, s.err
}

type disconnectedRemoteDocReader struct {
	stubRemoteDocReader
}

func (d *disconnectedRemoteDocReader) IsConnected() bool { return false }

func TestAnydoc_RoleAPIIsolatesInProcessFFIAndDelegatesToDocReader(t *testing.T) {
	prev := appruntime.ActiveProcessRole()
	t.Cleanup(func() { appruntime.SetActiveProcessRole(prev) })
	t.Setenv("WEKNORA_API_ALLOW_INPROC_ANYDOC", "")
	t.Setenv("WEKNORA_API_ALLOW_LOCAL_SUBPROCESS", "")
	appruntime.SetActiveProcessRole(appruntime.RoleAPI)

	// 1) Default engine preference never chooses in-process anydoc on RoleAPI.
	assert.Equal(t, "", preferAnydocWhenAvailable("docx"))
	assert.Equal(t, "", preferAnydocWhenAvailable("pptx"))
	assert.False(t, canUseLocalQPDF(), "RoleAPI must not spawn local qpdf subprocesses by default")

	// 2) NewReader fails cleanly when Remote is nil OR disconnected (IsConnected() == false).
	eng := &anydocEngine{}
	_, err := eng.NewReader(context.Background(), ReaderDeps{})
	require.Error(t, err)
	_, discErr := eng.NewReader(context.Background(), ReaderDeps{Remote: &disconnectedRemoteDocReader{}})
	require.Error(t, discErr, "non-nil disconnected DocReader must be rejected on RoleAPI")

	// 3) Connected remote DocReader delegates cleanly and sets parser + fallback metadata.
	remote := &stubRemoteDocReader{
		response: &types.ReadResult{
			MarkdownContent: "# Remote Parsed",
		},
	}
	reader, err := eng.NewReader(context.Background(), ReaderDeps{Remote: remote})
	require.NoError(t, err)

	// Nil request must return error cleanly without panicking.
	_, nilErr := reader.Read(context.Background(), nil)
	require.Error(t, nilErr)

	res, err := reader.Read(context.Background(), &types.ReadRequest{
		FileName:     "policy.docx",
		FileType:     "docx",
		FileContent:  []byte("not-even-valid-zip-proving-ffi-was-not-called"),
		ParserEngine: AnydocEngineName,
	})
	require.NoError(t, err)
	assert.True(t, remote.called, "RoleAPI must delegate to remote DocReader instead of running in-process anydoc FFI")
	assert.Equal(t, BuiltinEngineName, remote.lastReq.ParserEngine)
	assert.Equal(t, BuiltinEngineName, res.Metadata["parser"])
	assert.Equal(t, "api_role_isolation", res.Metadata["anydoc_fallback"])
}
