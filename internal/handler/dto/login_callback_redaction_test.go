package dto

// Regression lock for C-4 (docs/production-readiness-crosscheck.md):
// the IM / DingTalk scan-code login callbacks returned *types.Tenant directly,
// which serialised decrypted infrastructure secrets — cloud app_secret,
// object-storage keys, MinerU/PaddleOCR tokens and web-search API keys — to
// every user who scanned a QR code, Viewers included.
//
// Both handlers now assemble the response with
// NewTenantResponseWithRole(tenant, types.TenantRoleViewer). This test pins the
// property that makes that fix sufficient: a Viewer-role projection must never
// serialise any of those fields, regardless of what the stored row contains.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// secretBearingKeys are the JSON keys that must never appear in a login
// callback payload. They are the columns the reviewer flagged in C-4.
var secretBearingKeys = []string{
	"credentials",
	"storage_engine_config",
	"parser_engine_config",
	"web_search_config",
}

func TestLoginCallbackTenantProjectionHidesInfrastructureSecrets(t *testing.T) {
	tenant := sampleSecretTenant()

	// Whatever role the caller ends up having, the login callback pins Viewer.
	projected := NewTenantResponseWithRole(tenant, types.TenantRoleViewer)
	body, err := json.Marshal(projected)
	require.NoError(t, err)
	payload := string(body)

	for _, key := range secretBearingKeys {
		if strings.Contains(payload, `"`+key+`"`) {
			t.Errorf("login callback serialised %q; a QR-code login must not expose "+
				"decrypted infrastructure secrets", key)
		}
	}

	// The login screen does read these, so they must survive the projection.
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(body, &decoded))
	for _, key := range []string{"id", "name", "created_at", "updated_at"} {
		assert.Contains(t, decoded, key, "login screen needs %q", key)
	}
}

// Guards the choice of Viewer specifically: Admin/Owner projections legitimately
// include (redacted) integration configs, so pinning Viewer is what keeps the
// callback safe even for an administrator who scans the code.
func TestLoginCallbackRoleChoiceMatters(t *testing.T) {
	tenant := sampleSecretTenant()

	asViewer, err := json.Marshal(NewTenantResponseWithRole(tenant, types.TenantRoleViewer))
	require.NoError(t, err)
	asAdmin, err := json.Marshal(NewTenantResponseWithRole(tenant, types.TenantRoleAdmin))
	require.NoError(t, err)

	assert.NotContains(t, string(asViewer), `"parser_engine_config"`,
		"viewer projection must stay secret-free")
	assert.Contains(t, string(asAdmin), `"parser_engine_config"`,
		"admin projection includes redacted configs — this is why the callback pins Viewer")

	// Even the admin path must not leak raw secret values.
	assert.NotContains(t, string(asAdmin), "parser-secret-123")
}
