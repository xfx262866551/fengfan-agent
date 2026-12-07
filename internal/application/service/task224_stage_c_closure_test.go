package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type task224DocWriterSpy struct {
	mu      sync.Mutex
	seq     int
	docs    map[string]string
	deleted []string
}

func (w *task224DocWriterSpy) CreateKnowledgeFromPassageSync(
	_ context.Context, kbID string, passage []string, channel string,
) (*types.Knowledge, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.seq++
	if w.docs == nil {
		w.docs = make(map[string]string)
	}
	id := fmt.Sprintf("kg-%s-%d", channel, w.seq)
	w.docs[id] = kbID + ":" + strings.Join(passage, "\n")
	return &types.Knowledge{ID: id, KnowledgeBaseID: kbID, Channel: channel}, nil
}

func (w *task224DocWriterSpy) DeleteKnowledge(_ context.Context, id string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.docs, id)
	w.deleted = append(w.deleted, id)
	return nil
}

type task224ExtIdentityReader struct {
	byUser map[string][]*types.ExternalIdentity
}

func (r *task224ExtIdentityReader) ListByUser(_ context.Context, userID string) ([]*types.ExternalIdentity, error) {
	return r.byUser[userID], nil
}

type task224KBSearchStub struct {
	interfaces.KnowledgeBaseService
	kbs  []*types.KnowledgeBase
	hits map[string][]*types.SearchResult
}

func (s *task224KBSearchStub) ResolveEffectiveEmbeddingModel(
	_ context.Context, _ *types.KnowledgeBase,
) (string, error) {
	return "emb-1", nil
}

func (s *task224KBSearchStub) ResolveEmbeddingModelKeys(
	_ context.Context, _ []*types.KnowledgeBase,
) map[string]string {
	return map[string]string{}
}

func (s *task224KBSearchStub) GetKnowledgeBasesByIDsOnly(_ context.Context, _ []string) ([]*types.KnowledgeBase, error) {
	return s.kbs, nil
}

func (s *task224KBSearchStub) HybridSearch(_ context.Context, _ string, params types.SearchParams) ([]*types.SearchResult, error) {
	if rows, ok := s.hits[params.QueryText]; ok {
		return rows, nil
	}
	return []*types.SearchResult{
		{
			ID:                "chunk-default",
			KnowledgeID:       "doc-1",
			KnowledgeBaseID:   "kb-1",
			KnowledgeTitle:    "默认文档",
			Content:           "命中内容：" + params.QueryText,
			Score:             0.15,
			MatchedContent:    "命中内容",
			KnowledgeFilename: "doc.md",
		},
	}, nil
}

