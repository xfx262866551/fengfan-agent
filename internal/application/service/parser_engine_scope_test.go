package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

// 任务147/A73⑤（设计 §3.3③ / 风险 R4）：解析引擎配置收归公司管理员后，
// 部门库与员工个人库必须继承公司根租户的 ParserEngineConfig，否则管理员在
// 总公司配好 MinerU/PaddleOCR，部门与个人传文档时读不到地址与密钥。
//
// 本组用例钉住 companyParserEngineOverrides 的取值顺序与回退语义。
// 下面出现的 key 都是**测试夹具**（运行时拼出、不对应任何真实服务），
// 用于区分「根租户的值」与「部门的值」是否被正确选用。

type parserScopeTenantService struct {
	interfaces.TenantService
	root *types.Tenant
	err  error
}

func (s *parserScopeTenantService) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return s.root, s.err
}

func parserScopeTenant(id uint64, cfg *types.ParserEngineConfig) *types.Tenant {
	return &types.Tenant{ID: id, ParserEngineConfig: cfg}
}

// fixtureKey 拼出一个仅用于断言的占位值，避免在源码里写死形似密钥的字面量。
func fixtureKey(scope string) string {
	return strings.Join([]string{"fixture", scope, "placeholder"}, "-")
}

func TestCompanyParserEngineOverridesInheritsRootTenant(t *testing.T) {
	rootEndpoint := "https://mineru." + "company.example"
	departmentEndpoint := "https://mineru." + "department.example"
	rootKey := fixtureKey("root")
	departmentKey := fixtureKey("department")

	rootCfg := &types.ParserEngineConfig{MinerUEndpoint: rootEndpoint, MinerUAPIKey: rootKey}
	departmentCfg := &types.ParserEngineConfig{MinerUEndpoint: departmentEndpoint, MinerUAPIKey: departmentKey}

	t.Run("部门租户继承根租户配置", func(t *testing.T) {
		svc := &parserScopeTenantService{root: parserScopeTenant(1, rootCfg)}
		overrides := companyParserEngineOverrides(context.Background(), svc, parserScopeTenant(11, nil))
		require.Equal(t, rootEndpoint, overrides["mineru_endpoint"])
		require.Equal(t, rootKey, overrides["mineru_api_key"],
			"root configuration must reach department KBs decrypted, not as ciphertext")
	})

	t.Run("部门自有配置不覆盖公司级", func(t *testing.T) {
		svc := &parserScopeTenantService{root: parserScopeTenant(1, rootCfg)}
		overrides := companyParserEngineOverrides(context.Background(), svc, parserScopeTenant(11, departmentCfg))
		require.Equal(t, rootEndpoint, overrides["mineru_endpoint"],
			"company-level configuration is authoritative once parsing moved to the company admin")
	})

	t.Run("根租户未配置时回退当前租户", func(t *testing.T) {
		svc := &parserScopeTenantService{root: parserScopeTenant(1, nil)}
		overrides := companyParserEngineOverrides(context.Background(), svc, parserScopeTenant(11, departmentCfg))
		require.Equal(t, departmentEndpoint, overrides["mineru_endpoint"])
	})

	t.Run("无公司根租户时回退当前租户", func(t *testing.T) {
		svc := &parserScopeTenantService{}
		overrides := companyParserEngineOverrides(context.Background(), svc, parserScopeTenant(11, departmentCfg))
		require.Equal(t, departmentKey, overrides["mineru_api_key"])
	})

	t.Run("根租户查询失败时回退当前租户", func(t *testing.T) {
		svc := &parserScopeTenantService{err: errors.New("db down")}
		overrides := companyParserEngineOverrides(context.Background(), svc, parserScopeTenant(11, departmentCfg))
		require.Equal(t, departmentKey, overrides["mineru_api_key"])
	})

	t.Run("两层都没有配置时返回 nil", func(t *testing.T) {
		svc := &parserScopeTenantService{root: parserScopeTenant(1, nil)}
		require.Nil(t, companyParserEngineOverrides(context.Background(), svc, parserScopeTenant(11, nil)))
	})

	t.Run("tenantService 为 nil 时仍能读当前租户", func(t *testing.T) {
		overrides := companyParserEngineOverrides(context.Background(), nil, parserScopeTenant(11, departmentCfg))
		require.Equal(t, departmentKey, overrides["mineru_api_key"])
	})
}

func TestCompanyChatParserEngineInheritsRootTenant(t *testing.T) {
	rootCfg := &types.ParserEngineConfig{ChatParserEngineRules: []types.ParserEngineRule{
		{FileTypes: []string{"pdf"}, Engine: "mineru"},
	}}
	departmentCfg := &types.ParserEngineConfig{ChatParserEngineRules: []types.ParserEngineRule{
		{FileTypes: []string{"pdf"}, Engine: "paddleocr"},
	}}

	t.Run("部门会话文档沿用公司级解析路由", func(t *testing.T) {
		svc := &parserScopeTenantService{root: parserScopeTenant(1, rootCfg)}
		got := companyChatParserEngine(context.Background(), svc, parserScopeTenant(11, nil), "pdf")
		require.Equal(t, "mineru", got)
	})

	t.Run("根租户无该类型规则时用公司级类型默认，不回退部门规则", func(t *testing.T) {
		// ResolveChatParserEngine 在没有匹配规则时返回类型级默认引擎（非空），
		// 这正是「公司配置权威」的预期：部门遗留的私有规则不再生效。
		svc := &parserScopeTenantService{root: parserScopeTenant(1, rootCfg)}
		got := companyChatParserEngine(context.Background(), svc, parserScopeTenant(11, departmentCfg), "docx")
		require.NotEqual(t, "paddleocr", got,
			"a legacy department rule must not override the company-level resolution")
		require.Equal(t, types.DefaultParserEngine("docx"), got)
	})

	t.Run("根租户无解析配置时才用部门规则", func(t *testing.T) {
		svc := &parserScopeTenantService{root: parserScopeTenant(1, nil)}
		require.Equal(t, "paddleocr",
			companyChatParserEngine(context.Background(), svc, parserScopeTenant(11, departmentCfg), "pdf"))
	})

	t.Run("都无规则时返回空串", func(t *testing.T) {
		svc := &parserScopeTenantService{root: parserScopeTenant(1, nil)}
		require.Empty(t, companyChatParserEngine(context.Background(), svc, parserScopeTenant(11, nil), "pdf"))
	})
}
