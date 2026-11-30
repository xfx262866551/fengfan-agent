package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// WireEntityAliasExpansion 把实体别名扩容器与 enterprise.graph_hybrid_retrieval
// 开关接到知识库检索链路上（任务176/A87）。
//
// 与 WireEnterpriseTierWriteGate 同一写法：先断言到具体实现，再调用导出的
// With* 方法。这里只有**具体类型断言**（`svc.(*knowledgeBaseService)`），没有
// `. (interface{...})` 匿名接口断言，符合任务174 的容器契约。
//
// 开关默认关闭：未装配或未开启时检索行为与任务 175 基线完全一致。
func WireEntityAliasExpansion(
	svc interfaces.KnowledgeBaseService,
	expander EntityAliasExpansionSource,
	settings interfaces.SystemSettingService,
) {
	kbs, ok := svc.(*knowledgeBaseService)
	if !ok {
		return
	}
	kbs.WithEntityAliasExpander(expander)
	// 任务176b/A87⑤：图谱子图召回默认不接线——由 WireGraphSubgraphRecaller 单独装配。
	// 保持这里不动，是为了让「开开关但不接图谱」也仍是一个合法状态（176 基线）。
	//
	// 顺带把真正的层级写门与根租户读取能力装到词表服务上（任务176/177 返工 P1-5）：
	// CheckWritableForKB 只存在于 *knowledgeBaseService 上，容器解析不到它作为
	// 独立类型；根租户读取则走 kbs.tenantRepo（同一处装配，省一次 Invoke）。
	// 这里用**具体类型断言** *EntityAliasService，不再用匿名接口断言——签名漂移时
	// 匿名断言会静默 false 且零报错（任务174 契约点名过）。
	if aliasSvc, ok := expander.(*EntityAliasService); ok {
		aliasSvc.WithKBWriteGate(kbs)
		if kbs.tenantRepo != nil {
			aliasSvc.WithRootTenantGetter(kbs.tenantRepo)
		}
	}
	if settings == nil {
		// 没有设置服务时按默认关闭处理：宁可不开，也不在缺配置的环境里
		// 擅自改变检索行为。
		kbs.WithGraphHybridRetrievalGate(func(context.Context) bool { return false })
		return
	}
	kbs.WithGraphHybridRetrievalGate(func(ctx context.Context) bool {
		return settings.GetBool(ctx,
			types.GraphHybridRetrievalSettingKey,
			types.GraphHybridRetrievalEnvName, false)
	})
}

// WirePortalScopeAuthorizer 把 A32 层级写门装到门户服务上（任务179/A90）。
//
// 与 WireExpiryPolicyWriteGate 同一写法：具体类型断言（不是匿名接口断言）。
// 门户的「跨部门不得代发」正是靠这道写门落地——CheckWritableForKB 只存在于
// *knowledgeBaseService 上，容器解析不到它作为独立 Provider。
func WirePortalScopeAuthorizer(
	svc interfaces.KnowledgeBaseService, portals *WikiPortalService,
) {
	if portals == nil {
		return
	}
	kbs, ok := svc.(*knowledgeBaseService)
	if !ok {
		return
	}
	portals.WithPortalScopeAuthorizer(kbs)
}

// WireExpiryPolicyWriteGate 把 A32 层级写门装到过期策略服务上（任务177/A88）。
//
// 与 WireEntityAliasExpansion 同一写法：具体类型断言（不是匿名接口断言），
// 拿到 *knowledgeBaseService 后直接调用导出的 WithKBWriteGate。
// CheckWritableForKB 只存在于具体实现上，容器无法把它作为独立 Provider 解析。
func WireExpiryPolicyWriteGate(
	svc interfaces.KnowledgeBaseService, policy *ExpiryPolicyService,
) {
	if policy == nil {
		return
	}
	kbs, ok := svc.(*knowledgeBaseService)
	if !ok {
		return
	}
	policy.WithKBWriteGate(kbs)
}

// WireGraphSubgraphRecaller 把图谱子图召回接到检索链路（任务176b/A87⑤）。
//
// 与 WireEntityAliasExpansion 同一写法：**具体类型断言**（不是匿名接口断言），
// 拿到 *knowledgeBaseService 后直接调用导出的 WithGraphSubgraphRecaller。
// 容器里 GraphSearchService 早已 Provide，这里只是把它交给知识库服务。
//
// 传 nil 或类型不符时静默跳过：图谱是可选增益，未配置时检索必须照常工作。
func WireGraphSubgraphRecaller(
	svc interfaces.KnowledgeBaseService, recaller GraphSubgraphRecaller,
) {
	if recaller == nil {
		return
	}
	kbs, ok := svc.(*knowledgeBaseService)
	if !ok {
		return
	}
	kbs.WithGraphSubgraphRecaller(recaller)
}
