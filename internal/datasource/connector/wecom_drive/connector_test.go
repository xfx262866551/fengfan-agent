package wecom_drive

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWeComDrive_SSRFRejectsMetadataAndLoopback(t *testing.T) {
	conn := NewConnector()
	err := conn.Validate(context.Background(), &types.DataSourceConfig{
		Type: types.ConnectorTypeWeComDrive,
		Credentials: map[string]interface{}{
			"corp_id":     "ww_corp",
			"corp_secret": "secret",
		},
		Settings: map[string]interface{}{
			"base_url": "http://169.254.169.254/latest/meta-data/",
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "SSRF")

	errLoopback := conn.Validate(context.Background(), &types.DataSourceConfig{
		Type: types.ConnectorTypeWeComDrive,
		Credentials: map[string]interface{}{
			"corp_id":     "ww_corp",
			"corp_secret": "secret",
		},
		Settings: map[string]interface{}{
			"base_url": "http://127.0.0.1:18080",
		},
	})
	require.Error(t, errLoopback)
}

func TestWeComDrive_TokenExchangeRecursiveListACLAndIncrementalSync(t *testing.T) {
	var includeSecondFile atomic.Bool
	includeSecondFile.Store(true)

	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "ww_test_corp", r.URL.Query().Get("corpid"))
		assert.Equal(t, "corp_secret_123", r.URL.Query().Get("corpsecret"))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"errcode":      0,
			"errmsg":       "ok",
			"access_token": "wecom_tok_abc",
			"expires_in":   7200,
		})
	})
	mux.HandleFunc("/cgi-bin/wedrive/file_list", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "wecom_tok_abc", r.URL.Query().Get("access_token"))
		var body struct {
			SpaceID  string `json:"spaceid"`
			FatherID string `json:"fatherid"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.FatherID == "sub_folder_1" {
			var subItems []map[string]any
			if includeSecondFile.Load() {
				subItems = append(subItems, map[string]any{
					"fileid":    "file_public_2",
					"file_name": "部门通用报销标准.md",
					"spaceid":   "space_rd",
					"fatherid":  "sub_folder_1",
					"mtime":     int64(1700000200),
					"file_type": 2,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"errcode":  0,
				"errmsg":   "ok",
				"has_more": false,
				"file_list": map[string]any{
					"item": subItems,
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"errcode":  0,
			"errmsg":   "ok",
			"has_more": false,
			"file_list": map[string]any{
				"item": []map[string]any{
					{
						"fileid":    "file_sec_1",
						"file_name": "核心晋升委员会纪要.md",
						"spaceid":   "space_rd",
						"fatherid":  "space_rd",
						"mtime":     int64(1700000100),
						"file_type": 2,
					},
					{
						"fileid":    "sub_folder_1",
						"file_name": "子目录",
						"spaceid":   "space_rd",
						"fatherid":  "space_rd",
						"file_type": 1,
					},
				},
			},
		})
	})
	mux.HandleFunc("/cgi-bin/wedrive/file_acl_list", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			FileID string `json:"fileid"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.FileID == "file_sec_1" {
			restricted := true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"errcode":    0,
				"errmsg":     "ok",
				"restricted": restricted,
				"auth_list": []map[string]any{
					{"type": 1, "userid": "zhangsan", "auth": 1},
					{"type": 2, "departmentid": 10, "auth": 1},
				},
			})
			return
		}
		inherit := true
		_ = json.NewEncoder(w).Encode(map[string]any{
			"errcode":             0,
			"errmsg":              "ok",
			"inherit_father_auth": inherit,
		})
	})
	mux.HandleFunc("/cgi-bin/wedrive/file_download", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			FileID string `json:"fileid"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.FileID == "file_sec_1" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"errcode":      0,
				"errmsg":       "ok",
				"download_url": srvURL + "/download/file_sec_1",
				"cookie_name":  "wedrive_ticket",
				"cookie_value": "ticket_val_99",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"errcode": 0,
			"errmsg":  "ok",
			"content": "通用差旅住宿标准为一线城市 600 元/晚。",
		})
	})
	mux.HandleFunc("/download/file_sec_1", func(w http.ResponseWriter, r *http.Request) {
		ck, err := r.Cookie("wedrive_ticket")
		require.NoError(t, err)
		assert.Equal(t, "ticket_val_99", ck.Value)
		_, _ = w.Write([]byte("晋升委员会评审通过名单：李四。"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	conn := NewConnector().WithHTTPClient(srv.Client(), true)
	dsCfg := &types.DataSourceConfig{
		Type: types.ConnectorTypeWeComDrive,
		Credentials: map[string]interface{}{
			"corp_id":     "ww_test_corp",
			"corp_secret": "corp_secret_123",
		},
		ResourceIDs: []string{"space_rd"},
		Settings: map[string]interface{}{
			"base_url": srv.URL,
		},
	}

	require.NoError(t, conn.Validate(context.Background(), dsCfg))

	items, cursor1, err := conn.FetchIncremental(context.Background(), dsCfg, nil)
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.NotNil(t, cursor1)

	byID := map[string]types.FetchedItem{}
	for _, it := range items {
		byID[it.ExternalID] = it
	}
	assert.Contains(t, string(byID["file_sec_1"].Content), "晋升委员会")
	assert.Equal(t, types.DocumentACLModeRestricted, byID["file_sec_1"].Metadata["acl_mode"])
	assert.Contains(t, byID["file_sec_1"].Metadata["allowed_external_ids"], "wecom:zhangsan")
	assert.Contains(t, byID["file_sec_1"].Metadata["allowed_dept_ids"], "10")
	assert.Equal(t, types.DocumentACLModeInherit, byID["file_public_2"].Metadata["acl_mode"])

	// Second incremental sync with unchanged mtimes emits 0 items.
	items2, cursor2, err := conn.FetchIncremental(context.Background(), dsCfg, cursor1)
	require.NoError(t, err)
	assert.Empty(t, items2)

	// Removing file_public_2 on remote emits a deletion tombstone.
	includeSecondFile.Store(false)
	items3, _, err := conn.FetchIncremental(context.Background(), dsCfg, cursor2)
	require.NoError(t, err)
	require.Len(t, items3, 1)
	assert.Equal(t, "file_public_2", items3[0].ExternalID)
	assert.True(t, items3[0].IsDeleted)
}
