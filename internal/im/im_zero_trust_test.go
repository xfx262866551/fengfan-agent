package im

import (
	"context"
	"encoding/json"
	"mime/multipart"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/ratelimit"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stubZeroTrustBridge struct {
	fn func(ctx context.Context, channel *IMChannel, msg *IncomingMessage) IdentityResolution
}

func (b *stubZeroTrustBridge) ResolveUserID(_ context.Context, _, _ string) string {
	return ""
}

func (b *stubZeroTrustBridge) ResolveCaller(ctx context.Context, channel *IMChannel, msg *IncomingMessage) IdentityResolution {
	return b.fn(ctx, channel, msg)
}

type recordingIMAuditService struct {
	interfaces.AuditLogService
	mu   sync.Mutex
	logs []*types.AuditLog
}

func (a *recordingIMAuditService) Log(_ context.Context, entry *types.AuditLog) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	cp := *entry
	a.logs = append(a.logs, &cp)
	return nil
}

type recordingReplyAdapter struct {
	Adapter
	mu      sync.Mutex
	replies []string
}

func (a *recordingReplyAdapter) Platform() Platform { return PlatformDingtalk }

func (a *recordingReplyAdapter) SendReply(_ context.Context, _ *IncomingMessage, reply *ReplyMessage) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.replies = append(a.replies, reply.Content)
	return nil
}

type zeroTrustTenantLookup struct {
	interfaces.TenantService
	tenants map[uint64]*types.Tenant
}

func (s *zeroTrustTenantLookup) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if t, ok := s.tenants[id]; ok {
		return t, nil
	}
	return &types.Tenant{ID: id, Name: "tenant"}, nil
}

type zeroTrustAgentLookup struct {
	interfaces.CustomAgentService
	byTenant map[uint64]map[string]*types.CustomAgent
}

func (s *zeroTrustAgentLookup) GetAgentByID(ctx context.Context, id string) (*types.CustomAgent, error) {
	tid, _ := types.TenantIDFromContext(ctx)
	if m, ok := s.byTenant[tid]; ok {
		if a, ok2 := m[id]; ok2 {
			return a, nil
		}
	}
	return nil, assert.AnError
}

type zeroTrustSearchSessionService struct {
	resolutionSessionService
	mu          sync.Mutex
	lastTenant  uint64
	lastUser    string
	lastRole    types.TenantRole
	lastCaller  types.Caller
	searchCalls int
}

