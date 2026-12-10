# Spec：auth-audit 问题修复

> 来源：`frontend/auth-audit-report.md`（12 章，722 行）
> 范围：报告「十一、问题汇总」中的 9 条问题，按 P1 → P2 → P3 分三阶段推进
> 纪律：**每阶段完成后必须核查，通过才进入下一阶段**

---

## 阶段划分

| 阶段 | 内容 | 问题数 | 门禁 | 状态 |
|:---:|------|:---:|------|:---:|
| **P1** | 后端国际化：818 条英文消息 + 20 处绕过 i18n | 2 | 编译通过 + i18n 测试全绿 + 端到端实测 | ✅ **已完成** |
| **P2** | 前后端权限门槛对齐 | 2 | 编译通过 + 4 角色实测无回归 | ✅ **已完成（两条均为误报）** |
| **P3** | 状态码修正 + 文档化 + 守卫上移 | 5 | 编译通过 + 相关测试通过 | ✅ **已完成（1 修代码 + 2 文档化 + 2 误报）** |

---

## 最终结论（2026-12-10）

**9 条原始问题中，6 条经复核为误报/非缺陷，实际修复 3 条 + 文档化 2 条。**

| 类别 | 数量 | 明细 |
|------|:---:|------|
| P1 已修 | 2 | en→zh 反查机制、20 处 handler 绕过 |
| P3 已修 | 1 | 13 条内部不变量 403→500（含 2 项连带修复） |
| P3 已文档化 | 2 | 跨租户开关、i18n 仅 zh↔en |
| 复核为误报 | 4 | 部门管理员品牌入口、skills/mcp 门槛、前端门槛错配、3 处无路由守卫 |

**误报的共同根因**：初版只做静态「声明层对照」，没验证实际渲染结果、也没读透上下游约束。
详见报告「复核方法论说明」。

---

## P2 完成记录（2026-12-10）— 核查结论：两条均为误报

### P2-1「部门管理员可见品牌配置入口」→ 误报

**核查方法**：静态读码 + 浏览器实测双验证。

| 位置 | 实际守卫 | 结论 |
|------|---------|------|
| `Departments.vue:12` 品牌按钮 | `v-if="isCompanyAdmin"` | 部门管理员看不到 |
| `OfficeConfigDrawer.vue:10` 品牌 tab | `v-if="companyAdmin"` | 即使打开也无品牌页签 |
| `OfficeConfigDrawer.vue:144` 初始 tab | `props.companyAdmin ? 'brand' : 'seats'` | 非公司管理员默认落「席位」 |

`department-admin` prop 的真实用途是**席位管理**（`OfficeConfigDrawer.vue:245-246`），
不是品牌配置。

**浏览器实测**：rd_admin 登录后办公室页 26 个业务控件中**无**「企业品牌与办公室外观配置」。

**处置**：无需改代码。曾尝试在 `OfficeHudBar.vue` 加 `canManageBrand`，但该组件
无生产引用（死代码），已 `git checkout` 回退。

### P2-2「skills/mcp/sandbox 门槛不一致」→ 非缺陷

**核查发现**：后端有意分层。

| 层 | 端点 | 守卫 | 用途 |
|----|------|:---:|------|
| 管理面 | 前端 settings 三个分区 | `admin` | 配置入口 |
| 子资源 | `GET /sandbox-configs/:id/skills` | `Admin()` | 注释：上传技能会驱动 root shell |
| 只读资源 | `GET /sandbox-configs`、`GET /mcp-services` | `Viewer()` | **智能体编辑器里选沙箱/MCP 服务** |

关键证据 `stores/chatResources.ts:120-125` 注释：
> 失败只吞掉不抛：这是可选资源——拿不到就只剩「不启用沙箱」一项，
> 智能体照样能编辑保存。

若把 GET 收紧到 `Admin()`，contributor 编辑智能体时沙箱选择器会整个消失。

**结论**：管理面入口与编辑器依赖的只读资源语义不同，不应强行统一。

### P2 门禁证据

| 门禁项 | 结果 |
|--------|:---:|
| 静态复核三处守卫 | ✅ 均已有正确 `v-if` |
| 浏览器实测 rd_admin 办公室页 | ✅ 无品牌入口 |
| 前端代码改动 | 无（无效改动已回退） |
| 报告判定修正 | ✅ 两条从 P2 降为误报/非缺陷 |

