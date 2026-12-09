package utils

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type securityContractBundle struct {
	SchemaVersion int `json:"schema_version"`
	SSRFURLs      []struct {
		ID         string `json:"id"`
		URL        string `json:"url"`
		Whitelist  string `json:"whitelist"`
		ExpectSafe bool   `json:"expect_safe"`
		Note       string `json:"note"`
	} `json:"ssrf_urls"`
	MCPPathSegments []struct {
		ID          string `json:"id"`
		Segment     string `json:"segment"`
		ExpectValid bool   `json:"expect_valid"`
	} `json:"mcp_path_segments"`
}

func TestSharedSecurityContractVectors_GoParityAndMirrorSync(t *testing.T) {
	canonicalPath := filepath.Join("..", "..", "testdata", "contracts", "security_contract_vectors.json")
	mirrorPath := filepath.Join("..", "..", "docreader", "tests", "testdata", "security_contract_vectors.json")

	canonicalBytes, err := os.ReadFile(canonicalPath)
	require.NoError(t, err, "canonical security contract vector file must exist")
	mirrorBytes, err := os.ReadFile(mirrorPath)
	require.NoError(t, err, "docreader mirror security contract vector file must exist")

	assert.Equal(
		t,
		sha256.Sum256(canonicalBytes),
		sha256.Sum256(mirrorBytes),
		"testdata/contracts/security_contract_vectors.json and docreader mirror MUST stay byte-for-byte identical",
	)

	var bundle securityContractBundle
	require.NoError(t, json.Unmarshal(canonicalBytes, &bundle))
	assert.Equal(t, 1, bundle.SchemaVersion)
	require.NotEmpty(t, bundle.SSRFURLs)
	require.NotEmpty(t, bundle.MCPPathSegments)

	for _, tc := range bundle.SSRFURLs {
		t.Run(tc.ID, func(t *testing.T) {
			t.Setenv("SSRF_WHITELIST", tc.Whitelist)
			t.Setenv("SSRF_WHITELIST_EXTRA", "")
			t.Setenv("SSRF_DNS_WHITELIST_ONLY", "")
			ResetSSRFWhitelistForTest()
			t.Cleanup(ResetSSRFWhitelistForTest)

			err := ValidateURLForSSRF(tc.URL)
			assert.Equal(t, tc.ExpectSafe, err == nil, "url=%q whitelist=%q note=%s err=%v", tc.URL, tc.Whitelist, tc.Note, err)
		})
	}
}