func (s *zeroTrustSearchSessionService) GetSession(ctx context.Context, id string) (*types.Session, error) {
	var sess types.Session
	if err := s.db.WithContext(ctx).First(&sess, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *zeroTrustSearchSessionService) SearchKnowledge(
	ctx context.Context, _ []string, _ []string, _ []types.TagScope, _ string, _ *types.KnowledgeSearchOptions,
) (*types.RetrievalResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.searchCalls++
	s.lastTenant, _ = types.TenantIDFromContext(ctx)
	s.lastUser, _ = types.UserIDFromContext(ctx)
	s.lastRole = types.TenantRoleFromContext(ctx)
	s.lastCaller = types.CallerFromContext(ctx)
	return &types.RetrievalResult{}, nil
}

func TestIMZeroTrustHandleMessageBlocksUnmappedAndAudits(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Session{}))
	require.NoError(t, db.Exec(`CREATE TABLE im_channel_sessions (
		id TEXT PRIMARY KEY,
		platform TEXT NOT NULL,
		user_id TEXT NOT NULL,
		chat_id TEXT NOT NULL DEFAULT '',
		thread_id TEXT NOT NULL DEFAULT '',
		session_id TEXT NOT NULL,
		tenant_id INTEGER NOT NULL,
		agent_id TEXT DEFAULT '',
		im_channel_id TEXT DEFAULT '',
		status TEXT NOT NULL DEFAULT 'active',
		metadata TEXT DEFAULT '{}',
		created_at DATETIME,
		updated_at DATETIME,
		deleted_at DATETIME
	)`).Error)

	searchSess := &zeroTrustSearchSessionService{
		resolutionSessionService: resolutionSessionService{db: db},
	}
	svc := &Service{db: db, sessionService: searchSess}
	svc.tenantService = &zeroTrustTenantLookup{
		tenants: map[uint64]*types.Tenant{
			1:  {ID: 1, Name: "风帆总公司"},
			11: {ID: 11, Name: "研发部"},
		},
	}
	svc.cmdRegistry = NewCommandRegistry()
	svc.cmdRegistry.Register(newSearchCommand(searchSess, nil))
	svc.rateLimiter = ratelimit.New(nil, RedisKeyRateLimit, time.Minute, "test-inst")
	svc.rateLimitMax = 60

	audit := &recordingIMAuditService{}
	svc.SetAuditLogger(audit)

	replyAdapter := &recordingReplyAdapter{}
	ch := &IMChannel{
		ID:          "ch-root-1",
		TenantID:    1,
		Platform:    string(PlatformDingtalk),
		AgentID:     "root-shared-agent",
		SessionMode: string(SessionModeUser),
		Enabled:     true,
	}
	svc.channels = map[string]*channelState{
		ch.ID: {Channel: ch, Adapter: replyAdapter},
	}

	svc.SetIdentityBridge(&stubZeroTrustBridge{
		fn: func(_ context.Context, _ *IMChannel, msg *IncomingMessage) IdentityResolution {
			if msg.UserID == "ext-stranger" {
				return IdentityResolution{
					Allowed:      false,
					ZeroTrust:    true,
					DenyReason:   IMDenyUnmappedIdentity,
					ReplyMessage: "⚠️ 您的 IM 账号尚未绑定企业内部账号",
				}
			}
			return IdentityResolution{
				Allowed:   true,
				ZeroTrust: true,
				UserID:    "user-rd-viewer",
				Tenant:    &types.Tenant{ID: 11, Name: "研发部"},
				TenantID:  11,
				Role:      types.TenantRoleViewer,
			}
		},
	})
	svc.agentService = &zeroTrustAgentLookup{
		byTenant: map[uint64]map[string]*types.CustomAgent{
			1: {
				"root-shared-agent": {
					ID:         "root-shared-agent",
					TenantID:   1,
					Visibility: types.AgentVisibilityDepartment,
					Config:     types.CustomAgentConfig{KBSelectionMode: "selected", KnowledgeBases: []string{"kb-company"}},
				},
			},
		},
	}

	// 1) 未绑定外部群成员发送 /search 试图套取内部知识库 → 在创建会话与检索前被零信任拦截
	err = svc.HandleMessage(context.Background(), &IncomingMessage{
		MessageID:   "msg-unmapped-1",
		Platform:    PlatformDingtalk,
		ChatType:    ChatTypeGroup,
		ChatID:      "chat-group-1",
		UserID:      "ext-stranger",
		MessageType: MessageTypeText,
		Content:     "/search 薪酬制度",
	}, ch.ID)
	require.NoError(t, err)

	require.Len(t, replyAdapter.replies, 1)
	assert.Contains(t, replyAdapter.replies[0], "尚未绑定")
	assert.Equal(t, 0, searchSess.searchCalls, "unmapped external user must never reach SearchKnowledge")

	var sessionCount, mappingCount int64
	require.NoError(t, svc.db.Model(&types.Session{}).Count(&sessionCount).Error)
	require.NoError(t, svc.db.Model(&ChannelSession{}).Count(&mappingCount).Error)
	assert.Equal(t, int64(0), sessionCount, "blocked message must not create orphan sessions")
	assert.Equal(t, int64(0), mappingCount, "blocked message must not create channel_sessions")

	require.Len(t, audit.logs, 1)
	assert.Equal(t, types.AuditActionIMAccessDenied, audit.logs[0].Action)
	assert.Equal(t, types.AuditOutcomeDenied, audit.logs[0].Outcome)
	var details map[string]any
	require.NoError(t, json.Unmarshal(audit.logs[0].Details, &details))
	assert.Equal(t, string(IMDenyUnmappedIdentity), details["reason"])
	assert.Equal(t, "ext-stranger", details["external_user_id"])

	// 2) 已绑定研发部普通员工（Viewer）访问公司根机器人 → 实时映射为研发部(11) + Viewer（绝非硬编码 Contributor），并成功复用根共享智能体配置
	err = svc.HandleMessage(context.Background(), &IncomingMessage{
		MessageID:   "msg-mapped-1",
		Platform:    PlatformDingtalk,
		ChatType:    ChatTypeGroup,
		ChatID:      "chat-group-1",
		UserID:      "ext-rd-viewer",
		MessageType: MessageTypeText,
		Content:     "/search 年假规定",
	}, ch.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, searchSess.searchCalls)
	assert.Equal(t, uint64(11), searchSess.lastTenant, "company root bot must switch session context to employee's real active department")
	assert.Equal(t, "user-rd-viewer", searchSess.lastUser)
	assert.Equal(t, types.TenantRoleViewer, searchSess.lastRole, "must preserve real TenantRoleViewer instead of hardcoded Contributor")
	assert.Equal(t, types.Caller{
		TenantID: 11,
		UserID:   "user-rd-viewer",
		Role:     types.TenantRoleViewer,
	}, searchSess.lastCaller)
}

