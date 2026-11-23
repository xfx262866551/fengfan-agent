# tasks：企业级模型治理、去技术化与全链路消耗统计（阶段 4）

> 配套 `requirements.md` / `design.md`。C 档 spec。
> 精确触点、防坑约束与 DoD 检查表见 [任务清单-模型治理与全链路统计-147-149.md](../../任务清单-模型治理与全链路统计-147-149.md)。
> **执行纪律**：一次只推进一个任务；本任务全部门禁未过，不进入下一个任务。

## 交付批次

- **批次 1（去技术化与解析收口）**：任务 147 → A73
- **批次 2（内置容灾模型池）**：任务 148 → A74
- **批次 3（全链路消耗统计）**：任务 149 → A75

## 每任务的强制门禁（缺一不可）

1. 双端 Go 构建（`sqlite_fts5` 与 `sqlite_fts5 desktop`）+ 本任务新增/受影响单测（并发相关加 `-race`）
2. 前端 `type-check`、`check-i18n`、`styleGuard`
3. `python scripts/verify-enterprise.py`（10/10 PASS）
4. `python scripts/test_verify_enterprise.py`（全 OK）
5. 清并同步 `frontend/dist/*` → `web/`
6. `:18080` + `bsk` 真机走查（`e2e-bsk-smoke.py` + 多角色实测，`1440×900` 与 `1280×720`）
7. `python scripts/check-trace.py` 退出码 0
8. 矩阵与 `验收自查表.md` 同步；提交带任务号 + 四行说明；严禁 `--no-verify`

## 批次 1：去技术化与解析收口（任务 147）

| # | 任务 | 验证 | 覆盖 | 阶段 |
|:--|:--|:--|:--|:--|
| 147 | **全员去选模 + 思考控件独立 + 解析引擎收归公司管理员**（详单见任务清单 §1）。前端：`Input-field.vue` 移除 `.model-display` / `showModelSelector` / `__add_model__`，停用并清理 `last_chat_model` / `weknora_last_chat_model_id`，保留 `selectedModel` 计算与测试切片锚点，`.reasoning-effort-trigger` 升级为「深度思考 · 状态」并对 `embeddedMode` 放开；`AssistantPanel.vue` 移除用户选模绑定；`views/chat/index.vue`（含 L1640 的 `embeddedMode` 强制 `undefined`）与 `creatChat.vue` 不再透传 `summary_model_id`；`stores/settings.ts` 历史恢复不覆写模型。后端：`qa.go:334-336` / `resume.go:237` 无条件清空 `SummaryModelID`。知识库：`settingsAccess.ts` 收 `parser`/`vectorstore`/`storage` 入公司管理员集；`KnowledgeBaseEditorModal.vue` 与 `UploadConfirmDialog.vue` 按身份隐藏页签并修 `getDefaultSection()` 空页签；`knowledgebase.go` / `knowledgebase_parser_patch.go` / `knowledge.go` 过滤与 403；`knowledge.go:450` 与 `temporary_document_parse.go:201` 继承公司根租户 `ParserEngineConfig`；`/system/parser-engines/check` 与租户 `parser_engine_config` 收公司管理员 | 后端：`qa_model_override_test.go`（强传被清空 + 0 额外查库）、根租户解析配置继承单测、Patch 403 负对照；前端：`Input-field.noModelPicker.test.ts`、`UploadConfirmDialog` 重解析页签单测、`settingsAccess` 断言；后台 `Input-field.reasoning.test.ts` 全绿。浏览器：普通员工 `lisi@fengfan.local`、部门管理员、公司管理员三账号 × 主对话/新建对话/侧边助手/建库/上传/重解析 | A73 | 1 |

## 批次 2：内置容灾模型池（任务 148）

| # | 任务 | 验证 | 覆盖 | 阶段 |
|:--|:--|:--|:--|:--|
| 148 | **多供应商容灾模型池与熔断**（详单见任务清单 §2）。①`types.ModelParameters` 加 `upstream_model` + `types.Model.EffectiveUpstreamModel()`，5 类 `ConfigFromModel` 与 `runtime/resolve.go:92` 同步；②`model_pools` / `model_pool_members` 双库迁移（PG versioned + SQLite，**同步递增 `expectedSQLiteMigrationVersion`**），Embedding 同款同维强校验 400；③`internal/models/pool/`：priority 降序 + 组内 weight、首包前切备、失败分类冷却（`429` 30–60s / `5xx` 退避 / `401`·`402` 15min + 钉钉）、单机内存 + Redis 共享；④铁律：池在最外层包裹各自 `concurrency_wrapper`；池内 `UsageRecorder` + 响应 `ResolvedModelID` 双通道归因；首包后严禁切换、`continue-stream` 与 HITL `resume` 分治（B+ 软亲和）；⑤池能力取成员短板、每成员用自身协议与 `SanitizeReasoningEffort`；⑥管理端「容灾模型池」UI + `upstream_model` 与单价字段表单（6 语言） | 同 `upstream_model` 多渠道共存 + 目录识别 + `model_name_unique_test.go` 全绿；Embedding 混池 400；3×`MaxConcurrency=2` 并发 6 不互卡（`-race`）；故障注入 429/5xx/超时/401 首包前切备、首包后不切、`continue-stream` 不切、`resume` 软亲和；冷却状态/手动解除/钉钉告警；画图池 `1K`/`ratio`/图生图切备；`SSRF_WHITELIST` 全空核对 | A74 | 2 |

