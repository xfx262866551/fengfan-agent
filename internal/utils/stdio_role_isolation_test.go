package utils

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateStdioCommand_RoleAPIIsolation(t *testing.T) {
	t.Setenv("WEKNORA_ROLE", "all")
	t.Setenv("WEKNORA_API_ALLOW_LOCAL_SUBPROCESS", "")
	t.Setenv("WEKNORA_API_ALLOW_STDIO_MCP", "")

	assert.NoError(t, ValidateStdioCommand("npx"))
	assert.NoError(t, ValidateStdioCommand("uvx"))

	t.Setenv("WEKNORA_ROLE", "api")
	err := ValidateStdioCommand("npx")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "disabled on api role")

	t.Setenv("WEKNORA_API_ALLOW_STDIO_MCP", "true")
	assert.NoError(t, ValidateStdioCommand("npx"))
}
