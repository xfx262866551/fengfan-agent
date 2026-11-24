# requirements：企业级模型治理、去技术化与全链路消耗统计（阶段 4）

状态：已定案　档位：C　来源 PRD：企业agent平台-PRD.md（7.2-59、8-49）
设计真源：[企业级模型治理、去技术化与全链路消耗统计设计方案.md](../../企业级模型治理、去技术化与全链路消耗统计设计方案.md)
任务拆解：[任务清单-模型治理与全链路统计-147-149.md](../../任务清单-模型治理与全链路统计-147-149.md)
前置：阶段 1（租户/组织/权限/审计底座）、阶段 1d（公司根租户 `modelScopeTenantID` 口径）、阶段 2a（出图 tool 与画布）、阶段 2b（评测中台）

## 1 背景

现状有三个层面的问题，且互相牵连：

1. **员工端仍在面对技术选择**。主对话页、新建对话页、侧边 AI 助手都露出模型名与模型下拉（含「+ 添加模型」），员工需要自己判断用哪个模型；知识库建库/上传/重解析还露出「解析引擎 / 向量库 / 存储引擎」等基础设施页签。这与 PRD 7.2-52（模型只由公司管理员配置）目标不一致——配置权收了，但**使用端仍在问员工"你想用哪个模型"**。
2. **公司级解析配置不生效**。`getParserEngineOverridesFromContext` 只读当前请求租户的 `ParserEngineConfig`；一旦解析引擎设置收归公司管理员（存在根租户上），部门库与员工个人库传文档时读不到 MinerU/PaddleOCR 的地址与密钥，出现"管理员配了但没生效"。
3. **多供应商容灾与全链路统计缺失**。当前只能一条模型一条 Key，厂商 429/5xx 时用户直接看到报错；`llm_usage` 只有普通对话链路落库，Agent 多轮、Embedding、Rerank、VLM、ASR、营销出图都没有统一计量，管理诉求「谁、用哪个真实模型、做了什么、花了多少」无法回答。

## 2 目标

分三阶段（任务 147 → 148 → 149）落地，**一个任务过完全部门禁才进下一个**：

| 阶段 | 任务 | 目标 |
|:--|:--|:--|
| 1 | 147 | 全员去选模 + 思考开关独立 + 解析引擎收归公司管理员并自动继承 |
| 2 | 148 | 内置多供应商容灾模型池（首包前自动切备、熔断冷却、不跨模型拼接） |
| 3 | 149 | `llm_usage` 全链路扩列 + `/platform/operations` 四视图 + 部门隔离 |

## 3 非目标

| 不做 | 理由 |
|:--|:--|
| 动态智能路由（按问题难度分流） | 增加首字延迟与误判风险，收益不可验证 |
| 员工对话原文监控 | 运营统计只记行为与技术元数据；原文既不入库也不透出 |
| 发票级财务结算 | 只做基于后台可配单价的微元估算，不替代厂商账单 |
| Embedding 跨型号混池 | 向量维度/型号不一致会导致召回彻底失效，池内强校验 400 |
| 外挂独立网关 / 全局 `SSRF_WHITELIST` | 直连官方公网 HTTPS，`SSRF_WHITELIST` 保持全空 |
| 角色分叉的选模降级（如"管理员可见"） | 全员一致最简，且避免后端为判角色多查一次库 |

## 4 功能需求

### R1 对话使用端去模型化（任务 147）

| 编号 | 需求 | 优先级 |
|:--|:--|:--|
| R1.1 | 主对话页 / 新建对话页 / 侧边 AI 助手对**全员（含公司管理员）**不渲染模型名、模型下拉与「+ 添加模型」 | P0 |
| R1.2 | 思考控件升级为自解释的「深度思考 · <状态>」（关闭 / 自动 / 低 / 中 / 高），带图标与 tooltip | P0 |
| R1.3 | 思考控件保留能力自适应三态：`thinking_levels` 含 `off` 时开关+强度二合一；不含 `off` 的常开模型不虚设「关闭」并提示固定开启；空则隐藏 | P0 |
| R1.4 | 侧边 AI 助手（`embeddedMode`）同样显示并使用思考控件，不再被强制 `reasoningEffort = undefined` | P0 |
| R1.5 | 前端不再透传 `summary_model_id`；挂载时清理历史 `last_chat_model` / `weknora_last_chat_model_id` 残留，历史会话恢复不覆写模型选择 | P0 |
| R1.6 | 保留内部 `selectedModel` 计算（用于 `reasoningLevels`、视觉判断），并保住 `Input-field.reasoning.test.ts` 的行切片锚点 | P0 |
| R1.7 | 后端 `qa.go` / `resume.go` 无条件清空 `request.SummaryModelID`（0 角色判定、0 额外 DB 查询） | P0 |
| R1.8 | `sessionService.resolveChatModelID` 保留 `SummaryModelID` 入参能力，内部评测（`eval-runner`）与服务层既有单测零改动 | P0 |