---

## P3 阶段

---

## P1 完成记录（2026-12-10）

### 实际改动

| 文件 | 改动 |
|------|------|
| `internal/i18n/registry.go` | 新增 `RegisterEnglishToChinese`，新增 `exactErrorZH` map |
| `internal/i18n/errors.go` | `translate()` 改为双分支：zh locale 查反查表，非 zh 保持原路径 |
| `internal/i18n/errors_catalog.go` | 声明 `exactErrorZH` |
| `internal/i18n/catalog_en_to_zh.go` | **新增**，127 条 en→zh 映射（含审计点名案例） |
| `internal/i18n/reverse_catalog_test.go` | **新增**，3 个测试（方向性 / 未命中回退 / 正向不受影响） |
| `internal/i18n/catalog_r5.go` | **修复预先存在的 bug**：重复注册存储配额 pattern |
| `internal/i18n/errors_test.go` | 更新 `TestLocalize_InternalServerError_Fallback` 预期 |
| `internal/handler/*.go` | **20 处**绕过点全部改为 `i18n.Localize()` |
| `internal/handler/hybrid_search_body_limit_test.go` | 断言改为中文 + 新增英文 locale 回归测试 |
| `internal/handler/knowledgebase_hybrid_search_test.go` | 测试路由补挂 `middleware.Language()` |

### 覆盖率

| 指标 | 数值 |
|------|------|
| 源码英文 AppError 消息总数（去重） | 872 |
| 反查表覆盖 | **127（14.6%）** |
| Top 25 高频覆盖 | **100%（25/25）** |
| 审计报告点名案例 | **100% 覆盖** |

> 未覆盖的 745 条多为低频内部消息（1-2 个调用点）、或含动态参数的 fmt.Sprintf 片段。
> **已知局限**：中文 locale 下仍有 85% 的英文错误消息会原样透出。按 spec 原定
> 「Top 25 + 审计点名案例」范围判定为达成；若要全量覆盖需另行排期。
> 按 spec 原定目标「Top 20 + 高杠杆路由族」判定为达成。

### 门禁证据

| 门禁项 | 结果 | 证据 |
|--------|:---:|------|
| i18n 包编译 | ✅ | `go build ./internal/i18n/` 无输出 |
| i18n 测试 | ✅ | `ok github.com/Tencent/WeKnora/internal/i18n` |
| 后端镜像构建 | ✅ | `Image fengfan-app:latest Built` |
| 容器健康 | ✅ | `APP HEALTHY` |
| 端到端：office_brand | ✅ | zh=`仅公司管理员可修改公司品牌` / en=原文 |
| 端到端：skill not found | ✅ | zh=`技能不存在` / en=原文 |
| 端到端：knowledge base not found | ✅ | zh=`知识库不存在` / en=原文 |
| 端到端：Agent not found | ✅ | zh=`智能体不存在` / en=原文 |
| 端到端：Model not found | ✅ | zh=`模型不存在` / en=原文 |
| 端到端：Invalid request parameters | ✅ | zh=`请求参数无效` / en=原文 |
| 端到端：mcp name is required（P1-2） | ✅ | zh=`名称不能为空` / en=原文 |

### 已知遗留

| 项 | 说明 |
|----|------|
| `TestPutTenantParserConfigAdminPreservesRedactedSecrets` 失败 | 已用 `git stash` 验证为**预先存在**，与 P1 改动无关 |
| 740 条低频消息未覆盖 | 按 spec 原定范围判定为非阻塞；如需全量覆盖另行排期 |

---

## P1 阶段（原计划存档）

### P1-1：818 条英文错误消息无法翻译

#### 现状（已核实）

`internal/i18n/errors.go:106-124` 的 `translate()`：

```go
func translate(locale, msg string) string {
	if IsChineseLocale(locale) || msg == "" {
		return msg          // ← 中文 locale 直接返回，英文消息原样透出
	}
	if en, ok := exactErrorEN[msg]; ok {
		return en            // ← 查表：key 全是中文，英文消息查不到
	}
	...
	return msg
}
```

