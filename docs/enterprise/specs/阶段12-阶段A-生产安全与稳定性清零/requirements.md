# 阶段 A（阶段 12）：生产安全与稳定性清零 — 需求与验收标准

> 对应 PRD 定案：`7.2-84`、`7.2-85`、`7.2-86`（定案速查 `8-74`、`8-75`、`8-76`）。

## 1. 背景与目标

基于全仓深度代码审查与 2026 竞品对标报告（§二），当前代码库存在 11 项影响生产交付一致性、多租户零信任边界、检索准确性、配额可用性与前端沙箱安全的 P0/P1 缺陷。本阶段（阶段 A）目标是在不引入功能破坏的前提下，一次性清零全部 P0/P1 隐患，筑牢生产安全基线。

## 2. 功能与安全需求

### R1（阶段 12a）：生产编排 `docreader` 自有镜像收口与非 `root` 沙箱隔离
- **R1.1 生产编排 `docreader` 自有镜像对齐**：`docker-compose.yml` 与 `docker-compose.prod.yml` 将 `docreader` 镜像统一改为 `fengfan-docreader:${FENGFAN_VERSION:-latest}`，生产叠加层启用 `pull_policy: build`；同步更新 `scripts/build_images.sh` 构建标签与 `scripts/verify-enterprise.py` 部署门禁契约，杜绝生产环境拉取腾讯上游旧镜像抹除阶段 11c 定制解析能力。
- **R1.2 `docreader` 非特权容器与 LibreOffice 转换沙箱**：`docker/Dockerfile.docreader` 创建系统用户 `docreader`（UID/GID `10001`），授权 `/tmp/docreader` 与 Playwright 浏览器目录并以非 `root` 身份启动；`docreader/parser/ppt_convert.py` 与 `docreader/parser/excel_convert.py` 废弃裸 `subprocess.run`，统一通过 `SandboxExecutor` 注入阻断代理 `http://128.0.0.1:1` 与 POSIX 进程组超时强杀（`os.killpg`），阻断恶意 `.xls`/`.ppt` 外链探测容器内网与残留僵尸 `soffice.bin`。

### R2（阶段 12b）：Go 后端权限活跃态、检索过期屏蔽、在途配额释放、IM 回调验签与外源只读库/凭据加固
- **R2.1 `tenant_members` 默认强制活跃态过滤**：`internal/application/repository/tenant_member.go` 中 `Get`、`ListByUser`、`ListByTenant`、`CountFilteredByTenant`、`ListPagedByTenant`、`UpdateRole` 全部补齐 `status = 'active'` 条件，防止 `frozen`/`inactive` 成员记录穿透 IM 零信任身份桥、管理员角色判断与知识库授权校验；单列显式 `GetAnyStatus` 供调岗/重入部历史行恢复专用。
- **R2.2 Postgres/ParadeDB 过期屏蔽前置过滤**：`internal/application/repository/retriever/postgres/repository.go` 在 `VectorRetrieve`、`KeywordsRetrieve` 与 `buildKeywordsCTEQuery` 中完整消费 `RetrieveParams.ExcludeKnowledgeIDs` 与 `ExcludeChunkIDs`（生成 `NOT IN` 子句，且关键词检索存在任一排除项时自动走两段式 CTE 以规避 ParadeDB `NOT` 规划器报错），防止过期高分文档挤占 `TopK` 窗口。
- **R2.3 S1 工作流在途 Token 预留幂等释放**：`internal/application/service/agent_workflow_executors.go` 在 `execLLMNode` 调用模型前后保证透传非空 `RequestID`（缺失时自动生成 `wf-<runID>-<uuid>`）并返回幂等 `releaseFn` 在 `defer` 中兜底调用 `ReleaseInflight()`，彻底消除工作流执行后 `4000` Token 在途配额冻结 600 秒的泄漏问题。
- **R2.4 钉钉/飞书/企微 Webhook 验签与握手对齐**：
  - `DingTalkDirectoryWebhookHandler` 与 `DingTalkCallbackConfig` 合并 URL Query 参数（`signature`/`msg_signature`、`timestamp`、`nonce`），增加 `±5` 分钟时间戳防重放窗口，识别 `check_url` 握手事件并返回钉钉开放平台要求的标准 `{msg_signature, timeStamp, nonce, encrypt}` AES 加密 `"success"` JSON 回执。
  - `internal/im/feishu/adapter.go` 补齐加密事件模式下的 `X-Lark-Signature`（`SHA256(timestamp + nonce + encryptKey + rawBody)`）与时间戳窗口校验；`internal/im/wecom/webhook_adapter.go` 补齐回调时间戳 `±5` 分钟防重放校验。