### R2 知识库解析引擎与底层设施收口（任务 147）

| 编号 | 需求 | 优先级 |
|:--|:--|:--|
| R2.1 | `settingsAccess.ts` 将 `parser` / `vectorstore` / `storage` 纳入 `COMPANY_ADMIN_SETTINGS_SECTIONS`：仅公司管理员可见可改 | P0 |
| R2.2 | 知识库编辑器对非公司管理员隐藏 `parser` / `models` / `vectorStore` / `storage` 页签，建库自动继承公司默认 | P0 |
| R2.3 | 上传/重解析确认弹窗对非公司管理员隐藏 `parser` 页签；重解析默认页签**动态回退**到首个可见业务页签，不留空白 | P0 |
| R2.4 | 后端非公司管理员创建库：丢弃请求体自定义 `parser_engine_rules` / `parser_engine`（走公司默认） | P0 |
| R2.5 | 后端非公司管理员更新库：保留原 `ChunkingConfig.ParserEngineRules` 不变；调专属 `parser_engine` Patch 返回 `403` | P0 |
| R2.6 | 上传/重解析时非公司管理员的自定义 `parser_engine` / `parser_engine_rules` / `parser_engine_overrides` 被剥离，白名单仅放行 `pdf_force_scanned`（`"true"`/`"false"`） | P0 |
| R2.7 | `getParserEngineOverridesFromContext`（`knowledge.go:450`）与临时文档解析（`temporary_document_parse.go:201`）优先读**公司根租户** `ParserEngineConfig`，无则回退当前租户；凭证解密不丢 | P0 |
| R2.8 | `POST /system/parser-engines/check` 与更新租户 `parser_engine_config` 校验公司管理员（不再只校验部门 `admin`） | P0 |

### R3 内置多供应商容灾模型池（任务 148）

| 编号 | 需求 | 优先级 |
|:--|:--|:--|
| R3.1 | 新增 `models.parameters.upstream_model` 可选字段与 `types.Model.EffectiveUpstreamModel()`（`firstNonEmpty(Parameters.UpstreamModel, Name)`） | P0 |
| R3.2 | 5 类 `ConfigFromModel`（chat/vlm/embedding/rerank/asr）与 `runtime/resolve.go` 目录匹配全部改用 `EffectiveUpstreamModel()`；老记录回退 `m.Name` 100% 兼容 | P0 |
| R3.3 | 新增 `model_pools` / `model_pool_members` 双库迁移（PG versioned + SQLite），SQLite 迁移必须同步递增 `expectedSQLiteMigrationVersion` | P0 |
| R3.4 | 池策略 `priority_weighted`：`priority` 降序分组、组内按 `weight` 加权；全池冷却时挑冷却剩余最短者试探 | P0 |
| R3.5 | 首包前失败（建连超时 / TCP 断连 / TLS 错 / `429` / `5xx` / `401`·`402`·`403`）自动切同组下一健康成员，同组耗尽降级次 priority 组 | P0 |
| R3.6 | 失败分类冷却：`429` 30–60s、`5xx`/超时指数退避 60–300s、`401`/`402` 15min + 钉钉告警；单机内存状态表，配 Redis 时多副本共享 | P0 |
| R3.7 | `FailoverPool` 必须在最外层，内部成员各自持有独立 `concurrency_wrapper`；`GateNamedN` 只用真实 `member.ID`/`member.Name` | P0 |
| R3.8 | 真实模型归因双通道：池内 `UsageRecorder` 下沉计量 + `ChatResponse`/`StreamResponse` 末帧 `ResolvedModelID`/`ResolvedModelName`/`PoolID`/`FailoverFromModelID` | P0 |
| R3.9 | `FailoverPool.GetModelID()` 仅返回 `pool:<pool_id>` 作路由标识，严禁用于 `llm_usage` 计量或限流 Key | P0 |
| R3.10 | 首包后（含 `continue-stream` 断线重连）严禁跨模型拼接；HITL `resume` 为全新一轮，按 `preferModelID` → 同家族 → 备用软亲和 | P0 |
| R3.11 | Embedding 池强校验同 `EffectiveUpstreamModel()` 且同 `dimension`，不一致 `400` | P0 |
| R3.12 | 池对外 `supports_vision` 与 `context_window` 取启用成员短板；每成员用自身 `Source`/`thinking_format`/`SanitizeReasoningEffort` | P0 |
| R3.13 | 管理端「容灾模型池」界面（仅公司管理员）：成员排序/权重、健康状态、测活、手动解除冷却 | P1 |
| R3.14 | 全程直连公网 HTTPS，`SSRF_WHITELIST` 保持空白 | P0 |

