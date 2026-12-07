package handler

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func openTask228HandlerSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	return db
}

// 1. X-P1-04: MessageHandler.attachPendingPrompts preserves suspended & historical secure_form prompts on reload.
func TestTask228_MessageAttachPendingPromptsPreservesSecureForm(t *testing.T) {
	expires := time.Now().UTC().Add(30 * time.Minute)
	caller := types.Principal{Type: types.PrincipalWebUser, ID: "u-sec"}
	repo := &sessionPromptRepo{rows: []*types.AgentPrompt{
		{
			ID:                 "sec-suspended",
			TenantID:           11,
			SessionID:          "sess-1",
			AssistantMessageID: "msg-awaiting",
			UserID:             caller.StorageID(),
			Kind:               types.AgentPromptKindSecureForm,
			ToolCallID:         "call-sec-1",
			Status:             types.AgentPromptSuspended,
			Request:            types.JSON(`{"title":"Configure Jira Token","fields":[{"name":"api_token"}]}`),
			ExpiresAt:          &expires,
		},
		{
			ID:                 "sec-completed",
			TenantID:           11,
			SessionID:          "sess-1",
			AssistantMessageID: "msg-done",
			UserID:             caller.StorageID(),
			Kind:               types.AgentPromptKindSecureForm,
			ToolCallID:         "call-sec-0",
			Status:             types.AgentPromptDone,
			Request:            types.JSON(`{"title":"Configure Webhook Secret"}`),
			Response:           types.JSON(`{"submitted":true}`),
		},
		{
			ID:                 "sec-other-user",
			TenantID:           11,
			SessionID:          "sess-1",
			AssistantMessageID: "msg-awaiting",
			UserID:             "user:other",
			Kind:               types.AgentPromptKindSecureForm,
			Status:             types.AgentPromptSuspended,
		},
		{
			ID:                 "oauth-ignored",
			TenantID:           11,
			SessionID:          "sess-1",
			AssistantMessageID: "msg-done",
			UserID:             caller.StorageID(),
			Kind:               types.AgentPromptKindMCPOAuth,
			Status:             types.AgentPromptDone,
		},
	}}

	h := &MessageHandler{Prompts: repo}
	ctx := types.WithPrincipal(context.Background(), caller)
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 11, UserID: "u-sec", Role: types.TenantRoleContributor})

	msgAwaiting := &types.Message{ID: "msg-awaiting", RunState: types.MessageRunStateAwaitingInput}
	msgDone := &types.Message{ID: "msg-done", IsCompleted: true}

	h.attachPendingPrompts(ctx, "sess-1", []*types.Message{msgAwaiting, msgDone})

	require.NotNil(t, msgAwaiting.PendingPrompt, "suspended secure_form turn must retain pending_prompt across browser reload")
	assert.Equal(t, "sec-suspended", msgAwaiting.PendingPrompt.ID)
	assert.Equal(t, types.AgentPromptKindSecureForm, msgAwaiting.PendingPrompt.Kind)
	require.Len(t, msgAwaiting.PromptHistory, 1)
	assert.Equal(t, "sec-suspended", msgAwaiting.PromptHistory[0].ID)

	assert.Nil(t, msgDone.PendingPrompt)
	require.Len(t, msgDone.PromptHistory, 1, "completed secure_form prompt must remain in prompt_history")
	assert.Equal(t, "sec-completed", msgDone.PromptHistory[0].ID)
	assert.Equal(t, types.AgentPromptKindSecureForm, msgDone.PromptHistory[0].Kind)
}

type task228EvalSettingStub struct {
	interfaces.SystemSettingService
	consoleEnabled bool
}

func (s *task228EvalSettingStub) GetBool(_ context.Context, key, _ string, _ bool) bool {
	if key == EvalConsoleSettingKey {
		return s.consoleEnabled
	}
	return true
}

type task228EvalTenantStub struct {
	interfaces.TenantService
	root *types.Tenant
	all  []*types.Tenant
}

func (s *task228EvalTenantStub) GetCompanyRootTenant(_ context.Context) (*types.Tenant, error) {
	return s.root, nil
}

