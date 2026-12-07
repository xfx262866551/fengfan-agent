package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type task228IMAgentStub struct {
	interfaces.CustomAgentService
	agents map[string]*types.CustomAgent
}

func (s *task228IMAgentStub) GetAgentByID(ctx context.Context, id string) (*types.CustomAgent, error) {
	if a, ok := s.agents[id]; ok {
		return a, nil
	}
	return nil, service.ErrAgentNotFound
}

// X-P0-01: CreateIMChannel & UpdateIMChannel preserve existing secrets on empty `{}` / masked `"******"` /
// empty-string secret fields, and return IMChannelSummary so plaintext credentials never echo back.
func TestTask228_IMChannelCredentialPreservationAndSummaryRedaction(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE im_channels (
		id TEXT PRIMARY KEY,
		tenant_id INTEGER NOT NULL,
		agent_id TEXT NOT NULL,
		platform TEXT NOT NULL,
		name TEXT NOT NULL DEFAULT '',
		enabled NUMERIC NOT NULL DEFAULT 1,
		mode TEXT NOT NULL DEFAULT 'websocket',
		output_mode TEXT NOT NULL DEFAULT 'stream',
		locale TEXT NOT NULL DEFAULT '',
		knowledge_base_id TEXT DEFAULT '',
		bot_identity TEXT NOT NULL DEFAULT '',
		session_mode TEXT NOT NULL DEFAULT 'user',
		credentials TEXT NOT NULL DEFAULT '{}',
		created_at DATETIME,
		updated_at DATETIME,
		deleted_at DATETIME
	)`).Error)

	agentStub := &task228IMAgentStub{
		agents: map[string]*types.CustomAgent{
			"agent-1": {ID: "agent-1", TenantID: 10, Name: "Assistant"},
		},
	}
	imSvc := im.NewService(db, nil, nil, nil, agentStub, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	h := NewIMHandler(imSvc)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(10))
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	r.POST("/agents/:id/im-channels", h.CreateIMChannel)
	r.PUT("/im-channels/:id", h.UpdateIMChannel)

	// 1. Create channel (enabled=false so no websocket dials in unit test): response must NOT contain credentials.
	createBody := `{"platform":"feishu","name":"飞书机器人","enabled":false,"credentials":{"app_id":"cli_abc123","app_secret":"super-secret-xyz"}}`
	wCreate := httptest.NewRecorder()
	reqCreate := httptest.NewRequest(http.MethodPost, "/agents/agent-1/im-channels", bytes.NewBufferString(createBody))
	reqCreate.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wCreate, reqCreate)
	require.Equal(t, http.StatusOK, wCreate.Code, wCreate.Body.String())
	assert.NotContains(t, wCreate.Body.String(), "super-secret-xyz", "CreateIMChannel must never echo plaintext credentials")
	assert.NotContains(t, wCreate.Body.String(), `"credentials"`, "CreateIMChannel must return IMChannelSummary")

	var createResp struct {
		Data im.IMChannelSummary `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wCreate.Body.Bytes(), &createResp))
	require.NotEmpty(t, createResp.Data.ID)
	assert.True(t, createResp.Data.CredentialsConfigured)
	channelID := createResp.Data.ID

	// 2. Update with empty credentials `{}` -> stored credentials remain intact!
	wEmpty := httptest.NewRecorder()
	reqEmpty := httptest.NewRequest(http.MethodPut, "/im-channels/"+channelID,
		bytes.NewBufferString(`{"name":"飞书机器人v2","credentials":{}}`))
	reqEmpty.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wEmpty, reqEmpty)
	require.Equal(t, http.StatusOK, wEmpty.Code, wEmpty.Body.String())
	assert.NotContains(t, wEmpty.Body.String(), "super-secret-xyz")
	assert.NotContains(t, wEmpty.Body.String(), `"credentials"`)

	stored, err := imSvc.GetChannelByIDAndTenant(channelID, 10)
	require.NoError(t, err)
	var creds map[string]any
	require.NoError(t, json.Unmarshal(stored.Credentials, &creds))
	assert.Equal(t, "cli_abc123", creds["app_id"])
	assert.Equal(t, "super-secret-xyz", creds["app_secret"])

	// 3. Update with masked `"******"` and empty-string secret overwrite -> secret preserved while app_id updates!
	wMasked := httptest.NewRecorder()
	reqMasked := httptest.NewRequest(http.MethodPut, "/im-channels/"+channelID,
		bytes.NewBufferString(`{"credentials":{"app_id":"cli_updated","app_secret":"******","encrypt_key":""}}`))
	reqMasked.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wMasked, reqMasked)
	require.Equal(t, http.StatusOK, wMasked.Code, wMasked.Body.String())

	stored, err = imSvc.GetChannelByIDAndTenant(channelID, 10)
	require.NoError(t, err)
	creds = nil
	require.NoError(t, json.Unmarshal(stored.Credentials, &creds))
	assert.Equal(t, "cli_updated", creds["app_id"])
	assert.Equal(t, "super-secret-xyz", creds["app_secret"])

	wBlankSecret := httptest.NewRecorder()
	reqBlankSecret := httptest.NewRequest(http.MethodPut, "/im-channels/"+channelID,
		bytes.NewBufferString(`{"credentials":{"app_id":"cli_updated_2","app_secret":""}}`))
	reqBlankSecret.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wBlankSecret, reqBlankSecret)
	require.Equal(t, http.StatusOK, wBlankSecret.Code, wBlankSecret.Body.String())

	stored, err = imSvc.GetChannelByIDAndTenant(channelID, 10)
	require.NoError(t, err)
	creds = nil
	require.NoError(t, json.Unmarshal(stored.Credentials, &creds))
	assert.Equal(t, "cli_updated_2", creds["app_id"])
	assert.Equal(t, "super-secret-xyz", creds["app_secret"], "empty string must not wipe existing secret")

	// 4. Explicit new non-empty secret replaces stored secret and still never echoes in response.
	wRotate := httptest.NewRecorder()
	reqRotate := httptest.NewRequest(http.MethodPut, "/im-channels/"+channelID,
		bytes.NewBufferString(`{"credentials":{"app_secret":"rotated-secret-999"}}`))
	reqRotate.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRotate, reqRotate)
	require.Equal(t, http.StatusOK, wRotate.Code, wRotate.Body.String())
	assert.NotContains(t, wRotate.Body.String(), "rotated-secret-999")
	assert.NotContains(t, wRotate.Body.String(), `"credentials"`)

	stored, err = imSvc.GetChannelByIDAndTenant(channelID, 10)
	require.NoError(t, err)
	creds = nil
	require.NoError(t, json.Unmarshal(stored.Credentials, &creds))
	assert.Equal(t, "cli_updated_2", creds["app_id"])
	assert.Equal(t, "rotated-secret-999", creds["app_secret"])
}

