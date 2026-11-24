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
| 151 | **viewer 角色六语言统一纠正为正式员工**。`viewer` 是系统内置只读员工角色，当前中文显示「访客」、en-US 第 9525 行显示 `Viewer`、ja-JP 第 9525 行显示 `閲覧者`，企业语境易误判为外部人员且中英日语义分裂。**只改 `tenantMember.role.viewer`**：zh-CN L780 `正式员工` / zh-TW L780 `正式員工` / ko-KR L780 `정식 직원` / ru-RU L780 `Штатный сотрудник` / en-US L9525 `Employee` / ja-JP L9525 `正社員`。另两类已是「只读」的共享空间 `role.viewer`（L3588–3590 / L6760）、审计详情 `activity.detailValues.viewer`（L4045 / L6350–6351）及 `embed.*`/`brand.ts` 外部访问者「访客」**均不动**；同时在 `UserMenu.vue:653` `.user-tenant-meta-role` 补 `white-space: nowrap;` 防窄侧栏折行，后端 `viewer` 枚举不变 | ⑥条：①侧栏 `1280×720` 显示「正式员工」不折行；②成员管理/邀请列表同；③共享空间权限与审计详情仍「只读」；④英文显示 `Employee`、日文显示 `正社員`（审计详情仍 `Read-only`/`読み取り専用`）；⑤嵌入文案「访客」未变；⑥`check-i18n` 18/18、`verify-enterprise.py` 全绿且 `web/` 已同步 | A77 | 5 |

## 批次 4：知识库「未初始化」误报治理（任务 150）

> 详单见 [`方案计划书-知识库未初始化误报治理.md`](../../方案计划书-知识库未初始化误报治理.md)（复核者 2026-11-23 审计产出）。

| # | 任务 | 验证 | 覆盖 | 阶段 |
|:--|:--|:--|:--|:--|
| 150 | **知识库「未初始化」误报治理**。根因三层：①判定看每库 `summary_model_id`，但任务147 已把模型收归公司统一配置 → 管理员照提示操作无效、横幅永挂；②同一判定散落 5 处（`KnowledgeBaseList.vue`×3、`chatResources.ts`、`platform/index.vue`）且**前后端打架**——后端问答跳过空模型库并回退公司默认（`session_knowledge_qa.go:310`）实际能答，前端却拦截不让进（`KnowledgeBaseList.vue:1569`）；③文案不精确且员工无法自助。改法：A 抽 `frontend/src/utils/kbReadiness.ts` 统一判定，区分 `canChat`（库有模型**或**公司有默认）/ `canIngest`（必须库自身有模型，因 `knowledge_process.go:1697` 摘要不回退）/ `canEmbed`；B 横幅分级（信息条不阻断 vs 警告条列出库名）；C **取消「未初始化禁止进入」拦截**；D `chatResources.isKbModelReady` 对齐新口径让库回到可问答列表；E 建库时 `config.SummaryModelID` 为空则自动绑公司默认（`knowledgebase.go` ~942 落点）+ 清理存量空壳库；F 六语言文案精确化 | 负对照三条：**无公司默认+库无模型 → 仍显示阻断警告**（证明没一刀切放行）；库有模型公司无默认 → 正常无警告；库无模型公司有默认 → 信息提示且可聊不可传；`check-i18n` 全绿；`verify-enterprise.py` 全绿；真机 `bsk` 双角色验证 | A76 | 4 |

## 批次 6：阶段 4 审计收口返工（任务 152）

> 详单见 [`交付单-任务152-阶段4审计收口返工.md`](../../交付单-任务152-阶段4审计收口返工.md)（复核者 2026-11-23 对 `e80785e` 全盘审计产出）。

| # | 任务 | 验证 | 覆盖 | 阶段 |
| :-- | :-- | :-- | :-- | :-- |
| 152 | **阶段 4 审计 P0×4 + P1×5 + P2 全面收口返工**。①**P0-1**：修 `ops_stats.go:172-173` SQL 别名（`estimated_cost_micros`/`reasoning_on_calls`）并填充 `TopScenes`/`TopAgents`；`WithUsageAgent`/`WithUsageReasoningEffort`/`WithUsageTools` 接入真实问答与工具链路；`frontend/src/components/ModelEditorDialog.vue` 补 `pricing` 与 `upstream_model` 表单（6 语言）；②**P0-2**：默认对话池生效时 `chat_pipeline` 跳过二次计量，杜绝双记与 `pool:<id>` 泄漏，直连补全 `Provider` 与单价冻结；③**P0-3**：`FailoverChat.awaitFirstChunk` 识别 `ResponseTypeError` 触发切备、修复 `first.Usage`/`ctx.Done()` 与 `metering/chat.go` 早退 goroutine 泄漏；④**P0-4**：`ImageGen` 实时读池 + 共享 `HealthStore` + `ImageConfigured()` 修正，补齐 `FailoverEmbedder`/`FailoverReranker`/`FailoverVLM`/`FailoverASR` 打通全部 6 类池运行时；⑤**P1**：`OperationsStats.vue` 刷新与 `days` 联动、`menu.ts` 开放部门管理员入口、中文姓名搜索、模型表 `failover_out_calls`、部门筛选、CSV 公式注入中和、`ResolveScope` 验部门归属；`/model-pools` 允许公司 Admin/SystemAdmin 并增补 `PATCH` 更新池与成员端点及 `ClearCooldown` 校验；`poolUsageRecorder` 去热路径同步查库与 `Close()` 竞态、告警异步化、401 首次即长冷却、同家族亲和、补 env 与修正注释；收口任务 147 解析/存储接口与弹窗边界及任务 150 `EmbeddingModelID` 自动绑定；⑥**P2**：将 147–152 核心回归单测纳入 `verify-enterprise.py` | 4 项 P0 各自负对照与故障注入 + `-race` 并发收尾测试；CSV 公式中和与部门越权 403 单测；`:18080` + `bsk` 三角色真机全链路核对 `llm_usage`（1 条/无 `pool:`/费用>0/行为字段齐全）与 `/platform/operations` 四视图；`verify-enterprise.py` 与 `check-trace.py` 全绿 | A78 | 6 |
