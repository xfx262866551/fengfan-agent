package utils

import (
	"os"
	"strings"
)

// ResolvePublicBaseURL returns the configured public base URL without trailing slash,
// checking WEKNORA_PUBLIC_BASE_URL first, then FRONTEND_BASE_URL, then APP_EXTERNAL_URL.
func ResolvePublicBaseURL() string {
	for _, key := range []string{"WEKNORA_PUBLIC_BASE_URL", "FRONTEND_BASE_URL", "APP_EXTERNAL_URL"} {
		if val := strings.TrimSpace(os.Getenv(key)); val != "" {
			return strings.TrimRight(val, "/")
		}
	}
	return ""
}
