package runtime

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/assert"
)

func TestProcessRole_IsolationBoundaries(t *testing.T) {
	t.Setenv("WEKNORA_API_ALLOW_INPROC_ANYDOC", "")
	t.Setenv("WEKNORA_API_ALLOW_LOCAL_SUBPROCESS", "")

	// RoleAll & RoleWorker allow in-process FFI and local subprocesses.
	assert.True(t, RoleAll.AllowInProcessFFIParser())
	assert.True(t, RoleAll.AllowLocalSubprocess())
	assert.True(t, RoleWorker.AllowInProcessFFIParser())
	assert.True(t, RoleWorker.AllowLocalSubprocess())

	// RoleAPI denies both by default to minimize blast radius on online HTTP/SSE pods.
	assert.False(t, RoleAPI.AllowInProcessFFIParser())
	assert.False(t, RoleAPI.AllowLocalSubprocess())

	// Explicit opt-in overrides work independently.
	t.Setenv("WEKNORA_API_ALLOW_INPROC_ANYDOC", "true")
	assert.True(t, RoleAPI.AllowInProcessFFIParser())
	assert.False(t, RoleAPI.AllowLocalSubprocess())

	t.Setenv("WEKNORA_API_ALLOW_LOCAL_SUBPROCESS", "true")
	assert.True(t, RoleAPI.AllowLocalSubprocess())

	// Verify runtime init() wired utils.ValidateStdioCommand to honor CLI SetActiveProcessRole(RoleAPI).
	prev := ActiveProcessRole()
	t.Cleanup(func() { SetActiveProcessRole(prev) })
	t.Setenv("WEKNORA_ROLE", "all")
	t.Setenv("WEKNORA_API_ALLOW_LOCAL_SUBPROCESS", "")
	t.Setenv("WEKNORA_API_ALLOW_STDIO_MCP", "")
	SetActiveProcessRole(RoleAPI)
	assert.Error(t, utils.ValidateStdioCommand("npx"))
	SetActiveProcessRole(RoleAll)
	assert.NoError(t, utils.ValidateStdioCommand("npx"))
}
