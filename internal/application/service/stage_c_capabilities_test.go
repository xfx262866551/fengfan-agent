package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stageCAuditCollector struct {
	interfaces.AuditLogService
	mu   sync.Mutex
	logs []*types.AuditLog
}

func (c *stageCAuditCollector) Log(_ context.Context, entry *types.AuditLog) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := *entry
	c.logs = append(c.logs, &cp)
	return nil
}

func (c *stageCAuditCollector) countAction(action string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, l := range c.logs {
		if string(l.Action) == action {
			n++
		}
	}
	return n
}

func TestStageCAgenticRAG_CompoundDecompositionAndSingleHopBound(t *testing.T) {
	subs := DecomposeCompoundQuery("请对比差旅住宿标准与市内交通补贴上限以及餐饮报销流程")
	if len(subs) < 2 || len(subs) > MaxAgenticSubQueries {
		t.Fatalf("expected 2..%d sub-queries, got %d: %v", MaxAgenticSubQueries, len(subs), subs)
	}
	simple := DecomposeCompoundQuery("年假天数规定")
	if len(simple) != 1 || simple[0] != "年假天数规定" {
		t.Fatalf("expected simple query to pass through untouched, got %v", simple)
	}

	// Prove physical 1-hop lock (`MaxAgenticCorrectiveHops == 1`): even when every hop returns weak score 0.12,
	// ExecuteCorrectiveSearch must NEVER loop beyond 1 corrective hop!
	var calls atomic.Int32
	fused, hops, _, err := ExecuteCorrectiveSearch(
		context.Background(),
		"研发服务器采购审批流与保密协议归档要求",
		5,
		0.50,
		func(_ context.Context, subQ string) ([]*types.SearchResult, error) {
			n := calls.Add(1)
			return []*types.SearchResult{
				{
					ID:             "chunk-" + string(rune('0'+n)),
					KnowledgeID:    "doc-1",
					KnowledgeTitle: "通用行政制度",
					Content:        "包含部分采购说明: " + subQ,
					Score:          0.12,
				},
			}, nil
		},
	)
	if err != nil {
		t.Fatalf("ExecuteCorrectiveSearch error: %v", err)
	}
	if hops != 1 {
		t.Fatalf("expected exactly 1 corrective hop (hard ceiling), got %d", hops)
	}
	if len(fused) == 0 {
		t.Fatalf("expected non-empty RRF fused results")
	}
}

type stageCMockMemberReader struct {
	byTenant map[uint64][]*types.TenantMember
}

func (m *stageCMockMemberReader) GetMembership(_ context.Context, userID string, tenantID uint64) (*types.TenantMember, error) {
	for _, row := range m.byTenant[tenantID] {
		if row.UserID == userID {
			return row, nil
		}
	}
	return nil, nil
}

func (m *stageCMockMemberReader) ListByTenant(_ context.Context, tenantID uint64) ([]*types.TenantMember, error) {
	return m.byTenant[tenantID], nil
}

func (m *stageCMockMemberReader) ListByUser(_ context.Context, userID string) ([]*types.TenantMember, error) {
	var out []*types.TenantMember
	for _, list := range m.byTenant {
		for _, row := range list {
			if row.UserID == userID {
				out = append(out, row)
			}
		}
	}
	return out, nil
}

type stageCMockTenantReader struct {
	tenants map[uint64]*types.Tenant
	rootID  uint64
}

func (t *stageCMockTenantReader) GetCompanyRootTenant(_ context.Context) (*types.Tenant, error) {
	return t.tenants[t.rootID], nil
}

func (t *stageCMockTenantReader) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return t.tenants[id], nil
}

func (t *stageCMockTenantReader) ListChildTenants(_ context.Context, parentID uint64) ([]*types.Tenant, error) {
	var out []*types.Tenant
	for _, row := range t.tenants {
		if row.ParentID != nil && *row.ParentID == parentID {
			out = append(out, row)
		}
	}
	return out, nil
}

type stageCMockUserReader struct {
	users map[string]*types.User
}

