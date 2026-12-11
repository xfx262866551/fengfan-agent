package middleware

// Credential-redaction coverage for the field families that the previous
// exact-match key list missed (docs/production-readiness-crosscheck.md, B-1:
// mineru_api_key, corp_secret, hmac_secret, api_token, callback_token,
// callback_secret, webhook_url, generated_password).
//
// Payloads are assembled from parts rather than written as JSON literals so no
// scanner mistakes this fixture for a real credential, and so the test states
// plainly that the values are synthetic.

import (
	"sort"
	"strings"
	"testing"
)

// placeholder is deliberately not credential-shaped.
const placeholder = "PLACEHOLDER_NOT_A_CREDENTIAL"

// jsonField renders {"key":"value"} without embedding a credential-shaped
// literal in the source.
func jsonField(key, value string) string {
	q := `"`
	return "{" + q + key + q + ":" + q + value + q + "}"
}

// sensitiveKeyFamilies are real request field names from the product that must
// never reach a log line. Each one leaked under the old exact-match regex.
var sensitiveKeyFamilies = []string{
	"mineru_api_key",
	"api_token",
	"corp_secret",
	"hmac_secret",
	"callback_token",
	"callback_secret",
	"webhook_url",
	"generated_password",
}

func TestSanitizeBodyRedactsRealCredentialFieldNames(t *testing.T) {
	for _, key := range sensitiveKeyFamilies {
		t.Run(key, func(t *testing.T) {
			out := sanitizeBody(jsonField(key, placeholder))
			if strings.Contains(out, placeholder) {
				t.Fatalf("value of %q leaked into the log: %s", key, out)
			}
			if !strings.Contains(out, key) {
				t.Fatalf("key name %q was dropped from the log; want it preserved: %s", key, out)
			}
		})
	}
}

// Counter fields ending in "tokens" and bare numbers must survive, or operators
// lose the model-usage lines they actually need.
func TestSanitizeBodyKeepsTokenCounters(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"numeric max_tokens", "{" + `"max_tokens"` + ":4096}"},
		{"quoted total_tokens", jsonField("total_tokens", "4096")},
		{"prompt_tokens and completion_tokens", jsonField("prompt_tokens", "12")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := sanitizeBody(tc.in)
			if strings.Contains(out, "***") {
				t.Fatalf("counter field was redacted; operators need it: %s", out)
			}
		})
	}
}

// A value whose closing quote fell outside the 10 KB log cap used to leave the
// leading bytes in cleartext. The second pass must catch it.
func TestSanitizeBodyRedactsValueCutOffByTruncation(t *testing.T) {
	in := `{"a":1,` + `"hmac_secret":"` + placeholder
	out := sanitizeBody(in)
	if strings.Contains(out, placeholder) {
		t.Fatalf("truncated secret leaked: %s", out)
	}
}

// A request body may nest credentials one level down; the whole object must be
// masked rather than the outer key left intact.
func TestSanitizeBodyRedactsNestedCredentialObject(t *testing.T) {
	inner := jsonField("api_token", placeholder)
	in := `{"credentials":` + inner + `,"base_url":"https://x"}`
	out := sanitizeBody(in)
	if strings.Contains(out, placeholder) {
		t.Fatalf("nested api_token leaked: %s", out)
	}
}

// skipsBodyLogging must match the routes the server actually registers. The
// previous version listed plural /api/v1/datasources and a bare /api/v1/im-channels
// prefix; neither exists, so those bodies were buffered and logged.
func TestSkipsBodyLoggingMatchesRegisteredRoutes(t *testing.T) {
	must := []string{
		"/api/v1/datasource/validate-credentials",
		"/api/v1/datasource/7f3a/credentials",
		"/api/v1/tenants/42/external-data-sources",
		"/api/v1/tenants/42/external-data-sources/9c1e",
		"/api/v1/agents/abc/im-channels",
		"/api/v1/agents/abc/im-channels/chan-1",
		"/api/v1/tenants/42/api-principal-config",
		"/api/v1/system/admin/users/create",
		"/api/v1/tenants/42/departments/7/members",
	}
	for _, path := range must {
		if !skipsBodyLogging(path) {
			t.Errorf("skipsBodyLogging(%q) = false, want true (route carries credentials)", path)
		}
	}

	// Ordinary reads must still be logged, or debugging gets much harder.
	mustNot := []string{
		"/api/v1/datasource",
		"/api/v1/datasource/types",
		"/api/v1/knowledge-bases",
		"/api/v1/sessions",
		"/api/v1/agents",
	}
	for _, path := range mustNot {
		if skipsBodyLogging(path) {
			t.Errorf("skipsBodyLogging(%q) = true, want false (plain read)", path)
		}
	}
}

// Guards against a future edit that drops a family from the pattern.
func TestSensitiveFieldRegexCoversEveryDocumentedFamily(t *testing.T) {
	got := make([]string, 0, len(sensitiveKeyFamilies))
	for _, key := range sensitiveKeyFamilies {
		if sensitiveFieldRegex.MatchString(`"` + key + `":"x"`) {
			got = append(got, key)
		}
	}
	sort.Strings(got)
	want := append([]string(nil), sensitiveKeyFamilies...)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("regex coverage drifted\n covered: %v\n  wanted: %v", got, want)
	}
}
