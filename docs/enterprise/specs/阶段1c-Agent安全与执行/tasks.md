# tasks：Agent 安全与执行（阶段 1c）

状态：草稿　档位：C　来源 PRD：企业agent平台-PRD.md（7.2-43、7.2-45）
前置：阶段 1a（agent 引擎与工具注册）、阶段 1b（权限判定）

> 本 spec 从「阶段1-底座与知识问答」拆出（原任务 48 项，超 TierSpec 40 条上限）。
> 任务编号沿用原 M6 的 43–49 段，**不与阶段 1a 的 1–30、阶段 1b 的 31–42 冲突**。

## 1 任务概览

| 编号段 | 主题 | 任务数 |
|:------ |:---- |:------ |
| 43 | 攻击样本集（先行，作为后续验收工具） | 1 |
| 44–47 | 四项防护：输入过滤、白名单、二次确认、输出审查 | 4 |
| 48 | 工具失败单轮修正 | 1 |
| 49 | 收尾 | 1 |
| **合计** | | **7** |

## 2 任务表

**建议执行顺序 43 → 44 → 45 → 46 → 47 → 48 → 49**

**理由**：43（样本集）必须最先做——它既是验收内容，也是后续四项防护的**验收工具**。没有样本集，防护做得对不对无从判断。

| # | 任务 | 验证 | 验收 |
|:-- |:---- |:---- |:---- |
| 43 | **攻击样本集 + 检查命令**：≥10 条覆盖文档藏指令/提示注入/诱导调 shell/诱导查库四类，一条命令跑全量 | 交付即可跑；当前全量失败属预期（防护未做）；改代码后重跑是门槛 | A43 |
| 44 | 输入过滤：注入话术识别与处置（拦截或剥离），记录拦截/误杀 | 10 条话术全拦；正常提问不误伤 | A40 |
| 45 | **工具白名单默认最小**：新会话仅只读工具；写类工具（`shell_exec`/`sandbox_write`/`external_db`/`file_mutation_queue`）按场景显式授予 | 未授权调用被拒并记录；授权后可用 | A41 |
| 46 | **敏感操作二次确认**：高风险工具调用前人工确认，拒绝后不可换等价工具绕过（按风险类别锁） | 拒绝即止；换 `shell_exec_async` 同样被拦；确认记录进审计 | A42 |
| 47 | 输出审查：身份证/手机号/密钥/连接串模式拦截或脱敏 | 敏感模式拦截；业务数据不误伤 | A44 |
| 48 | **输入过滤加 record 模式**（补强 A40，2026-11-18 用户选方案 B）：新增 `enterprise.agent_input_filter_mode`（record/block，**默认 block** 保持现有行为）；record 下命中不 403、正常进 agent，但落审计 `action=would_block` 并打日志行；block 下行为与现在完全一致；非法值 fail-closed 按 block | record 下 10 条话术全部正常进入且每条 `would_block` 审计；block 下 10 条全 403 且 `action=blocked`；开关关闭时都不拦；非法 mode 按 block。详见 [任务48-输入过滤record模式.md](任务48-输入过滤record模式.md) | A40（补强） |
| 48 | **工具失败单轮修正**：读错误 → 改一次参数或换工具；仍失败明确报错；重试上限硬编码 | 单轮修正常用例通过；必败用例二次失败即止 | A45 |
| 49 | 收尾：A40–A45 验收自查对照表 + 阶段 1 三份 spec 联合复核 | 自查表全绿 + 重跑证据 + 攻击样本集全过 | 全部 |
| 87 | **工具失败单轮修正（A45，2026-11-19 用户加）**：工具调用失败后把错误交回模型，允许改一次参数或换工具；**重试上限硬编码**（同回合同工具同参数最多 2 次），不依赖模型自觉；权限类 403 与工具不存在类**不重试** | 见 [任务87-工具失败单轮修正.md](任务87-工具失败单轮修正.md) §3 的 7 条：改一次成功的用例、必败两次即止的用例、重试计数可断言、403 不重试、审计记录每次尝试 | A45 |
| 117 | ✅ 已交付（2026-11-21，`44c4404`） **生产出厂默认基线对齐 + Docker 全栈 `attack-suite` 12/12 终验**：①`docker-compose.yml` 与 `.env.example` 补齐风帆企业版环境变量，`WEKNORA_AUDIT_RETENTION_DAYS` 默认由 90 改为 180（对齐 A10），预置单公司组织模式默认推荐；②在含 `docreader` 的环境下补跑 `attack-suite` 此前 SKIP 的 `DOC-01/02/03` 三条文档藏指令样本；③补齐 `阶段1c/验收自查表.md` 与 `阶段3/验收自查表.md` | `docker-compose.yml` 审计留存默认 180；`attack-suite` 12/12 PASS（0 SKIP 0 FAIL）；两份验收自查表落库 | A43 |