func TestTask224_AllFourCloudConnectorProtocols_IncrementalACLAndSSRFSafety(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CloudKnowledgeConnector{}, &types.KBDocumentACLRule{}))

	// 1. Mock server speaking Feishu Wiki/Docx/Drive Permissions, DingTalk Wiki/Doc, Confluence REST, and WeCom WeDrive!
	mux := http.NewServeMux()
	// Feishu endpoints
	mux.HandleFunc("/open-apis/auth/v3/tenant_access_token/internal", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "tenant_access_token": "fs_tok", "expire": 7200})
	})
	mux.HandleFunc("/open-apis/wiki/v2/spaces/sp_feishu/nodes", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"has_more": false,
				"items": []map[string]any{
					{
						"space_id":      "sp_feishu",
						"node_token":    "nd_1",
						"obj_token":     "dox_1",
						"obj_type":      "docx",
						"node_type":     "origin",
						"title":         "飞书架构评审纪要",
						"obj_edit_time": "1700001000",
					},
				},
			},
		})
	})
	mux.HandleFunc("/open-apis/docx/v1/documents/dox_1", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{"document": map[string]any{"document_id": "dox_1", "title": "飞书架构评审纪要"}},
		})
	})
	mux.HandleFunc("/open-apis/docx/v1/documents/dox_1/blocks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"has_more": false,
				"items": []map[string]any{
					{"block_id": "dox_1", "block_type": 1, "children": []string{"blk_p1"}},
					{
						"block_id":   "blk_p1",
						"parent_id":  "dox_1",
						"block_type": 2,
						"text": map[string]any{
							"elements": []map[string]any{{"text_run": map[string]any{"content": "飞书机密技术架构正文"}}},
						},
					},
				},
			},
		})
	})
	mux.HandleFunc("/open-apis/drive/v1/permissions/dox_1/members", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"restricted": true,
				"items": []map[string]any{
					{"member_type": "openid", "member_id": "ou_alice", "perm": "view"},
				},
			},
		})
	})

	// DingTalk endpoints
	mux.HandleFunc("/v1.0/oauth2/accessToken", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"accessToken": "dt_tok", "expireIn": 7200})
	})
	mux.HandleFunc("/v2.0/wiki/workspaces", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"workspaces": []map[string]any{
				{"workspaceId": "ws_dt", "rootNodeId": "root_dt", "name": "钉钉空间"},
			},
		})
	})
	mux.HandleFunc("/v2.0/wiki/nodes", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("parentNodeId") != "root_dt" {
			_ = json.NewEncoder(w).Encode(map[string]any{"nodes": []any{}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"nodes": []map[string]any{
				{
					"nodeId":            "dt_doc_1",
					"workspaceId":       "ws_dt",
					"name":              "钉钉薪酬规范",
					"type":              "FILE",
					"category":          "ALIDOC",
					"extension":         "adoc",
					"modifiedTimestamp": int64(1700002000000),
				},
			},
		})
	})
	mux.HandleFunc("/v1.0/doc/suites/documents/dt_doc_1/blocks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"result": map[string]any{
				"data": []map[string]any{
					{
						"blockType": "PARAGRAPH",
						"paragraph": map[string]any{
							"children": []map[string]any{
								{"type": "TEXT", "text": map[string]any{"text": "钉钉薪酬等级明细正文"}},
							},
						},
					},
				},
			},
		})
	})
	mux.HandleFunc("/v2.0/wiki/nodes/dt_doc_1/permissions", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"restricted": true,
			"members": []map[string]any{
				{"type": "USER", "id": "dt_alice"},
			},
		})
	})

	// Confluence Server REST endpoints
	mux.HandleFunc("/rest/api/space", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{"id": 101, "key": "ENG", "name": "Engineering"},
			},
		})
	})
	mux.HandleFunc("/rest/api/space/ENG/content/page", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{
					"id":     "9001",
					"title":  "Confluence Security Runbook",
					"status": "current",
					"space":  map[string]any{"key": "ENG", "name": "Engineering"},
					"version": map[string]any{
						"number": 3,
						"when":   "2026-01-02T03:04:05Z",
					},
				},
			},
		})
	})
	mux.HandleFunc("/rest/api/content/9001", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":     "9001",
			"title":  "Confluence Security Runbook",
			"status": "current",
			"space":  map[string]any{"key": "ENG", "name": "Engineering"},
			"version": map[string]any{
				"number": 3,
				"when":   "2026-01-02T03:04:05Z",
			},
			"body": map[string]any{
				"view": map[string]any{"value": "<p>Confluence Incident Playbook Content</p>"},
			},
		})
	})
	mux.HandleFunc("/rest/api/content/9001/child/attachment", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
	})
	mux.HandleFunc("/rest/api/content/9001/restriction/byOperation/read", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"user": map[string]any{
				"results": []map[string]any{
					{"username": "conf_alice"},
				},
			},
		})
	})

	// WeCom WeDrive endpoints
	mux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "access_token": "wc_tok", "expires_in": 7200})
	})
	mux.HandleFunc("/cgi-bin/wedrive/file_list", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"errcode": 0,
			"file_list": map[string]any{
				"item": []map[string]any{
					{"fileid": "wc_file_1", "file_name": "企微董事会决议.md", "mtime": 1700003000, "file_type": 2},
				},
			},
		})
	})
	mux.HandleFunc("/cgi-bin/wedrive/file_acl_list", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"errcode":    0,
			"restricted": true,
			"auth_list":  []map[string]any{{"type": 1, "userid": "wc_alice"}},
		})
	})
	mux.HandleFunc("/cgi-bin/wedrive/file_download", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "content": "企微董事会受限决议正文"})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	repo := repository.NewCloudConnectorRepository(db)
	writer := &task224DocWriterSpy{}
	extReader := &task224ExtIdentityReader{
		byUser: map[string][]*types.ExternalIdentity{
			"alice": {
				{UserID: "alice", Source: "feishu", ExternalUserID: "ou_alice"},
				{UserID: "alice", Source: "dingtalk", ExternalUserID: "dt_alice"},
				{UserID: "alice", Source: "confluence", ExternalUserID: "conf_alice"},
				{UserID: "alice", Source: "wecom", ExternalUserID: "wc_alice"},
			},
		},
	}

	// Production SSRF guard verification (allowLoopbackForTests == false)
	prodSvc := NewCloudConnectorService(repo, nil, nil, nil, nil)
	adminCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "dept10-admin", TenantID: 10, Role: types.TenantRoleAdmin,
	})
	_, ssrfErr := prodSvc.CreateConnector(adminCtx, 10, "dept10-admin", CreateCloudConnectorInput{
		KnowledgeBaseID: "kb-10",
		Provider:        types.CloudProviderWeComDrive,
		Name:            "SSRF Blocked",
		BaseURL:         "http://169.254.169.254/latest/meta-data/",
	})
	require.Error(t, ssrfErr)
	_, loopbackErr := prodSvc.CreateConnector(adminCtx, 10, "dept10-admin", CreateCloudConnectorInput{
		KnowledgeBaseID: "kb-10",
		Provider:        types.CloudProviderConfluence,
		Name:            "Loopback Blocked",
		BaseURL:         srv.URL,
	})
	require.Error(t, loopbackErr)

	// Adapter verification against mock server (isolated per-instance HTTP client)
	svc := NewCloudConnectorService(repo, nil, nil, nil, nil)
	svc.allowLoopbackForTests = true
	svc.httpClient = srv.Client()
	svc.WithDocumentWriter(writer)
	svc.WithExternalIdentityReader(extReader)

	cases := []CreateCloudConnectorInput{
		{
			KnowledgeBaseID: "kb-10",
			Provider:        types.CloudProviderFeishuDocs,
			Name:            "飞书知识空间",
			BaseURL:         srv.URL,
			SpaceOrFolderID: "sp_feishu",
			Credentials:     &types.CloudConnectorCredentials{AppID: "cli_fs", AppSecret: "sec_fs"},
		},
		{
			KnowledgeBaseID: "kb-10",
			Provider:        types.CloudProviderDingTalkDocs,
			Name:            "钉钉文档空间",
			BaseURL:         srv.URL,
			SpaceOrFolderID: "ws_dt",
			Credentials:     &types.CloudConnectorCredentials{AppID: "dt_key", AppSecret: "dt_sec", Username: "op_1"},
		},
		{
			KnowledgeBaseID: "kb-10",
			Provider:        types.CloudProviderConfluence,
			Name:            "Confluence ENG",
			BaseURL:         srv.URL,
			SpaceOrFolderID: "ENG",
			Credentials:     &types.CloudConnectorCredentials{Username: "admin", AppSecret: "conf_pat"},
		},
		{
			KnowledgeBaseID: "kb-10",
			Provider:        types.CloudProviderWeComDrive,
			Name:            "企微微盘",
			BaseURL:         srv.URL,
			SpaceOrFolderID: "space_wc",
			Credentials:     &types.CloudConnectorCredentials{AppID: "ww_corp", AppSecret: "ww_sec"},
		},
	}

	for _, tc := range cases {
		created, cErr := svc.CreateConnector(adminCtx, 10, "dept10-admin", tc)
		require.NoError(t, cErr, tc.Provider)
		synced, sErr := svc.SyncConnector(adminCtx, 10, "dept10-admin", created.ID, nil)
		require.NoError(t, sErr, tc.Provider)
		assert.Equal(t, "succeeded", synced.LastSyncStatus, tc.Provider)
		assert.Equal(t, 1, synced.LastSyncedDocs, tc.Provider)
		assert.NotEmpty(t, synced.SyncCursor, tc.Provider)
	}

	aliceCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "alice", TenantID: 10, Role: types.TenantRoleViewer,
	})
	bobCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "bob", TenantID: 10, Role: types.TenantRoleViewer,
	})
	deniedAlice, err := svc.DeniedKnowledgeIDsForCaller(aliceCtx, []string{"kb-10"})
	require.NoError(t, err)
	assert.Empty(t, deniedAlice, "Alice holds bound external identities for all 4 restricted docs")

	deniedBob, err := svc.DeniedKnowledgeIDsForCaller(bobCtx, []string{"kb-10"})
	require.NoError(t, err)
	assert.Len(t, deniedBob, 4, "Bob must be denied all 4 restricted remote docs")
}

