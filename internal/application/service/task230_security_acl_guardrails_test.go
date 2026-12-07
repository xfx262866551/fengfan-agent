package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type task230DocWriterStub struct {
	failOnTitle string
	nextID      int
	deletedIDs  []string
}

func (w *task230DocWriterStub) CreateKnowledgeFromPassageSync(
	_ context.Context, kbID string, passage []string, _ string,
) (*types.Knowledge, error) {
	if w.failOnTitle != "" && len(passage) > 0 && containsSubstr(passage[0], w.failOnTitle) {
		return nil, errors.New("simulated ingest failure")
	}
	w.nextID++
	return &types.Knowledge{
		ID:              "doc-" + string(rune('a'+w.nextID)),
		KnowledgeBaseID: kbID,
	}, nil
}

func (w *task230DocWriterStub) DeleteKnowledge(_ context.Context, id string) error {
	w.deletedIDs = append(w.deletedIDs, id)
	return nil
}

func containsSubstr(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && indexOf(s, sub) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// 1. PROD-P0-01: External IM dept IDs map through external_org_nodes and never collide with local tenants.id.
func TestTask230_CloudConnectorExternalDeptMappingNoCollision(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CloudKnowledgeConnector{}, &types.KBDocumentACLRule{}, &types.ExternalOrgNode{}))

	// External wecom dept "2" maps to internal WeKnora tenant_id=42 (NOT tenant 2!).
	require.NoError(t, db.Create(&types.ExternalOrgNode{
		ID:             "node-1",
		Source:         "wecom",
		ExternalDeptID: "2",
		Name:           "研发部",
		TenantID:       42,
	}).Error)

	repo := repository.NewCloudConnectorRepository(db)
	svc := NewCloudConnectorService(repo, nil, nil, nil, nil)

	mapped := CloudDocumentSyncPayload{}
	svc.mapExternalDeptPermission(context.Background(), "wecom", "2", &mapped)
	assert.Equal(t, []uint64{42}, mapped.AllowedDeptIDs, "mapped external dept must resolve to internal tenant_id 42")
	assert.Empty(t, mapped.AllowedExternalIDs)

	unmapped := CloudDocumentSyncPayload{}
	svc.mapExternalDeptPermission(context.Background(), "wecom", "99", &unmapped)
	assert.Empty(t, unmapped.AllowedDeptIDs, "unmapped external dept ID 99 must NEVER be placed into internal AllowedDeptIDs")
	assert.Equal(t, []string{"wecom_dept:99"}, unmapped.AllowedExternalIDs)
}

// 2. PROD-P0-07: Failed re-ingest tightens existing inherit ACL to restricted & preserves SyncCursor.
func TestTask230_CloudConnectorSyncFailClosedAndCursorPreserved(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CloudKnowledgeConnector{}, &types.KBDocumentACLRule{}))

	repo := repository.NewCloudConnectorRepository(db)
	writer := &task230DocWriterStub{}
	svc := NewCloudConnectorService(repo, nil, nil, nil, nil)
	svc.WithDocumentWriter(writer)

	conn := &types.CloudKnowledgeConnector{
		ID:              "conn-1",
		TenantID:        11,
		KnowledgeBaseID: "kb-11",
		Provider:        types.CloudProviderFeishuDocs,
		Name:            "飞书研发库",
		Enabled:         true,
		SyncCursor:      "cursor-v1",
		EncryptedConfig: "{}",
	}
	require.NoError(t, repo.CreateConnector(context.Background(), conn))

	// First sync: document starts as `inherit`.
	ctx := context.Background()
	_, err = svc.executeConnectorSync(ctx, conn, "u-admin", []CloudDocumentSyncPayload{{
		ExternalDocID: "ext-doc-1",
		Title:         "架构设计",
		Content:       "公开版内容",
		ACLMode:       types.DocumentACLModeInherit,
	}})
	require.NoError(t, err)

	rule1, err := repo.GetDocumentACLRuleByExternalDoc(ctx, "kb-11", types.CloudProviderFeishuDocs, "ext-doc-1")
	require.NoError(t, err)
	require.NotNil(t, rule1)
	assert.Equal(t, types.DocumentACLModeInherit, rule1.ACLMode)

	// Second sync: remote tightens to `restricted`, but re-ingest fails -> old copy MUST be tightened immediately & cursor unchanged!
	writer.failOnTitle = "架构设计"
	conn.SyncCursor = "cursor-v1"
	updatedConn, syncErr := svc.executeConnectorSync(ctx, conn, "u-admin", []CloudDocumentSyncPayload{{
		ExternalDocID:  "ext-doc-1",
		Title:          "架构设计",
		Content:        "机密新版内容",
		ACLMode:        types.DocumentACLModeRestricted,
		AllowedUserIDs: []string{"u-vip"},
	}})
	require.Error(t, syncErr)
	require.NotNil(t, updatedConn)
	assert.Equal(t, "failed", updatedConn.LastSyncStatus)
	assert.Equal(t, "cursor-v1", updatedConn.SyncCursor)

	rule2, err := repo.GetDocumentACLRuleByExternalDoc(ctx, "kb-11", types.CloudProviderFeishuDocs, "ext-doc-1")
	require.NoError(t, err)
	require.NotNil(t, rule2)
	assert.Equal(t, types.DocumentACLModeRestricted, rule2.ACLMode, "existing doc ACL must be tightened immediately even if re-ingest fails")
	assert.Equal(t, types.StringSliceJSON{"u-vip"}, rule2.AllowedUserIDs)
}