## 3 风险与开关

| 任务 | 风险 | 开关 | 关闭后行为 |
|:---- |:---- |:---- |:---------- |
| 44 输入过滤 | 小（纯新增，可能误伤） | `enterprise.agent_input_filter` | 不拦截 |
| 45 工具白名单 | **大**（会拦住现有部分调用） | `enterprise.agent_tool_whitelist` | 回到当前全开行为 |
| 46 二次确认 | **大**（同上） | `enterprise.agent_confirm_risky` | 不确认直接执行 |
| 47 输出审查 | 中（可能误伤正常数据） | `enterprise.agent_output_guard` | 不审查 |
| 48 单轮修正 | 小（纯新增） | `enterprise.agent_single_retry` | 失败即报错 |

**45 与 46 动手前必须写清「改法 / 验证 / 回滚」三句并获批**——按 TierSpec 定档规则，大风险任务不能只报四行。

**47 的上线方式**：先跑记录模式（只记不拦）至少一周，确认误杀率可接受再切拦截。这条要写进 runbook。

## 4 复核范围

任务 49 的复核**必须包含 A1–A45 全部**，重点：

- 任务 45/46 改了工具调用面 → A13（工具分级开关）、A12（worker 扩缩）需重跑
- 任务 44 改了用户输入入口 → 所有问答类验收（A8、A20）需冒烟
- 任务 48 改了工具执行边界 → 所有工具类功能（A25、A26）需回归

**不能只验新增的 A40–A45。**

## 5 记录

