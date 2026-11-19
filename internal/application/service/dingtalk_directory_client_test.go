package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeDingTalkServer 模拟钉钉开放平台：token + 部门树 + 成员分页。
func fakeDingTalkServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/gettoken", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "key", r.URL.Query().Get("appkey"))
		require.Equal(t, "secret", r.URL.Query().Get("appsecret"))
		json.NewEncoder(w).Encode(map[string]any{
			"errcode": 0, "access_token": "tok-123", "expires_in": 7200,
		})
	})
	mux.HandleFunc("/topapi/v2/department/listsub", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "tok-123", r.URL.Query().Get("access_token"))
		var body struct {
			DeptID string `json:"dept_id"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		switch body.DeptID {
		case "1":
			json.NewEncoder(w).Encode(map[string]any{
				"errcode": 0,
				"result": []map[string]any{
					{"dept_id": 10, "name": "研发部", "parent_id": 1},
					{"dept_id": 20, "name": "市场部", "parent_id": 1},
				},
			})
		case "10":
			json.NewEncoder(w).Encode(map[string]any{
				"errcode": 0,
				"result": []map[string]any{
					{"dept_id": 11, "name": "平台组", "parent_id": 10},
				},
			})
		default:
			json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "result": []map[string]any{}})
		}
	})
	mux.HandleFunc("/topapi/v2/user/list", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			DeptID string `json:"dept_id"`
			Cursor int64  `json:"cursor"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		switch {
		case body.DeptID == "1":
			json.NewEncoder(w).Encode(map[string]any{
				"errcode": 0,
				"result": map[string]any{
					"has_more": false, "next_cursor": 0,
					"list": []map[string]any{{
						"userid": "u1", "unionid": "un1", "name": "张三",
						"dept_id_list": []int{1, 10},
						"leader_in_dept": []map[string]any{
							{"dept_id": 10, "leader": true},
						},
					}},
				},
			})
		case body.DeptID == "10":
			json.NewEncoder(w).Encode(map[string]any{
				"errcode": 0,
				"result": map[string]any{
					"has_more": false, "next_cursor": 0,
					"list": []map[string]any{{
						"userid": "u2", "unionid": "un2", "name": "李四",
						"dept_id_list": []int{10},
					}},
				},
			})
		case body.DeptID == "20" && body.Cursor == 0:
			json.NewEncoder(w).Encode(map[string]any{
				"errcode": 0,
				"result": map[string]any{
					"has_more": true, "next_cursor": 7,
					"list": []map[string]any{{
						"userid": "u3", "unionid": "un3", "name": "王五",
						"dept_id_list": []int{20},
					}},
				},
			})
		case body.DeptID == "20" && body.Cursor == 7:
			json.NewEncoder(w).Encode(map[string]any{
				"errcode": 0,
				"result": map[string]any{
					"has_more": false, "next_cursor": 0,
					"list": []map[string]any{{
						"userid": "u4", "unionid": "un4", "name": "赵六",
						"dept_id_list": []int{20},
					}},
				},
			})
		default:
			json.NewEncoder(w).Encode(map[string]any{
				"errcode": 0,
				"result":  map[string]any{"has_more": false, "next_cursor": 0, "list": []any{}},
			})
		}
	})
	return httptest.NewServer(mux)
}

// 正例：部门递归 + 成员去重/分页 + 主管标记
func TestDingTalkDirectoryClientFetch(t *testing.T) {
	srv := fakeDingTalkServer(t)
	defer srv.Close()
	client := NewDingTalkDirectoryClient(srv.URL, "key", "secret", srv.Client())

	depts, err := client.FetchDepartments(context.Background())
	require.NoError(t, err)
	require.Len(t, depts, 3)
	assert.Equal(t, "11", depts[2].DeptID) // 递归到二级部门

	users, err := client.FetchUsers(context.Background())
	require.NoError(t, err)
	require.Len(t, users, 4)
	byID := map[string]DirectoryUser{}
	for _, u := range users {
		byID[u.ExternalUserID] = u
	}
	assert.True(t, byID["u1"].Leader, "leader_in_dept must set Leader")
	assert.ElementsMatch(t, []string{"1", "10"}, byID["u1"].DeptIDs)
	assert.Equal(t, "un2", byID["u2"].UnionID)
	assert.Contains(t, byID, "u4", "second page must be fetched")
}

// 负例：errcode != 0 → 明确错误
func TestDingTalkDirectoryClientError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"errcode": 40014, "errmsg": "invalid token"})
	}))
	defer srv.Close()
	client := NewDingTalkDirectoryClient(srv.URL, "key", "secret", srv.Client())
	_, err := client.FetchDepartments(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "40014")
}

// 未配置凭据 → nil 客户端（runner 休眠）
func TestDingTalkDirectoryClientFromEnvDisabled(t *testing.T) {
	t.Setenv("DINGTALK_APP_KEY", "")
	t.Setenv("DINGTALK_APP_SECRET", "")
	assert.Nil(t, NewDingTalkDirectoryClientFromEnv())
}

// Runner：nil syncer 不启动（休眠），Stop 安全
func TestDingTalkDirectoryRunnerDormant(t *testing.T) {
	runner := NewDingTalkDirectorySyncRunner(nil)
	runner.Start(context.Background())
	runner.Stop()
}
