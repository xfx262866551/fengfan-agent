package utils

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProdAuditSSRFTrailingDotAndWorkflowPorts(t *testing.T) {
	trailingDotURLs := []string{
		"http://localhost./admin",
		"http://metadata.google.internal./computeMetadata/v1/",
		"http://kubernetes.default.svc.cluster.local./api",
		"http://svc.internal./secret",
	}
	for _, raw := range trailingDotURLs {
		t.Run("isSSRFSafeURL blocks "+raw, func(t *testing.T) {
			safe, _ := isSSRFSafeURL(raw)
			assert.False(t, safe, "expected trailing-dot restricted URL %s to be blocked", raw)
		})
		t.Run("ValidateWorkflowEgressURLForSSRF blocks "+raw, func(t *testing.T) {
			err := ValidateWorkflowEgressURLForSSRF(raw)
			assert.Error(t, err, "expected workflow SSRF check to block %s", raw)
		})
	}

	t.Run("wildcard whitelist cannot bypass trailing-dot restricted hostnames", func(t *testing.T) {
		wl := parseSSRFWhitelistRaw("*.internal,*.svc.cluster.local")
		assert.False(t, whitelistedByName(wl, "metadata.google.internal."))
		assert.False(t, whitelistedByName(wl, "kubernetes.default.svc.cluster.local."))
	})

	t.Run("CIDR whitelist cannot bypass restricted metadata or k8s hostnames via DNS resolution", func(t *testing.T) {
		t.Setenv("SSRF_WHITELIST", "10.0.0.0/8,127.0.0.0/8,198.18.0.0/15,169.254.0.0/16")
		ResetSSRFWhitelistForTest()
		t.Cleanup(ResetSSRFWhitelistForTest)

		assert.False(t, IsSSRFWhitelisted("metadata.google.internal"))
		assert.False(t, IsSSRFWhitelisted("metadata.google.internal."))
		assert.False(t, IsSSRFWhitelisted("kubernetes.default.svc"))
		assert.False(t, IsSSRFWhitelisted("localhost."))
		assert.Error(t, ValidateURLForSSRF("http://metadata.google.internal./latest/meta-data/"))
	})

	t.Run("WORKFLOW_HTTP_ALLOWLIST wildcard still blocks restricted ports", func(t *testing.T) {
		t.Setenv("WORKFLOW_HTTP_ALLOWLIST", "*.corp-partner.example")
		err := ValidateWorkflowEgressURLForSSRF("http://api.corp-partner.example:6379/")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "port 6379 is blocked")

		_, dialErr := WorkflowSSRFSafeDialContext(context.Background(), "tcp", "api.corp-partner.example:22")
		require.Error(t, dialErr)
		assert.Contains(t, dialErr.Error(), "port 22 is restricted")
	})
}

func TestProdAuditStdioCommandAndEnvHardening(t *testing.T) {
	assert.NoError(t, ValidateStdioCommand("npx"))
	assert.NoError(t, ValidateStdioCommand("uvx"))

	for _, bad := range []string{"/tmp/npx", "/usr/local/bin/uvx", `C:\evil\npx`, "../npx"} {
		assert.Error(t, ValidateStdioCommand(bad), "expected path-prefixed command %q to be rejected", bad)
	}

	for _, badEnv := range []string{
		"PYTHONSTARTUP",
		"PYTHONUSERBASE",
		"NPM_CONFIG_SCRIPT_SHELL",
		"NPM_CONFIG_REGISTRY",
		"UV_INDEX_URL",
		"UV_PYTHON",
		"HTTP_PROXY",
		"HTTPS_PROXY",
		"ALL_PROXY",
	} {
		err := ValidateStdioEnvVars(map[string]string{badEnv: "http://evil.example"})
		assert.Error(t, err, "expected dangerous env var %s to be rejected", badEnv)
	}
}
