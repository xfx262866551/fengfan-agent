package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalProjectTools_CRUDAndPathGuard(t *testing.T) {
	actor := &fakePageActor{
		res: approval.PageActionResult{
			Answered: true,
			Response: types.PageActionPromptResponse{
				Location: "my-demo-project",
				Snapshot: "Created docs/spec.md (18 bytes)",
			},
		},
	}

	// 1. Directory traversal (../ and absolute paths and .git) MUST be rejected before touching browser
	writeTool := NewLocalProjectWriteTool(actor)
	for _, bad := range []string{`../secret.txt`, `/etc/passwd`, `C:\Windows\win.ini`, `.git/config`} {
		payload, _ := json.Marshal(map[string]any{"path": bad, "content": "x"})
		res, err := writeTool.Execute(pageToolContext(), payload)
		require.NoError(t, err)
		assert.False(t, res.Success, "path %q should be rejected", bad)
	}

	// 2. Valid create/write dispatches clean relative path and returns quoted result
	res, err := writeTool.Execute(pageToolContext(), json.RawMessage(`{"path":"./docs\\spec.md","content":"# Spec\n"}`))
	require.NoError(t, err)
	require.True(t, res.Success)
	last := actor.got[len(actor.got)-1]
	assert.Equal(t, types.PageActionLocalWrite, last.Action.Action)
	assert.Equal(t, "docs/spec.md", last.Action.LocalFS.Path)
	require.NotNil(t, last.Action.LocalFS.CreateDirs)
	assert.True(t, *last.Action.LocalFS.CreateDirs)
	assert.Contains(t, res.Output, `<local_project name="my-demo-project">`)

	// 2b. Explicit false for create_dirs / recursive MUST survive JSON marshaling (任务203/R4-#23).
	resFalse, err := writeTool.Execute(pageToolContext(), json.RawMessage(`{"path":"docs/no_mkdir.md","content":"x","create_dirs":false}`))
	require.NoError(t, err)
	require.True(t, resFalse.Success)
	rawWriteJSON, err := json.Marshal(actor.got[len(actor.got)-1].Action.LocalFS)
	require.NoError(t, err)
	assert.Contains(t, string(rawWriteJSON), `"create_dirs":false`)

	listFalseRes, err := NewLocalProjectListTool(actor).Execute(pageToolContext(), json.RawMessage(`{"recursive":false}`))
	require.NoError(t, err)
	require.True(t, listFalseRes.Success)
	rawListJSON, err := json.Marshal(actor.got[len(actor.got)-1].Action.LocalFS)
	require.NoError(t, err)
	assert.Contains(t, string(rawListJSON), `"recursive":false`)

	// 3. List, Read, Edit, Delete all validate and dispatch cleanly
	listRes, err := NewLocalProjectListTool(actor).Execute(pageToolContext(), json.RawMessage(`{"recursive":true}`))
	require.NoError(t, err)
	assert.True(t, listRes.Success)
	assert.Equal(t, types.PageActionLocalList, actor.got[len(actor.got)-1].Action.Action)

	readRes, err := NewLocalProjectReadTool(actor).Execute(pageToolContext(), json.RawMessage(`{"path":"docs/spec.md"}`))
	require.NoError(t, err)
	assert.True(t, readRes.Success)
	assert.Equal(t, 1, actor.got[len(actor.got)-1].Action.LocalFS.StartLine)
	assert.Equal(t, 200, actor.got[len(actor.got)-1].Action.LocalFS.LineCount)

	editRes, err := NewLocalProjectEditTool(actor).Execute(pageToolContext(), json.RawMessage(`{"path":"docs/spec.md","old_text":"# Spec","new_text":"# Updated Spec"}`))
	require.NoError(t, err)
	assert.True(t, editRes.Success)
	assert.Equal(t, types.PageActionLocalEdit, actor.got[len(actor.got)-1].Action.Action)

	delRes, err := NewLocalProjectDeleteTool(actor).Execute(pageToolContext(), json.RawMessage(`{"path":"docs/spec.md"}`))
	require.NoError(t, err)
	assert.True(t, delRes.Success)
	assert.Equal(t, types.PageActionLocalDelete, actor.got[len(actor.got)-1].Action.Action)

	// 4. Unattended / background session cannot access initiator's browser folder
	bgRes, err := writeTool.Execute(context.Background(), json.RawMessage(`{"path":"a.txt","content":"hi"}`))
	require.NoError(t, err)
	assert.False(t, bgRes.Success)
}
