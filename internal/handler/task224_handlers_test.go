package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestTask224_CloudConnectorAndOfficeFocusHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CloudKnowledgeConnector{}, &types.KBDocumentACLRule{}))

	cloudSvc := service.NewCloudConnectorService(repository.NewCloudConnectorRepository(db), nil, nil, nil, nil)
	cloudHandler := NewCloudConnectorHandler(cloudSvc)

	presence := service.NewTeamPresenceAggregatorForContainer()
	officeSvc := service.NewOfficeCollaborationServiceForContainer(presence, nil, nil, nil, nil)
	officeHandler := NewOfficeCollaborationHandler(officeSvc, presence).WithFocus(officeSvc)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			UserID:   "admin-u1",
			TenantID: 10,
			Role:     types.TenantRoleAdmin,
		})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	r.POST("/api/v1/cloud-connectors", cloudHandler.CreateConnector)
	r.PUT("/api/v1/cloud-connectors/:id", cloudHandler.UpdateConnector)
	r.GET("/api/v1/knowledge-bases/:id/documents-acl", cloudHandler.ListDocumentACLRules)
	r.PUT("/api/v1/knowledge-bases/:id/documents/:doc_id/acl", cloudHandler.UpsertDocumentACL)
	r.PUT("/api/v1/office/focus", officeHandler.UpdateMyFocus)

	// 1. Create & Update Cloud Connector via HTTP
	createBody, _ := json.Marshal(map[string]any{
		"knowledge_base_id":  "kb-100",
		"provider":           "wecom_drive",
		"name":               "企微研发盘",
		"space_or_folder_id": "sp_100",
		"credentials": map[string]any{
			"app_id":     "ww_100",
			"app_secret": "sec_100",
		},
	})
	wCreate := httptest.NewRecorder()
	reqCreate, _ := http.NewRequest(http.MethodPost, "/api/v1/cloud-connectors", bytes.NewReader(createBody))
	reqCreate.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wCreate, reqCreate)
	require.Equal(t, http.StatusCreated, wCreate.Code)

	var createResp struct {
		Success bool                          `json:"success"`
		Data    types.CloudKnowledgeConnector `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wCreate.Body.Bytes(), &createResp))
	require.True(t, createResp.Data.HasCredentials)

	updateBody, _ := json.Marshal(map[string]any{
		"name":               "企微研发盘-已更新",
		"sync_interval_mins": 30,
		"enabled":            false,
	})
	wUpdate := httptest.NewRecorder()
	reqUpdate, _ := http.NewRequest(
		http.MethodPut, "/api/v1/cloud-connectors/"+createResp.Data.ID, bytes.NewReader(updateBody),
	)
	reqUpdate.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wUpdate, reqUpdate)
	require.Equal(t, http.StatusOK, wUpdate.Code)

	var updateResp struct {
		Success bool                          `json:"success"`
		Data    types.CloudKnowledgeConnector `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wUpdate.Body.Bytes(), &updateResp))
	assert.Equal(t, "企微研发盘-已更新", updateResp.Data.Name)
	assert.Equal(t, 30, updateResp.Data.SyncIntervalMins)
	assert.False(t, updateResp.Data.Enabled)
	assert.True(t, updateResp.Data.HasCredentials, "omitting credentials on PUT must preserve stored secret")

	// 2. Upsert doc ACL and batch GET /documents-acl
	aclBody, _ := json.Marshal(map[string]any{
		"acl_mode":         "restricted",
		"allowed_user_ids": []string{"alice"},
	})
	wACL := httptest.NewRecorder()
	reqACL, _ := http.NewRequest(
		http.MethodPut, "/api/v1/knowledge-bases/kb-100/documents/doc-9/acl", bytes.NewReader(aclBody),
	)
	reqACL.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wACL, reqACL)
	require.Equal(t, http.StatusOK, wACL.Code)

	wListACL := httptest.NewRecorder()
	reqListACL, _ := http.NewRequest(http.MethodGet, "/api/v1/knowledge-bases/kb-100/documents-acl", nil)
	r.ServeHTTP(wListACL, reqListACL)
	require.Equal(t, http.StatusOK, wListACL.Code)
	var listACLResp struct {
		Success bool                      `json:"success"`
		Data    []types.KBDocumentACLRule `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wListACL.Body.Bytes(), &listACLResp))
	require.Len(t, listACLResp.Data, 1)
	assert.Equal(t, "doc-9", listACLResp.Data[0].KnowledgeID)
	assert.Equal(t, "restricted", listACLResp.Data[0].ACLMode)

	// 3. PUT /api/v1/office/focus
	wFocus := httptest.NewRecorder()
	reqFocus, _ := http.NewRequest(http.MethodPut, "/api/v1/office/focus", bytes.NewBufferString(`{"focus_mode":true}`))
	reqFocus.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wFocus, reqFocus)
	require.Equal(t, http.StatusOK, wFocus.Code)
	assert.Contains(t, wFocus.Body.String(), `"focus_mode":true`)
	assert.True(t, presence.IsUserFocusing("admin-u1"))
}