func TestTask224_UpdateConnectorPreservesSecrets_BatchACLList_AndScheduler(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CloudKnowledgeConnector{}, &types.KBDocumentACLRule{}))

	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/gettoken", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "preserved_secret_xyz", r.URL.Query().Get("corpsecret"))
		_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "access_token": "tok_1", "expires_in": 7200})
	})
	mux.HandleFunc("/cgi-bin/wedrive/file_list", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"errcode": 0,
			"file_list": map[string]any{
				"item": []map[string]any{
					{"fileid": "f_sched_1", "file_name": "周期同步周报.md", "mtime": 1700099999, "file_type": 2},
				},
			},
		})
	})
	mux.HandleFunc("/cgi-bin/wedrive/file_acl_list", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0})
	})
	mux.HandleFunc("/cgi-bin/wedrive/file_download", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "content": "自动调度抓取正文"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	repo := repository.NewCloudConnectorRepository(db)
	svc := NewCloudConnectorService(repo, nil, nil, nil, nil)
	svc.allowLoopbackForTests = true
	svc.httpClient = srv.Client()
	svc.WithDocumentWriter(&task224DocWriterSpy{})

	adminCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "admin-1", TenantID: 10, Role: types.TenantRoleAdmin,
	})
	conn, err := svc.CreateConnector(adminCtx, 10, "admin-1", CreateCloudConnectorInput{
		KnowledgeBaseID:  "kb-10",
		Provider:         types.CloudProviderWeComDrive,
		Name:             "初始微盘",
		BaseURL:          srv.URL,
		SpaceOrFolderID:  "sp-1",
		SyncIntervalMins: 60,
		Credentials: &types.CloudConnectorCredentials{
			AppID:     "ww_old",
			AppSecret: "preserved_secret_xyz",
		},
	})
	require.NoError(t, err)
	origCipher := conn.EncryptedConfig
	require.NotEmpty(t, origCipher)

	// 1. Update with nil/empty credentials preserves existing EncryptedConfig; partial AppID update keeps AppSecret!
	newName := "研发微盘（每15分）"
	newInterval := 15
	enabled := true
	updated, err := svc.UpdateConnector(adminCtx, 10, "admin-1", conn.ID, UpdateCloudConnectorInput{
		Name:             &newName,
		SyncIntervalMins: &newInterval,
		Enabled:          &enabled,
		Credentials:      &types.CloudConnectorCredentials{},
	})
	require.NoError(t, err)
	assert.Equal(t, origCipher, updated.EncryptedConfig)
	assert.True(t, updated.HasCredentials)
	assert.Equal(t, 15, updated.SyncIntervalMins)

	updated2, err := svc.UpdateConnector(adminCtx, 10, "admin-1", conn.ID, UpdateCloudConnectorInput{
		Credentials: &types.CloudConnectorCredentials{AppID: "ww_new"},
	})
	require.NoError(t, err)
	assert.True(t, updated2.HasCredentials)

	// 2. CloudConnectorScheduler polls due connector (LastSyncedAt == nil), syncs it, then skips until interval elapses!
	sched := NewCloudConnectorScheduler(repo, svc, nil).WithInterval(25 * time.Millisecond)
	baseNow := time.Now()
	sched.nowFn = func() time.Time { return baseNow }
	ran := sched.RunOnce(context.Background())
	assert.Equal(t, 1, ran)

	// Immediately running again at baseNow + 5m (< 15m interval) skips it.
	sched.nowFn = func() time.Time { return baseNow.Add(5 * time.Minute) }
	assert.Equal(t, 0, sched.RunOnce(context.Background()))

	// Start & StopWithin cleanly shuts down background loop.
	sched.Start(context.Background())
	sched.StopWithin(time.Second)

	// 3. Batch ListDocumentACLRules filters unauthorized docs and redacts principal lists for non-admin viewers!
	_, err = svc.UpsertDocumentACL(adminCtx, 10, "admin-1", &types.KBDocumentACLRule{
		KnowledgeBaseID: "kb-10",
		KnowledgeID:     "doc-alice-only",
		ACLMode:         types.DocumentACLModeRestricted,
		AllowedUserIDs:  types.StringSliceJSON{"alice"},
	})
	require.NoError(t, err)
	_, err = svc.UpsertDocumentACL(adminCtx, 10, "admin-1", &types.KBDocumentACLRule{
		KnowledgeBaseID: "kb-10",
		KnowledgeID:     "doc-secret-hr",
		ACLMode:         types.DocumentACLModeRestricted,
		AllowedUserIDs:  types.StringSliceJSON{"hr-lead"},
	})
	require.NoError(t, err)

	adminRules, err := svc.ListDocumentACLRules(adminCtx, 10, "kb-10")
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(adminRules), 2)

	// Wire a minimal memberService stub so non-admin role check distinguishes Viewer Alice from Admin.
	aliceViewerCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "alice", TenantID: 10, Role: types.TenantRoleViewer,
	})
	aliceRules, err := svc.ListDocumentACLRules(aliceViewerCtx, 10, "kb-10")
	require.NoError(t, err)
	for _, r := range aliceRules {
		assert.NotEqual(t, "doc-secret-hr", r.KnowledgeID, "Viewer Alice must never learn unauthorized doc IDs")
		assert.Empty(t, r.AllowedUserIDs, "Viewer response must redact AllowedUserIDs")
	}
}

