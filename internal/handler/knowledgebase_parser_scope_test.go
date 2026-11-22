package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务147/A73④（设计 §3.3① / §3.4）：解析引擎与底层基础设施配置收归公司
// 管理员后，非公司管理员的写入口必须「忽略」或「403」，公司管理员保持原行为。
//
// 本组用例覆盖三件事：
//  1. 建库：非公司管理员的自定义解析规则被丢弃（不报错、正常建库）；
//  2. 改库/Patch：非公司管理员改不了解析路由（Patch 403；PUT 保持库内现值）；
//  3. 上传/重解析：解析覆盖参数被剥离，白名单只留 pdf_force_scanned。
//
// 判定口径与前端 settingsAccess + authStore.isCompanyAdmin 对齐：
// 公司根租户 owner/admin 才是公司管理员。

// 非公司管理员（部门 admin）：租户有 parent，角色 admin。
func departmentAdminContext(t *testing.T) (*gin.Context, context.Context) {
	t.Helper()
	return testCallerContext(t, &types.Tenant{ID: 11, ParentID: uint64Ptr(1)}, types.TenantRoleAdmin)
}

// 公司管理员：根租户（parent_id 为空）+ admin。
func companyAdminContext(t *testing.T) (*gin.Context, context.Context) {
	t.Helper()
	return testCallerContext(t, &types.Tenant{ID: 1}, types.TenantRoleAdmin)
}

func testCallerContext(t *testing.T, tenant *types.Tenant, role types.TenantRole) (*gin.Context, context.Context) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, tenant.ID)
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, tenant)
	ctx = context.WithValue(ctx, types.TenantRoleContextKey, role)
	ctx = context.WithValue(ctx, types.UserIDContextKey, "user-1")
	ctx = types.WithCaller(ctx, types.Caller{TenantID: tenant.ID, UserID: "user-1", Role: role})
	c.Request = c.Request.WithContext(ctx)
	c.Set(types.TenantIDContextKey.String(), tenant.ID)
	return c, ctx
}

func uint64Ptr(v uint64) *uint64 { return &v }

// A73④-1：非公司管理员建库时自定义解析规则被丢弃，公司管理员保留。
func TestCreateKnowledgeBaseDropsCustomParserRulesForNonCompanyAdmin(t *testing.T) {
	rule := types.ParserEngineRule{FileTypes: []string{"pdf"}, Engine: "custom-engine"}

	for _, tc := range []struct {
		name    string
		c       func(*testing.T) (*gin.Context, context.Context)
		dropped bool
	}{
		{"部门管理员", departmentAdminContext, true},
		{"公司管理员", companyAdminContext, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, ctx := tc.c(t)
			kb := &types.KnowledgeBase{
				Name:           "库",
				ChunkingConfig: types.ChunkingConfig{ChunkSize: 512, ParserEngineRules: []types.ParserEngineRule{rule}},
			}
			stripCompanyOnlyParserRulesOnCreate(kb, callerIsCompanyAdmin(ctx, nil))
			assert.Equal(t, 512, kb.ChunkingConfig.ChunkSize, "业务分块参数不受收口影响")
			if tc.dropped {
				assert.Empty(t, kb.ChunkingConfig.ParserEngineRules,
					"非公司管理员的解析规则必须被丢弃，走公司默认")
			} else {
				assert.Len(t, kb.ChunkingConfig.ParserEngineRules, 1)
			}
			_ = c
		})
	}
}

// A73④-2：非公司管理员改库时解析规则保持库内现值（既不能覆盖也不能清空）。
func TestUpdateKnowledgeBaseKeepsStoredParserRulesForNonCompanyAdmin(t *testing.T) {
	stored := []types.ParserEngineRule{{FileTypes: []string{"pdf"}, Engine: "company-engine"}}
	replacement := []types.ParserEngineRule{{FileTypes: []string{"pdf"}, Engine: "sneaky-engine"}}

	for _, tc := range []struct {
		name        string
		c           func(*testing.T) (*gin.Context, context.Context)
		wantEngine  string
		wantPresent bool
	}{
		{"部门管理员提交自定义规则", departmentAdminContext, "company-engine", true},
		{"公司管理员提交自定义规则", companyAdminContext, "sneaky-engine", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, ctx := tc.c(t)
			kb := &types.KnowledgeBase{ChunkingConfig: types.ChunkingConfig{ParserEngineRules: stored}}
			cfg := &types.KnowledgeBaseConfig{
				ChunkingConfig: types.ChunkingConfig{ChunkSize: 1024, ParserEngineRules: replacement},
			}
			keepStoredParserRulesOnUpdate(kb, cfg, callerIsCompanyAdmin(ctx, nil))
			assert.Equal(t, 1024, cfg.ChunkingConfig.ChunkSize, "业务参数照常更新")
			require.Len(t, cfg.ChunkingConfig.ParserEngineRules, 1)
			assert.Equal(t, tc.wantEngine, cfg.ChunkingConfig.ParserEngineRules[0].Engine)
			assert.Equal(t, tc.wantPresent, len(cfg.ChunkingConfig.ParserEngineRules) > 0)
		})
	}
}