### R4 全链路消耗统计与运营看板（任务 149）

| 编号 | 需求 | 优先级 |
|:--|:--|:--|
| R4.1 | `llm_usage` PG/SQLite 增量扩列（11 列）并建 3 个联合索引，历史数据不破 | P0 |
| R4.2 | 全 6 类模型（Chat/VLM/Embedding/Rerank/ASR/ImageGen）统一落库，覆盖 Agent 多轮、入库、重排、看图、语音、出图、自动化 | P0 |
| R4.3 | `estimated_cost_micros`（微元）在落库瞬间按当前单价快照冻结，后续改价不篡改历史 | P0 |
| R4.4 | 写入走 `context.WithoutCancel` + 有界异步，DB 抖动只打警告，绝不阻塞首字响应 | P0 |
| R4.5 | `llm_usage.model_id` 写真实成员 `models.id`（严禁 `pool:<id>`），`model` 写 `EffectiveUpstreamModel()` | P0 |
| R4.6 | 10 个标准 `scene` 枚举统一：`chat_rag`/`chat_agent`/`doc_workflow`/`external_db`/`marketing_image`/`automation`/`kb_ingest`/`kb_rerank`/`vlm_vision`/`asr_voice` | P0 |
| R4.7 | `/platform/operations` 四视图：公司总览与容灾健康、员工消耗与行为画像（含 CSV 导出）、单人行为流水抽屉、按模型与供应商统计 | P0 |
| R4.8 | 三个新接口 `GET /operations/users`、`/operations/users/:user_id/activities`、`/operations/models` | P0 |
| R4.9 | 后端强制 RBAC：公司管理员看全公司；部门管理员仅本部门，跨部门或全公司 `403`；普通员工查他人 `403` | P0 |
| R4.10 | 隐私红线：`llm_usage` 与 `/activities` 不落、不透出对话正文与检索原文 | P0 |

## 5 非功能需求

| 项 | 要求 |
|:--|:--|
| 兼容性 | 老模型记录不填 `upstream_model` 天然回退 `m.Name`；单模型 `ModelID` 调用链零迁移可用 |
| 性能 | 去选模后端 0 额外 DB 查询；链路统计异步写入不增加首字延迟 |
| 安全 | `SSRF_WHITELIST` 全空；池与统计接口均不收客户端自报的真实模型 ID |
| 可回滚 | 模块一/二靠代码回退；模块三把默认绑回单模型即可绕开池；模块四仅增量加列 |

## 6 验收

> **编号说明**：A1–A20 属阶段 1a；A21–A27 属阶段 3；A30–A39 属阶段 1b；A40–A45 属阶段 1c；A46–A48 属阶段 1b 跨阶段；A49–A71 属阶段 1d；A67–A70 属阶段 2a；A72 属阶段 2b。本 spec 使用 **A73–A78**（A76 任务 150 知识库未初始化误报、A77 任务 151 viewer 角色文案、A78 任务 152 阶段 4 审计收口返工）。

