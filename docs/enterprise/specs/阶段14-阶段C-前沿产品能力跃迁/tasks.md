# 阶段 C（阶段 14）：2026 代差级产品能力跃迁 — 任务清单

| 任务 | 标题 | 关联验收 | 核心交付物 | 状态 |
| :--- | :--- | :--- | :--- | :--- |
| 217 | 深度文档智能 2.0：扫描页表格结构化还原、双栏 XY-Cut 阅读序、原生两列键值表、红头纯红标题保护与双端五级中文制度树 | A123 | `docreader/parser/table_structure.py`、`docreader/parser/image_preprocess.py`、`docreader/parser/pdf_parser.py`、`docreader/splitter/header_hook.py`、`internal/infrastructure/chunker/` 及 Linux 容器/`-race` 单测 | ✅ 已完成 |
| 218 | 轻量级 Agentic RAG 二跳自检与企业云文档（飞书/钉钉/企微微盘/Confluence）增量权限连接器 | A124 | PG `000190` + SQLite `000094` 双库迁移、`internal/searchutil/agentic_rag.go`、`internal/application/service/agentic_rag.go`、`cloud_connector_service.go`、`handler/cloud_connector.go`、全链路文档级 ACL SQL 下推与 `-race` 正负对照单测 | ✅ 已完成 |
| 219 | 企业级 MCP 统一安全治理网关、`/v1/chat/completions` 多模态/Tool 完备协议与工作流/公文画布 IDE 升级 | A125 | `internal/mcp/governance.go`、`handler/mcp_service.go`、`handler/openai_compat.go`、`service/simple_chat_service.go`、`service/agent_workflow_service.go`（单节点 `debug-run`）、`WorkflowOrchestratorView.vue`、`WorkflowNodeInspector.vue`、`CanvasPanel.vue` 及单测 | ✅ 已完成 |
| 220 | 3D 数字办公室「空间轻协同」进化：敲门轻会话、安全卡片/画布共享与 AI 员工实时进度环/产出预览 | A126 | `internal/application/service/office_knock.go`、`handler/office_collaboration.go`、`OfficeIsometricStage.ts`、`EmployeeActivityDrawer.vue`、`OfficeCollaborationView.vue`、6 国语言词典及空间轻协同单测 | ✅ 已完成 |