func (u *stageCMockUserReader) GetUsersByIDs(_ context.Context, ids []string) (map[string]*types.User, error) {
	out := make(map[string]*types.User, len(ids))
	for _, id := range ids {
		if usr, ok := u.users[id]; ok {
			out[id] = usr
		}
	}
	return out, nil
}

type stageCMockKBAuth struct {
	kbs map[string]*types.KnowledgeBase
}

func (a *stageCMockKBAuth) GetKnowledgeBaseByIDs(_ context.Context, ids []string) ([]*types.KnowledgeBase, error) {
	var out []*types.KnowledgeBase
	for _, id := range ids {
		if kb, ok := a.kbs[id]; ok {
			out = append(out, kb)
		}
	}
	return out, nil
}

func (a *stageCMockKBAuth) AuthorizeCallerKBRead(ctx context.Context, kbID string) error {
	kb := a.kbs[kbID]
	if kb == nil {
		return ErrOfficeForbidden
	}
	caller := types.CallerFromContext(ctx)
	if kb.Hierarchy == types.KBHierarchyPersonal {
		if caller.UserID == "" || kb.CreatorID != caller.UserID {
			return ErrOfficeForbidden
		}
		return nil
	}
	if kb.TenantID != caller.TenantID {
		return ErrOfficeForbidden
	}
	return nil
}

type stageCMockKnowledgeRepo struct {
	interfaces.KnowledgeRepository
	docs map[string]*types.Knowledge
}

func (r *stageCMockKnowledgeRepo) GetKnowledgeByIDOnly(_ context.Context, id string) (*types.Knowledge, error) {
	if d, ok := r.docs[id]; ok {
		return d, nil
	}
	return nil, errors.New("not found")
}