type stubKBWriteTierChecker struct {
	fn func(ctx context.Context, kbID string, kbTenantID uint64) (bool, error)
}

func (c *stubKBWriteTierChecker) CheckWritableForKB(ctx context.Context, kbID string, kbTenantID uint64) (bool, error) {
	return c.fn(ctx, kbID, kbTenantID)
}

type recordingIMKnowledgeService struct {
	interfaces.KnowledgeService
	mu        sync.Mutex
	createdKB []string
	createdFn []string
}

func (s *recordingIMKnowledgeService) CreateKnowledgeFromFile(
	_ context.Context,
	kbID string,
	fh *multipart.FileHeader,
	_ map[string]string,
	_ *bool,
	_ string,
	_ []string,
	_ string,
	_ *types.KnowledgeProcessOverrides,
) (*types.Knowledge, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.createdKB = append(s.createdKB, kbID)
	s.createdFn = append(s.createdFn, fh.Filename)
	return &types.Knowledge{ID: "kn-1", KnowledgeBaseID: kbID, FileName: fh.Filename}, nil
}

type scopedInfoKBService struct {
	interfaces.KnowledgeBaseService
}

func (s *scopedInfoKBService) ListKnowledgeBases(ctx context.Context) ([]*types.KnowledgeBase, error) {
	uid, _ := types.UserIDFromContext(ctx)
	all := []*types.KnowledgeBase{
		{ID: "kb-dept-11", Name: "研发部公共规范库", TenantID: 11},
	}
	if uid == "user-rd-viewer" {
		all = append(all, &types.KnowledgeBase{ID: "kb-personal-viewer", Name: "我的个人笔记库", TenantID: 11})
	}
	// 同部门其他同事（如 user-colleague）的私有库不会出现在 ListKnowledgeBases(ctx) 中
	return all, nil
}