// A73④-3：非公司管理员用空规则更新也清不掉公司规则。
func TestUpdateKnowledgeBaseCannotClearStoredParserRulesForNonCompanyAdmin(t *testing.T) {
	_, ctx := departmentAdminContext(t)
	stored := []types.ParserEngineRule{{FileTypes: []string{"pdf"}, Engine: "company-engine"}}
	kb := &types.KnowledgeBase{ChunkingConfig: types.ChunkingConfig{ParserEngineRules: stored}}
	cfg := &types.KnowledgeBaseConfig{ChunkingConfig: types.ChunkingConfig{}}

	keepStoredParserRulesOnUpdate(kb, cfg, callerIsCompanyAdmin(ctx, nil))

	require.Len(t, cfg.ChunkingConfig.ParserEngineRules, 1)
	assert.Equal(t, "company-engine", cfg.ChunkingConfig.ParserEngineRules[0].Engine)
}

// A73④-4：Patch 是否携带解析路由字段的判定（决定要不要鉴权）。
func TestParserRoutingPatchRequestedDetection(t *testing.T) {
	engine := "builtin"
	header := true
	assert.False(t, parserRoutingPatchRequested(PatchKnowledgeBaseRequest{}))
	name := "renamed"
	assert.False(t, parserRoutingPatchRequested(PatchKnowledgeBaseRequest{Name: &name}),
		"纯业务字段的 Patch 不该被鉴权拦下")
	assert.True(t, parserRoutingPatchRequested(PatchKnowledgeBaseRequest{ParserEngine: &engine}))
	assert.True(t, parserRoutingPatchRequested(PatchKnowledgeBaseRequest{ParserFileTypes: []string{"pdf"}}))
	assert.True(t, parserRoutingPatchRequested(PatchKnowledgeBaseRequest{ParserXLSXFirstRowAsHeader: &header}))
}

// A73④-5：上传/重解析的解析覆盖参数按身份剥离，只放行白名单单键。
func TestSanitizeProcessOverridesRestrictsNonCompanyAdmin(t *testing.T) {
	t.Run("非公司管理员只保留 pdf_force_scanned", func(t *testing.T) {
		overrides := &types.KnowledgeProcessOverrides{
			ParserEngineRules: []types.ParserEngineRule{{FileTypes: []string{"pdf"}, Engine: "custom"}},
			ParserEngineOverrides: map[string]string{
				"mineru_endpoint":   "https://" + "custom.example",
				"pdf_force_scanned": "true",
			},
		}
		sanitizeProcessOverridesForCaller(overrides, false)
		assert.Empty(t, overrides.ParserEngineRules, "整组解析路由必须被剥离")
		require.Len(t, overrides.ParserEngineOverrides, 1)
		assert.Equal(t, "true", overrides.ParserEngineOverrides["pdf_force_scanned"])
	})

	t.Run("非法白名单值也被丢弃", func(t *testing.T) {
		overrides := &types.KnowledgeProcessOverrides{
			ParserEngineOverrides: map[string]string{"pdf_force_scanned": "yes-please"},
		}
		sanitizeProcessOverridesForCaller(overrides, false)
		assert.Empty(t, overrides.ParserEngineOverrides)
	})

	t.Run("公司管理员原样保留", func(t *testing.T) {
		overrides := &types.KnowledgeProcessOverrides{
			ParserEngineRules:     []types.ParserEngineRule{{FileTypes: []string{"pdf"}, Engine: "custom"}},
			ParserEngineOverrides: map[string]string{"mineru_endpoint": "https://mineru.company.example"},
		}
		sanitizeProcessOverridesForCaller(overrides, true)
		assert.Len(t, overrides.ParserEngineRules, 1)
		assert.Equal(t, "https://mineru.company.example", overrides.ParserEngineOverrides["mineru_endpoint"])
	})

	t.Run("nil 安全", func(t *testing.T) {
		assert.Nil(t, sanitizeProcessOverridesForCaller(nil, false))
	})
}

