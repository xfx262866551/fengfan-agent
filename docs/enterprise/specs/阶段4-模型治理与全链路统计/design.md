# design：企业级模型治理、去技术化与全链路消耗统计（阶段 4）

> 配套 `requirements.md`。C 档 spec。
> 唯一架构真源：[企业级模型治理、去技术化与全链路消耗统计设计方案.md](../../企业级模型治理、去技术化与全链路消耗统计设计方案.md)（含 6 项复核工程加固）。
> 本文件只记录**决策编号与取舍**，细节全部指向设计真源章节，避免出现第二份真源。

## 1 架构定位

```text
员工使用端（去技术化）                     公司管理员（集中治理）
  对话/侧边助手：无选模，仅深度思考          模型管理 + 容灾池 + 解析引擎 + 运营看板
  建库/上传：无解析引擎页签                          │
        │                                            │
        └──────────► 服务端权威解析（0 角色分叉） ◄────┘
                          │
              ┌───────────┴────────────┐
              ▼                        ▼
    FailoverPool（最外层）        统一 UsageRecorder
    成员各自 concurrency_wrapper   → llm_usage（异步、快照冻结）
```

**刻意不走外挂网关**：外挂会把个人统计撕成两截，且迫使全局 `SSRF_WHITELIST` 开口；直连官方公网 HTTPS 时白名单可保持全空。

## 2 复用清单（不造轮子）

| 需要 | 复用什么 | 位置 |
|:--|:--|:--|
| 公司根租户解析口径 | `modelScopeTenantID` 范式 | `internal/application/service/model.go:60` |
| 公司管理员判定 | `middleware.isCompanyAdminCaller` / `OrgStructureService.IsCompanyAdmin` | `internal/middleware/auth.go:370` |
| 限流 | `limiter.GateNamedN` | `internal/models/limiter/governor.go:60` |
| 并发包装 | `chat`/`embedding`/`vlm` 既有 `concurrency_wrapper` | `internal/models/*/concurrency_wrapper.go` |
| 思考档位能力 | `types.PickDefaultModel` / `reasoningEffort.ts` | 前后端既有 |
| 出图 | `MarketingService` + `MARKETING_IMAGE_*` 兜底 | `internal/application/service/marketing_service.go` |
| 运营聚合 | `operations_stats.go` / `usage_department_service.go` | 既有 |
| 审计 | `AuditLogService` + 事件常量 | 既有 |

**新引入依赖**：无。

## 3 关键设计决策

### D1 全员收敛而非按角色分叉（任务 147）

| 方案 | 优点 | 缺点 | 结论 |
|:--|:--|:--|:--|
| 员工隐藏、管理员保留选模 | 管理员可临时换模型 | 前后端两套状态；后端判角色**多查一次库** | 否 |
| **全员隐藏，管理员走调试抽屉** | 0 角色分叉、0 额外查库；权威解析在服务端 | 管理员日常换模型要多点两下 | **采用** |

落地：前端 `modelId` 传 `''`；后端 `qa.go`/`resume.go` 无条件 `request.SummaryModelID = ""`。
`resolveChatModelID` 保留入参能力，确保 `eval-runner` 与服务层单测零改动。

### D2 内部 `selectedModel` 必须保留（任务 147）

思考档位（`reasoningLevels`）、视觉能力判断都依赖 `selectedModel`。所以只删**用户可见的选模 UI 与 localStorage 个人选模**，`selectedModel` 改为由默认链（`pickDefaultChatModelId`，对齐后端 `types.PickDefaultModel`）推导。

**硬约束**：`Input-field.reasoning.test.ts` 按行切片 `const selectedModel = computed(` → `// 模型展示名`，两个标记必须保留且响应式语义不变。

### D3 思考控件自解释 + 三态自适应（任务 147）

去掉相邻模型名后，控件必须自解释：按钮文案 `深度思考 · <状态>`，tooltip 说明语义。
三态来自 `thinking_levels`：

1. 含 `off` → 首个是「关闭」，其余档位 = 开关 + 强度二合一；
2. 不含 `off`（常开推理模型）→ **不虚设关闭**，提示「当前默认模型固定开启深度思考」；
3. 为空 → 隐藏控件。

`embeddedMode` 不再屏蔽（`views/chat/index.vue:1640` 的强制 `undefined` 移除），侧边助手同样下发思考强度。

### D4 解析引擎收归公司管理员的边界（任务 147）

