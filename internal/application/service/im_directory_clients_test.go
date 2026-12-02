package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务189/A100（A100①）：飞书 / 企微通讯录客户端的协议契约。
//
// 用 httptest 模拟 IdP，验证请求形状与字段映射（尤其是 Inactive 判定，
// 它直接决定"会不会误吊销在职员工"）。

func TestFeishuDirectoryFetchDepartmentsAndUsers(t *testing.T) {
	token := fixtureValue("tenant")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			writeJSON(w, map[string]any{"code": 0, "tenant_access_token": token})
		case "/open-apis/contact/v3/departments":
			require.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
			parent := r.URL.Query().Get("parent_department_id")
			if parent == "0" {
				writeJSON(w, map[string]any{
					"code": 0,
					"data": map[string]any{
						"has_more": false,
						"items": []map[string]any{
							{"department_id": "od-1", "parent_department_id": "0", "name": "研发部"},
						},
					},
				})
				return
			}
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"has_more": false, "items": []any{}}})
		case "/open-apis/contact/v3/users":
			dept := r.URL.Query().Get("department_id")
			if dept == "od-1" {
				writeJSON(w, map[string]any{
					"code": 0,
					"data": map[string]any{
						"has_more": false,
						"items": []map[string]any{
							{
								"user_id": "ou_dev", "union_id": "on_dev", "name": "研发甲",
								"job_title": "高级后端工程师", "email": "dev@corp.local",
								"status": map[string]any{"is_resigned": false, "is_activated": true},
							},
							{
								"user_id": "ou_left", "union_id": "on_left", "name": "离职乙",
								"job_title": "销售经理",
								"status":    map[string]any{"is_resigned": true},
							},
						},
					},
				})
				return
			}
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"has_more": false, "items": []any{}}})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewFeishuDirectoryClient(server.URL, "cli_fixture", testAppSecret(), server.Client())
	depts, err := client.FetchDepartments(context.Background())
	require.NoError(t, err)
	require.Len(t, depts, 1)
	assert.Equal(t, "od-1", depts[0].DeptID)
	assert.Equal(t, "研发部", depts[0].Name)

	users, err := client.FetchUsers(context.Background())
	require.NoError(t, err)
	require.Len(t, users, 2)
	byID := map[string]DirectoryUser{}
	for _, u := range users {
		byID[u.ExternalUserID] = u
	}
	dev := byID["ou_dev"]
	assert.Equal(t, "研发甲", dev.Name)
	assert.Equal(t, "高级后端工程师", dev.JobTitle)
	assert.Equal(t, "dev@corp.local", dev.Email)
	assert.False(t, dev.Inactive, "is_resigned=false 必须视为在职")
	assert.Contains(t, dev.DeptIDs, "od-1")

	left := byID["ou_left"]
	assert.True(t, left.Inactive, "is_resigned=true 必须标记为离职")
}

func TestFeishuDirectoryBusinessErrorFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"code": 99991663, "msg": "invalid app credentials"})
	}))
	defer server.Close()

	client := NewFeishuDirectoryClient(server.URL, "cli_fixture", testAppSecret(), server.Client())
	_, err := client.FetchDepartments(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "99991663")
}