- **R2.5 外源只读数据库门禁与 TLS 连接加固**：
  - `external_datasource_connector.go` 为 MySQL 显式注册 `tls_mode="require"` / `"skip-verify"` 对应的 `mysql.RegisterTLSConfig`，修复 SQL Server `tls_mode="require"` 误设 `TrustServerCertificate=true` 的降级漏洞（仅 `skip-verify` 允许跳过证书校验）。
  - `external_datasource_readonly.go` 移除 Postgres 与 SQL Server 表级写权限探针的 `LIMIT 50` 抽样盲区，改为单条数据库侧 `EXISTS (...)` 全表聚合探测；MySQL `SHOW GRANTS` 补充拦截 `EXECUTE` 且在无法验证只读保证时拒绝静默放行（仅当 `@@read_only = 1` 或会话只读确认成立时允许降级，否则 fail-closed）。
  - `external_sql_checker.go` 词法分析器补齐 Postgres `$$...$$` / `$tag$...$tag$` 美元引号字面量解析，并将 `SET_CONFIG`、`PG_LS_DIR`、`PG_STAT_FILE`、`LO_IMPORT`、`LO_EXPORT`、`PG_READ_BINARY_FILE` 纳入禁用函数黑名单。
- **R2.6 凭据加密、原子令牌轮换与流/向量稳定性加固**：
  - `mcp_oauth.go` 仓储透明接入 `utils.EncryptAESGCM` / `DecryptAESGCM`（`SYSTEM_AES_KEY`）加密存储 `client_secret`、`access_token`、`refresh_token`（兼容历史明文平滑读取）。
  - `user.go` `RefreshToken` 改为数据库单条原子 `UPDATE ... WHERE token = ? AND is_revoked = false` CAS 轮换防并发重放，`Logout` 同步写入 `revocationStore` 使未过期 Access JWT 立即失效。
  - `cmd/server/main.go` `http.Server` 显式设置 `ReadHeaderTimeout: 10 * time.Second` 与 `IdleTimeout: 120 * time.Second` 防御 Slowloris 连接耗尽。
  - `internal/stream/memory_manager.go` 为已完成流或空闲超期流增加 TTL 自动回收防 Lite 模式内存无限增长；`qdrant/repository.go` 使用基于 `(source_type, source_id)` 的确定性 `uuid.NewSHA1` 点位 ID 消除重试重复脏向量。

### R3（阶段 12c）：前端画布沙箱隔离、DOMPurify `<think>` 保留、状态清理与反代/持久化/CI 跨平台收口
- **R3.1 画布网页预览同源隔离与安全外链**：`frontend/src/components/chat/CanvasPanel.vue` 移除 `iframe` 上的 `allow-same-origin`（收敛为 `sandbox="allow-scripts allow-forms"`），切断沙箱脚本读取父窗口 `localStorage` JWT 的逃逸路径；下载回退 `window.open` 与 `.url` 导出前强制校验仅允许 `http:` / `https:` 协议。
- **R3.2 DOMPurify `<think>` 保留、流缓冲清理、登出清店与 SSE 自动恢复**：
  - `markdownDomPurify.ts` 与 `security.ts` 显式配置 `ADD_TAGS: ['think']`（解决 `USE_PROFILES` 覆盖 `ALLOWED_TAGS` 导致深度思考 `<think>` 标签被剥离的问题）。
  - `frontend/src/api/chat/streame.ts` 移除无消费者读取的 `buffer.push(parsed)` 内存泄漏。
  - `frontend/src/stores/auth.ts` 在 `clearSessionResourceCaches()` 中同步清理 `useOfficeCollaborationStore().resetState()` 与 `useChatCanvasStore().clear()`，杜绝同浏览器切换账号残留上一用户的 3D 办公室态势或右侧画布内容。
  - `officeCollaboration.ts` 与工作流运行 SSE 连接在遇到 `401` 时自动尝试单飞刷新 Token 后重连，并在网络瞬断时采用带上限指数退避重连。
