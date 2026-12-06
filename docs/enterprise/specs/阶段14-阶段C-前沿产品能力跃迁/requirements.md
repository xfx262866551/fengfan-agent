# 阶段 C（阶段 14）：2026 代差级产品能力跃迁 — 需求与验收标准

> 对应 PRD 定案：`7.2-90`、`7.2-91`、`7.2-92`、`7.2-93`（定案速查 `8-80`、`8-81`、`8-82`、`8-83`）。

## 1. 背景与目标

阶段 A 与阶段 B 已全面闭环生产安全边界、首屏包体瘦身（`-76.7%`）、百页扫描 PDF 无锁流式 OCR、K8s 多副本无状态总线以及信创离线/可观测交付。面向 2026 头部竞品（`RAGFlow DeepDoc` / `MinerU 2.x`、`Onyx` / `Glean`、`Copilot Studio` / `Dify Enterprise`、`SoWork` / `Roam`），阶段 C 聚焦补齐四项代差级核心产品力：
1. **深度文档智能 2.0**：解决扫描件无线/有线表格退化为纯文本行、双栏论文/公报跨栏串读、原生 PDF 两列键值审批表漏抽、公文红头纯红标题被红章滤镜误擦以及五级制度 `一、/（一）/第X款` 面包屑断层问题。
2. **轻量级 Agentic RAG 与企业云文档权限连接器**：解决复杂复合提问首轮召回不全问题（控制最多 1 跳补搜不发散），并打通飞书云文档、钉钉知识库、企微微盘与 Confluence 的增量同步与文档级 ACL 镜像隔离。
3. **企业级 MCP 统一安全治理网关与工作流/公文画布 IDE 升级**：防范外部 MCP Server 动态篡改工具 Schema 实施 Tool Poisoning（Rug-Pull 攻击），补齐对外 `/v1/chat/completions` 多模态与 Tool-Calling 完整协议，并为工作流编排器补齐高频快捷键与单节点独立重放调试、为公文画布补齐在线修订对比体验。
4. **3D 数字办公室「空间轻协同」进化**：让精致 Blender 3D 办公沙盘从「态势感知台」升维为「日常生产力协作场」，支持一键敲门轻会话、安全卡片/草稿共享以及运行中 AI 数字员工头顶悬浮进度环与最新脱敏产出预览。

## 2. 功能与安全需求

### R1（阶段 14a / 任务 217）：深度文档智能 2.0（对标 DeepDoc / MinerU 2.x）
- **R1.1 扫描页有线/无线表格结构化重建**：
  - 在 `docreader/parser/image_preprocess.py` 与 `pdf_parser.py` 中新增扫描页表格结构重建器：结合 OpenCV 横纵表线投影与 OCR 文本行水平/垂直列对齐聚类（`reconstruct_scanned_tables_from_ocr_lines`），将对齐的多行多列扫描表格自动还原为标准 GFM Markdown 表格（转义内部 `|`），同时保留行级 `bbox` 引用定位，非表格散文保持原样不误判。
- **R1.2 双栏版面 XY-Cut 阅读顺序恢复与原生两列键值表提取**：
  - 对双栏排版的论文/行业公报页（通栏页眉标题 + 左右双栏正文且中缝无跨越文本），按「顶部通栏区 → 左栏自上而下 → 右栏自上而下 → 底部通栏区」重排阅读顺序，消除左右栏同行拼接乱序。
  - 放宽并精准增强 `pdf_parser.py` 原生 PDF 两列键值表（如政务立项表、合同要素表：`字段名 | 内容值` 连续 `≥ 3` 行且左列窄、右列对齐）的结构化提取，同时保持双栏散文防误判守卫。
- **R1.3 红头文件纯红标题连通域保护**：
  - 升级 `suppress_red_stamps_bgr`：对高红掩码执行连通域几何形态分析——将位于版面上部、宽高比显著横向延展（或无封闭圆环轮廓、呈水平排列大字块）的**红头文件纯红主标题/发文字号**从印章擦除掩码中豁免保留，仅抑制近似圆形/椭圆形公章、财务章与五角星徽连通域，确保红头标题 OCR 召回率 100%。