type stubGraphRepo230 struct {
	candidates *types.GraphSearchCandidates
}

func (r *stubGraphRepo230) SearchGraph(_ context.Context, _ types.NameSpace, _ string) (*types.GraphSearchCandidates, error) {
	return r.candidates, nil
}

type stubGraphEvidenceRepo230 struct {
	rows []types.GraphSearchSourceChunk
}

func (r *stubGraphEvidenceRepo230) GetGraphSourceChunks(_ context.Context, _ uint64, _ string, _ []string) ([]types.GraphSearchSourceChunk, error) {
	return r.rows, nil
}

type stubDocACLChecker230 struct {
	denied []string
}

func (c *stubDocACLChecker230) DeniedKnowledgeIDsForCaller(_ context.Context, _ []string) ([]string, error) {
	return c.denied, nil
}
func (c *stubDocACLChecker230) CanCallerReadKnowledge(_ context.Context, _, _ string) (bool, error) {
	return true, nil
}

// 3. PROD-P0-02: GraphSearchService blocks both restricted ACL documents and exclude-policy expired documents.
func TestTask230_GraphSearchFiltersRestrictedACLAndExpiredDocs(t *testing.T) {
	past := time.Now().UTC().Add(-24 * time.Hour)
	future := time.Now().UTC().Add(24 * time.Hour)
	svc := NewGraphSearchService(
		&stubGraphRepo230{
			candidates: &types.GraphSearchCandidates{
				Graph: &types.GraphData{
					Node: []*types.GraphNode{
						{ID: "n-ok", Name: "公开制度", KnowledgeID: "doc-ok", Chunks: []string{"c-ok"}},
						{ID: "n-acl", Name: "机密薪酬", KnowledgeID: "doc-secret", Chunks: []string{"c-acl"}},
						{ID: "n-exp", Name: "旧版制度", KnowledgeID: "doc-expired", Chunks: []string{"c-exp"}},
					},
				},
			},
		},
		&stubGraphEvidenceRepo230{
			rows: []types.GraphSearchSourceChunk{
				{ID: "c-ok", TenantID: 11, KnowledgeBaseID: "kb-11", KnowledgeID: "doc-ok", Title: "公开", Content: "有效内容", ExpiresAt: &future},
				{ID: "c-acl", TenantID: 11, KnowledgeBaseID: "kb-11", KnowledgeID: "doc-secret", Title: "机密", Content: "机密内容", ExpiresAt: &future},
				{ID: "c-exp", TenantID: 11, KnowledgeBaseID: "kb-11", KnowledgeID: "doc-expired", Title: "过期", Content: "过期内容", ExpiresAt: &past},
			},
		},
	)
	WireGraphSearchDocumentACL(svc, &stubDocACLChecker230{denied: []string{"doc-secret"}})

	kb := &types.KnowledgeBase{
		ID:                    "kb-11",
		TenantID:              11,
		IndexingStrategy:      types.IndexingStrategy{GraphEnabled: true},
		ExtractConfig:         &types.ExtractConfig{Enabled: true},
		ExpiryRetrievalPolicy: types.ExpiryPolicyExclude,
	}
	grant := &access.KBAccess{
		KnowledgeBase:     kb,
		EffectiveTenantID: kb.TenantID,
		Caller:            types.Caller{TenantID: 11, UserID: "u-reader", Role: types.TenantRoleViewer},
		Permission:        types.OrgRoleViewer,
	}
	ctx := grant.WithGrant(types.WithCaller(context.Background(), grant.Caller))
	res, err := svc.Search(ctx, kb, types.GraphSearchRequest{Query: "制度"})
	require.NoError(t, err)
	require.Len(t, res.Entities, 1)
	assert.Equal(t, "doc-ok", res.Entities[0].KnowledgeID)
	require.Len(t, res.SourceChunks, 1)
	assert.Equal(t, "c-ok", res.SourceChunks[0].ID)
}

