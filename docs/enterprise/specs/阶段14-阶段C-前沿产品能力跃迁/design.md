# 阶段 C（阶段 14）：2026 代差级产品能力跃迁 — 架构设计

## 1. 设计原则

1. **严格继承三级权限与零信任底座**：企业云文档 ACL 是对现有「公司/部门/个人」三级知识库权限的**交集收窄（Intersection Narrowing）**，绝不允许绕过知识库级权限；3D 办公室敲门共享卡片必须校验**收发双方**对关联资源的读取权限，杜绝元数据侧信道泄露。
2. **有界低延迟智能**：Agentic RAG 严格采用「规则启发式快判 + 有界并行子查询（`≤3`）+ 最多 `1` 跳纠偏补搜」，简单查询零额外开销，复杂查询延迟可控且无死循环可能。
3. **双库对称与零主包污染**：新增表结构在 PostgreSQL（`000190`）与 SQLite（`000094`）100% 语义对齐；3D 办公室进度环与轻协同逻辑严守懒加载边界，主包零 `three` 引入。

## 2. 核心设计决策

### D1 深度文档智能 2.0（对应 A123 / 任务 217）
- **扫描页表格结构化重建（`docreader/parser/table_structure.py` + `image_preprocess.py` + `pdf_parser.py`）**：
  - 输入单页 OCR 行/词框 `[{text, bbox: [x0,y0,x1,y1]}]`（及可选二值图横纵形态学开运算线段）：
    1. 按纵坐标 `y_center` 容差将同一物理表格行的多个离散文本框归并为候选行组；
    2. 当连续 `≥ 2` 个物理行包含 `≥ 2` 个水平分离的文本单元且列边界 `x` 投影对齐（或落在检测到的网格线交集内）时，判定为表格区，按全局列锚点对齐填充单元格（转义内部 `|`），生成标准 GFM Markdown 表（`| 列1 | 列2 |\n| --- | --- |`），其余单列段落保持原文本行与精确 `bbox`。
- **双栏版面 XY-Cut 阅读序与原生 PDF 两列键值表**：
  - 新增 `reorder_two_column_blocks(items, page_width)`：统计页面中部 `[0.44W, 0.56W]` 纵向空白中缝（Valley），若左半区 `[0, 0.48W]` 与右半区 `[0.52W, W]` 均存在 `≥ 3` 行正文且跨中缝长行仅出现在顶部/底部（通栏标题/页脚），则切分为 `Header -> Left Column -> Right Column -> Footer` 顺序输出。
  - 在 `pdf_parser.py` 扩展 `_reconstruct_two_col_kv_tables`：识别左列窄标签（`≤ 24` 字符、无句末句号）+ 右列值且垂直行对齐连续 `≥ 3` 行的两列政务/合同要素表，同时排除双栏长句散文（左列平均字数 `> 24` 或含句号时保持散文）。
- **红头文件纯红标题保护**：
  - 在 `suppress_red_stamps_bgr` 中通过 `cv2.connectedComponentsWithStats` 分析高红像素连通域（或膨胀聚合行团）：若连通域团位于页面上半部（`y < 0.42 * H`）、宽高比 `w / h >= 3.2` 且无闭合圆环/椭圆弧特征（内部空洞比低、非公章环），判定为**红头机关名称横排大字**，将其从擦除掩码中清零豁免，仅对印章连通域执行通道抬升抑制。
- **双端五级中文制度树**：
  - 扩展 Python `docreader/splitter/chinese_headings.py`（或对应切分器）与 Go `internal/infrastructure/chunker/chunker.go`：支持 L1 `第[一二三...0-9]+章/编`、L2 `第[一二三...0-9]+节`、L3 `第[一二三...0-9]+条`、L4 `[一二三四五六七八九十]+、`、L5 `（[一二三四五六七八九十0-9]+）` 或 `第[一二三...0-9]+款`，跨块自动拼接有效祖先链。

### D2 轻量级 Agentic RAG 与企业云文档权限连接器（对应 A124 / 任务 218）
- **Corrective 1-Hop Agentic RAG（`internal/application/service/agentic_rag.go`）**：
  - `DecomposeCompoundQuery(query)`：对含对比连词/并列多问号/多制度维度的复杂提问，拆解为 `2–3` 个聚焦子查询；对短直问直接返回原查询（`1` 路）。
  - `ExecuteCorrectiveHybridSearch(ctx, searchFn, params)`：
    1. 并行执行子查询检索（`errgroup`，继承租户/调用者 `ctx`），对多路结果执行加权 RRF 融合；
    2. `EvaluateRetrievalSufficiency(query, subQueries, results, threshold)`：检查 Top-K 分数与子查询关键词覆盖率；若不充分且当前 `hop == 0`，提取缺失切面词构造 1 条精炼补搜查询执行第 2 跳召回（`hop = 1`，物理常量锁定最多 1 次补搜），再次 RRF 合并后返回。