func TestStageCCloudConnector_SSRFEncryptionAndDocumentACLIsolation(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&types.CloudKnowledgeConnector{}, &types.KBDocumentACLRule{}); err != nil {
		t.Fatalf("automigrate cloud connector tables: %v", err)
	}

	kbAuth := &stageCMockKBAuth{
		kbs: map[string]*types.KnowledgeBase{
			"kb-dept-10": {ID: "kb-dept-10", TenantID: 10, Hierarchy: types.KBHierarchyDepartment},
			"kb-alice-p": {ID: "kb-alice-p", TenantID: 10, Hierarchy: types.KBHierarchyPersonal, CreatorID: "alice"},
		},
	}
	members := &stageCMockMemberReader{
		byTenant: map[uint64][]*types.TenantMember{
			10: {
				{UserID: "dept10-admin", TenantID: 10, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
				{UserID: "alice", TenantID: 10, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
				{UserID: "bob", TenantID: 10, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive},
				{UserID: "eve-dept20-admin", TenantID: 10, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive},
			},
			20: {
				{UserID: "eve-dept20-admin", TenantID: 20, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
			},
		},
	}
	audit := &stageCAuditCollector{}
	repo := repository.NewCloudConnectorRepository(db)
	// Wrap mock member reader with TenantMemberService stub? Wait: CloudConnectorService uses interfaces.TenantMemberService;
	// let's test viaCallerContext + explicit rolesByTenant!
	svc := NewCloudConnectorService(repo, nil, nil, nil, audit)
	svc.kbRepo = nil // exercise connector validation directly

	adminCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "dept10-admin", TenantID: 10, Role: types.TenantRoleAdmin,
	})
	viewerCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "bob", TenantID: 10, Role: types.TenantRoleViewer,
	})

	// 1. SSRF base_url must be rejected!
	_, ssrfErr := svc.CreateConnector(adminCtx, 10, "dept10-admin", CreateCloudConnectorInput{
		KnowledgeBaseID: "kb-dept-10",
		Provider:        types.CloudProviderFeishuDocs,
		Name:            "Feishu SSRF",
		BaseURL:         "http://169.254.169.254/latest/meta-data/",
	})
	if ssrfErr == nil {
		t.Fatalf("expected SSRF metadata base_url to be rejected")
	}

	// 2. Non-admin viewer cannot create connector or modify document ACL!
	if _, vErr := svc.CreateConnector(viewerCtx, 10, "bob", CreateCloudConnectorInput{
		KnowledgeBaseID: "kb-dept-10",
		Provider:        types.CloudProviderFeishuDocs,
		Name:            "Feishu Unauthorized",
	}); !errors.Is(vErr, ErrCloudConnectorForbidden) {
		t.Fatalf("expected viewer CreateConnector to fail with ErrCloudConnectorForbidden, got %v", vErr)
	}

	// 3. Valid connector encrypts credentials via AES-GCM and strips ciphertext from JSON.
	created, err := svc.CreateConnector(adminCtx, 10, "dept10-admin", CreateCloudConnectorInput{
		KnowledgeBaseID: "kb-dept-10",
		Provider:        types.CloudProviderFeishuDocs,
		Name:            "飞书研发空间",
		Credentials: &types.CloudConnectorCredentials{
			AppID:     "cli_xxx",
			AppSecret: "super-secret-feishu-token",
		},
	})
	if err != nil {
		t.Fatalf("CreateConnector failed: %v", err)
	}
	if !created.HasCredentials || strings.Contains(created.EncryptedConfig, "super-secret-feishu-token") {
		t.Fatalf("expected credentials to be AES-GCM encrypted at rest")
	}
	wireJSON, _ := json.Marshal(created)
	if strings.Contains(string(wireJSON), "super-secret") || strings.Contains(string(wireJSON), created.EncryptedConfig) {
		t.Fatalf("EncryptedConfig leaked into serialized JSON: %s", string(wireJSON))
	}

	// 4. Restricted Document ACL: Alice is allowed, Bob (same dept!) is blocked,
	//    and Eve (Admin in Dept 20, Viewer in Dept 10) cannot escalate via AllowedRoles=["admin"]!
	_, err = svc.UpsertDocumentACL(adminCtx, 10, "dept10-admin", &types.KBDocumentACLRule{
		KnowledgeBaseID: "kb-dept-10",
		KnowledgeID:     "doc-restricted-salary",
		ACLMode:         types.DocumentACLModeRestricted,
		AllowedUserIDs:  types.StringSliceJSON{"alice"},
		AllowedRoles:    types.StringSliceJSON{"admin"},
	})
	if err != nil {
		t.Fatalf("UpsertDocumentACL failed: %v", err)
	}

	aliceCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "alice", TenantID: 10, Role: types.TenantRoleContributor,
	})
	if ok, _ := svc.CanCallerReadKnowledge(aliceCtx, "kb-dept-10", "doc-restricted-salary"); !ok {
		t.Fatalf("expected Alice (in AllowedUserIDs) to read restricted doc")
	}
	if ok, _ := svc.CanCallerReadKnowledge(viewerCtx, "kb-dept-10", "doc-restricted-salary"); ok {
		t.Fatalf("expected Bob (same department, not in ACL) to be DENIED")
	}
	deniedBob, err := svc.DeniedKnowledgeIDsForCaller(viewerCtx, []string{"kb-dept-10"})
	if err != nil || len(deniedBob) != 1 || deniedBob[0] != "doc-restricted-salary" {
		t.Fatalf("expected DeniedKnowledgeIDsForCaller for Bob=[doc-restricted-salary], got %v (err=%v)", deniedBob, err)
	}

	// Cross-tenant role escalation check: caller in tenant 20 with role=admin trying to read tenant 10's doc!
	eveCrossTenantCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "eve-dept20-admin", TenantID: 20, Role: types.TenantRoleAdmin,
	})
	if ok, _ := svc.CanCallerReadKnowledge(eveCrossTenantCtx, "kb-dept-10", "doc-restricted-salary"); ok {
		t.Fatalf("expected Admin of Dept 20 NOT to match AllowedRoles=[admin] on Dept 10's restricted document")
	}

	// 5. Task 220 Zero-Trust Office Knock Huddle test using the same ACL & KB tier rules!
	parentID := uint64(1)
	tenants := &stageCMockTenantReader{
		rootID: 1,
		tenants: map[uint64]*types.Tenant{
			1:  {ID: 1, Name: "总部", Status: "active"},
			10: {ID: 10, Name: "研发部", ParentID: &parentID, Status: "active"},
			20: {ID: 20, Name: "市场部", ParentID: &parentID, Status: "active"},
		},
	}
	users := &stageCMockUserReader{
		users: map[string]*types.User{
			"alice":            {ID: "alice", Username: "Alice"},
			"bob":              {ID: "bob", Username: "Bob"},
			"eve-dept20-admin": {ID: "eve-dept20-admin", Username: "Eve"},
		},
	}
	kgRepo := &stageCMockKnowledgeRepo{
		docs: map[string]*types.Knowledge{
			"doc-public-dept10":     {ID: "doc-public-dept10", TenantID: 10, KnowledgeBaseID: "kb-dept-10", Title: "研发周报规范"},
			"doc-restricted-salary": {ID: "doc-restricted-salary", TenantID: 10, KnowledgeBaseID: "kb-dept-10", Title: "核心薪酬方案"},
			"doc-alice-private":     {ID: "doc-alice-private", TenantID: 10, KnowledgeBaseID: "kb-alice-p", Title: "Alice私人笔记"},
		},
	}
	presence := &TeamPresenceAggregator{}
	officeSvc := &OfficeCollaborationService{
		presence: presence,
		members:  members,
		users:    users,
		tenants:  tenants,
		audit:    audit,
	}
	nowVal := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	knockSvc := NewOfficeKnockService(officeSvc, members, users, kgRepo, kbAuth, svc, presence, audit)
	knockSvc.nowFn = func() time.Time { return nowVal }

	// 5a. Alice CANNOT share her private personal KB doc with Bob via Knock (`403`)!
	if _, pErr := knockSvc.SendKnock(aliceCtx, 10, types.OfficeKnockCreateRequest{
		TargetUserID: "bob",
		Topic:        "看下我的私人笔记",
		KnowledgeID:  "doc-alice-private",
	}); !errors.Is(pErr, ErrOfficeForbidden) {
		t.Fatalf("expected sharing private personal KB doc via knock to be rejected 403, got %v", pErr)
	}

	// 5b. Alice CANNOT share a restricted ACL doc that Bob lacks ACL permission to read (`403`)!
	if _, rErr := knockSvc.SendKnock(aliceCtx, 10, types.OfficeKnockCreateRequest{
		TargetUserID: "bob",
		Topic:        "看下受限文档",
		KnowledgeID:  "doc-restricted-salary",
	}); !errors.Is(rErr, ErrOfficeForbidden) {
		t.Fatalf("expected sharing restricted ACL doc with unauthorized colleague to be rejected 403, got %v", rErr)
	}

	// 5c. Alice CAN knock Bob with a shared department doc readable by BOTH parties!
	knockItem, kErr := knockSvc.SendKnock(aliceCtx, 10, types.OfficeKnockCreateRequest{
		TargetUserID: "bob",
		Topic:        "一起核对周报规范",
		KnowledgeID:  "doc-public-dept10",
	})
	if kErr != nil || knockItem.KnowledgeTitle != "研发周报规范" {
		t.Fatalf("expected valid shared-doc knock to succeed, got item=%+v err=%v", knockItem, kErr)
	}

	// 5d. Immediate second knock within 30s hits rate limit (`429`)!
	if _, rlErr := knockSvc.SendKnock(aliceCtx, 10, types.OfficeKnockCreateRequest{
		TargetUserID: "bob",
		Topic:        "再敲一次",
	}); !errors.Is(rlErr, ErrOfficeKnockRateLimited) {
		t.Fatalf("expected 30s knock cooldown to return ErrOfficeKnockRateLimited, got %v", rlErr)
	}

	// 5e. Only Bob sees the knock in his inbox; Alice cannot ack Bob's knock (`403`); Bob can accept!
	bobInbox, _ := knockSvc.ListInbox(viewerCtx, 10)
	if len(bobInbox) != 1 || bobInbox[0].ID != knockItem.ID {
		t.Fatalf("expected Bob inbox to have 1 knock, got %+v", bobInbox)
	}
	if _, ackErr := knockSvc.AckKnock(aliceCtx, 10, knockItem.ID, "accepted"); !errors.Is(ackErr, ErrOfficeForbidden) {
		t.Fatalf("expected sender Alice acking Bob's knock to be rejected 403, got %v", ackErr)
	}
	acked, ackErr := knockSvc.AckKnock(viewerCtx, 10, knockItem.ID, "accepted")
	if ackErr != nil || acked.Status != types.OfficeKnockStatusAccepted {
		t.Fatalf("expected Bob ack to succeed, got %+v err=%v", acked, ackErr)
	}
}