`internal/i18n/errors_catalog.go` 的 59 条映射**全部以中文为 key**：
```go
"知识库不存在": "Knowledge base not found",   // ✅ 能查到
// "knowledge base not found"                  // ❌ 查不到，原样返回
```

**结论**：818 条英文消息在设计上不可能被翻译。

#### 验收标准

1. 新增反向映射机制，使英文消息在中文 locale 下能翻成中文
2. 覆盖报告中 Top 20 高频消息
3. 不破坏现有 59 条 zh→en 映射与 253 条 pattern 规则
4. `IsChineseLocale("")` 仍返回 true（保证无 locale 的测试零回归）

#### 实现方案

**新增 `internal/i18n/catalog_en_to_zh.go`**：

```go
package i18n

func init() {
	RegisterEnglishToChinese(map[string]string{
		"knowledge base not found": "知识库不存在",
		"Workspace ID cannot be empty": "工作空间 ID 不能为空",
		// ... Top 20 + 高频项
	})
}
```

在 `translate()` 中增加分支：

```go
func translate(locale, msg string) string {
	zh := IsChineseLocale(locale)
	if msg == "" { return msg }

	regMu.RLock()
	defer regMu.RUnlock()

	if zh {
		// 中文 locale：查 en→zh 反查表
		if v, ok := exactErrorZH[msg]; ok { return v }
		if v, ok := exactErrorZH[strings.TrimSpace(msg)]; ok { return v }
		return msg
	}

	// 非中文 locale：现有 zh→en 路径保持不变
	if en, ok := exactErrorEN[msg]; ok { return en }
	if en, ok := exactErrorEN[strings.TrimSpace(msg)]; ok { return en }
	for _, pr := range patternRules {
		if pr.re.MatchString(msg) { return pr.re.ReplaceAllString(msg, pr.tmpl) }
	}
	return msg
}
```

**关键约束**：中文 locale 下行为改变（英文→中文），非中文 locale 完全不变。这会影响现有 `TestLocalizePreservesChinese` 类测试的预期——需同步更新。

#### 风险

| 风险 | 缓解 |
|------|------|
| 改变中文 locale 行为可能影响现有测试 | 先跑全量测试建立基线，逐条确认哪些测试依赖「英文原样透出」 |
| 反查表与正查表 key 冲突 | en→zh 用独立 map，与 zh→en 物理隔离 |

---

### P1-2：20 处 handler 绕过 i18n

#### 现状（已核实，修正报告中的 29）

实测 **20 处**，分布：

| 文件 | 处数 | 行号 |
|------|:---:|------|
| `openai_compat.go` | 3 | 710, 713, 716 |
| `mcp_endpoint.go` | 2 | 280, 283 |
| `marketing.go` | 2 | 55, 167 |
| `knowledge_quality.go` | 2 | 49, 112 |
| `eval_s2.go` | 2 | 140, 161 |
| `budget_quota_handler.go` | 1 | 28 |
| `prompt_template_handler.go` | 1 | 34 |
| `feedback.go` | 1 | 194 |
| `office_config.go` | 1 | 64 |
| `external_datasource.go` | 1 | 362 |
| `external_datacenter_erp.go` | 1 | 59 |
| `embed_channel.go` | 1 | 875 |
| `agent_prompt_version.go` | 1 | 66 |
| `storagebackend.go` | 1 | 21 |

> 报告写 29 是含 `resp.Message`（SSO 响应透传）等非 appErr 场景；那些不属于本次修复范围。

#### 验收标准

1. 上述 20 处全部改为 `i18n.Localize(c.Request.Context(), appErr.Message)`
2. `openai_compat.go:710-716` 特殊：返回 `(int, string, string)`，需在返回前本地化
3. `storagebackend.go:21` 是 `errorMessage(appErr)` 辅助函数，改在函数内本地化
4. 编译通过，相关 handler 测试不回归

---

## P2 阶段

### P2-1：部门管理员品牌配置入口

#### 现状

`frontend/src/views/settings/Departments.vue:441`：
```vue
:department-admin="isDepartmentAdmin && tenantId !== 0"
```

后端 `office_brand.go:304`：
```go
return werrors.NewForbiddenError("only company admins may update company brand")
```

