# 阶段 15：2026-12-07 全项目深度审计 57 项问题清零收口 — 技术设计决策

## 架构设计原则

1. **复用优先、拒绝平行造轮子**：直接桥接复用仓内成熟的 `internal/datasource/connector/{feishu,dingtalk,confluence}` 流式协议引擎与前端数据源交互组件，仅增量补齐 `wecom_drive` 与 `kb_document_acl_rules` 权限映射。
2. **波次解耦、契约先行**：先落地双库 Schema `v191/v95` 与 GORM `Scan` 底座（D1），再将 Go 安全逻辑（D2）、前端体验修复（D3）、DocReader（D5）、编排脚本（D6）并行推进，随后合龙阶段 C 全栈 UI（D4）与统一门禁真机终验（D7）。

### D1 双库迁移 `v191/v95`、SQLite 统一 `asJSONBytes` 与仓储方言分流
- 在 `internal/types/json_scan.go` 提供统一辅助函数 `scanJSONValue(src any, dst any) error`，支持 `[]byte`、`string` 与 `nil` 输入，替换 `internal/types/` 下全部 26 个自定义 JSON 类型的 `Scan` 实现，确保 SQLite `TEXT` 列反序列化不丢配置。
- `ModelPool.DeletedAt` 切换为 `gorm.DeletedAt`；`ModelPoolRepository.Delete` 在事务内先执行主表 `Where("id = ? AND tenant_id = ?", id, tenantID).Delete(&types.ModelPool{})`，仅当 `RowsAffected > 0` 时删除 `model_pool_members`。
- 新增成对迁移 PG `000191` / SQLite `000095`（`expectedSQLiteMigrationVersion = 95`）：升级 `wiki_portals.tenant_id` 为 `BIGINT`、通过标准重建表/外键约束为 `kb_document_acl_rules` 补齐 `ON DELETE CASCADE`、清理 SQLite 重复 `running` 评测记录并补齐 `WHERE deleted_at IS NULL` 局部索引。
- 移除 GORM struct tag 中会吞噬布尔 `false` 的 `default:true`，改为代码层显式初始化或指针字段，并为 `CloudKnowledgeConnector`、`KBDocumentACLRule` 补齐 `BeforeCreate` UUID 生成钩子。

### D2 Go 安全护栏双保险、流式滑窗脱敏与全链路多租户/ACL 强隔离
- **敏感工具二次确认与流式滑窗脱敏**：`ConfirmedTool` 在 `t.category != ""` 时强制 `action.Always = true`；输出审查与工具白名单在布尔开关为 `true` 且未显式指定 `_MODE=record` 时默认取 `mask` / `enforce`；抽取通用流式滑窗脱敏器（保留尾部 32 字符 holdback 窗口匹配跨 chunk 手机号/身份证/卡号/密钥，流结束 `Flush` 并在需要时发 `replace` 终态帧），同时服务主对话 `qa.go` 与 `/v1/chat/completions`。
- **文档级 ACL 与个人库零越权**：克隆与移动前统一过 `DeniedKnowledgeIDsForCaller`，克隆复制 `kb_document_acl_rules`、跨库移动同步更新 `knowledge_base_id`，`wikiPageService` 注入 `DocumentACLChecker`；`CloudConnectorService` 写门禁首步调用 `CheckWritableForKB` 物理阻断任何管理员操作他人 `personal` 库，且云端同步的 `restricted` 文档不再对本地超管无条件豁免。
- **生命周期、部门冻结与配额闭环**：调岗/离职单事务补齐 `agent_prompt_versions`、`chunk_image_assets`、`cloud_knowledge_connectors`、`kb_document_acl_rules` 租户归属迁移及 `tenant_id IS NULL` 平台 Key 吊销；`EmbedAuth`、共享智能体、`/r/:token` 与 `/files` 统一校验所属部门未停用且鉴权文件响应头设为 `private, no-store`；`RecordUsageDelta` 无条件先释放 `inflight` 并在 `qa.go`/`GetChatModel` 挂载 `sync.Once` `defer` 释放守卫。

### D3 前端阻断异常修复、跨空间激活租户对齐与全站交互一致性
- 调整 `OfficeCollaborationView.vue` 组合式状态声明顺序，将依赖 `isUnassigned` 的 immediate watcher 下移至全部核心 computed 之后。
- 为无租户新员工（`tenant_id == 0`）在 `auth.go` `isTenantOptionalAPI` 最小化放行 `/system/capabilities`、`/system/parser-engines`、`/office/weather`、`PUT /me/office-avatar`，修复 `deploymentCapabilities.ts` 请求失败置 `loaded=true` 的负缓存及首屏双空态叠压。
- 统一梳理 `CanvasPanel.vue`、`KnowledgeBaseEditorModal.vue`、`AutomationEditor.vue` 空间切换语义为激活空间 `effectiveTenantId`；`CanvasPanel` 保存修订时按工作流状态区分调用 `PUT /document-workflows/:wf_id/draft`（保留 `workflowId`）或已结单派生新草稿；补齐工作流 `isDirty` 运行/发布拦截、`@` 本地路径 `/` 支持与多标签同步、6 国语言 14 条控制台提示词全量对齐。