- **R1.4 中文五级制度完整层级树与高价值图表视觉摘要钩子**：
  - 在 Python `docreader` 与 Go `internal/infrastructure/chunker` 双端将中文制度大纲状态机扩展至完整五级：`第X章 → 第X节 → 第X条 → 一、/二、 → （一）/第X款`，跨分块自动继承完整面包屑前缀，上级标题切换时自动清空下级槽位。
  - 为高价值统计图/架构图内嵌图像提供可选结构化视觉摘要索引钩子（兼容现有多模态管线与多向量检索，不破坏未开启 VLM 的部署）。

### R2（阶段 14b / 任务 218）：轻量级 Agentic RAG 二跳自检与企业云文档权限连接器
- **R2.1 低延迟 Corrective 1-Hop Agentic RAG**：
  - 新增纯 Go 轻量查询分解与充分性自检模块（`internal/application/service/agentic_rag.go`，挂载至 `KnowledgeBaseService.HybridSearch` 可选增强与 `SearchKnowledgeTool`）：
    - **并行子查询拆解**：识别多意图/对比型/多条件复合查询，拆解为最多 `3` 条正交子查询并行检索并通过加权 RRF 融合去重；简单直问零额外开销直通。
    - **Rerank 后充分性自检（硬上限 `1` 跳）**：当首轮召回最高相关性低于阈值或存在未覆盖子查询切面时，自动生成精炼纠偏补搜查询执行最多 **1 次**补充检索并合并重排，物理锁死 `maxHops = 1` 严防死循环与延迟失控。
- **R2.2 企业云文档增量连接器与文档级 ACL 权限镜像（双库迁移 PG `000190` / SQLite `000094`）**：
  - 成对新增 PostgreSQL `000190_cloud_connectors_and_mcp_governance` 与 SQLite `000094_cloud_connectors_and_mcp_governance` 迁移（更新 `expectedSQLiteMigrationVersion = 94`）：
    - `cloud_knowledge_connectors`：管理飞书云文档（`feishu_docs`）、钉钉知识库（`dingtalk_docs`）、企业微信微盘（`wecom_drive`）与 `confluence` 连接配置（归属公司库或部门库、增量游标 `sync_cursor`、定时周期、AES-GCM 加密凭据、最近同步状态与统计）。
    - `kb_document_acl_rules`：存储云端镜像下来的文档级访问控制规则（`knowledge_id`、`acl_mode: inherit | restricted`、允许的 `user_id` / `dept_tenant_id` / 外部身份 `external_user_id` / 角色白名单）。
  - **严格安全红线**：①所有云连接器 HTTP 请求统一强制走 `secutils.NewSSRFSafeHTTPClient` 防 SSRF；②凭据存库强制 AES-GCM 加密且响应体物理脱敏；③当文档标记为 `restricted` 时，知识检索与文档预览必须在知识库级权限通过后**二次校验调用者命中 `kb_document_acl_rules`**（公司根 Owner/系统超管按合规审计策略可控，未在文档 ACL 白名单内的同部门普通同事物理不可召回或预览该受限文档！）。

### R3（阶段 14c / 任务 219）：企业级 MCP 统一安全治理网关、`/v1/chat/completions` 完备协议与工作流/画布 IDE 升级
- **R3.1 租户级 MCP 统一安全治理网关**：
  - 扩展 `mcp_services` 治理策略（含双库迁移新增治理字段或 JSONB 强类型配置 `governance_policy`）：
    - **Schema SHA-256 指纹锁定（Tool Poisoning / Rug-Pull 防护）**：管理员一键锁定（Pin）当前已审核的远端 MCP 工具列表名称、描述与 JSON Schema 的规范化 SHA-256 摘要；当开启 `pin_tool_schemas = true` 且远端 MCP Server 返回的工具集或描述/参数发生篡改时，网关立即阻断暴露与调用（返回明确安全告警并记录 `mcp.schema_drift_blocked` 审计）。
    - **部门/角色精细化授权、RPM 滑窗限流与全量调用审计**：支持限制某 MCP 服务仅允许指定部门 ID 列表与最低租户角色（`viewer`/`contributor`/`admin`/`owner`）调用，支持单服务每分钟最大调用次数（`max_rpm`）限流，每次工具调用写入脱敏 `audit_logs`（`mcp.tool_invoked` / `mcp.access_denied`）。