func TestIMZeroTrustBlocksViewerFileIngestionAndAllowsAdmin(t *testing.T) {
	knSvc := &recordingIMKnowledgeService{}
	svc := &Service{
		tenantService: &zeroTrustTenantLookup{
			tenants: map[uint64]*types.Tenant{
				11: {ID: 11, Name: "研发部"},
			},
		},
		knowledgeService: knSvc,
	}
	svc.SetKBWriteChecker(&stubKBWriteTierChecker{
		fn: func(ctx context.Context, _ string, kbTenantID uint64) (bool, error) {
			caller := types.CallerFromContext(ctx)
			return caller.TenantID == kbTenantID && caller.Role.HasPermission(types.TenantRoleAdmin), nil
		},
	})

	ch := &IMChannel{
		ID:              "ch-dept-11",
		TenantID:        11,
		Platform:        string(PlatformDingtalk),
		KnowledgeBaseID: "kb-dept-11",
		Enabled:         true,
	}
	attachment := &imDownloadedAttachment{
		fileName: "draft-note.md",
		content:  []byte("# 临时讨论记录"),
	}

	// 1) 普通部门员工（Viewer）发文件：仅作当轮附件，严禁写入部门知识库（P0-1）
	viewerCtx := types.WithCaller(context.Background(), types.Caller{TenantID: 11, UserID: "user-rd-viewer", Role: types.TenantRoleViewer})
	svc.processDownloadedFileToKnowledgeBase(viewerCtx, ch, attachment)
	assert.Empty(t, knSvc.createdKB, "viewer must never ingest chat attachments into department KB")

	// 2) 跨部门管理员（TenantID=12 Admin）发文件：同样严禁写入研发部知识库
	otherAdminCtx := types.WithCaller(context.Background(), types.Caller{TenantID: 12, UserID: "user-hr-admin", Role: types.TenantRoleAdmin})
	svc.processDownloadedFileToKnowledgeBase(otherAdminCtx, ch, attachment)
	assert.Empty(t, knSvc.createdKB, "cross-department admin must never ingest into another department KB")

	// 3) 本部门管理员（TenantID=11 Admin）发文件：通过写门禁，正常入库
	deptAdminCtx := types.WithCaller(context.Background(), types.Caller{TenantID: 11, UserID: "user-rd-admin", Role: types.TenantRoleAdmin})
	svc.processDownloadedFileToKnowledgeBase(deptAdminCtx, ch, attachment)
	require.Equal(t, []string{"kb-dept-11"}, knSvc.createdKB)
	assert.Equal(t, []string{"draft-note.md"}, knSvc.createdFn)
}

func TestIMZeroTrustInfoIsolatesPersonalKBAndAuditDedups(t *testing.T) {
	infoCmd := newInfoCommand(&scopedInfoKBService{})
	callerCtx := context.WithValue(context.Background(), types.UserIDContextKey, "user-rd-viewer")
	callerCtx = context.WithValue(callerCtx, types.TenantIDContextKey, uint64(11))

	res, err := infoCmd.Execute(callerCtx, &CommandContext{
		TenantID:  11,
		AgentName: "研发助手",
		CustomAgent: &types.CustomAgent{
			Name:   "研发助手",
			Config: types.CustomAgentConfig{KBSelectionMode: "all"},
		},
	}, nil)
	require.NoError(t, err)
	assert.Contains(t, res.Content, "研发部公共规范库")
	assert.Contains(t, res.Content, "我的个人笔记库")
	assert.NotContains(t, res.Content, "同事私密库")

	audit := &recordingIMAuditService{}
	svc := &Service{}
	svc.SetAuditLogger(audit)
	ch := &IMChannel{ID: "ch-1", TenantID: 1, Platform: string(PlatformDingtalk)}
	deny := IdentityResolution{Allowed: false, ZeroTrust: true, DenyReason: IMDenyUnmappedIdentity}

	// 60s 内同一外部成员重复触发拒绝只记 1 条审计，不同外部成员正常记录（P2-1）
	svc.recordIMAccessDenied(context.Background(), ch, &IncomingMessage{UserID: "spammer-1", ChatType: ChatTypeGroup}, deny)
	svc.recordIMAccessDenied(context.Background(), ch, &IncomingMessage{UserID: "spammer-1", ChatType: ChatTypeGroup}, deny)
	assert.Len(t, audit.logs, 1)

	svc.recordIMAccessDenied(context.Background(), ch, &IncomingMessage{UserID: "spammer-2", ChatType: ChatTypeGroup}, deny)
	assert.Len(t, audit.logs, 2)
}
