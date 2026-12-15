package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPromptTemplateVersionHTTPContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "http.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	for _, name := range []string{"000072_prompt_templates_library.up.sql", "000073_prompt_templates_unique_tenant.up.sql",
		"000103_prompt_template_versions.up.sql"} {
		sql, err := os.ReadFile(filepath.Join("..", "..", "migrations", "sqlite", name))
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(sql)).Error)
	}
	require.NoError(t, db.Exec("CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT)").Error)
	require.NoError(t, db.Exec("INSERT INTO users VALUES ('owner', 'Editor')").Error)
	svc := service.NewPromptTemplateService(repository.NewPromptTemplateRepository(db), nil, nil, nil, nil)
	h := NewPromptTemplateHandler(svc)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		user := c.GetHeader("X-Test-User")
		if user == "" {
			user = "owner"
		}
		ctx := context.WithValue(c.Request.Context(), types.UserIDContextKey, user)
		ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(11))
		c.Request = c.Request.WithContext(ctx)
	})
	group := r.Group("/api/v1/tenants/:id/prompt-templates")
	group.POST("", h.CreatePromptTemplate)
	group.PUT("/:template_id", h.UpdatePromptTemplate)
	group.DELETE("/:template_id", h.DeletePromptTemplate)
	group.GET("/:template_id/versions", h.ListPromptTemplateVersions)
	group.POST("/:template_id/versions/:version/rollback", h.RollbackPromptTemplate)
	const base = "/api/v1/tenants/11/prompt-templates"
	request := func(method, path, body, user string, status int) map[string]interface{} {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-User", user)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s %s: %s", method, path, w.Body.String())
		var response map[string]interface{}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		require.Equal(t, status < 400, response["success"])
		if status >= 400 {
			require.NotNil(t, response["error"])
			return response
		}
		if response["data"] == nil {
			return response
		}
		return response["data"].(map[string]interface{})
	}
	created := request("POST", base, `{"scope":"personal","title":"Initial","body":"{{name}}"}`, "", 201)
	require.EqualValues(t, 1, created["current_version"])
	require.Equal(t, []interface{}{"name"}, created["variables"])
	path := base + "/" + created["id"].(string)
	request("PUT", path, `{"body":"Changed"}`, "", 200)
	request("PUT", path, `{"enabled":false,"expected_version":2}`, "", 200)
	noChange := request("PUT", path, `{}`, "", 200)
	require.EqualValues(t, 3, noChange["current_version"])
	request("PUT", path, `{"expected_version":1}`, "", 409)
	page := request("GET", path+"/versions?limit=2", "", "", 200)
	require.Equal(t, created["id"], page["template_id"])
	require.EqualValues(t, 3, page["current_version"])
	require.Equal(t, true, page["can_rollback"])
	require.Equal(t, true, page["has_more"])
	require.EqualValues(t, 2, page["next_before_version"])
	versions := page["versions"].([]interface{})
	require.Len(t, versions, 2)
	latest := versions[0].(map[string]interface{})
	for _, key := range []string{"id", "template_id", "version", "title", "group_name", "body", "variables",
		"sort_order", "enabled", "actor_user_id", "actor_name", "created_at", "operation", "restored_from_version"} {
		_, present := latest[key]
		require.True(t, present, "missing %s", key)
	}
	require.Equal(t, "Editor", latest["actor_name"])
	require.Equal(t, []interface{}{}, latest["variables"])
	require.Nil(t, latest["restored_from_version"])
	tail := request("GET", path+"/versions?before_version=2&limit=2", "", "", 200)
	require.Equal(t, false, tail["has_more"])
	require.Nil(t, tail["next_before_version"])
	require.Len(t, tail["versions"], 1)
	for _, query := range []string{"limit=0", "limit=101", "limit=abc", "before_version=-1", "before_version=abc"} {
		request("GET", path+"/versions?"+query, "", "", 400)
	}
	rollbackPath := path + "/versions/1/rollback"
	for _, body := range []string{`{}`, `{"expected_version":null}`, `{"expected_version":0}`, `{"expected_version":"3"}`, `bad`} {
		request("POST", rollbackPath, body, "", 400)
	}
	request("POST", path+"/versions/abc/rollback", `{"expected_version":3}`, "", 400)
	request("POST", path+"/versions/3/rollback", `{"expected_version":3}`, "", 400)
	request("POST", rollbackPath, `{"expected_version":1}`, "", 409)
	request("POST", path+"/versions/99/rollback", `{"expected_version":3}`, "", 404)
	request("GET", path+"/versions", "", "other", 403)
	request("POST", rollbackPath, `{"expected_version":3}`, "other", 403)
	restored := request("POST", rollbackPath, `{"expected_version":3}`, "", 200)
	require.EqualValues(t, 4, restored["current_version"])
	require.Equal(t, created["body"], restored["body"])
	require.Equal(t, created["variables"], restored["variables"])
	final := request("GET", path+"/versions", "", "", 200)
	require.Len(t, final["versions"], 4)
	restoredSnapshot := final["versions"].([]interface{})[0].(map[string]interface{})
	require.Equal(t, "rollback", restoredSnapshot["operation"])
	require.EqualValues(t, 1, restoredSnapshot["restored_from_version"])
	request("DELETE", path, "", "", 200)
	request("GET", path+"/versions", "", "", 404)
	request("POST", rollbackPath, fmt.Sprintf(`{"expected_version":%d}`, 4), "", 404)
}