- **R3.3 生产反代路由、持久化卷、备份脚本与 CI/跨平台单测收口**：
  - `frontend/nginx.conf`、`deploy/nginx-ssl.conf.example`、`deploy/Caddyfile.example` 全部补齐 `/v1/` 流式反向代理（禁用缓冲，打通 S3 对外 OpenAI 兼容 `/v1/chat/completions`），并在 `nginx-ssl.conf.example` 与 `Caddyfile.example` 中为 `/embed/*` 豁免全局 `X-Frame-Options: SAMEORIGIN`。
  - `.env.example` 默认注释占位 `LANGFUSE_*`；`docker-compose.yml` 为 `redis` 增加命名卷 `redis_data:/data` 与 `redis-cli ping` 健康检查，并将 `minio` 等可选组件端口默认绑定 `${MINIO_BIND:-127.0.0.1}`；`helm/templates/secrets.yaml` 在未显式提供 `secrets.systemAesKey` 且集群无现存 Secret 时要求显式配置或给出确定性报错提示，防止 ArgoCD/Flux 离线渲染轮换密钥；`scripts/prod-backup.sh` 改用安全键值逐行解析 `.env`（替代危险 `source .env`）并支持可选连带备份本地文件目录 `/data/files` 或 MinIO 数据卷。
  - `.github/workflows/docker-image.yml` 锁定 `jlumbroso/free-disk-space` 为不可变 Commit SHA；`.github/workflows/app.yml` 扩展 Go 单测覆盖面；`scripts/check-trace.py` 升级 `\bA\d{1,3}\b` 支持三位数验收号；修复 Windows 本地环境下因硬编码 `/bin/bash`、无特权 `os.Symlink` 或反斜杠 `file://` URI 失败的跨平台 Go 单测。

## 3. 可判定验收标准

| 编号 | 验收条款 | 判定方法 |
| :--- | :--- | :--- |
| A117 | **生产编排 `docreader` 自有镜像收口与非 `root` 沙箱隔离（12a）**：①`docker compose -f docker-compose.yml -f docker-compose.prod.yml config` 解析出 `fengfan-docreader` 且 `verify-enterprise.py` 部署门禁全绿；②`Dockerfile.docreader` 以非 `root` `docreader:10001` 运行，`ppt_convert.py` 与 `excel_convert.py` 全部通过 `SandboxExecutor` 执行并具备代理阻断与超时进程组强杀单测覆盖 | `pytest docreader` + `verify-enterprise.py` 部署门禁 |
| A118 | **Go 后端多租户活跃态、过期预过滤、在途配额释放、IM 回调验签与外源只读库/凭据收口（12b）**：①`frozen`/`inactive` 成员在 `tenant_member` 默认查询返回空且被 IM 零信任与鉴权中间件拦截，`GetAnyStatus` 正常支撑调岗恢复；②Postgres 检索器单测验证 `ExcludeKnowledgeIDs`/`ExcludeChunkIDs` 生成正确预过滤 SQL；③S1 工作流连续执行 `execLLMNode` 后 Redis 在途预留归零无泄漏；④钉钉通讯录回调支持 URL Query 签名、防重放与加密 `"success"` 握手，飞书/企微回调验签防重放单测全绿；⑤外源库 MySQL/MSSQL TLS、全表 `EXISTS` 探针、MySQL fail-closed、PG `$$` 词法拦截、MCP OAuth AES-GCM 加密、`RefreshToken` 并发 CAS、`MemoryStreamManager` TTL 与 Qdrant UUIDv5 全部单测 `-race` 通过 | Go `-race` 全套新增与回归单测 |
| A119 | **前端画布沙箱隔离、DOMPurify `<think>` 保留、状态清理与反代/持久化/CI 跨平台收口（12c）**：①`CanvasPanel.vue` `sandbox` 不含 `allow-same-origin` 且拦截 `javascript:`/`data:` 外链弹窗；②DOMPurify 保留 `<think>` 标签，`streame.ts` 零冗余数组堆积，登出清空办公室与画布 Store，SSE `401` 自动刷新重连；③Nginx/Caddy 三套反代均包含 `/v1/` 流式转发与 `/embed/` 帧头豁免；④Redis 持久化卷、`prod-backup.sh` 安全解析、`check-trace.py` 三位验收号与 Windows 本地 Go 全包测试守卫全绿 | 前端单测 + `verify-enterprise.py` 全门禁 + 独立子代理盲审 |