| 编号 | 验收标准 | 判定方式 |
|:--|:--|:--|
| A73 | **去技术化与解析收口（任务 147）**：①普通员工、部门管理员、公司管理员三种账号在主对话页 / 新建对话页 / 侧边助手均无模型名、模型下拉与「+ 添加模型」，只有「深度思考 · 状态」且三态正确（可关 / 常开不虚设关闭 / 无能力隐藏），侧边助手同样生效；②Web 会话请求强传 `summary_model_id` 被忽略（0 额外 DB 查库），`eval-runner` 与 `session_model_requirement_test.go` 不受影响；③普通员工与部门管理员在系统设置、建库/编辑库、上传/重解析弹窗完全看不到 `parser`/`vectorstore`/`storage`/`models`，重解析不落空白页签；④后端非公司管理员自定义解析规则被忽略、专属 Patch 返回 403；⑤公司根租户 `ParserEngineConfig` 对部门库与个人库真实生效（凭证不丢）；⑥`verify-enterprise.py` 10/10、`test_verify_enterprise.py` 全 OK、`e2e-bsk-smoke.py` 与 `:18080` 多角色真机走查通过、`check-trace.py` 退出码 0 | 单测（前后端）+ 三账号浏览器实测 + 接口负对照（403/忽略）+ SQL/日志证据 |
| A74 | **内置容灾模型池（任务 148）**：①同一 `upstream_model`（如 `deepseek-chat`、`BAAI/bge-m3`）的多供应商渠道合法共存于 `models` 且目录能力识别准确，任务 84 唯一索引测试全绿；②Embedding 跨型号/跨维度入池被 `400` 拦截；③3 条 `MaxConcurrency=2` 成员入池可并发 6 而不互卡（`FailoverPool` 外层无共享限流锁）；④主渠道断网/超时/`429`/`5xx` 时首包前自动切到健康 DS 或 GLM 正常回答，页面无报错；⑤首包后断流与 `continue-stream` 绝不跨模型拼接；⑥HITL `resume` 按 `preferModelID` → 同家族 → 备用软亲和；⑦冷却窗可看状态、可手动解除、`401`/`402` 触发钉钉告警；⑧`SSRF_WHITELIST` 保持全空，画图池 `1K`/`ratio`/图生图切备验通，真实 `member.ID` 与 `EffectiveUpstreamModel()` 完整回传 | 故障注入单测 + `-race` 并发测试 + 真实断网/429 实测 + 浏览器实测 + 环境变量核对 |
| A75 | **全链路消耗统计（任务 149）**：①员工一次涵盖检索/工具/看图/生图/语音的操作后，`/platform/operations` 人员榜与行为抽屉能查到：谁、部门、智能体、场景、工具列表、思考档位、真实供应商与 `models.id`（绝无 `pool:<id>`，切备有标记）、Input/Output/Cache Token、画图张数、耗时、快照冻结费用；②部门管理员查其他部门或全公司 `403`，普通员工查他人 `403`；③库与接口零对话正文原文；④修改模型单价后历史 `estimated_cost_micros` 不变；⑤高并发异步写不阻塞首字响应；⑥`verify-enterprise.py`、`test_verify_enterprise.py`、`e2e-bsk-smoke.py`、`:18080` 真机、`check-trace.py` 全过 | 单价冻结单测 + 部门隔离与员工越权负对照 + 隐私负对照（SQL 扫描 + 接口字段）+ 慢写注入 + 多角色端到端浏览器实测 |
| A76 | **知识库「未初始化」误报治理（任务 150）**：①判定口径贴合真实能力——有公司默认模型时知识库**可正常问答**，不再被前端判定为「未初始化」而拦截进入；②`canIngest`（上传/摘要）仍严格要求库自身绑定模型，与后端 `knowledge_process.go` 不回退的行为一致，不得因放松 `canChat` 而让用户上传后才失败；③横幅分级：仅缺对话模型时显示**非阻断**信息条，缺上传能力时显示警告并**列出具体库名**；④判定逻辑收敛到单一共享模块，不得在 5 处各写一份；⑤建库未指定模型时自动绑定公司默认对话模型；⑥**负对照三条**：无公司默认且库无模型 → 仍显示阻断警告（证明未一刀切放行）；库有模型且公司无默认 → 正常无警告；库无模型且公司有默认 → 信息提示且可聊不可传；⑦六语言文案精确化，`check-i18n`、`verify-enterprise.py`、`check-trace.py` 全绿 | 判定单测 + 三负对照 + `bsk` 双角色真机 + 六语言键名一致性审计 |
| A77 | **viewer 角色文案纠正（任务 151）**：①`tenantMember.role.viewer` 在六语言同步改为企业内部员工语义——zh-CN `正式员工`、zh-TW `正式員工`、en-US `Employee`（L9525）、ja-JP `正社員`（L9525）、ko-KR `정식 직원`、ru-RU `Штатный сотрудник`，彻底消除中英日语义分裂与「访客=外部人员」误解；②**只改 `tenantMember.role.viewer`**，共享空间 `role.viewer`、审计详情 `activity.detailValues.viewer`（已是「只读」/`Read-only`/`読み取り専用`）及嵌入/分享场景外部访问者「访客」均不得改动（负对照）；③`UserMenu.vue` `.user-tenant-meta-role` 补 `white-space: nowrap;` 防窄屏折行，侧栏/成员管理/邀请列表一次生效；④后端权限枚举保持 `viewer` 不变，无 DB 迁移；⑤`check-i18n`、`verify-enterprise.py`、`check-trace.py` 全绿 | 六语言键路径审计 + 三处 UI 真机截图（含英文/日文对照 + 1280×720 不折行）+ 负对照 grep |
| A78 | **阶段 4 审计收口返工（任务 152）**：①`ops_stats.go` SQL 别名对齐 `estimated_cost_micros`/`reasoning_on_calls` 且 `WithUsageAgent`/`WithUsageReasoningEffort`/`WithUsageTools` 接入真实生产链路，`ModelEditorDialog.vue` 补齐 `pricing` 与 `upstream_model` 表单，员工榜费用与思考率不再恒为 0；②默认池生效时 `chat_pipeline` 不再双记（全库零 `pool:<id>`），直连补全 `Provider` 与单价冻结；③`FailoverChat` 识别流式首包 `ResponseTypeError` 切备不标健康，修复 `metering/chat.go` 早退 goroutine 泄漏；④`Embedding`/`Rerank`/`VLM`/`ASR`/`ImageGen` 五类非 Chat 池全面打通运行时并共用 `HealthStore`；⑤运营看板 7/30/90 刷新联动、部门管理员侧栏入口、姓名搜索、`failover_out_calls`、部门筛选、CSV 公式注入中和、`ResolveScope` 严校；⑥`/model-pools` 公司 Admin/SystemAdmin 鉴权 + 成员编辑端点 + `ClearCooldown` 归属校验 + 异步计量/告警防竞态与环境变量对齐；⑦收口任务 147 解析/存储权限残留与任务 150 `EmbeddingModelID` 自动绑定，并将 147–152 回归单测纳入 `verify-enterprise.py` | 故障注入/并发 `-race` 单测 + SQL/隐私/CSV 注入负对照 + 三角色端到端真机 `bsk` 复验 + `verify-enterprise.py` 全绿 |