- **云文档连接器与文档级 ACL 镜像（PG `000190` + SQLite `000094`）**：
  - 新增 `types.CloudKnowledgeConnector`（支持 `feishu_docs` / `dingtalk_docs` / `wecom_drive` / `confluence`）与 `types.KBDocumentACLRule`（`kb_document_acl_rules`：`id`, `tenant_id`, `knowledge_base_id`, `knowledge_id`, `acl_mode`, `allowed_user_ids`, `allowed_dept_ids`, `allowed_external_ids`, `allowed_roles`）。
  - 新增 `CloudConnectorService` + `CloudConnectorHandler`（`/api/v1/cloud-connectors` CRUD + 手动增量同步 `POST /api/v1/cloud-connectors/:id/sync` + 文档 ACL 查看/同步）：凭据经 `secutils.EncryptAESGCM` 存库，外呼统一走 `secutils.NewSSRFSafeHTTPClient`。
  - 在 `KnowledgeBaseService` 检索前置/后置过滤与 `KnowledgeService` 文档读取入口注入 `DocumentACLFilter`：当知识库内存在 `restricted` 文档且调用者非公司根管理员时，自动将该调用者未命中的 `restricted` `knowledge_id` 压入 `ExcludeKnowledgeIDs` 并在结果集双保险复核剔除，确保 0 越权召回。

### D3 企业级 MCP 统一安全治理网关、`/v1/chat/completions` 完备协议与工作流/画布 IDE（对应 A125 / 任务 219）
- **MCP 统一安全治理网关（`internal/mcp/governance.go` + `mcp_service.go`）**：
  - 双库迁移为 `mcp_services` 增加 `governance_config` JSON 列（`pin_tool_schemas bool`、`pinned_schema_hash varchar(64)`、`pinned_tool_hashes map[string]string`、`allowed_dept_ids []uint64`、`min_role string`、`max_rpm int`）。
  - 新增管理员接口 `POST /api/v1/mcp-services/:id/pin-schemas`（拉取当前远端工具定义计算规范化 SHA-256 指纹并锁定）与 `PUT /api/v1/mcp-services/:id/governance`；在工具发现与调用执行入口统一过 `EnforceMCPGovernance`（校验部门/角色白名单、滑窗 RPM 限流、比对实时工具 Schema Hash 防 Rug-Pull 篡改，并写入 `audit_logs`）。
- **`/v1/chat/completions` 多模态与 Tool-Calling 协议（`internal/handler/openai_compat.go`）**：
  - `types.OpenAIChatMessage` 自定义 `UnmarshalJSON` / `MarshalJSON`：无损支持 `content: "string"` 与 `content: [{"type":"text",...}, {"type":"image_url",...}]`（提取文本与受控图片附件；外链 `image_url` 校验 `ValidateURLForSSRF`），同时解析 `tools`、`tool_choice`、`tool_calls` 与 `tool_call_id`；当请求显式携带 `tools` 且命中模型原生 `ToolCalls` 时，在同步 JSON 与 SSE `chat.completion.chunk` 中按标准 OpenAI 结构返回 `tool_calls` 与 `finish_reason: "tool_calls"`。
- **工作流画布 IDE 与公文画布在线修订**：
  - 后端新增 `POST /api/v1/workflows/:id/nodes/:node_id/debug-run`（权限与 `TriggerRun` 一致：已发布需管理员、草稿限创建者或管理员，执行单节点独立沙箱验证并返回 `{node_id, status, output, duration_ms, error}`，不污染正式运行历史表）。
  - 前端 `WorkflowOrchestratorView.vue` 增加键盘快捷键（忽略 `INPUT`/`TEXTAREA`/`contenteditable` 焦点）`Delete`/`Backspace`、`Ctrl/Cmd+Z`（20 步快照撤销栈）、`Ctrl/Cmd+S`，并在节点属性栏提供「单步试运行」调试面板；`CanvasPanel.vue` 为文档产物增加「编辑 / 修订对比 / 保存新版本」内联工具栏。

### D4 3D 数字办公室「空间轻协同」进化（对应 A126 / 任务 220）
- **空间轻协同后端（`internal/application/service/office_knock.go` + `handler/office_collaboration.go`）**：
  - 基于进程内存 + 可选 Redis Pub/Sub（`weknora:office:knocks:v1`）实现轻量免建表或含审计留痕的敲门协同队列（TTL `2h`，每接收方上限 `50` 条）：
    - `SendKnock`：校验发送方与目标员工同属本公司活跃成员且在调用者可见范围内（`department_peer` 可敲本部门同事，部门主管可敲本部门，公司管理员可敲全公司）；若携带 `knowledge_id`，同时调用知识库与文档 ACL 读取校验确认**发送方和接收方双方**均可读（否则 `403` + `rbac.access_denied`）；同一 `(sender, target)` `30s` 冷却防刷屏；写 `audit_logs`（`office.knock_sent`）并触发 `presence.NotifyChanged()`。
- **3D 进度环与前端轻协同交互**：
  - `OfficeIsometricStage.ts`：为处于工作态（`status !== 'idle'`）的 AI 数字员工头顶状态胶囊注入动态环形 SVG 进度条（`office-ai-progress-ring`），在 AI 工位抽屉展示最近一次运行脱敏摘要预览卡；在选中在线同事快捷栏提供「敲门轻会话」与「共享当前知识卡/画布」弹窗，接收方顶栏收到轻协同胶囊可一键接受并唤起助手协同对话。