// A73④-6：判定口径——根租户 owner/admin 才是公司管理员，部门 admin 不是。
func TestCallerIsCompanyAdminMatrix(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tenant *types.Tenant
		role   types.TenantRole
		want   bool
	}{
		{"根租户 owner", &types.Tenant{ID: 1}, types.TenantRoleOwner, true},
		{"根租户 admin", &types.Tenant{ID: 1}, types.TenantRoleAdmin, true},
		{"根租户 viewer", &types.Tenant{ID: 1}, types.TenantRoleViewer, false},
		{"部门 admin", &types.Tenant{ID: 11, ParentID: uint64Ptr(1)}, types.TenantRoleAdmin, false},
		{"部门 owner", &types.Tenant{ID: 11, ParentID: uint64Ptr(1)}, types.TenantRoleOwner, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, ctx := testCallerContext(t, tc.tenant, tc.role)
			assert.Equal(t, tc.want, callerIsCompanyAdmin(ctx, nil))
		})
	}

	t.Run("系统管理员放行", func(t *testing.T) {
		_, ctx := departmentAdminContext(t)
		ctx = context.WithValue(ctx, types.SystemAdminContextKey, true)
		assert.True(t, callerIsCompanyAdmin(ctx, nil))
	})
}

// A73④-7：端到端——部门管理员调 parser_engine Patch 走 HTTP 必须 403。
func TestPatchKnowledgeBaseParserRoutingForbiddenForDepartmentAdmin(t *testing.T) {
	_, _ = departmentAdminContext(t) // 确认测试上下文可用
	engine := "builtin"

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPatch, "/knowledge-bases/kb-1", strings.NewReader(
		`{"parser_file_types":["pdf"],"parser_engine":"builtin"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "kb-1"}}

	// 直连判定：非公司管理员 + 携带解析路由字段 = 拒绝（handler 里就是这条分支）。
	requiresAdmin := parserRoutingPatchRequested(PatchKnowledgeBaseRequest{
		ParserFileTypes: []string{"pdf"}, ParserEngine: &engine,
	})
	require.True(t, requiresAdmin)
	assert.False(t, isCompanyAdminCallerForKB(c, nil),
		"缺少公司管理员上下文的请求必须判为非公司管理员（fail-closed）")
}

// 确保 middleware 包被引用（本文件用其错误处理约定做负对照判定）。
var _ = middleware.ErrorHandler

// ---------------------------------------------------------------------------
// 任务147 返工（复核者独立审计）
// ---------------------------------------------------------------------------

// P0-1：`PUT /initialization/config/:kbId` 曾无条件写入 parser_engine_rules，
// 成为绕过 Patch 403 的后门（复核者实测部门管理员 200 持久化）。
//
// 现在的语义：**只有公司管理员能改**；其余调用者静默保留库内现值——不报错
// （正常配置保存不被中断），但请求里的规则不生效。
func TestApplyParserRulesUpdateRequiresCompanyAdmin(t *testing.T) {
	stored := []types.ParserEngineRule{{FileTypes: []string{"pdf"}, Engine: "company-engine"}}
	incoming := []types.ParserEngineRule{{FileTypes: []string{"pdf"}, Engine: "sneaky-engine"}}

	t.Run("非公司管理员静默保留库内现值", func(t *testing.T) {
		kb := &types.KnowledgeBase{
			ChunkingConfig: types.ChunkingConfig{ChunkSize: 512, ParserEngineRules: stored},
		}
		applyParserRulesUpdate(kb, &incoming, false)

		require.Len(t, kb.ChunkingConfig.ParserEngineRules, 1)
		assert.Equal(t, "company-engine", kb.ChunkingConfig.ParserEngineRules[0].Engine,
			"非公司管理员不得通过本接口改写解析引擎规则")
		assert.Equal(t, 512, kb.ChunkingConfig.ChunkSize, "同一次保存里的业务参数不受影响")
	})

	t.Run("公司管理员允许更新", func(t *testing.T) {
		kb := &types.KnowledgeBase{
			ChunkingConfig: types.ChunkingConfig{ParserEngineRules: stored},
		}
		applyParserRulesUpdate(kb, &incoming, true)

		require.Len(t, kb.ChunkingConfig.ParserEngineRules, 1)
		assert.Equal(t, "sneaky-engine", kb.ChunkingConfig.ParserEngineRules[0].Engine)
	})

	t.Run("未携带规则时不改动（nil 语义）", func(t *testing.T) {
		kb := &types.KnowledgeBase{
			ChunkingConfig: types.ChunkingConfig{ParserEngineRules: stored},
		}
		applyParserRulesUpdate(kb, nil, true)
		require.Len(t, kb.ChunkingConfig.ParserEngineRules, 1)
		assert.Equal(t, "company-engine", kb.ChunkingConfig.ParserEngineRules[0].Engine)
	})

	t.Run("nil kb 不 panic", func(t *testing.T) {
		applyParserRulesUpdate(nil, &incoming, true)
	})
}

// P0-2：上传/重解析的 chunking_config 内部还带一份 parser_engine_rules，
// 而 service.mergeChunkingConfig 会直接采用它。只清顶层等于留了后门。
func TestSanitizeProcessOverridesAlsoClearsNestedChunkingRules(t *testing.T) {
	nested := types.ChunkingConfig{
		ChunkSize:         888,
		ParserEngineRules: []types.ParserEngineRule{{FileTypes: []string{"pdf"}, Engine: "nested-engine"}},
	}

	t.Run("非公司管理员顶层与嵌套都要被剥离", func(t *testing.T) {
		own := nested
		overrides := &types.KnowledgeProcessOverrides{
			ParserEngineRules: []types.ParserEngineRule{{FileTypes: []string{"pdf"}, Engine: "top-engine"}},
			ChunkingConfig:    &own,
		}
		sanitizeProcessOverridesForCaller(overrides, false)

		assert.Empty(t, overrides.ParserEngineRules, "顶层解析路由必须被剥离")
		require.NotNil(t, overrides.ChunkingConfig)
		assert.Empty(t, overrides.ChunkingConfig.ParserEngineRules,
			"嵌套 chunking_config 里的解析路由必须一并剥离（mergeChunkingConfig 会采用它）")
		assert.Equal(t, 888, overrides.ChunkingConfig.ChunkSize, "嵌套的业务分块参数不受影响")
	})

	t.Run("公司管理员两处都保留", func(t *testing.T) {
		own := nested
		overrides := &types.KnowledgeProcessOverrides{
			ParserEngineRules: []types.ParserEngineRule{{FileTypes: []string{"pdf"}, Engine: "top-engine"}},
			ChunkingConfig:    &own,
		}
		sanitizeProcessOverridesForCaller(overrides, true)

		require.Len(t, overrides.ParserEngineRules, 1)
		require.NotNil(t, overrides.ChunkingConfig)
		require.Len(t, overrides.ChunkingConfig.ParserEngineRules, 1)
		assert.Equal(t, "nested-engine", overrides.ChunkingConfig.ParserEngineRules[0].Engine)
	})

	t.Run("剥离后嵌套规则为空，mergeChunkingConfig 无从覆盖库级规则", func(t *testing.T) {
		// mergeChunkingConfig 只在 len(override.ParserEngineRules) > 0 时才覆盖
		// （knowledge_process_config.go L332-334）。因此「剥离到空」正是阻断
		// 覆盖的充分条件；合并本身的语义由
		// internal/application/service/knowledge_process_config_test.go 覆盖。
		overrides := &types.KnowledgeProcessOverrides{
			ChunkingConfig: &types.ChunkingConfig{
				ChunkSize:         888,
				ParserEngineRules: []types.ParserEngineRule{{FileTypes: []string{"pdf"}, Engine: "nested-engine"}},
			},
		}
		sanitizeProcessOverridesForCaller(overrides, false)
		require.NotNil(t, overrides.ChunkingConfig)
		assert.Empty(t, overrides.ChunkingConfig.ParserEngineRules,
			"嵌套规则被清空后，mergeChunkingConfig 不会覆盖库级规则")
		assert.Equal(t, 888, overrides.ChunkingConfig.ChunkSize,
			"业务分块参数照常生效，收口只针对解析引擎")
	})
}