- **R3.2 `/v1/chat/completions` 多模态与 Tool-Calling 完备协议**：
  - 升级 `internal/handler/openai_compat.go` 与 `types.OpenAIChatMessage`：
    - `content` 同时兼容传统纯字符串与 OpenAI 标准多模态数组（`[{"type":"text","text":"..."}, {"type":"image_url","image_url":{"url":"data:image/...;base64,..."}}]`，对 `https://` 外链图严格执行 SSRF 校验或限安全 `data:image/*` Base64，拒绝 `file://`/`http://169.254.*` 内网探测）。
    - 支持请求传入 `tools`、`tool_choice` 与历史 `tool` 角色消息/`assistant.tool_calls`；当客户端传入外部 `tools` 时支持透传大模型原生 Function Calling 并在非流式（`finish_reason: "tool_calls"`）与流式 SSE（`delta.tool_calls`）中返回标准 OpenAI 格式响应。
- **R3.3 工作流画布 IDE 快捷键/单节点调试重放与公文画布在线修订**：
  - `WorkflowOrchestratorView.vue`：①支持画布焦点下 `Delete`/`Backspace` 删除选中节点或连线（自动忽略输入框焦点防误删）、`Ctrl/Cmd+Z`（及 `Ctrl/Cmd+Shift+Z` 重做）有界历史栈、`Ctrl/Cmd+S` 快捷保存；②新增**单节点独立调试运行与历史节点重放抽屉**（`POST /api/v1/workflows/:id/nodes/:node_id/debug-run`：输入模拟上游 JSON 变量即可单步验证单个节点的真实输出与耗时，严格复用租户/致命三角与 SSRF 安全门禁）。
  - `CanvasPanel.vue`：为 `document` / Markdown 公文草稿产物新增**「在线编辑与修订对比（Revision Diff）」模式**——支持直接在画布内编辑润色正文、逐行高亮查看相对上一版本的增删修订差异（复用 `diffWikiLines`），一键保存生成新画布版本或放弃还原。

### R4（阶段 14d / 任务 220）：3D 数字办公室「空间轻协同」进化（对标 SoWork / Roam）
- **R4.1 在线同事「一键敲门轻会话（Knock Huddle）」与安全卡片/画布引用共享**：
  - 后端新增鉴权空间轻协同接口（`POST /api/v1/tenants/:id/office/knocks`、`GET /api/v1/tenants/:id/office/knocks/inbox`、`POST /api/v1/tenants/:id/office/knocks/:knock_id/ack`）：
    - 支持向当前可见范围内的在线真人同事发送轻量「敲门协同邀请」（含简短协同主题 `≤ 80` 字、可选关联的知识文档 ID 或画布产物会话引用）；
    - **零信任权限校验**：发送方与接收方必须同属当前活跃公司且满足办公室可见范围；若附带 `knowledge_id`，服务端强制校验**发送方与接收方双方**对该知识库及文档级 ACL 均具备合法读权限（任一方无读权即拒绝 `403`，**严禁借敲门卡片把个人未分享私有库或他部门未借调库标题/摘要透给无权同事**！）；内置同对同事 `30s` 频控防刷屏骚扰，写入 `audit_logs` 并经 `TeamPresenceAggregator` 实时唤醒接收方办公室顶栏轻提示气泡，接收方点击即可一键带上下文开启助手协同会话。
  - 前端 `OfficeCollaborationView.vue`：选中在线同部门/可见同事时，角色快捷条与右侧抽屉新增「敲门协同」与「分享当前知识卡/画布」快捷入口，顶栏展示收到的待响应敲门轻卡片。