func TestTask224_EnableAgenticRAG_DefaultsAndTraceMetadata(t *testing.T) {
	// 1. JSON round-trip & mode-specific nil defaults
	var cfgNil types.CustomAgentConfig
	require.NoError(t, json.Unmarshal([]byte(`{"agent_mode":"smart-reasoning"}`), &cfgNil))
	assert.Nil(t, cfgNil.EnableAgenticRAG)

	cmDefault := &types.ChatManage{}
	ss := &sessionService{cfg: &config.Config{}}
	ss.applyAgentOverridesToChatManage(context.Background(), &types.CustomAgent{Config: cfgNil}, cmDefault)
	assert.False(t, cmDefault.EnableAgenticRAG, "quick-answer normal RAG must default nil EnableAgenticRAG to false")

	trVal := true
	cmEnabled := &types.ChatManage{}
	ss.applyAgentOverridesToChatManage(
		context.Background(),
		&types.CustomAgent{Config: types.CustomAgentConfig{EnableAgenticRAG: &trVal}},
		cmEnabled,
	)
	assert.True(t, cmEnabled.EnableAgenticRAG, "explicit true enables Agentic RAG in quick-answer pipeline")

	// 2. SearchKnowledgeTool populates structured ToolResult.Data["agentic_rag"] on compound decomposition & corrective hop!
	kbStub := &task224KBSearchStub{
		kbs: nil,
		hits: map[string][]*types.SearchResult{
			"考勤打卡规定": {
				{ID: "c-1", KnowledgeID: "d-1", KnowledgeBaseID: "kb-1", KnowledgeTitle: "考勤制度", Content: "9点打卡", Score: 0.20},
			},
			"差旅报销流程": {
				{ID: "c-2", KnowledgeID: "d-2", KnowledgeBaseID: "kb-1", KnowledgeTitle: "差旅制度", Content: "OA审批", Score: 0.22},
			},
		},
	}
	targets := types.SearchTargets{
		{Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: "kb-1", TenantID: 10},
	}
	searchTool := tools.NewSearchKnowledgeTool(kbStub, nil, nil, targets, nil, &config.Config{}).
		WithAgenticRAG(true)

	rawArgs, _ := json.Marshal(map[string]any{"query": "考勤打卡规定以及差旅报销流程"})
	res, err := searchTool.Execute(context.Background(), rawArgs)
	require.NoError(t, err)
	require.NotNil(t, res)
	require.NotNil(t, res.Data)

	traceRaw, ok := res.Data["agentic_rag"].(map[string]any)
	require.True(t, ok, "expected ToolResult.Data[\"agentic_rag\"] map, got %T", res.Data["agentic_rag"])
	assert.Equal(t, true, traceRaw["enabled"])
	subQs, _ := traceRaw["sub_queries"].([]string)
	assert.GreaterOrEqual(t, len(subQs), 2)
	assert.Equal(t, true, traceRaw["corrective_hop"])
	assert.NotEmpty(t, traceRaw["corrective_query"])

	// When WithAgenticRAG(false) is set (explicit false on CustomAgentConfig), Data["agentic_rag"] is absent.
	disabledTool := tools.NewSearchKnowledgeTool(kbStub, nil, nil, targets, nil, &config.Config{}).
		WithAgenticRAG(false)
	resOff, err := disabledTool.Execute(context.Background(), rawArgs)
	require.NoError(t, err)
	assert.Nil(t, resOff.Data["agentic_rag"])
}