## 7 风险与开关

| 风险 | 说明 | 应对 |
|:--|:--|:--|
| R1 隐藏选模时误删 `selectedModel` | 思考档位与视觉判断依赖它 | 保留计算与测试切片锚点，新增 `Input-field.noModelPicker.test.ts` |
| R2 老浏览器缓存锁死旧模型 | 后台换默认后老用户不同步 | 挂载清历史 key，历史恢复不覆写，后端强制清空 |
| R3 隐藏 `parser` 后重解析空屏 | 默认页签写死 `'parser'` | 动态回退首个可见业务页签 + 单测 |
| R4 收口后部门/个人库读不到根租户解析配置 | 解析直接失败 | 两处统一优先读根租户 `ParserEngineConfig` |
| R5 异型号 Embedding 混池 | 召回彻底失效 | 入池强校验同型号同维度，否则 400 |
| R6 多副本熔断不同步 | A 节点绕开、B 节点仍撞坏 | 配 Redis 后共享冷却键；单机才走内存 |
| R7 统计写入拖慢对话 | 首字延迟与写热点 | 异步无阻塞 + 联合索引 + 时间窗分页 |
| R8 越权查看他人行为画像 | 隐私泄露 | 服务端强制 RBAC 交集校验，越权 403 |
| R9 多渠道撞唯一索引或改错上游模型名 | 无法配池 / 厂商拒收 | `upstream_model` + `EffectiveUpstreamModel()`，6 处同步 |
| R10 限流包装器套在池外层 | 多供应商共享单锁 | 池在最外层，成员各自持 `concurrency_wrapper` |

**开关**：本阶段不新增业务开关——去技术化是产品定案而非灰度特性；池未配置时按单模型原链路运行（等价于关闭）；统计写入为 best-effort，异常只打日志。

## 8 与已有资产的关系

| 已有 | 本阶段怎么处理 |
|:--|:--|
| `settingsAccess.ts` / `Settings.vue` | 扩展 `COMPANY_ADMIN_SETTINGS_SECTIONS`（复用现有公司管理员判定） |
| `modelScopeTenantID`（`model.go:60`） | 作为解析引擎根租户继承的对齐范式，不改其本身 |
| `llm_usage`（`enterprise_kb.go`） | 纯增量扩列，不改既有列语义 |
| `chat_pipeline/recording.go` | 保留既有普通对话计量，改为统一走新的异步计量出口 |
| `operations_stats.go` / `usage_department_service.go` | 扩展，不重写 |
| 任务 84 唯一索引 `000157` | 保持不动，靠 `upstream_model` 解耦 |
| `ModelDebugDrawer.vue` | 作为公司管理员单模型调试的正式入口，不改 |