- **R4.2 运行中 AI 数字员工头顶悬浮实时进度环与最新产出缩略预览**：
  - `OfficeIsometricStage.ts` 与 `OfficeCollaborationView.vue`：当 AI 数字员工处于运行态（`status !== 'idle'`）时，头顶胶囊旁渲染灵动环形进度指示器（Progress Ring），点击 AI 数字员工打开抽屉即可直观查看最近一次运行的脱敏步骤进度与最新产出摘要预览卡。
  - 全量新增文案同步对齐 `zh-CN`、`zh-TW`、`en-US`、`ja-JP`、`ko-KR`、`ru-RU` 六语言词典，`npm run check-i18n` 与 `assert-three-lazy.mjs` 100% 通过。

## 3. 可判定验收标准

| 编号 | 验收条款 | 判定方法 |
| :--- | :--- | :--- |
| A123 | **深度文档智能 2.0（14a）**：①扫描页多列对齐文本/有线表自动还原为合法 GFM Markdown 表格；②双栏版面按左栏→右栏正确恢复阅读序，原生 PDF 两列键值表准确提取且不误伤散文；③红头文件顶部纯红横排标题连通域完整保留、圆形红章有效抑制；④Python `docreader` 与 Go `chunker` 双端完整支持五级中文制度树（`章→节→条→一、→（一）/款`）面包屑继承，Linux 容器单测、Go `chunker` `-race` 单测与 `docreader-bench` 全部通过 | Linux 容器 `docreader` 单测 + Go `chunker` `-race` + `docreader-bench` 实测 |
| A124 | **轻量级 Agentic RAG 与企业云文档权限连接器（14b）**：①复合查询自动拆解（`≤ 3` 路）并行召回 + Rerank 后不充分自动触发最多 1 跳补搜（`maxHops=1` 零死循环）；②PG `000190` 与 SQLite `000094` 双库迁移（`expectedSQLiteMigrationVersion=94`）成对通过，飞书/钉钉/企微微盘/Confluence 连接器强制走 SSRF 安全客户端与 AES-GCM 凭据加密；③`kb_document_acl_rules` `restricted` 文档对授权员工正常召回、对未授权同部门同事 100% 物理过滤拦截 | 双库迁移测试 + Go `-race` Agentic RAG & 文档级 ACL 正负对照单测 |
| A125 | **企业级 MCP 统一安全网关、`/v1/chat/completions` 完备协议与工作流/画布 IDE 升级（14c）**：①开启 Schema Pinning 后远端 MCP 工具描述或参数篡改立即拦截并记 `mcp.schema_drift_blocked` 审计，部门/角色越权与超 RPM 调用返回 `403`/`429`；②`/v1/chat/completions` 兼容多模态 `content` 数组（拦截非法 SSRF 图片 URL）与 `tools`/`tool_calls` 同步及 SSE 流式返回；③工作流编排器支持 `Delete`/`Ctrl+Z`/`Ctrl+S` 与单节点 `debug-run` API/抽屉，`CanvasPanel.vue` 支持公文草稿在线编辑与行级修订对比保存新版本 | Go `-race` MCP 网关/OpenAI 协议/单步调试单测 + 前端构建与组件单测 |
| A126 | **3D 数字办公室「空间轻协同」进化（14d）**：①在线同事一键敲门轻会话与卡片共享全链路打通，跨公司/不可见同事或接收方无读权的私有库文档共享严格拦截 `403` 且 `30s` 频控生效；②运行中 AI 数字员工渲染头顶实时进度环并在抽屉透出脱敏产出预览；③6 国语言 `check-i18n`、`assert-three-lazy.mjs`、`verify-enterprise.py` 全绿，独立子代理盲审 `0 P0 / 0 P1 / 0 P2` | Go `-race` 空间轻协同越权负对照单测 + 前端单测 + 独立子代理盲审 |