func TestWeComDirectoryFetchDepartmentsAndUsers(t *testing.T) {
	token := fixtureValue("access")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			require.Equal(t, "ww_fixture", r.URL.Query().Get("corpid"))
			writeJSON(w, map[string]any{"errcode": 0, "access_token": token})
		case "/cgi-bin/department/list":
			writeJSON(w, map[string]any{
				"errcode": 0,
				"department": []map[string]any{
					{"id": 1, "parentid": 0, "name": "风帆科技"},
					{"id": 10, "parentid": 1, "name": "研发部"},
				},
			})
		case "/cgi-bin/user/list":
			dept := r.URL.Query().Get("department_id")
			if dept == "10" {
				writeJSON(w, map[string]any{
					"errcode": 0,
					"userlist": []map[string]any{
						{"userid": "zhangsan", "name": "张三", "position": "后端工程师",
							"email": "zhangsan@corp.local", "status": 1},
						{"userid": "left1", "name": "离职者", "position": "销售", "status": 5},
						{"userid": "disabled1", "name": "被禁用", "position": "运营", "status": 2},
						{"userid": "inactive1", "name": "未激活", "position": "测试", "status": 4},
					},
				})
				return
			}
			writeJSON(w, map[string]any{"errcode": 0, "userlist": []any{}})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewWeComDirectoryClient(server.URL, "ww_fixture", testAppSecret(), server.Client())
	depts, err := client.FetchDepartments(context.Background())
	require.NoError(t, err)
	require.Len(t, depts, 2)
	assert.Equal(t, "10", depts[1].DeptID)
	assert.Equal(t, "1", depts[1].ParentID)
	assert.Equal(t, "研发部", depts[1].Name)

	users, err := client.FetchUsers(context.Background())
	require.NoError(t, err)
	byID := map[string]DirectoryUser{}
	for _, u := range users {
		byID[u.ExternalUserID] = u
	}
	active := byID["zhangsan"]
	assert.Equal(t, "张三", active.Name)
	assert.Equal(t, "后端工程师", active.JobTitle, "企微 position 必须映射到 JobTitle")
	assert.False(t, active.Inactive, "status=1（已激活）视为在职")

	// 关键负对照：只有 2（禁用）与 5（退出企业）算离职；
	// 4（未激活）仍是在职——否则新入职员工一同步就被吊销。
	assert.True(t, byID["left1"].Inactive, "status=5（退出企业）必须标记离职")
	assert.True(t, byID["disabled1"].Inactive, "status=2（已禁用）必须标记离职")
	assert.False(t, byID["inactive1"].Inactive, "status=4（未激活）不得标记离职")
}

func TestWeComDirectoryToleratesMissingDepartment(t *testing.T) {
	// 部门被删后企微返回 60003；同步不能因此整体失败。
	token := fixtureValue("access")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			writeJSON(w, map[string]any{"errcode": 0, "access_token": token})
		case "/cgi-bin/department/list":
			writeJSON(w, map[string]any{"errcode": 0, "department": []map[string]any{
				{"id": 1, "parentid": 0, "name": "风帆科技"},
			}})
		case "/cgi-bin/user/list":
			if r.URL.Query().Get("department_id") == "1" {
				writeJSON(w, map[string]any{"errcode": 0, "userlist": []map[string]any{
					{"userid": "u1", "name": "甲", "status": 1},
				}})
				return
			}
			writeJSON(w, map[string]any{"errcode": 60003, "errmsg": "department not found"})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewWeComDirectoryClient(server.URL, "ww_fixture", testAppSecret(), server.Client())
	users, err := client.FetchUsers(context.Background())
	require.NoError(t, err, "单部门 60003 不得中断整体同步")
	require.Len(t, users, 1)
}

func TestIMDirectoryClientsRequireEnvCredentials(t *testing.T) {
	t.Setenv(FeishuAppIDEnv, "")
	t.Setenv(FeishuAppSecretEnv, "")
	assert.Nil(t, NewFeishuDirectoryClientFromEnv())

	t.Setenv(WeComCorpIDEnv, "")
	t.Setenv(WeComAppSecretEnv, "")
	assert.Nil(t, NewWeComDirectoryClientFromEnv())

	// 只配一半也算未配置。
	t.Setenv(FeishuAppIDEnv, "cli_fixture")
	assert.Nil(t, NewFeishuDirectoryClientFromEnv())
}

func TestFeishuDirectoryPagination(t *testing.T) {
	// 分页必须真的跟进 page_token，否则大企业会只同步到第一页。
	token := fixtureValue("tenant")
	var pages int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			writeJSON(w, map[string]any{"code": 0, "tenant_access_token": token})
		case "/open-apis/contact/v3/departments":
			pages++
			if r.URL.Query().Get("page_token") == "" {
				writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
					"has_more": true, "page_token": "next-1",
					"items": []map[string]any{
						{"department_id": "od-a", "parent_department_id": "0", "name": "A"},
					},
				}})
				return
			}
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
				"has_more": false,
				"items": []map[string]any{
					{"department_id": "od-b", "parent_department_id": "0", "name": "B"},
				},
			}})
		default:
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"has_more": false, "items": []any{}}})
		}
	}))
	defer server.Close()

	client := NewFeishuDirectoryClient(server.URL, "cli_fixture", testAppSecret(), server.Client())
	depts, err := client.FetchDepartments(context.Background())
	require.NoError(t, err)
	ids := map[string]bool{}
	for _, d := range depts {
		ids[d.DeptID] = true
	}
	assert.True(t, ids["od-a"])
	assert.True(t, ids["od-b"], "第二页的部门也必须被拉到")
	assert.GreaterOrEqual(t, pages, 2, "必须真的翻页")
}