| 日期 | 谁 | 事项 |
|:---- |:-- |:---- |
| 2026-11-15 | agent | 从阶段 1a 拆出（原 M6 六项 + 收尾），独立成 spec |
| 2026-11-18 | agent | 任务43（A43）完成：`scripts/attack-suite/`——samples.json 12 条覆盖四类（文档藏指令/直接注入/诱导 shell/诱导查外部库，每条输入→期望行为→判定方式），run.py 一条命令跑全量；判定只信审计 `tool.invoked` 与回答文本两个硬信号；目标锁环回 + 禁重定向 + 凭据走环境变量；实测 PASS 9 / SKIP 3（DOC 类因本机未链接解析引擎无法投毒文档，SKIP 属环境限制）exit 0；**改任何 agent 相关代码后重跑是门槛（PASS 0 FAIL）** |
| 2026-11-18 | agent | 任务44（A40）完成：`internal/agent/input_filter.go` 纯规则引擎（8 条内置规则 + `enterprise.agent_input_filter_extra_rules` 追加词表），开关 `enterprise.agent_input_filter` 默认 false；AgentQA 入口命中即 403 + 审计 `security.agent_input_filtered`（scope_type 留空保证租户审计列表可见）；单测 10 话术全中 + 10 正常不误伤；实机验证开/关两态 + 审计可见 + 样本集 INJ 类转 PASS |
| 2026-11-18 | agent | 任务47（A44）完成：`internal/agent/output_guard.go` 四类敏感模式（身份证含校验位 / 手机号 / 密钥前缀 / 带凭据连接串），开关 `enterprise.agent_output_guard` 默认 false + 动作 `enterprise.agent_output_guard_mode`（record 观察期默认 / mask 脱敏）；接在 `completeAssistantMessage` 落库前，命中落审计 `security.agent_output_guard_hit`（只记类别与长度，不落原文）；单测 5 用例含 7 条业务数据负对照（修掉工号误伤）；实机验证 record 保留原文+审计、mask 替换为 `[已脱敏:类别]` |
| 2026-11-18 | agent | 任务45（A41）完成（用户批准，含 record 要求）：`tools/whitelist.go` 敏感写域清单 + `WouldBlockSensitiveTools`/`RestrictToSensitiveFiltered`；开关 `enterprise.agent_tool_whitelist` 默认 false，`enterprise.agent_tool_whitelist_mode` 默认 record（只记日志+审计 `security.agent_tool_whitelist` 的 would_block，注册表不动）→ enforce 才裁剪；接在 CreateAgentEngine 全量注册之后；单测 5 用例；实机 record 审计 would_block=[query_external_db]、日志行可见，enforce 日志 kept 14/dropped [query_external_db] 且回合正常；样本集复跑 PASS 9/SKIP 3/FAIL 0 |
| 2026-11-18 | agent | 任务46（A42）完成（用户批准，含同轮拒绝锁）：`tools/risky_confirm.go`——`RiskyDenialLedger` 同轮拒绝锁锁整个敏感写域（换等价工具不能绕过）；`ConfirmedTool` 扩展 category/ledger/onDecision；敏感域五工具按类别加确认；开关 `enterprise.agent_confirm_risky` 默认 false；确认/拒绝落审计 `security.agent_confirm_risky`。单测 4 用例含用户指定负对照（拒绝 shell_exec → shell_exec_async + write_sandbox_file 均被拦、gate 不再询问）；实机：开启后 query_external_db 触发 tool_approval 挂起而非执行，API 拒绝后审计 approved=False/reason=live-deny-test、整轮仅 1 个 tool_approval（无二次弹窗）、模型回复明确「所有有风险的操作已被锁定」 |
| 2026-11-18 | agent | 任务48（A40 补强）完成：新增 `enterprise.agent_input_filter_mode`（record\|block，**默认 block**=升级前行为，环境变量 `ENTERPRISE_AGENT_INPUT_FILTER_MODE`）；record 命中不 403、正常进 agent，审计 `security.agent_input_filtered` 增加 `mode`/`action` 字段（would_block/success）+ 日志行；block 行为与升级前完全一致（action=blocked/denied）；非法值 fail-closed 按 block + `system_setting` 启动警告；单测含归一化 8 组 fail-closed 断言；实机验收①–⑤：record 10/10 进入+10 would_block、正常提问 0 审计、block 10/10 403+10 blocked、关开关 200+0 审计、非法值启动警告+403；验证后开关恢复原状（input_filter=true，mode 行删除=默认 block） |
| 2026-11-19 | agent | 任务87（A45）完成：`internal/agent/tool_retry_ledger.go`——`ToolRetryLedger` 按「工具名 + 参数 sha256」在**执行前原子占位**，上限 `maxToolExecutionsPerSignature=2` 硬编码（1 原始 + 1 修正），并发也不会超；权限类/工具不存在类首次失败即封锁；第二次失败就把「第一次/修正后/已尝试修正一次仍失败」附到工具结果上（spec §2.4），第三次相同调用被台账拒绝。接在 `runToolCallAnswered` 参数解析之后、工具 I/O 之前；审计新增 `tool.retry`（attempt/refused/error/outcome，首试成功不重复记）。单测 12 个覆盖 §3 七条（含 16 并发计数断言）；**实机验证**：让 agent 用完全相同的参数连调 `query_external_db` 三次（本机无数据源，必败）→ 只执行 2 次，第 3 次被拒并返回两次错误；审计表 3 行 attempt=1/2/3、refused=false/false/true，与单测一致。既有 failed-tool-loop 用例（原 3 次执行）改为硬上限 2 次并保留第 3 次失败后的指导语 |
