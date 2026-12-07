package wecom_drive

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWecomDriveClient_RedactsCorpSecretAndAccessTokenInTransportErrors(t *testing.T) {
	ctx := context.Background()

	// 1. GetAccessToken failure against an unreachable server must redact corpsecret in *url.Error.
	closedSrv := httptest.NewServer(http.NewServeMux())
	closedURL := closedSrv.URL
	closedClient := closedSrv.Client()
	closedSrv.Close()

	clientSecret, err := NewClient(&Config{
		BaseURL:           closedURL,
		CorpID:            "ww_corp_test",
		CorpSecret:        "WE_SUPER_CORP_SECRET_999",
		SkipURLValidation: true,
		HTTPClient:        closedClient,
	})
	require.NoError(t, err)

	_, err = clientSecret.GetAccessToken(ctx)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "WE_SUPER_CORP_SECRET_999")
	assert.Contains(t, err.Error(), "corpsecret=[REDACTED]")

	// 2. postJSON failure with static access_token must redact access_token in *url.Error.
	clientToken, err := NewClient(&Config{
		BaseURL:           closedURL,
		APIToken:          "WE_SUPER_ACCESS_TOKEN_888",
		SkipURLValidation: true,
		HTTPClient:        closedClient,
	})
	require.NoError(t, err)

	_, err = clientToken.ListSpaceFiles(ctx, "space_1")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "WE_SUPER_ACCESS_TOKEN_888")
	assert.Contains(t, err.Error(), "access_token=[REDACTED]")

	// 3. DownloadFileContent failure on signed download_url query secret must redact token/secret.
	dlMux := http.NewServeMux()
	dlMux.HandleFunc("/cgi-bin/wedrive/file_download", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"errcode":      0,
			"download_url": closedURL + "/file/blob?token=WE_SUPER_DL_TOKEN_777&secret=WE_SUPER_DL_SEC_666",
		})
	})
	liveSrv := httptest.NewServer(dlMux)
	defer liveSrv.Close()

	clientDL, err := NewClient(&Config{
		BaseURL:           liveSrv.URL,
		APIToken:          "WE_STATIC_API_TOK",
		SkipURLValidation: true,
		HTTPClient:        liveSrv.Client(),
	})
	require.NoError(t, err)

	_, err = clientDL.DownloadFileContent(ctx, "file_42")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "WE_SUPER_DL_TOKEN_777")
	assert.NotContains(t, err.Error(), "WE_SUPER_DL_SEC_666")
	assert.Contains(t, err.Error(), "token=[REDACTED]")
	assert.Contains(t, err.Error(), "secret=[REDACTED]")
}