type task228OrgJoinStub struct {
	interfaces.OrgStructureService
	gotDeptID uint64
	gotReason string
	isComp    bool
}

func (s *task228OrgJoinStub) CreateJoinRequest(
	_ context.Context, caller types.Caller, deptTenantID uint64, reason string,
) (*types.DepartmentJoinRequest, error) {
	s.gotDeptID = deptTenantID
	s.gotReason = reason
	return &types.DepartmentJoinRequest{
		ID:           "jr-1",
		UserID:       caller.UserID,
		DeptTenantID: deptTenantID,
		Reason:       reason,
		Status:       string(types.JoinRequestStatusPending),
	}, nil
}

func (s *task228OrgJoinStub) IsCompanyAdmin(_ context.Context, _ string) (bool, error) {
	return s.isComp, nil
}

// X-P0-04: Unassigned user department join request accepts empty/omitted reason without HTTP 400.
func TestTask228_JoinRequestAllowsEmptyReason(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &task228OrgJoinStub{}
	h := NewOrgStructureHandler(stub, nil)

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{UserID: "new-user-1"})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	r.POST("/tenants/join-requests", h.CreateJoinRequest)

	for _, payload := range []string{
		`{"dept_tenant_id":11,"reason":""}`,
		`{"dept_tenant_id":11}`,
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/tenants/join-requests", bytes.NewBufferString(payload))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, "payload=%s body=%s", payload, w.Body.String())
		assert.Equal(t, uint64(11), stub.gotDeptID)
		assert.Equal(t, "", stub.gotReason)
	}
}

