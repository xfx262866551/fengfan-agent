package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// companyParserEngineOverrides 解析文档解析引擎覆盖参数，取值顺序与
// modelService.modelScopeTenantID 完全同构（任务147/A73⑤，设计 §3.3③ / 风险 R4）：
//
//  1. 公司根租户的 ParserEngineConfig（非空时）——解析引擎配置已收归公司管理员，
//     部门库与员工个人库必须继承，否则管理员在总公司配好 MinerU/PaddleOCR 后，
//     部门与个人传文档时读不到地址与密钥；
//  2. 当前请求租户的 ParserEngineConfig（无根租户 / 根租户未配置 / 查询失败）。
//
// 凭证安全：两份配置都存放在 DB 密文中，必须经 ToOverridesMap() 输出解密后的
// 值。继承根租户不绕过解密路径，也不得把密文当明文下发。
func companyParserEngineOverrides(
	ctx context.Context,
	tenantService interfaces.TenantService,
	current *types.Tenant,
) map[string]string {
	return CompanyParserEngineOverrides(ctx, tenantService, current)
}

// CompanyParserEngineOverrides 解析文档解析引擎覆盖参数，取值顺序为：
// 1. 公司根租户 ParserEngineConfig（非空时）；2. 当前请求租户 ParserEngineConfig。
func CompanyParserEngineOverrides(
	ctx context.Context,
	tenantService interfaces.TenantService,
	current *types.Tenant,
) map[string]string {
	if tenantService != nil {
		if root, err := tenantService.GetCompanyRootTenant(ctx); err == nil &&
			root != nil && root.ParserEngineConfig != nil {
			if overrides := root.ParserEngineConfig.ToOverridesMap(); len(overrides) > 0 {
				return overrides
			}
		}
	}
	if current != nil {
		return current.ParserEngineConfig.ToOverridesMap()
	}
	return nil
}

// companyChatParserEngine 解析会话级文档的解析引擎选择，取值顺序同
// companyParserEngineOverrides：先公司根租户的 ChatParserEngineRules，
// 无匹配再回退当前租户。
func companyChatParserEngine(
	ctx context.Context,
	tenantService interfaces.TenantService,
	current *types.Tenant,
	fileType string,
) string {
	return CompanyChatParserEngine(ctx, tenantService, current, fileType)
}

// CompanyChatParserEngine 解析会话级文档的解析引擎选择。
func CompanyChatParserEngine(
	ctx context.Context,
	tenantService interfaces.TenantService,
	current *types.Tenant,
	fileType string,
) string {
	if tenantService != nil {
		if root, err := tenantService.GetCompanyRootTenant(ctx); err == nil &&
			root != nil && root.ParserEngineConfig != nil {
			if engine := root.ParserEngineConfig.ResolveChatParserEngine(fileType); engine != "" {
				return engine
			}
		}
	}
	if current != nil {
		return current.ParserEngineConfig.ResolveChatParserEngine(fileType)
	}
	return ""
}
