# design：Agent 能力接入与画布（阶段 2a）

状态：草稿　档位：C　对应 requirements A67–A70

## 1 现状核实（S 系列）

### S1 三条接入通道全部已存在

| 通道 | 代码位置 | 状态 |
|:-----|:---------|:-----|
| **内置 tool** | `internal/agent/tools/`（97 个 .go 文件，`catalog.go` 组织） | ✅ 成熟 |
| **Skill** | `internal/agent/skills/`（loader/manager/env_resolver/shell_staging/skill_frontmatter） | ✅ 基础设施完整 |
| **MCP** | `internal/mcp/`（client/SSE/资源/工具/OAuth） | ✅ 基础设施完整 |

**结论：不需要新建任何通道，只需把能力放到正确的通道里。**

### S2 营销出图当前走错通道

`internal/application/service/marketing_service.go` + `internal/handler/marketing.go` +
`router/routes_enterprise.go:132-135`：

```go
marketing.POST("/prompt/enhance", g.Contributor(), h.Marketing.EnhancePrompt)
marketing.POST("/images", g.Contributor(), h.Marketing.GenerateImage)
```

- 通过 `MARKETING_IMAGE_BASE_URL` / `_API_KEY` / `_MODEL` / `_SIZE` 环境变量配置
- 内部用 `utils.NewSSRFSafeHTTPClient`（SSRF 防护已有）
- 支持品牌规范检索（`MarketingBrandSearcher`，走 `HybridSearch`）
- **但 agent 调不到** —— 不是 tool，不在 `catalog.go` 里

### S3 OA 查询方向是对的

`internal/agent/tools/external_db.go` 里的 `query_external_db` tool：

- 在 `catalog.go` 注册，分级 `read`
- 只定义"问什么"，NL2SQL 与执行由 `ExternalDBQueryRunner` 完成（避免 tools↔service 循环依赖）
- 受数据源启停与表白名单约束

**这是正确做法，保留。**

### S4 `ask_user` 工具与前端组件都已存在

**工具**：`internal/agent/tools/ask_user.go`

三种形态：
```
1. 自由文本：只给 question
2. 选项：options: ["A","B"] + multi_select
3. 表单：fields: [{name, label, type: text|number|select|multiselect}]
```

**前端**：`views/chat/components/AskUserCard.vue`

**结论：出图前的引导能力已现成，不需要新做。**

### S5 产物（Artifacts）是文件型，不是画布

`types/message.go:344 MessageArtifact`：`URL / FileName / FileType / FileSize / ContentHash / SourcePath`。

前端 `ChatArtifactsDrawer.vue` / `ChatArtifactsPanel.vue` 是**文件列表 + 下载**，
沙箱生成 pptx/pdf 后收集。**没有右侧常驻画布、没有版本切换。**

## 2 方案决策（D 系列）

### D1 能力接入三分法（A67）

**决策**：按「需要业务知识吗」来决定通道。

| 判据 | 通道 | 例子 |
|:-----|:-----|:-----|
| 高频、强类型、需审计，模型只需"调一下" | **内置 tool** | 知识库检索、文件解析、SQL 执行 |
| 外部系统、厂商多、字段各异、企业自己维护 | **MCP** | OA、ERP、CRM |
| 多步骤、需要"先查再问、不满意怎么重试"的业务知识 | **Skill** | 营销出图、公文写作、周报 |

**为什么不是全用 MCP**：核心高频能力走进程内 tool 更快、可强类型、审计更细；MCP 有进程间开销。

**为什么不是全用 tool**：每接一个企业的 OA 都改代码，不可持续。MCP 让企业自己写 server。

**为什么需要 Skill**：有些能力的关键不在"调什么接口"，而在"怎么问、怎么改、怎么验收"——
这是提示词知识，不是代码。

### D2 营销出图：tool + Skill 双层（A68）

**决策**：拆成两层，而不是把 HTTP handler 直接改成 tool。

```
上层 Skill（业务知识）
  marketing-image/SKILL.md
    - 开始时检查：尺寸？风格？品牌？
    - 缺什么用什么问（ask_user）
    - 能查的自己查（品牌库）
    - 出图后自检：符合品牌色吗？文字可读吗？
    - 不满意怎么办（重试规则）

底层 tool（能力）
  generate_marketing_image
    参数：prompt, size, brand_kb_id?, reference_image?
    返回：image_url, revised_prompt
```

**为什么拆两层**：
- tool 只管"按给定参数出图"，无状态、可测、可换提供商
- Skill 管"什么时候问什么、怎么判断好坏"，改这些不用编译

**保留 HTTP 端点吗**：**保留**。前端页面（如果还有）和 tool 共用同一个 `MarketingService`，
不重复实现。但**新能力不再只做 HTTP**。

### D3 画布：右侧面板 + 版本（A69）