type task228KBMyPermServiceStub struct {
	interfaces.KnowledgeBaseService
	byID     map[string]*types.KnowledgeBase
	list     []*types.KnowledgeBase
	writable map[string]bool
}

func (s *task228KBMyPermServiceStub) ListKnowledgeBases(context.Context) ([]*types.KnowledgeBase, error) {
	return s.list, nil
}

func (s *task228KBMyPermServiceStub) GetKnowledgeBaseByIDTrusted(_ context.Context, id string, _ string) (*types.KnowledgeBase, error) {
	if kb, ok := s.byID[id]; ok {
		return kb, nil
	}
	return nil, repository.ErrKnowledgeBaseNotFound
}

func (s *task228KBMyPermServiceStub) FillKnowledgeBaseCounts(context.Context, *types.KnowledgeBase) error {
	return nil
}

func (s *task228KBMyPermServiceStub) CheckOrgReadable(_ context.Context, kbID string, _ uint64) (bool, error) {
	_, ok := s.byID[kbID]
	return ok, nil
}

func (s *task228KBMyPermServiceStub) CheckWritableForKB(_ context.Context, kbID string, _ uint64) (bool, error) {
	if s.writable == nil {
		return true, nil
	}
	return s.writable[kbID], nil
}

// X-P2-01: Both ListKnowledgeBases and GetKnowledgeBase populate my_permission on every KB DTO,
// including same-tenant colleague-shared personal KBs, enterprise company KBs, and grant KBs.
func TestTask228_KBListAndGetAlwaysPopulateMyPermission(t *testing.T) {
	gin.SetMode(gin.TestMode)
	kbs := []*types.KnowledgeBase{
		{ID: "kb-own-personal", Name: "我的个人库", TenantID: 11, CreatorID: "user-a", Hierarchy: types.KBHierarchyPersonal, AccessSource: "personal"},
		{ID: "kb-colleague-personal", Name: "同事分享个人库", TenantID: 11, CreatorID: "user-b", Hierarchy: types.KBHierarchyPersonal, AccessSource: "grant"},
		{ID: "kb-company", Name: "全员制度库", TenantID: 1, CreatorID: "root-admin", Hierarchy: types.KBHierarchyEnterprise, AccessSource: "company"},
		{ID: "kb-borrowed-dept", Name: "借调市场部库", TenantID: 12, CreatorID: "mkt-admin", Hierarchy: types.KBHierarchyDepartment, AccessSource: "grant"},
		{ID: "kb-own-dept-readonly", Name: "本部门库", TenantID: 11, CreatorID: "dept11-admin", Hierarchy: types.KBHierarchyDepartment, AccessSource: "department"},
	}
	byID := make(map[string]*types.KnowledgeBase, len(kbs))
	for _, kb := range kbs {
		byID[kb.ID] = kb
	}
	svc := &task228KBMyPermServiceStub{
		byID: byID,
		list: kbs,
		writable: map[string]bool{
			"kb-own-personal":       true,
			"kb-colleague-personal": false,
			"kb-company":            false,
			"kb-borrowed-dept":      false,
			"kb-own-dept-readonly":  false,
		},
	}
	orgStub := &task228OrgJoinStub{isComp: false}
	enabled := true
	h := &KnowledgeBaseHandler{
		cfg:        &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}},
		service:    svc,
		orgService: orgStub,
	}

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		caller := types.Caller{TenantID: 11, UserID: "user-a", Role: types.TenantRoleContributor}
		ctx := types.WithCaller(c.Request.Context(), caller)
		ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(11))
		ctx = context.WithValue(ctx, types.UserIDContextKey, "user-a")
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleContributor)
		c.Set(types.TenantIDContextKey.String(), uint64(11))
		c.Set(types.UserIDContextKey.String(), "user-a")
		c.Set(types.TenantRoleContextKey.String(), types.TenantRoleContributor)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	r.GET("/knowledge-bases", h.ListKnowledgeBases)
	r.GET("/knowledge-bases/:id", h.GetKnowledgeBase)

	// 1. Check ListKnowledgeBases
	wList := httptest.NewRecorder()
	r.ServeHTTP(wList, httptest.NewRequest(http.MethodGet, "/knowledge-bases", nil))
	require.Equal(t, http.StatusOK, wList.Code, wList.Body.String())

	var listEnv struct {
		Success bool             `json:"success"`
		Data    []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wList.Body.Bytes(), &listEnv))
	require.Len(t, listEnv.Data, 5)
	expectedPerms := map[string]string{
		"kb-own-personal":       "admin",
		"kb-colleague-personal": "viewer",
		"kb-company":            "viewer",
		"kb-borrowed-dept":      "viewer",
		"kb-own-dept-readonly":  "viewer",
	}
	for _, item := range listEnv.Data {
		id := item["id"].(string)
		assert.Equal(t, expectedPerms[id], item["my_permission"], "list my_permission mismatch for %s", id)
	}

	// 2. Check GetKnowledgeBase for every KB (including same-tenant colleague personal KB!)
	for id, wantPerm := range expectedPerms {
		wGet := httptest.NewRecorder()
		r.ServeHTTP(wGet, httptest.NewRequest(http.MethodGet, "/knowledge-bases/"+id, nil))
		require.Equal(t, http.StatusOK, wGet.Code, "id=%s body=%s", id, wGet.Body.String())
		var getEnv struct {
			Success bool           `json:"success"`
			Data    map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(wGet.Body.Bytes(), &getEnv))
		assert.Equal(t, wantPerm, getEnv.Data["my_permission"], "detail my_permission mismatch for %s", id)
	}

	// 3. Positive control: Company Admin sees "admin" on enterprise company KB.
	orgStub.isComp = true
	wComp := httptest.NewRecorder()
	r.ServeHTTP(wComp, httptest.NewRequest(http.MethodGet, "/knowledge-bases/kb-company", nil))
	require.Equal(t, http.StatusOK, wComp.Code)
	var compEnv struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wComp.Body.Bytes(), &compEnv))
	assert.Equal(t, "admin", compEnv.Data["my_permission"])
}

