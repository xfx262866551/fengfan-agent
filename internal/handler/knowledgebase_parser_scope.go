package handler

import (
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// 任务147/A73④（设计 §3.3① / D4）：知识库解析引擎与底层基础设施配置收口。
//
// 背景：`parser` / `vectorstore` / `storage` / `models` 属于基础设施配置，已
// 收归公司管理员（前端只留入口给公司管理员）。前端隐藏不是安全边界，因此后端
// 在写入口做三件事：
//
//  1. 非公司管理员**创建**库：丢弃请求体里的自定义解析引擎规则，走公司默认；
//  2. 非公司管理员**更新**库：保留库原有的解析引擎规则不变（不能借更新清空或
//     改写公司策略）；
//  3. 非公司管理员**调用专属解析路由 Patch**：直接 403——该接口的语义就是
//     「改解析引擎」，非公司管理员没有这个权限。
//
// 判定统一走 callerIsCompanyAdmin，普通路径只读上下文（0 额外 DB 查询）。

// isCompanyAdminCallerForKB 是 handler 侧的便捷包装：统一从 gin.Context
// 取请求上下文，避免每个入口各写一遍。
func isCompanyAdminCallerForKB(c *gin.Context, orgSvc interfaces.OrgStructureService) bool {
	if c == nil {
		return false
	}
	return callerIsCompanyAdmin(c.Request.Context(), orgSvc)
}

// stripCompanyOnlyParserRulesOnCreate 在非公司管理员建库时丢弃自定义解析引擎
// 配置。
//
// 只动解析引擎相关字段：分块策略、语言、父子分块等业务参数保持原样——它们是
// 库所有者的正当选择，不属于基础设施收口范围。
func stripCompanyOnlyParserRulesOnCreate(kb *types.KnowledgeBase, companyAdmin bool) {
	if companyAdmin || kb == nil {
		return
	}
	kb.ChunkingConfig.ParserEngineRules = nil
}

// keepStoredParserRulesOnUpdate 在非公司管理员更新库时，把库原有的解析引擎
// 规则写回待更新配置。
//
// 语义：非公司管理员可以改分块等业务参数，但解析引擎规则必须保持库内现值——
// 既不能用请求体覆盖成自定义引擎，也不能用空值把公司规则清掉。
func keepStoredParserRulesOnUpdate(
	kb *types.KnowledgeBase, cfg *types.KnowledgeBaseConfig, companyAdmin bool,
) {
	if companyAdmin || kb == nil || cfg == nil {
		return
	}
	cfg.ChunkingConfig.ParserEngineRules = kb.ChunkingConfig.ParserEngineRules
}

// parserRoutingPatchRequested 判断一次 Patch 是否在动解析引擎路由。
//
// 只判「是否携带解析路由字段」，不判值：即便传的是空串（语义为"清除路由"），
// 也属于只有公司管理员能做的动作。
func parserRoutingPatchRequested(patch PatchKnowledgeBaseRequest) bool {
	return patch.ParserFileTypes != nil || patch.ParserEngine != nil ||
		patch.ParserXLSXFirstRowAsHeader != nil
}

// sanitizeUploadParserOverrides 在非公司管理员上传/重解析时清理解析引擎相关
// 覆盖参数，只保留业务白名单键。
//
// 白名单只有一个：pdf_force_scanned（"true"/"false"）——它对应「扫描件识别
// 不佳」的真实业务诉求，但不暴露任何引擎品牌与技术参数。
func sanitizeUploadParserOverrides(overrides map[string]string, companyAdmin bool) map[string]string {
	if companyAdmin || len(overrides) == 0 {
		return overrides
	}
	cleaned := make(map[string]string, 1)
	if raw, ok := overrides["pdf_force_scanned"]; ok {
		value := strings.ToLower(strings.TrimSpace(raw))
		if value == "true" || value == "false" {
			cleaned["pdf_force_scanned"] = value
		}
	}
	if len(cleaned) == 0 {
		return nil
	}
	return cleaned
}

// applyParserRulesUpdate 决定一次「配置写入」是否真的改写解析引擎规则。
//
// 任务147 返工 P0-1：`PUT /initialization/config/:kbId` 原先无条件写
// `kb.ChunkingConfig.ParserEngineRules`，成了绕过 Patch 403 的后门。这里把判断
// 收敛成一处纯函数，便于单测直接验证「非公司管理员拿不到写入权」。
//
// 语义与非公司管理员的其他入口一致：**静默保留库内现值**——不报错（不打断正常
// 配置保存），但请求里的规则不生效。
func applyParserRulesUpdate(
	kb *types.KnowledgeBase, incoming *[]types.ParserEngineRule, companyAdmin bool,
) {
	if kb == nil || incoming == nil || !companyAdmin {
		return
	}
	kb.ChunkingConfig.ParserEngineRules = *incoming
}

// sanitizeProcessOverridesForCaller 是上传/重解析链路的统一入口：非公司管理员
// 时把解析引擎相关字段从 KnowledgeProcessOverrides 中剥掉。
//
// 注意这里清的是「覆盖参数」而不是「库配置」：库级规则已由建库/改库入口收口，
// 上传时的这几条是另一条可以绕过公司策略的路径——parser_engine_rules 会整组
// 覆盖解析路由，parser_engine_overrides 会把自定义端点/密钥塞进 docreader。
//
// 任务147 返工 P0-2（复核者实测嵌套绕过）：顶层 ParserEngineRules 之外，
// chunking_config 内部还带一份 ParserEngineRules，而
// service.mergeChunkingConfig 会直接采用它（knowledge_process_config.go
// L332-334）。只清顶层等于留了后门，两处必须一起清。
func sanitizeProcessOverridesForCaller(
	overrides *types.KnowledgeProcessOverrides, companyAdmin bool,
) *types.KnowledgeProcessOverrides {
	if companyAdmin || overrides == nil {
		return overrides
	}
	overrides.ParserEngineRules = nil
	if overrides.ChunkingConfig != nil {
		overrides.ChunkingConfig.ParserEngineRules = nil
	}
	overrides.ParserEngineOverrides = sanitizeUploadParserOverrides(overrides.ParserEngineOverrides, false)
	return overrides
}