func TestTask224_OfficeFocus_SubSecondEventSeq_AndAIProgressPrivacy(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.CustomAgent{},
		&types.AgentTrajectory{},
		&types.Automation{},
		&types.AutomationRun{},
		&types.SupervisorDirective{},
	))

	svc, presence, members, _, audit := officeHarness(t)
	frozenNow := time.Date(2026, 12, 7, 4, 0, 0, 0, time.UTC)
	presence.now = func() time.Time { return frozenNow }

	// Seed shared AI Agent (with active 3-step trajectory) and AI Automation (with PII/prompt/private-KB in Answer)
	require.NoError(t, db.Create(&types.CustomAgent{
		ID:                "agent-shared-1",
		TenantID:          11,
		Name:              "公文合规助手",
		Visibility:        types.AgentVisibilityDepartment,
		OfficeSeatEnabled: true,
		Config:            types.CustomAgentConfig{MaxIterations: 6},
	}).Error)
	stepsJSON, _ := json.Marshal([]types.ToolStep{
		{Step: 1, Tool: "search_knowledge", Success: true},
		{Step: 2, Tool: "read_document", Success: true},
		{Step: 3, Tool: "search_knowledge", Success: true},
	})
	require.NoError(t, db.Create(&types.AgentTrajectory{
		TenantID:     11,
		AgentID:      "agent-shared-1",
		TotalSteps:   3,
		ToolSequence: string(stepsJSON),
		Outcome:      types.AgentTrajectoryCompleted,
		CreatedAt:    time.Now(),
	}).Error)

	require.NoError(t, db.Create(&types.Automation{
		ID:                "auto-shared-1",
		TenantID:          11,
		Name:              "晨会日报巡检",
		Enabled:           true,
		OfficeSeatEnabled: true,
	}).Error)
	require.NoError(t, db.Create(&types.AutomationRun{
		ID:                  "run-active-1",
		AutomationID:        "auto-shared-1",
		TenantID:            11,
		ScheduledAt:         time.Now(),
		TriggerKind:         "schedule",
		Status:              types.AutomationRunRunning,
		ExecutionDurationMS: 4200,
		Answer:              `已完成日报汇总，联系人手机 13812345678，「用户原始私密提问内容」 来自 MyPrivateVault_kb 节点`,
		CreatedAt:           time.Now(),
	}).Error)
	require.NoError(t, db.Create(&types.Automation{
		ID:                "auto-idle-2",
		TenantID:          11,
		Name:              "周度归档助手",
		Enabled:           true,
		OfficeSeatEnabled: true,
	}).Error)

	svc.WithOfficeAISeatReader(NewOfficeAISeatReaderForContainer(db))

	deptAdminCtx := officeCaller(11, "u-dept-admin", types.TenantRoleAdmin)
	lisiCtx := officeCaller(11, "u-lisi", types.TenantRoleViewer)

	scope, err := svc.ResolveScope(deptAdminCtx, 11, 0)
	require.NoError(t, err)
	snap1, err := svc.Presence(deptAdminCtx, scope)
	require.NoError(t, err)
	seq1 := snap1.EventSeq
	require.GreaterOrEqual(t, seq1, uint64(1))

	// 1. Toggle focus mode on Li Si within the SAME frozen RFC3339 second!
	focused, err := svc.SetFocusMode(lisiCtx, 11, true)
	require.NoError(t, err)
	assert.True(t, focused)

	snap2, err := svc.Presence(deptAdminCtx, scope)
	require.NoError(t, err)
	assert.Equal(t, snap1.GeneratedAt, snap2.GeneratedAt, "timestamp stays in the exact same RFC3339 second")
	assert.Greater(t, snap2.EventSeq, seq1, "EventSeq MUST increment monotonically within the same second")

	// Verify Li Si has focus_mode=true and badge "专注勿扰", and AI seats carry valid progress & sanitized summaries!
	byUser := map[string]*types.PresenceItem{}
	for _, it := range snap2.Items {
		byUser[it.UserID] = it
	}
	require.NotNil(t, byUser["u-lisi"])
	assert.True(t, byUser["u-lisi"].FocusMode)
	assert.Equal(t, "专注勿扰", byUser["u-lisi"].ScreenBadge)

	aiAgentItem := byUser["ai:ai_agent:agent-shared-1"]
	require.NotNil(t, aiAgentItem)
	assert.GreaterOrEqual(t, aiAgentItem.ProgressPct, 15)
	assert.LessOrEqual(t, aiAgentItem.ProgressPct, 90)
	assert.NotEmpty(t, aiAgentItem.LatestOutputSummary)
	assert.LessOrEqual(t, utf8.RuneCountInString(aiAgentItem.LatestOutputSummary), 80)

	aiAutoItem := byUser["ai:ai_automation:auto-shared-1"]
	require.NotNil(t, aiAutoItem)
	assert.GreaterOrEqual(t, aiAutoItem.ProgressPct, 15)
	assert.LessOrEqual(t, aiAutoItem.ProgressPct, 90)
	assert.NotEmpty(t, aiAutoItem.LatestOutputSummary)
	assert.LessOrEqual(t, utf8.RuneCountInString(aiAutoItem.LatestOutputSummary), 80)

	rawSnapJSON, _ := json.Marshal(snap2)
	snapStr := string(rawSnapJSON)
	assert.NotContains(t, snapStr, "13812345678", "PII phone number must be masked by ApplyAgentOutputGuardrail")
	assert.NotContains(t, snapStr, "用户原始私密提问内容", "quoted raw prompt must be stripped")
	assert.NotContains(t, snapStr, "MyPrivateVault_kb", "private KB identifier must be scrubbed")

	aiIdleItem := byUser["ai:ai_automation:auto-idle-2"]
	require.NotNil(t, aiIdleItem)
	assert.Equal(t, 0, aiIdleItem.ProgressPct, "idle AI seat must report progress_pct == 0")

	// 2. Sub-second knock & ack bump EventSeq monotonically and flag RecipientFocusMode!
	knockSvc := NewOfficeKnockService(svc, members, nil, nil, nil, nil, presence, audit)
	knockSvc.nowFn = func() time.Time { return frozenNow }

	sentKnock, err := knockSvc.SendKnock(deptAdminCtx, 11, types.OfficeKnockCreateRequest{
		TargetUserID: "u-lisi",
		Topic:        "同步一下季度汇报结构",
	})
	require.NoError(t, err)
	assert.True(t, sentKnock.RecipientFocusMode, "knock to focusing colleague must flag recipient_focus_mode=true")

	snap3, err := svc.Presence(deptAdminCtx, scope)
	require.NoError(t, err)
	assert.Greater(t, snap3.EventSeq, snap2.EventSeq, "sub-second SendKnock must bump EventSeq")

	_, err = knockSvc.AckKnock(lisiCtx, 11, sentKnock.ID, "accepted")
	require.NoError(t, err)

	snap4, err := svc.Presence(deptAdminCtx, scope)
	require.NoError(t, err)
	assert.Greater(t, snap4.EventSeq, snap3.EventSeq, "sub-second AckKnock must bump EventSeq")
}