func TestStageCWorkflow_DebugRunNodeSandboxAndRBAC(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&types.WorkflowDefinition{}, &types.WorkflowRun{}, &types.WorkflowNodeExecution{}); err != nil {
		t.Fatalf("automigrate workflow tables: %v", err)
	}
	repo := repository.NewAgentWorkflowRepository(db)
	svc := NewAgentWorkflowService(repo, nil, nil, nil, nil, nil, nil)

	ownerCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "wf-owner", TenantID: 10, Role: types.TenantRoleContributor,
	})
	otherCtx := types.WithCaller(context.Background(), types.Caller{
		UserID: "other-user", TenantID: 10, Role: types.TenantRoleContributor,
	})

	def, _, err := svc.Create(ownerCtx, 10, "wf-owner", WorkflowCreateInput{
		Name: "单步调试测试流",
		Graph: types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "trig_1", Type: types.WorkflowNodeTrigger, Label: "触发", Config: map[string]any{"trigger_type": "manual"}},
				{
					ID: "var_1", Type: types.WorkflowNodeVariable, Label: "变量拼接",
					Config: map[string]any{
						"assignments": []any{
							map[string]any{"key": "greeting", "mode": "set", "value_expr": "你好：{{input.query}}"},
						},
					},
				},
				{
					ID: "out_1", Type: types.WorkflowNodeOutput, Label: "输出",
					Config: map[string]any{
						"outputs": []any{map[string]any{"key": "res", "value_expr": "{{vars.greeting}}"}},
					},
				},
			},
			Edges: []types.WorkflowEdge{
				{ID: "e1", Source: "trig_1", Target: "var_1"},
				{ID: "e2", Source: "var_1", Target: "out_1"},
			},
		},
	})
	if err != nil {
		t.Fatalf("create workflow: %v", err)
	}

	// Non-owner non-admin cannot debug-run another user's workflow node!
	if _, fErr := svc.DebugRunNode(otherCtx, 10, "other-user", def.ID, "var_1", WorkflowNodeDebugInput{
		MockInputs: map[string]any{"query": "越权探测"},
	}); !errors.Is(fErr, ErrWorkflowForbidden) {
		t.Fatalf("expected non-owner DebugRunNode to fail with ErrWorkflowForbidden, got %v", fErr)
	}

	// Owner debug-runs `var_1` in isolation with mock input and zero `workflow_runs` pollution!
	debugRes, dErr := svc.DebugRunNode(ownerCtx, 10, "wf-owner", def.ID, "var_1", WorkflowNodeDebugInput{
		MockInputs: map[string]any{"query": "风帆平台"},
	})
	if dErr != nil {
		t.Fatalf("DebugRunNode error: %v", dErr)
	}
	if debugRes.Status != types.WorkflowNodeStatusCompleted {
		t.Fatalf("expected completed status, got %+v", debugRes)
	}
	varsOut, _ := debugRes.Output["variables"].(map[string]any)
	if varsOut["greeting"] != "你好：风帆平台" {
		t.Fatalf("unexpected variable node output: %+v", debugRes.Output)
	}
	runs, total, _ := svc.ListRuns(ownerCtx, 10, def.ID, 1, 20)
	if total != 0 || len(runs) != 0 {
		t.Fatalf("DebugRunNode must not pollute formal workflow_runs history, got total=%d", total)
	}
}