## 批次 3：全链路消耗统计（任务 149）

| # | 任务 | 验证 | 覆盖 | 阶段 |
|:--|:--|:--|:--|:--|
| 149 | **全链路计量与运营看板**（详单见任务清单 §3）。①`llm_usage` PG/SQLite 增量扩 11 列（`model_id`/`model_type`/`pool_id`/`failover_from_model_id`/`agent_id`/`agent_name`/`tools_used`/`reasoning_effort`/`unit_count`/`duration_ms`/`estimated_cost_micros`）+ 3 个联合索引，同步 `expectedSQLiteMigrationVersion`；②统一 `UsageRecorder` 出口，覆盖 Agent 多轮 / Embedding / Rerank / VLM / ASR / 出图 / 自动化，10 个标准 `scene`；`context.WithoutCancel` + 有界异步，DB 抖动只 `Warnf`；③`estimated_cost_micros` 落库瞬间按单价快照冻结；④`model_id` 写真实成员 ID（绝无 `pool:<id>`）、`model` 写 `EffectiveUpstreamModel()`；⑤`/platform/operations` 四视图 + CSV 导出；⑥三个新接口与后端 RBAC（公司管理员全量 / 部门管理员本部门 / 员工 403） | 单价冻结（改价后历史不变）；部门 B 查部门 A 与全公司 403、员工查他人 403；隐私负对照（库与接口零正文）；慢写/失败注入不阻塞首字；真实端到端：员工跑检索+工具+看图+生图+语音后，管理员在看板逐一核对含切备标记与真实 `models.id` | A75 | 3 |

## 批次 5：角色文案纠正（任务 151）

> 详单见 [`交付单-任务151-viewer角色显示.md`](../../交付单-任务151-viewer角色显示.md)（复核者 2026-11-23 用户反馈产出）。

| # | 任务 | 验证 | 覆盖 | 阶段 |
|:--|:--|:--|:--|:--|
| 151 | **viewer 角色中文显示「访客」易误解**。`viewer` 是系统内置只读员工角色，但中文显示「访客」在企业语境里等于「外部人员」，员工（如 `lisi@fengfan.local`）看到会以为账号异常。改为 `正式员工` / `正式員工` / `정식 직원` / `Штатный сотрудник`；**en-US `Read-only` 与 ja-JP `読み取り専用` 语义已准确不改**。**只改 `tenantMember.role.viewer`（各语言包行 780 附近）**，另两处已是「只读」的 `detail.role.viewer`（约 3590）、`activity.detailValues.viewer`（约 6351）以及 `embed.ts`/`brand.ts` 里指外部访问者的「访客」**均不动**。改动经 `useRoleLabel.ts:22` 一次生效于侧栏 `UserMenu.vue:19/67`、成员管理 `TenantMembers.vue:23/237`、邀请列表 `MyInvitationsDialog.vue:37` | ⑥条：①侧栏显示「正式员工」；②成员管理页同；③权限详情与审计详情仍「只读」；④英文/日文未变；⑤嵌入文案「访客」未变；⑥`check-i18n` 18/18、`verify-enterprise.py` 全绿。另注意「正式员工」比「访客」长，窄侧栏若换行需加 `nowrap`，**不得回退到「访客」** | A77 | 5 |

## 批次 4：知识库「未初始化」误报治理（任务 150）

> 详单见 [`方案计划书-知识库未初始化误报治理.md`](../../方案计划书-知识库未初始化误报治理.md)（复核者 2026-11-23 审计产出）。

| # | 任务 | 验证 | 覆盖 | 阶段 |
|:--|:--|:--|:--|:--|
| 150 | **知识库「未初始化」误报治理**。根因三层：①判定看每库 `summary_model_id`，但任务147 已把模型收归公司统一配置 → 管理员照提示操作无效、横幅永挂；②同一判定散落 5 处（`KnowledgeBaseList.vue`×3、`chatResources.ts`、`platform/index.vue`）且**前后端打架**——后端问答跳过空模型库并回退公司默认（`session_knowledge_qa.go:310`）实际能答，前端却拦截不让进（`KnowledgeBaseList.vue:1569`）；③文案不精确且员工无法自助。改法：A 抽 `frontend/src/utils/kbReadiness.ts` 统一判定，区分 `canChat`（库有模型**或**公司有默认）/ `canIngest`（必须库自身有模型，因 `knowledge_process.go:1697` 摘要不回退）/ `canEmbed`；B 横幅分级（信息条不阻断 vs 警告条列出库名）；C **取消「未初始化禁止进入」拦截**；D `chatResources.isKbModelReady` 对齐新口径让库回到可问答列表；E 建库时 `config.SummaryModelID` 为空则自动绑公司默认（`knowledgebase.go` ~942 落点）+ 清理存量空壳库；F 六语言文案精确化 | 负对照三条：**无公司默认+库无模型 → 仍显示阻断警告**（证明没一刀切放行）；库有模型公司无默认 → 正常无警告；库无模型公司有默认 → 信息提示且可聊不可传；`check-i18n` 全绿；`verify-enterprise.py` 全绿；真机 `bsk` 双角色验证 | A76 | 4 |