type task230GuardrailSettingsStub struct {
	interfaces.SystemSettingService
}

func (task230GuardrailSettingsStub) GetBool(_ context.Context, key, _ string, _ bool) bool {
	return key == "enterprise.agent_output_guard" || key == "enterprise.agent_input_filter"
}
func (task230GuardrailSettingsStub) GetString(_ context.Context, key, _, def string) string {
	if key == "enterprise.agent_output_guard_mode" {
		return "mask"
	}
	if key == "enterprise.agent_input_filter_mode" {
		return "block"
	}
	return def
}
func (task230GuardrailSettingsStub) GetStringList(_ context.Context, _, _ string, _ []string) []string {
	return nil
}

// 4. PROD-P0-03: Service-layer EventBus output guardrail masks cross-chunk PII on non-Web channels.
func TestTask230_WrapEventBusWithOutputGuardrailMasksStreamingPII(t *testing.T) {
	bus := event.NewEventBus()
	var assembled string
	bus.On(event.EventAgentFinalAnswer, func(_ context.Context, evt event.Event) error {
		if d, ok := evt.Data.(event.AgentFinalAnswerData); ok {
			assembled += d.Content
		}
		return nil
	})
	var completedFinal string
	bus.On(event.EventAgentComplete, func(_ context.Context, evt event.Event) error {
		if d, ok := evt.Data.(event.AgentCompleteData); ok {
			completedFinal = d.FinalAnswer
		}
		return nil
	})

	ctx, guardedBus := WrapEventBusWithOutputGuardrail(
		context.Background(), bus, task230GuardrailSettingsStub{}, nil, "sess-im-1", "msg-1",
	)
	assert.True(t, types.IsOutputGuardrailAttached(ctx))

	// Split a mobile phone number across two chunks to verify 32-rune sliding window masking.
	require.NoError(t, guardedBus.Emit(ctx, event.Event{
		ID: "ans-1", Type: event.EventAgentFinalAnswer, Data: event.AgentFinalAnswerData{Content: "联系人手机 1380013"},
	}))
	require.NoError(t, guardedBus.Emit(ctx, event.Event{
		ID: "ans-1", Type: event.EventAgentFinalAnswer, Data: event.AgentFinalAnswerData{Content: "8000 请核实", Done: true},
	}))
	require.NoError(t, guardedBus.Emit(ctx, event.Event{
		ID: "done-1", Type: event.EventAgentComplete, Data: event.AgentCompleteData{FinalAnswer: "密钥 sk-proj-1234567890abcdefghijklmnop"},
	}))

	assert.NotContains(t, assembled, "13800138000")
	assert.Contains(t, assembled, "联系人手机")
	assert.NotContains(t, completedFinal, "sk-proj-1234567890abcdefghijklmnop")
}

type failingScheduledSyncer230 struct {
	calls atomic.Int32
}

func (f *failingScheduledSyncer230) SyncConnectorScheduled(_ context.Context, _ *types.CloudKnowledgeConnector) error {
	f.calls.Add(1)
	return errors.New("upstream 503")
}

// 5. PROD-P2-05: CloudConnectorScheduler applies exponential backoff instead of 60s infinite retry storm.
func TestTask230_CloudConnectorSchedulerExponentialBackoff(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CloudKnowledgeConnector{}))

	repo := repository.NewCloudConnectorRepository(db)
	require.NoError(t, repo.CreateConnector(context.Background(), &types.CloudKnowledgeConnector{
		ID: "conn-fail", TenantID: 11, KnowledgeBaseID: "kb-11", Provider: types.CloudProviderFeishuDocs,
		Name: "故障连接器", Enabled: true, SyncIntervalMins: 60, EncryptedConfig: "{}",
	}))

	syncer := &failingScheduledSyncer230{}
	sched := NewCloudConnectorScheduler(repo, syncer, nil)
	now := time.Now()
	sched.nowFn = func() time.Time { return now }

	// First tick fails and sets 2m backoff.
	assert.Equal(t, 0, sched.RunOnce(context.Background()))
	assert.Equal(t, int32(1), syncer.calls.Load())

	// Second tick 60s later MUST be skipped due to backoff.
	now = now.Add(60 * time.Second)
	assert.Equal(t, 0, sched.RunOnce(context.Background()))
	assert.Equal(t, int32(1), syncer.calls.Load(), "failing connector must not retry every 60s")

	// After 2m backoff expires, retries once more and doubles backoff to 4m.
	now = now.Add(2 * time.Minute)
	assert.Equal(t, 0, sched.RunOnce(context.Background()))
	assert.Equal(t, int32(2), syncer.calls.Load())
}