func (s *task228EvalTenantStub) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	for _, t := range s.all {
		if t.ID == id {
			return t, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (s *task228EvalTenantStub) ListTenants(_ context.Context) ([]*types.Tenant, error) {
	return s.all, nil
}

// 2. X-P1-16: GET /api/v1/eval/target-catalog enforces 404 (disabled), 403 (non-CompanyAdmin),
// and 200 cross-department catalog response shape for CompanyAdmin.
func TestTask228_EvalTargetCatalogEndpointGuardsAndPayload(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTask228HandlerSQLite(t)
	require.NoError(t, db.Exec(`
		CREATE TABLE custom_agents (
			id VARCHAR(36) NOT NULL, name VARCHAR(255) NOT NULL, description TEXT, avatar VARCHAR(64),
			is_builtin INTEGER DEFAULT 0, tenant_id INTEGER NOT NULL, created_by VARCHAR(36),
			visibility VARCHAR(32) NOT NULL DEFAULT 'department', office_seat_enabled INTEGER NOT NULL DEFAULT 0,
			active_prompt_version INTEGER NULL, ab_test_config TEXT NULL, config TEXT NOT NULL DEFAULT '{}',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME NULL, PRIMARY KEY (id, tenant_id)
		);
		CREATE TABLE agent_prompt_versions (
			id VARCHAR(36) PRIMARY KEY, agent_id VARCHAR(64) NOT NULL, tenant_id INTEGER NOT NULL,
			version_number INTEGER NOT NULL, content TEXT NOT NULL, description VARCHAR(500) DEFAULT '',
			created_by VARCHAR(64) NOT NULL DEFAULT '', created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
	`).Error)
	require.NoError(t, db.AutoMigrate(&types.WorkflowDefinition{}, &types.EvalDeepRun{}, &types.EvalPromptCandidate{}))

	rootID := uint64(1)
	root := &types.Tenant{ID: rootID, Name: "集团总部", Status: "active"}
	dept11 := &types.Tenant{ID: 11, ParentID: &rootID, Name: "研发中心", Status: "active"}
	deptArchived := &types.Tenant{ID: 12, ParentID: &rootID, Name: "停用部门", Status: "disabled"}

	v1 := 1
	require.NoError(t, db.Exec(`
		INSERT INTO custom_agents (id, name, is_builtin, tenant_id, active_prompt_version)
		VALUES
			('builtin-smart-reasoning', '内置推理', 1, 11, NULL),
			('ag-rd-qa', '研发知识顾问', 0, 11, ?),
			('ag-disabled', '停用部门助手', 0, 12, NULL);
	`, v1).Error)
	require.NoError(t, db.Create(&types.AgentPromptVersion{
		ID: "pv-rd-1", AgentID: "ag-rd-qa", TenantID: 11, VersionNumber: 1, Content: "sys", Description: "线上稳定版", CreatedBy: "u-admin",
	}).Error)
	require.NoError(t, db.Create(&types.WorkflowDefinition{
		ID: "wf-rd-release", TenantID: 11, Name: "发版巡检流", Version: 2, IsPublished: true,
	}).Error)

	settingStub := &task228EvalSettingStub{consoleEnabled: false}
	orgStub := &stubEvalOrgSvc{companyAdmins: map[string]bool{"u-company-admin": true}}
	s2Svc := service.NewEvalS2Service(repository.NewEvalS2Repository(db), nil, nil)
	s2Svc.SetTenantService(&task228EvalTenantStub{
		root: root,
		all:  []*types.Tenant{root, dept11, deptArchived},
	})
	h := NewEvalHandler(nil, settingStub, orgStub, db)
	h.SetS2Service(s2Svc)

	callEndpoint := func(userID string, tenantID uint64) *httptest.ResponseRecorder {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Request = c.Request.WithContext(types.WithCaller(c.Request.Context(), types.Caller{
				TenantID: tenantID, UserID: userID, Role: types.TenantRoleAdmin,
			}))
			c.Next()
		})
		r.GET("/api/v1/eval/target-catalog", h.GetTargetCatalog)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/eval/target-catalog", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 1) Disabled -> 404 even for company admin.
	wDisabled := callEndpoint("u-company-admin", 1)
	assert.Equal(t, http.StatusNotFound, wDisabled.Code)

	// 2) Enabled + non-company admin -> 403.
	settingStub.consoleEnabled = true
	wForbidden := callEndpoint("u-dept-admin", 11)
	assert.Equal(t, http.StatusForbidden, wForbidden.Code)

	// 3) Enabled + company admin -> 200 with cross-department agents & workflows.
	wOK := callEndpoint("u-company-admin", 1)
	require.Equal(t, http.StatusOK, wOK.Code)

	var resp struct {
		Success bool                      `json:"success"`
		Data    service.EvalTargetCatalog `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wOK.Body.Bytes(), &resp))
	assert.True(t, resp.Success)
	require.Len(t, resp.Data.Agents, 1)
	assert.Equal(t, "ag-rd-qa", resp.Data.Agents[0].ID)
	assert.Equal(t, "研发知识顾问", resp.Data.Agents[0].Name)
	assert.Equal(t, uint64(11), resp.Data.Agents[0].TenantID)
	assert.Equal(t, "研发中心", resp.Data.Agents[0].TenantName)
	require.Len(t, resp.Data.Agents[0].PromptVersions, 1)
	assert.Equal(t, 1, resp.Data.Agents[0].PromptVersions[0].Version)
	assert.Equal(t, "线上稳定版", resp.Data.Agents[0].PromptVersions[0].Label)
	assert.Equal(t, "active", resp.Data.Agents[0].PromptVersions[0].Status)

	require.Len(t, resp.Data.Workflows, 1)
	assert.Equal(t, "wf-rd-release", resp.Data.Workflows[0].ID)
	assert.Equal(t, "发版巡检流", resp.Data.Workflows[0].Name)
	assert.Equal(t, 2, resp.Data.Workflows[0].Version)
	assert.Equal(t, "published", resp.Data.Workflows[0].Status)
	assert.Equal(t, uint64(11), resp.Data.Workflows[0].TenantID)
	assert.Equal(t, "研发中心", resp.Data.Workflows[0].TenantName)
}

type task228TenantRepoStub struct {
	interfaces.TenantRepository
	root *types.Tenant
}

func (s *task228TenantRepoStub) GetCompanyRootTenant(_ context.Context) (*types.Tenant, error) {
	return s.root, nil
}

// 3. X-P1-17: SupervisorDirectiveHandler.ExportDirectives streams >100 rows by default (up to 5000)
// and emits snake_case JSONL keys without CSV formula-prefix mangling in JSONL mode.
func TestTask228_DirectiveExportHandlerJSONLSnakeCaseAndLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTask228HandlerSQLite(t)
	require.NoError(t, db.AutoMigrate(&types.SupervisorDirective{}, &types.DirectiveEvent{}))

	root := &types.Tenant{ID: 1, Name: "总部", Status: "active"}
	tenantRepoStub := &task228TenantRepoStub{root: root}

	repo := repository.NewSupervisorDirectiveRepository(db)
	svc := service.NewSupervisorDirectiveServiceForContainer(repo, nil, nil, tenantRepoStub, nil)
	h := NewSupervisorDirectiveHandler(svc)

	now := time.Now().UTC()
	for i := 0; i < 125; i++ {
		title := fmt.Sprintf("指令-%03d", i)
		if i == 124 {
			title = "=CMD('calc')"
		}
		require.NoError(t, db.Create(&types.SupervisorDirective{
			ID:                 fmt.Sprintf("d-%03d", i),
			CompanyTenantID:    1,
			SenderUserID:       "u-root",
			SenderRole:         string(types.TenantRoleOwner),
			TargetUserID:       "u-emp",
			TargetDeptTenantID: 11,
			TargetKind:         types.DirectiveTargetHuman,
			DirectiveType:      types.DirectiveTypeInstruct,
			Title:              title,
			Content:            "详细要求",
			ReplySummary:       "已执行",
			Status:             types.DirectiveStatusReplied,
			SentAt:             now.Add(time.Duration(i) * time.Second),
		}).Error)
	}

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 1, UserID: "u-root", Role: types.TenantRoleOwner,
		}))
		c.Next()
	})
	r.GET("/api/v1/tenants/:id/directives/export", h.ExportDirectives)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/tenants/1/directives/export?format=jsonl", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "application/x-ndjson")

	var lines []map[string]any
	scanner := bufio.NewScanner(bytes.NewReader(w.Body.Bytes()))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var obj map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &obj))
		lines = append(lines, obj)
	}
	require.NoError(t, scanner.Err())
	require.Len(t, lines, 125, "JSONL export without limit param must export >100 rows (up to 5000)")

	// Newest first (i=124 has raw '=CMD('calc')' preserved in JSONL).
	assert.Equal(t, "=CMD('calc')", lines[0]["title"])
	assert.Equal(t, "d-124", lines[0]["id"])
	assert.Equal(t, float64(11), lines[0]["dept_tenant_id"])
	assert.Equal(t, "已执行", lines[0]["reply_summary"])
	_, hasPascal := lines[0]["DeptTenant"]
	assert.False(t, hasPascal)
}