| 归属 | 谁可改 | 依据 |
|:--|:--|:--|
| 业务配置（名称/描述/层级/分块/标签/问答） | 部门管理员与个人库所有者 | 阶段 1d 口径不变 |
| 基础设施（`parser` / `vectorstore` / `storage` / `models`） | **仅公司管理员** | 7.2-52 配置权上收的自然延伸 |

前后端双端收口：前端隐藏入口（不是安全边界），后端在 `Create/Update/Patch` 与上传链路过滤，专属 `parser_engine` Patch 直接 403。

**只放行一个业务白名单键** `pdf_force_scanned`（`"true"`/`"false"`）——它对应「扫描件识别不佳」的真实业务诉求，但不暴露任何引擎品牌与参数。

### D5 公司根租户 `ParserEngineConfig` 继承（任务 147，关键隐患修复）

**问题**：`getParserEngineOverridesFromContext` 只读 `ctx` 里当前租户的 `ParserEngineConfig`。解析引擎设置上收到根租户后，部门库与员工个人库传文档时读不到 MinerU/PaddleOCR 地址与密钥。

**改法**：对齐 `modelScopeTenantID` —— 先取公司根租户（`TenantService.GetCompanyRootTenant`），其 `ParserEngineConfig` 非空则用；为空/无根租户则回退当前租户。
两处必须同步（缺一即出现"部门可用、个人库不可用"的半失效）：

- `internal/application/service/knowledge.go:450`（知识库文档解析）
- `internal/application/service/temporary_document_parse.go:201`（会话临时文档解析）

凭证安全：`ParserEngineConfig` 在 DB 中是密文，`ToOverridesMap()` 输出解密后的值；继承根租户**不得**绕过解密路径，也不得把密文直接当明文下发。

### D6 重解析默认页签动态回退（任务 147）

`UploadConfirmDialog.getDefaultSection()` 当前 `mode === 'reparse'` 直接返回 `'parser'`。隐藏 `parser` 后该页签不存在 → 右侧空白且无激活项。

改法：先算可见页签集合，`reparse` 时若 `parser` 可见则仍选它（保留管理员习惯），否则回退第一个可见业务页签（`chunking` → `multimodal` → `tags`）。
**必须单测**：非公司管理员 reparse 时 `activeSection` 属于可见集合，且不等于 `'parser'`。

### D7 `upstream_model` 解耦任务 84 唯一索引（任务 148）

**已核实耦合**：`000157` 迁移强制 `(tenant_id, type, lower(name)) WHERE deleted_at IS NULL` 唯一；而 5 类 `ConfigFromModel` 直接把 `m.Name` 当上游模型名发出，`resolve.go:92` 也用它查能力目录。

| 方案 | 结果 | 结论 |
|:--|:--|:--|
| 放开唯一索引 | 退回任务 84 之前的重复模型问题 | 否 |
| 把渠道名当上游模型名发出去 | 厂商 404 + 目录匹配失败 | 否 |
| **`m.Name` 作渠道名 + `parameters.upstream_model` 存真实型号** | 唯一索引保留、目录仍能匹配 | **采用** |

`EffectiveUpstreamModel()` = `firstNonEmpty(m.Parameters.UpstreamModel, m.Name)`。
**6 处必须同步**（缺一不可，漏一处就出现"某类型模型发错名字"）：`chat.go:108`、`vlm.go:92`、`embedding/embedder.go:129`、`rerank/reranker.go:140`、`asr.go:80`、`runtime/resolve.go:92`。

### D8 `FailoverPool` 的层序与限流不变量（任务 148，R10）

```text
FailoverPool
  ├─ Member1: concurrency_wrapper → langfuse → debug → remote
  ├─ Member2: concurrency_wrapper → ...
  └─ Member3: concurrency_wrapper → ...
```

- 池在**最外层**：并发名额按成员各自计算；成员 A 满可立即切成员 B（这本身就是一种压力信号）。
- **严禁**把 `concurrency_wrapper` 套在池外层，**严禁**用 `pool:<id>` 作 `GateNamedN` 的 Key。
- 验收口径：3 条 `MaxConcurrency=2` 的成员入池可跑 6 并发不互卡（可用 `-race` + 计数断言）。

### D9 真实模型归因双通道（任务 148，R9 的运行时对应项）

`GetModelID()` 在池里只能回答"我是池"，无法回答"这次实际打了谁"。