type task228ShareLookupStub struct {
	interfaces.KBShareService
	perm   types.OrgMemberRole
	shared bool
}

func (s *task228ShareLookupStub) CheckTenantKBPermission(
	_ context.Context, _ string, _ uint64, _ types.TenantRole,
) (types.OrgMemberRole, bool, error) {
	return s.perm, s.shared, nil
}

type task228BatchKGServiceStub struct {
	interfaces.KnowledgeService
	docs map[string]*types.Knowledge
}

func (s *task228BatchKGServiceStub) GetKnowledgeBatch(_ context.Context, _ uint64, ids []string) ([]*types.Knowledge, error) {
	out := make([]*types.Knowledge, 0, len(ids))
	for _, id := range ids {
		if d, ok := s.docs[id]; ok {
			out = append(out, d)
		}
	}
	return out, nil
}

func (s *task228BatchKGServiceStub) GetKnowledgeByIDOnly(_ context.Context, id string) (*types.Knowledge, error) {
	return s.docs[id], nil
}

func (s *task228BatchKGServiceStub) MoveKnowledgeToFolder(_ context.Context, _ string, ids []string, _ string) (int64, error) {
	return int64(len(ids)), nil
}

func (s *task228BatchKGServiceStub) RenameKnowledgeFolder(_ context.Context, _ string, _, _ string) (int64, error) {
	return 2, nil
}

func (s *task228BatchKGServiceStub) UpdateKnowledgeTagBatch(_ context.Context, _ string, _ map[string][]string) error {
	return nil
}

func (s *task228BatchKGServiceStub) ListKnowledgeByKnowledgeBaseID(_ context.Context, _ string) ([]*types.Knowledge, error) {
	out := make([]*types.Knowledge, 0, len(s.docs))
	for _, d := range s.docs {
		out = append(out, d)
	}
	return out, nil
}

type task228NoopEnqueuer struct{}

func (task228NoopEnqueuer) Enqueue(_ *asynq.Task, _ ...asynq.Option) (*asynq.TaskInfo, error) {
	return &asynq.TaskInfo{ID: "task-228"}, nil
}