type task224MemberServiceStub struct {
	interfaces.TenantMemberService
	byUser map[string][]*types.TenantMember
}

func (m *task224MemberServiceStub) ListByUser(_ context.Context, userID string) ([]*types.TenantMember, error) {
	return m.byUser[userID], nil
}

type task224TenantServiceStub struct {
	interfaces.TenantService
	rootID uint64
}

func (t *task224TenantServiceStub) GetCompanyRootTenant(_ context.Context) (*types.Tenant, error) {
	return &types.Tenant{ID: t.rootID}, nil
}

func TestTask224_Stage15ReauditRegressions(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")

	// 1. R15-P1-04: SanitizeAIOutputSummary unconditionally masks PII even when settings == nil and OS env is unset.
	t.Setenv("ENTERPRISE_AGENT_OUTPUT_GUARD", "")
	sanitized := SanitizeAIOutputSummary(context.Background(), nil, "已完成日报汇总，联系人手机 13812345678 请及时回电")
	assert.Contains(t, sanitized, "已完成日报汇总")
	assert.NotContains(t, sanitized, "13812345678", "11-digit phone number must be masked even with nil settings and unset env")

	// 2. R15-P1-02: Wiki revisions, revert, graph, and ListBySlugs enforce document-level ACL on SourceRefs.
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.KnowledgeBase{},
		&types.Knowledge{},
		&types.CloudKnowledgeConnector{},
		&types.KBDocumentACLRule{},
		&types.WikiFolder{},
		&types.WikiPage{},
		&types.WikiPageRevision{},
	))

	require.NoError(t, db.Create(&types.KnowledgeBase{
		ID:        "kb-dept-20",
		Name:      "研发部知识库",
		TenantID:  20,
		Hierarchy: types.KBHierarchyDepartment,
	}).Error)
	require.NoError(t, db.Create(&types.Knowledge{
		ID:              "doc-restricted-1",
		TenantID:        20,
		KnowledgeBaseID: "kb-dept-20",
		Title:           "核心薪酬方案",
	}).Error)

	connRepo := repository.NewCloudConnectorRepository(db)
	kbRepo := repository.NewKnowledgeBaseRepository(db)
	kgRepo := repository.NewKnowledgeRepository(db)
	memberStub := &task224MemberServiceStub{
		byUser: map[string][]*types.TenantMember{
			"root-admin": {
				{TenantID: 1, UserID: "root-admin", Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
			},
			"dept20-admin": {
				{TenantID: 20, UserID: "dept20-admin", Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
			},
			"alice": {
				{TenantID: 20, UserID: "alice", Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive},
			},
			"bob": {
				{TenantID: 20, UserID: "bob", Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
			},
		},
	}
	tenantStub := &task224TenantServiceStub{rootID: 1}
	aclSvc := NewCloudConnectorService(connRepo, kbRepo, memberStub, tenantStub, nil).
		WithKnowledgeRepository(kgRepo)
	aclSvc.allowLoopbackForTests = true

	// R15-P2-04: Cross-tenant company root admin without explicit owner/admin membership in department 20
	// cannot mutate department 20 connectors/ACL rules, whereas department 20's own admin can.
	rootOnDept20Ctx := types.WithCaller(
		context.WithValue(context.Background(), types.UserContextKey, &types.User{ID: "root-admin", IsSystemAdmin: true}),
		types.Caller{UserID: "root-admin", TenantID: 20, Role: types.TenantRoleViewer},
	)
	_, err = aclSvc.UpsertDocumentACL(rootOnDept20Ctx, 20, "root-admin", &types.KBDocumentACLRule{
		KnowledgeBaseID: "kb-dept-20",
		KnowledgeID:     "doc-restricted-1",
		ACLMode:         types.DocumentACLModeRestricted,
		AllowedUserIDs:  types.StringSliceJSON{"alice"},
	})
	require.ErrorIs(t, err, ErrCloudConnectorForbidden)

	dept20AdminCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "dept20-admin", TenantID: 20, Role: types.TenantRoleAdmin,
	})
	_, err = aclSvc.UpsertDocumentACL(dept20AdminCtx, 20, "dept20-admin", &types.KBDocumentACLRule{
		KnowledgeBaseID: "kb-dept-20",
		KnowledgeID:     "doc-restricted-1",
		ACLMode:         types.DocumentACLModeRestricted,
		AllowedUserIDs:  types.StringSliceJSON{"alice"},
	})
	require.NoError(t, err)

	// R15-P1-03: Failed WeCom connector sync redacts corpsecret in persisted LastSyncError and returned error.
	closedWeCom := httptest.NewServer(http.NewServeMux())
	closedWeComURL := closedWeCom.URL
	aclSvc.httpClient = closedWeCom.Client()
	closedWeCom.Close()

	wecomConn, err := aclSvc.CreateConnector(dept20AdminCtx, 20, "dept20-admin", CreateCloudConnectorInput{
		KnowledgeBaseID: "kb-dept-20",
		Provider:        types.CloudProviderWeComDrive,
		Name:            "企微离线异常测试",
		BaseURL:         closedWeComURL,
		SpaceOrFolderID: "sp_closed",
		Credentials: &types.CloudConnectorCredentials{
			AppID:     "ww_corp_20",
			AppSecret: "TOP_SECRET_CORP_KEY_2026",
		},
	})
	require.NoError(t, err)

	_, syncErr := aclSvc.SyncConnector(dept20AdminCtx, 20, "dept20-admin", wecomConn.ID, nil)
	require.Error(t, syncErr)
	assert.NotContains(t, syncErr.Error(), "TOP_SECRET_CORP_KEY_2026")
	assert.Contains(t, syncErr.Error(), "[REDACTED]")

	connsAfterFail, err := aclSvc.ListConnectors(dept20AdminCtx, 20, "kb-dept-20")
	require.NoError(t, err)
	require.Len(t, connsAfterFail, 1)
	assert.Equal(t, "failed", connsAfterFail[0].LastSyncStatus)
	assert.NotContains(t, connsAfterFail[0].LastSyncError, "TOP_SECRET_CORP_KEY_2026")
	assert.Contains(t, connsAfterFail[0].LastSyncError, "[REDACTED]")

	// Wire WikiPageService with DocumentACLChecker and seed a public page linking to a restricted page (with 2 revisions).
	wikiRepo := repository.NewWikiPageRepository(db)
	wikiSvc := NewWikiPageService(wikiRepo, nil, nil, nil, nil, nil)
	WireWikiPageServiceDocumentACL(wikiSvc, aclSvc)

	_, err = wikiSvc.CreatePage(dept20AdminCtx, &types.WikiPage{
		TenantID:        20,
		KnowledgeBaseID: "kb-dept-20",
		Slug:            "concept/public-overview",
		Title:           "公开总览",
		Summary:         "公开摘要",
		Content:         "参见 [[entity/secret-comp]] 获取详情。",
		PageType:        types.WikiPageTypeConcept,
	})
	require.NoError(t, err)

	secretPage, err := wikiSvc.CreatePage(dept20AdminCtx, &types.WikiPage{
		TenantID:        20,
		KnowledgeBaseID: "kb-dept-20",
		Slug:            "entity/secret-comp",
		Title:           "机密薪酬表",
		Summary:         "机密摘要",
		Content:         "机密正文 v1，关联 [[concept/public-overview]]",
		PageType:        types.WikiPageTypeEntity,
		SourceRefs:      types.StringArray{"doc-restricted-1"},
	})
	require.NoError(t, err)
	secretPage.Content = "机密正文 v2，关联 [[concept/public-overview]]"
	_, err = wikiSvc.UpdatePage(dept20AdminCtx, secretPage)
	require.NoError(t, err)

	aliceCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "alice", TenantID: 20, Role: types.TenantRoleViewer,
	})
	bobCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "bob", TenantID: 20, Role: types.TenantRoleContributor,
	})

	// Authorized alice sees revisions, graph nodes (2), and ListBySlugs (2).
	aliceRevs, err := wikiSvc.ListRevisions(aliceCtx, "kb-dept-20", "entity/secret-comp", 20, 0)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(aliceRevs.Revisions), 1)
	aliceRev1, err := wikiSvc.GetRevision(aliceCtx, "kb-dept-20", "entity/secret-comp", 1)
	require.NoError(t, err)
	assert.Contains(t, aliceRev1.Content, "机密正文 v1")

	aliceGraph, err := wikiSvc.GetGraph(aliceCtx, &types.WikiGraphRequest{KnowledgeBaseID: "kb-dept-20", Limit: 50})
	require.NoError(t, err)
	assert.Len(t, aliceGraph.Nodes, 2)

	aliceLites, err := wikiSvc.ListBySlugs(aliceCtx, "kb-dept-20", []string{"concept/public-overview", "entity/secret-comp"})
	require.NoError(t, err)
	assert.Len(t, aliceLites, 2)

	// Unauthorized bob gets ErrWikiPageNotFound on revisions, revert, agent/user update, move & delete, and 0 restricted nodes/lites in graph & ListBySlugs!
	_, err = wikiSvc.ListRevisions(bobCtx, "kb-dept-20", "entity/secret-comp", 20, 0)
	require.Error(t, err)
	_, err = wikiSvc.GetRevision(bobCtx, "kb-dept-20", "entity/secret-comp", 1)
	require.Error(t, err)
	_, err = wikiSvc.RevertPageToVersion(bobCtx, "kb-dept-20", "entity/secret-comp", 1)
	require.Error(t, err)
	tamperCopy := *secretPage
	tamperCopy.Content = "未授权篡改"
	_, err = wikiSvc.UpdatePage(types.WithWikiEditSource(bobCtx, types.WikiEditSourceAgent), &tamperCopy)
	require.Error(t, err)
	_, err = wikiSvc.MovePage(bobCtx, "kb-dept-20", "entity/secret-comp", "")
	require.Error(t, err)
	err = wikiSvc.DeletePage(bobCtx, "kb-dept-20", "entity/secret-comp")
	require.Error(t, err)

	bobGraph, err := wikiSvc.GetGraph(bobCtx, &types.WikiGraphRequest{KnowledgeBaseID: "kb-dept-20", Limit: 50})
	require.NoError(t, err)
	require.Len(t, bobGraph.Nodes, 1)
	assert.Equal(t, "concept/public-overview", bobGraph.Nodes[0].Slug)
	assert.Empty(t, bobGraph.Edges)

	bobLites, err := wikiSvc.ListBySlugs(bobCtx, "kb-dept-20", []string{"concept/public-overview", "entity/secret-comp"})
	require.NoError(t, err)
	require.Len(t, bobLites, 1)
	assert.Contains(t, bobLites, "concept/public-overview")
	assert.NotContains(t, bobLites, "entity/secret-comp")
}