**决策**：新建 `CanvasPanel.vue`，不复用 `ChatArtifactsDrawer`（后者是文件列表，语义不同）。

**布局**：
```
┌─────────────────────┬──────────────────────┐
│ 对话                 │ 画布（可关闭）        │
│                     │ ┌──────────────────┐ │
│                     │ │   当前版本渲染     │ │
│                     │ └──────────────────┘ │
│                     │ V1 V2 V3  ← 版本切换  │
│                     │ [下载] [重新生成]      │
└─────────────────────┴──────────────────────┘
```

**数据模型**：新增 `canvas_items` / `canvas_versions` 两张表（或复用 `message_artifacts` 加版本字段）。

**版本策略**：保留最近 N 个（N 待用户确认，推荐 10）；超出后删最旧的 blob，保留元数据。

**触发方式**：待用户确认（推荐：首次自动弹出 + 记住用户选择）。

### D4 出图模型能力校验（A70）

**决策**：配置时校验，不通过则明确警告；画布的"继续改"按钮在模型不支持图生图时禁用并说明原因。

**为什么不能在运行时才失败**：用户会先配一个只有文生图的模型，用着用着发现"改不了"，
体验很差。**配置时就该说清**。

**能力来源**：提供商文档无法自动探测，所以用**配置声明**：

```
MARKETING_IMAGE_CAPABILITIES=text2image,image2image,edit
```

配置里声明支持哪些能力，画布按声明决定是否启用"继续改"。

### D5 会话产物持久化与画布按会话隔离回放（A68④、A69⑦，2026-11-22 审计新增）

**背景与根因**：2026-11-22 上线前审计发现，会话二次打开后图片/公文草稿/问数透视表丢失，且「产物」独立页（`/platform/artifacts`）和会话产物抽屉为空——因为 `ListArtifactLibrary` 仅查 `message_artifacts` 表，此前只有沙箱 `ArtifactCollector` 写入该表，而内置工具 `generate_marketing_image` 与 `submit_document_workflow` 在 `persist.go` 落库前剥离了 `image_data_uri`/`content` 却未写入 `message_artifacts`，前端 `chatCanvas` 也仅存内存且切换会话不重置、不回放。

**决策**：不新建冗余业务表，统一复用现有 `FileService` + `ResourceCatalog` + `message_artifacts` 链路：
1. **图片持久落盘与跨重启改图**：`generate_marketing_image` 生成成功后将图片字节存入当前租户 `FileService`、绑定受鉴权保护的 `resource://<handle>` 并写入 `message_artifacts`（`tool_result.data` 保留轻量引用而非大 Base64）；进程重启导致 `LastImageCache` 未命中时，自动回退读取本会话最近一条图片 artifact 供图生图使用；同时在 `NewAgentService` 构造函数中一次性初始化 `marketingImageLast`，消除请求路径懒加载的并发 Data Race。
2. **文档产物入表与专属回放卡片**：`submit_document_workflow` 建单时同步生成 `.md` 只读快照写入 `message_artifacts`（自动进入会话产物抽屉与 `/platform/artifacts`），并在 `ToolResultRenderer.vue` 新增文档工作流专属回放卡片，支持按 `workflow_id` 拉取最新正文与审批状态并在右侧画布重新打开。
3. **画布按会话隔离与历史回放**：在 `frontend/src/views/chat/index.vue` 切换会话时立即重置 `useChatCanvasStore`，历史消息加载完成后遍历历史工具结果/产物记录自动回填本会话产生过的图片、文档与 `query_external_db` 透视表到画布版本栈。

## 3 分期与回滚

| 批 | 内容 | 可独立验证 |
|:---|:-----|:-----------|
| 1 | `ask_user` 接入出图流程（不新建工具，只写 Skill 提示词） | 用户说"做张海报"，agent 弹尺寸选项 |
| 2 | `generate_marketing_image` tool 化 | agent 能在对话中出图 |
| 3 | 画布面板（单版本，先不做版本历史） | 出图后右侧显示 |
| 4 | 版本历史 | 连改 3 次能回看 |
| 5 | 能力声明与校验 | 不支持的模型禁用"继续改" |
| 6 | OA 的 MCP 通道（与上述并行） | 企业自写 server 能接入 |

**回滚**：画布是新增 UI，关掉入口即可；tool 化保留原 HTTP 端点，可退回按钮式。

## 4 与既有实现的冲突

| 冲突 | 处理 |
|:-----|:-----|
| 营销出图只做 HTTP | 保留端点，新增 tool（双轨，不拆旧的） |
| `ChatArtifactsDrawer` 是文件列表 | **不复用**，新建画布组件（语义不同） |
| 阶段 2 代码 4375 行无 spec | 本 spec 只覆盖营销部分，其余待补（见断点清单） |