// X-P1-10: Authorized cross-tenant shared editors (Contributor in tenant 2 with OrgRoleEditor share on
// tenant 1's KB) pass requireKBOwnershipOrAdmin across MoveKnowledgeToFolder, RenameKnowledgeFolder,
// UpdateKnowledgeTagBatch, and RebuildKnowledgeBaseIndex, while viewer shares and same-tenant
// non-creators remain blocked with 403.
func TestTask228_CrossTenantSharedEditorBatchKnowledgeOps(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}

	sharedKB := &types.KnowledgeBase{ID: "kb-t1", TenantID: 1, CreatorID: "owner-t1"}
	sameTenantKB := &types.KnowledgeBase{ID: "kb-t2", TenantID: 2, CreatorID: "another-user-t2"}

	kbSvc := &stubKBService{get: func(_ context.Context, id string) (*types.KnowledgeBase, error) {
		switch id {
		case sharedKB.ID:
			return sharedKB, nil
		case sameTenantKB.ID:
			return sameTenantKB, nil
		default:
			return nil, repository.ErrKnowledgeBaseNotFound
		}
	}}
	kgSvc := &task228BatchKGServiceStub{
		docs: map[string]*types.Knowledge{
			"doc-1": {ID: "doc-1", TenantID: 1, KnowledgeBaseID: "kb-t1", ParseStatus: "completed"},
		},
	}
	shareStub := &task228ShareLookupStub{perm: types.OrgRoleEditor, shared: true}
	h := &KnowledgeHandler{
		cfg:            cfg,
		kbService:      kbSvc,
		kgService:      kgSvc,
		kbShareService: shareStub,
		asynqClient:    task228NoopEnqueuer{},
	}

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		caller := types.Caller{TenantID: 2, UserID: "editor-t2", Role: types.TenantRoleContributor}
		ctx := types.WithCaller(c.Request.Context(), caller)
		ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(2))
		ctx = context.WithValue(ctx, types.UserIDContextKey, "editor-t2")
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleContributor)
		c.Set(types.TenantIDContextKey.String(), uint64(2))
		c.Set(types.UserIDContextKey.String(), "editor-t2")
		c.Set(types.TenantRoleContextKey.String(), types.TenantRoleContributor)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})

	kbWriteGuard := middleware.RequireKBAccess(
		middleware.KBIDFromParam("id"), types.OrgRoleEditor, kbSvc, shareStub, nil, cfg, nil,
	)
	r.POST("/knowledge/folder", h.MoveKnowledgeToFolder)
	r.PUT("/knowledge-bases/:id/folders", kbWriteGuard, h.RenameKnowledgeFolder)
	r.PUT("/knowledge/tags", h.UpdateKnowledgeTagBatch)
	r.POST("/knowledge/batch-delete", h.BatchDeleteKnowledge)
	r.POST("/knowledge/batch-reparse", h.BatchReparseKnowledge)
	r.POST("/knowledge-bases/:id/rebuild-index", kbWriteGuard, h.RebuildKnowledgeBaseIndex)

	// 1. MoveKnowledgeToFolder -> 200
	wMove := httptest.NewRecorder()
	reqMove := httptest.NewRequest(http.MethodPost, "/knowledge/folder",
		bytes.NewBufferString(`{"kb_id":"kb-t1","knowledge_ids":["doc-1"],"folder_path":"/guides"}`))
	reqMove.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wMove, reqMove)
	require.Equal(t, http.StatusOK, wMove.Code, wMove.Body.String())

	// 2. RenameKnowledgeFolder (behind KBAccessWrite which rewrites execution TenantID!) -> 200
	wRename := httptest.NewRecorder()
	reqRename := httptest.NewRequest(http.MethodPut, "/knowledge-bases/kb-t1/folders",
		bytes.NewBufferString(`{"from":"/guides","to":"/handbook"}`))
	reqRename.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRename, reqRename)
	require.Equal(t, http.StatusOK, wRename.Code, wRename.Body.String())

	// 3. UpdateKnowledgeTagBatch (both with explicit kb_id and inferred from doc-1) -> 200
	wTags := httptest.NewRecorder()
	reqTags := httptest.NewRequest(http.MethodPut, "/knowledge/tags",
		bytes.NewBufferString(`{"updates":{"doc-1":["tag-a"]}}`))
	reqTags.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wTags, reqTags)
	require.Equal(t, http.StatusOK, wTags.Code, wTags.Body.String())

	// 4. BatchDeleteKnowledge -> 200
	wDel := httptest.NewRecorder()
	reqDel := httptest.NewRequest(http.MethodPost, "/knowledge/batch-delete",
		bytes.NewBufferString(`{"kb_id":"kb-t1","ids":["doc-1"]}`))
	reqDel.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wDel, reqDel)
	require.Equal(t, http.StatusOK, wDel.Code, wDel.Body.String())

	// 5. BatchReparseKnowledge -> 200
	wReparse := httptest.NewRecorder()
	reqReparse := httptest.NewRequest(http.MethodPost, "/knowledge/batch-reparse",
		bytes.NewBufferString(`{"kb_id":"kb-t1","ids":["doc-1"]}`))
	reqReparse.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wReparse, reqReparse)
	require.Equal(t, http.StatusOK, wReparse.Code, wReparse.Body.String())

	// 6. RebuildKnowledgeBaseIndex (behind KBAccessWrite) -> 200
	wRebuild := httptest.NewRecorder()
	r.ServeHTTP(wRebuild, httptest.NewRequest(http.MethodPost, "/knowledge-bases/kb-t1/rebuild-index", nil))
	require.Equal(t, http.StatusOK, wRebuild.Code, wRebuild.Body.String())

	// Negative 1: Same-tenant non-creator Contributor on kb-t2 is still 403!
	wSameTenant := httptest.NewRecorder()
	reqSameTenant := httptest.NewRequest(http.MethodPost, "/knowledge/batch-delete",
		bytes.NewBufferString(`{"kb_id":"kb-t2","ids":["doc-1"]}`))
	reqSameTenant.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wSameTenant, reqSameTenant)
	require.Equal(t, http.StatusForbidden, wSameTenant.Code, wSameTenant.Body.String())

	// Negative 2: Cross-tenant Viewer share is rejected with 403!
	shareStub.perm = types.OrgRoleViewer
	wViewer := httptest.NewRecorder()
	reqViewer := httptest.NewRequest(http.MethodPost, "/knowledge/batch-delete",
		bytes.NewBufferString(`{"kb_id":"kb-t1","ids":["doc-1"]}`))
	reqViewer.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wViewer, reqViewer)
	require.Equal(t, http.StatusForbidden, wViewer.Code, wViewer.Body.String())
}