| 通道 | 内容 | 用途 |
|:--|:--|:--|
| 主：池内下沉计量 | 选定 member 并完成调用时，直接向 `UsageRecorder` 传 `(member.ID, member.Provider, EffectiveUpstreamModel(), pool.ID, failoverFromModelID, duration, tokens)` | `llm_usage` 精确归因，无竞态 |
| 辅：响应末帧元数据 | `ChatResponse`/`StreamResponse` 增 `ResolvedModelID`/`ResolvedModelName`/`PoolID`/`FailoverFromModelID` | `finalize.go` 落库与排障 |

**标识纪律**：`FailoverPool.GetModelID()` 返回 `pool:<pool_id>`，`GetModelName()` 返回 `pool.Name`——两者都**禁止**用于计量或限流 Key。

### D10 两类"恢复"严格分治（任务 148）

| 路径 | 语义 | 策略 |
|:--|:--|:--|
| `continue-stream`（`stream.go:37`） | 单轮流输出中途断线重附着 | 首包后**严禁**换模型拼接；原模型故障即冷却并报错，让用户重问 |
| HITL `resume`（`resume.go:47-85`） | Agent 结束一轮后等待批准，恢复即**全新一轮** | B+ 软亲和：`preferModelID`（服务端快照，不接受客户端覆盖）→ 同家族健康渠道 → 池优先级降级备用 |

判据是"是否已有首包发出"，不是"是否同一个 session"。

### D11 `llm_usage` 纯增量扩列 + 单价快照冻结（任务 149）

- **只加列不加语义**：既有 `provider`/`model`/`input_tokens`/`output_tokens`/`cache_*`/`scene`/`session_id` 全部保持，新增 11 列全部可空。
- **成本冻结**：`estimated_cost_micros` 在写入瞬间按当时单价算好存下；管理员改价不改历史（否则月报会随改价漂移）。
- **索引**：`(tenant_id, user_id, created_at)`、`(model_id, created_at)`、`(scene, created_at)`——分别服务员工榜、模型视图、场景分布。
- **SQLite 迁移必须同步** `internal/database/migration_sqlite_versioned_schema_test.go` 的 `expectedSQLiteMigrationVersion`（历史踩坑：漏更导致 3 条测试齐挂）。

### D12 异步无阻塞写入（任务 149，R7）

`context.WithoutCancel(ctx)` 保证请求结束后计量仍能完成（否则用户断开即丢账）；有界通道 + 单写协程保证不无限堆积；DB 错误只 `Warnf`，绝不向对话链路返回错误。

统计是"尽力而为"的旁路：**它的失败不能让用户看不到答案**。

### D13 运营看板 RBAC 与隐私红线（任务 149，R8）

| 角色 | 可见范围 |
|:--|:--|
| 公司管理员 | 全公司汇总、任意部门下钻、任意员工与模型 |
| 部门管理员 | **仅本部门子租户**；跨部门或全公司视图 → `403` |
| 普通员工 | 无榜单与明细权限；查他人 → `403` |

隐私红线：`llm_usage` 无正文字段，`/activities` 只返回元数据（场景、工具名、模型、Token、耗时、费用）。负对照要求：SQL 全表扫描找不到提问原文，接口响应体不含 `query`/`answer`/`content` 类字段。

## 4 分阶段落地顺序

| 阶段 | 任务 | 前置 | 交付物 |
|:--|:--|:--|:--|
| 1 | 147 | 无 | 前端去选模 + 思考控件；后端清空 `summary_model_id`；解析引擎收口 + 根租户继承 |
| 2 | 148 | 147 | `upstream_model` + 池双表迁移 + `internal/models/pool/` + 管理 UI |
| 3 | 149 | 148 | `llm_usage` 扩列 + 异步计量 + 四视图 + RBAC |

**串行原因**：149 的"真实模型归因"直接依赖 148 的 `UsageRecorder` 与 `ResolvedModelID`；148 的池成员配置依赖 147 已收口的管理入口。

## 5 回滚策略

| 模块 | 回滚方式 | 影响 |
|:--|:--|:--|
| 去选模 / 解析收口 | 代码回退（无 DB 变更） | 立即恢复旧界面 |
| 容灾池 | 把默认绑定改回单模型 ID | 池调度被绕开，单模型链路不受影响 |
| 统计扩列 | 仅新增可空列，回退代码即停止写入 | 历史数据不破 |