### D4 阶段 C 企业云连接器真协议桥接、四大缺失 UI 与 3D 空间轻协同完备化
- **云连接器桥接架构**：保留 `cloud_knowledge_connectors` 企业级加密配置与文档级 ACL 表结构，底层将 `feishu_docs`、`dingtalk_docs`、`confluence` 委托至 `internal/datasource/connector/*` 真实流式拉取器（统一注入 `SSRFSafeHTTPClient`），新增 `internal/datasource/connector/wecom_drive` 对接企业微信微盘接口，补齐 `PUT /api/v1/cloud-connectors/:id` 与后台周期同步调度器。
- **四大管理 UI 收口**：新增 `frontend/src/api/cloud-connector.ts`，在知识库详情集成云连接器配置/同步面板与单文档受限 ACL 弹窗（配列表 `restricted` 锁标），在 `McpServiceDialog.vue`/`McpMetadataPanel.vue` 集成部门/角色门禁、`max_rpm` 与一键 Pin Schema 指纹控件，在智能体/知识库与聊天检索思维链中暴露 `enable_agentic_rag` 开关与拆解/补搜步骤。
- **3D 轻协同完备化**：新增 `PUT /api/v1/office/focus`、在办公室快照引入单调 `event_seq` 解决秒级 `RFC3339` 同秒漏推、将敲门弹窗裸 UUID 输入替换为可搜索授权文档选择器、为运行中 AI 员工透出真实步骤进度百分比与脱敏产出摘要。

### D5 DocReader 扫描路由收口、流式并发 OCR 与沙箱网络硬隔离
- 废除 `pdf_force_scanned=true` 向旧 `PDFScannedParser` 裸图输出的短路，统一进入 `_prepare_routed_pdf` 享受分批无锁光栅化、RapidOCR 进程池、红章抑制、XY-Cut 与扫描表重建，并将扫描页跨页表头传播移至 OCR 表格重建之后；补齐内嵌统计图/架构图 `pdf_chart_figure` 几何候选打标与 Go `heading_splitter.go` `#` 标题下中文 3～5 级子栈追踪。
- `OpenDataLoaderParser` 移除请求级 `odl_hybrid_url` 覆盖；`SandboxExecutor` 强制锁定 `DEFAULT_BLOCKING_PROXY` 并无条件清空 `no_proxy/NO_PROXY`；`ScannedOCRRunner` 拆分排队等待超时与单页推理超时，修复 Windows `TempFileContext` 文件锁、`DocxParser` `fork`、`.epub/.xmind` ZIP 膨胀比守卫及 `WebParser` 并发上限。

### D6 容器/Helm/反代/离线构建与生产运维脚本全对齐
- `Makefile` `build-prod` 默认附加 `sqlite_fts5` 并统一 Lite 二进制名 `fengfan-lite`；Helm Chart 全量对齐 `docker-compose.prod.yml` 企业镜像、安全环境变量、Ingress 流式与内部路由封堵；默认开启图谱混合检索与评测控制台，对齐宿主机反代 `3600s` 超时与 `/v1/chat/completions` `: ping` 心跳；透传全套离线构建参数与 `DOCREADER_*` 变量，彻底清除 `migrate.sh` 密码打印与裸 `source .env`。

### D7 门禁与 CI 单一真源合一、本机容器重建与 8 角色真机盲审封版
- 升级 `verify-enterprise.py` 与 `.github/workflows/app.yml` 消除漏跑测试盲区与双轨偏差；重建本机 `:50051` `fengfan-docreader` 容器并同步 `web/`，以全量门禁 + SQLite 冷启动 + `:18080` 8 角色 `bsk` 真机复验 + 独立子代理 `/tierspec-review` 盲审清零作为唯一完工判据。

### D8 全仓前后端横向契约对齐、激活空间单一真源与根空间 `CompanyAdmin` 作用域归一
- **凭据不回显安全更新范式**：对后端脱敏不回传明文凭据的资源（`IMChannel`、`Workflow` `http_request` 头），前端仅在用户实际编辑凭据输入时才提交新值且不再双写冗余明文数组 `header_rows`；后端在更新入口对空对象/掩码占位符保留原存储密文，并在创建/更新/读取出口统一执行摘要脱敏。
- **跨空间 `effectiveTenantId` 单一真源与根空间 `CompanyAdmin` 鉴权归一**：前端 `authStore.currentTenantId` 直接委托 `effectiveTenantId`；后端对公司全局底座（模型、模型池、IM 组织同步、外部数据源含 `Disable`、知识质量治理、组织部门管理）统一通过调用者在公司根租户的 `owner/admin` 成员关系（或 `IsSystemAdmin`）鉴权，并将数据读写作用域自动锚定至 `root.ID`，消除切入子部门空间后的 `403` 撕裂；运营看板与预算配额路由层统一放行 `g.Viewer()` 交由服务层 `ResolveScope` 精细裁决。
- **全链路状态恢复、门户只读视图与深链闭环**：消息历史加载白名单纳入 `secure_form`；门户对 `company_auth`/`department_auth` 未认证请求返回 `401` 衔接前端 Token 刷新/登录回跳，同时清洗 `[c001]`、解析 `[[slug|label]]` 并提供门户级受控图片代理；打通待办与工作流/自动化深链参数、非管理员被指派审批人运行读取权及评测中台跨部门目标选择目录。