type task228IMMemberStub struct {
	members map[string]map[uint64]*types.TenantMember
}

func (s *task228IMMemberStub) GetMembership(_ context.Context, userID string, tenantID uint64) (*types.TenantMember, error) {
	if byT, ok := s.members[userID]; ok {
		return byT[tenantID], nil
	}
	return nil, nil
}

// X-P1-02 + X-P1-03: IMDirectorySyncHandler checks IsSystemAdminFromContext BEFORE caller.Role
// or tenant.ParentID, and allows Company Admins (active root Owner/Admin) when viewing from a child dept.
func TestTask228_IMDirectorySyncSystemAdminAndRootAdminInChildDept(t *testing.T) {
	gin.SetMode(gin.TestMode)
	status := &imSyncStatusStub{items: []service.IMDirectorySyncStatus{
		{Provider: service.IMProviderDingTalk, Configured: true},
	}}
	h := NewIMDirectorySyncHandler(status, &imSyncTriggerStub{}, imSyncTenants()).
		WithMemberReader(&task228IMMemberStub{
			members: map[string]map[uint64]*types.TenantMember{
				"company-root-admin": {
					1: {UserID: "company-root-admin", TenantID: 1, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
				},
			},
		})

	runReq := func(caller types.Caller, sysAdmin bool, path string) *httptest.ResponseRecorder {
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.Use(func(c *gin.Context) {
			ctx := types.WithCaller(c.Request.Context(), caller)
			if sysAdmin {
				ctx = context.WithValue(ctx, types.SystemAdminContextKey, true)
			}
			c.Request = c.Request.WithContext(ctx)
			c.Next()
		})
		r.GET("/api/v1/tenants/:id/im-sync/status", h.GetStatus)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}

	// 1. SystemAdmin with Role=Viewer on child department 11 -> 200 OK
	wSys := runReq(types.Caller{TenantID: 11, UserID: "sysadmin", Role: types.TenantRoleViewer}, true, "/api/v1/tenants/11/im-sync/status")
	require.Equal(t, http.StatusOK, wSys.Code, wSys.Body.String())

	// 2. Company root admin switched to child department 11 (Role=Viewer in dept 11) -> 200 OK
	wComp := runReq(types.Caller{TenantID: 11, UserID: "company-root-admin", Role: types.TenantRoleViewer}, false, "/api/v1/tenants/11/im-sync/status")
	require.Equal(t, http.StatusOK, wComp.Code, wComp.Body.String())

	// 3. Negative: Department-only admin on child department 11 -> 403 Forbidden
	wDept := runReq(types.Caller{TenantID: 11, UserID: "dept-only-admin", Role: types.TenantRoleAdmin}, false, "/api/v1/tenants/11/im-sync/status")
	require.Equal(t, http.StatusForbidden, wDept.Code, wDept.Body.String())
}

// X-P1-11: WikiPortalHandler maps ErrPortalUnauthorized to HTTP 401 while keeping ErrPortalForbidden as 403.
func TestTask228_WikiPortalHandlerMapsUnauthorizedTo401(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.WikiPortal{}, &types.KnowledgeBase{}, &types.Tenant{}, &types.WikiPage{}))

	rootID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "总部", Status: "active"}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 11, Name: "研发部", ParentID: &rootID, Status: "active"}).Error)
	require.NoError(t, db.Create(&types.KnowledgeBase{
		ID: "kb-dept11", TenantID: 11, Name: "研发知识库", Type: types.KnowledgeBaseTypeWiki, Hierarchy: types.KBHierarchyDepartment,
	}).Error)
	require.NoError(t, db.Create(&types.WikiPortal{
		ID: "p-1", KBID: "kb-dept11", TenantID: 11, Slug: "rd-handbook",
		Title: "研发手册", AccessMode: types.PortalAccessDepartment, Status: types.PortalStatusPublished,
	}).Error)
	require.NoError(t, db.Create(&types.WikiPage{
		ID: "wp-1", TenantID: 11, KnowledgeBaseID: "kb-dept11", Slug: "intro",
		Title: "简介", Summary: "导读 [c001]", Content: "正文内容 [c001, c002]", PageType: "index",
	}).Error)

	portalSvc := service.NewWikiPortalServiceForContainer(
		repository.NewWikiPortalRepository(db),
		repository.NewWikiPageRepository(db),
		repository.NewKnowledgeBaseRepository(db),
		repository.NewTenantRepository(db),
		nil,
	)
	h := NewWikiPortalHandler(portalSvc)

	// Anonymous request -> 401 Unauthorized
	rAnon := gin.New()
	rAnon.Use(middleware.ErrorHandler())
	rAnon.GET("/portal/:slug", h.PublicPortalMeta)
	wAnon := httptest.NewRecorder()
	rAnon.ServeHTTP(wAnon, httptest.NewRequest(http.MethodGet, "/portal/rd-handbook", nil))
	require.Equal(t, http.StatusUnauthorized, wAnon.Code, wAnon.Body.String())

	// Authenticated outsider -> 403 Forbidden
	rOut := gin.New()
	rOut.Use(middleware.ErrorHandler())
	rOut.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: 12, UserID: "outsider", Role: types.TenantRoleViewer})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	rOut.GET("/portal/:slug", h.PublicPortalMeta)
	wOut := httptest.NewRecorder()
	rOut.ServeHTTP(wOut, httptest.NewRequest(http.MethodGet, "/portal/rd-handbook", nil))
	require.Equal(t, http.StatusForbidden, wOut.Code, wOut.Body.String())

	// Authenticated department member -> 200 OK & [c001] stripped from page response
	rMem := gin.New()
	rMem.Use(middleware.ErrorHandler())
	rMem.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: 11, UserID: "member-11", Role: types.TenantRoleViewer})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	rMem.GET("/portal/:slug/pages/*page_slug", h.PublicPortalPage)
	wPage := httptest.NewRecorder()
	rMem.ServeHTTP(wPage, httptest.NewRequest(http.MethodGet, "/portal/rd-handbook/pages/intro", nil))
	require.Equal(t, http.StatusOK, wPage.Code, wPage.Body.String())
	assert.NotContains(t, wPage.Body.String(), "[c001")
	assert.Contains(t, wPage.Body.String(), `"kb_id":"kb-dept11"`)
}