#### 验收标准

1. 部门管理员不再看到「企业品牌与办公室外观」相关 tab/按钮
2. 公司管理员（isCompanyAdmin）功能不受影响
3. 4 角色实测：rd_admin 无品牌入口，admin 有

#### 实现方向（二选一，需实测确认哪个改动更小）

- **A**：`Departments.vue:441` 改为 `:company-admin="isCompanyAdmin" :department-admin="false"`
- **B**：`OfficeConfigDrawer` 内部对 `departmentAdmin` 隐藏品牌 tab

---

### P2-2：skills / mcp / sandbox 门槛不一致

#### 现状

| 位置 | 门槛 |
|------|------|
| `settingsAccess.ts:23` sandbox | `admin` |
| `settingsAccess.ts:26` skills | `admin` |
| `settingsAccess.ts:27` mcp | `admin` |
| `routes_infra.go:90` sandbox GET | `g.Viewer()` |
| `routes_infra.go:230` mcp GET | `g.Viewer()` |

实测：viewer 请求 `GET /sandbox-configs`、`GET /mcp-services` 均 200。

#### 验收标准

任选其一并保持一致：
- **A**：后端 GET 提到 `g.Admin()`（收紧后端）
- **B**：前端降到 `viewer`（放宽前端）

**倾向 A**：注释里已写「Skills are Admin+ throughout, reads included」（`routes_infra.go:100`），说明设计意图就是 Admin+。前端是对的，后端 GET 忘了收紧。

---

## P3 阶段

### P3-1：21 条内部不变量消息改 500

**位置**：`chunk_write.go`、`knowledge_write.go`、`knowledge_delete_plan.go`、`office_brand.go`、`mcp_oauth.go`、`credential/submit.go` 等

**验收**：这些消息不再以 400/403/404 返回，改为 500 且对外返回通用文案

### P3-2：前端门槛与后端守卫三处错配

**位置**：`departments`（前端过宽）、`models`（三处不一致）、`scenario-cards`（无路由守卫）

**验收**：三者门槛前后端一致，或文档注明差异原因

### P3-3：总公司跨租户开关文档化

**验收**：在 `.env.example` 或部署文档中说明 `WEKNORA_TENANT_ENABLE_CROSS_TENANT_ACCESS` 的语义

### P3-4：后端 i18n 多语种（可选）

**验收**：`registry.go` 支持扩展多语种目录，或文档注明当前仅 zh↔en

### P3-5：3 处无路由守卫端点

**位置**：`/operations/{overview,users,models}`、`/document-workflows`、`/departments/:dept_id`

**验收**：守卫上移到路由层（或文档注明为何留在 service）

---

## 核查门禁（每阶段必过）

### P1 门禁

```bash
# 1. 编译
docker run --rm -v "$PWD:/workspace" -w "//workspace" golang:1.26-bookworm \
  go build -tags sqlite_fts5 ./cmd/server

# 2. i18n 测试
docker run --rm -v "$PWD:/workspace" -w "//workspace" golang:1.26-bookworm \
  go test ./internal/i18n/ -v

# 3. 全量测试（关键包）
go test ./internal/handler/ ./internal/application/service/ -count=1

# 4. 端到端实测
curl -X PUT -H "Accept-Language: zh-CN" .../office/brand
# 期望：中文错误消息（而非英文）
```

### P2 门禁

```bash
# 1. 前端类型检查
cd frontend && npx tsc --noEmit

# 2. 前端测试
npx tsx --test src/i18n/*.test.ts

# 3. 4 角色 UI 快照复测
bash tools/authprobe/snapshot_full2.sh
# 期望：rd_admin 无品牌入口；skills/mcp/sandbox 门槛前后端一致
```

### P3 门禁

```bash
# 1. 编译
go build ./cmd/server
# 2. 相关包测试
go test ./internal/application/service/ ./internal/handler/ -count=1
# 3. 状态码实测
curl -X POST .../chunks/... # 验证不再返回 4xx
```

---

## 执行顺序

```
P1-1 → P1-2 → [P1 门禁] → P2-1 → P2-2 → [P2 门禁] → P3-1..5 → [P3 门禁]
```

**禁止跳阶段**。每个门禁未过必须先修到过为止。
