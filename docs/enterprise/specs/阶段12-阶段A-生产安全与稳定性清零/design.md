# 阶段 A（阶段 12）：生产安全与稳定性清零 — 架构设计

## 1. 设计原则

1. **安全默认闭合（Fail-Closed）**：成员状态、数据库只读探针、IM 回调验签、加密密钥渲染与前端 iframe 沙箱一律遵循最小权限与失败拒绝原则，禁止静默降级放行。
2. **向后兼容平滑演进**：MCP OAuth 凭据加密采用 `enc:v1:` 前缀自识别格式，无缝兼容存量明文记录并在下次写入时自动升级密文；`GetAnyStatus` 显式承接调岗复职路径，不破坏既有组织生命周期状态机。
3. **零匿名断言与门禁闭环**：所有新增依赖注入保持具名窄接口（`internal/container/container.go` `0` 处匿名接口断言），每项修复均配备可回归的自动化单测或门禁断言。

## 2. 核心设计决策

### D1 生产编排 `docreader` 自有镜像收口与 LibreOffice 统一沙箱（对应 A117）
- **镜像命名与三环境契约统一**：
  - 将 `docker-compose.yml` 中 `docreader.image` 由 `wechatopenai/weknora-docreader:...` 改为 `fengfan-docreader:${FENGFAN_VERSION:-latest}`；在 `docker-compose.prod.yml` 为 `docreader` 显式声明 `image: fengfan-docreader:${FENGFAN_VERSION:-latest}` 与 `pull_policy: build`（仅 `sandbox` 保持上游可选工具镜像）。
  - 同步更新 `scripts/build_images.sh`（默认同时打 `fengfan-app`、`fengfan-docreader`、`fengfan-ui` 标签并保留向后兼容别名）与 `scripts/verify-enterprise.py` 的 `check_deploy_contract` 3-env 镜像解析断言。
- **`docreader` 非特权运行与 `SandboxExecutor` 复用**：
  - 在 `docker/Dockerfile.docreader` runner 阶段固定 `PLAYWRIGHT_BROWSERS_PATH=/ms-playwright` 安装 WebKit，创建系统账号 `groupadd -g 10001 docreader && useradd -u 10001 -g docreader -m -s /usr/sbin/nologin docreader`，将 `/app`、`/tmp/docreader`、`/ms-playwright` 赋权后切换 `USER 10001:10001`。
  - 将 `SandboxExecutor` 提取为 `docreader/utils/sandbox_executor.py` 公共安全执行器（`doc_parser.py` 保持重导出兼容），在 `ppt_convert.py` 与 `excel_convert.py` 中统一调用 `SandboxExecutor(default_timeout=120).execute_in_sandbox(cmd)`，强制注入 `http_proxy=http://128.0.0.1:1` 并在超时后按进程组 `SIGTERM -> SIGKILL` 彻底回收 `soffice.bin`。

### D2 Go 后端权限活跃态、检索预过滤、在途配额释放、回调验签与只读库/凭据加固（对应 A118）
- **`tenant_members` 状态守卫**：
  - 在 `interfaces.TenantMemberRepository` 新增 `GetAnyStatus(ctx, userID, tenantID)`；将 `Get`、`ListByUser`、`ListByTenant`、`CountFilteredByTenant`、`ListPagedByTenant`、`UpdateRole` 全部加上 `AND status = 'active'`（`types.TenantMemberStatusActive`）。检查 `org_lifecycle.go` 与 `im_directory_sync.go` 中需要探测已冻结/历史行再恢复的场景，精准切换至 `GetAnyStatus`。
- **Postgres/ParadeDB 过期屏蔽前置过滤**：
  - `VectorRetrieve` 在构建 `WHERE` 子句时，若 `len(params.ExcludeKnowledgeIDs) > 0` 追加 `knowledge_id NOT IN (?)`，若 `len(params.ExcludeChunkIDs) > 0` 追加 `chunk_id NOT IN (?)`。
  - `KeywordsRetrieve` 扩展排除表达式构建器 `buildKeywordExclusionClause(params)`，合并 `ExcludeGeneratedQuestionKBIDs`、`ExcludeKnowledgeIDs`、`ExcludeChunkIDs`：只要存在任一排除条件即走 `buildKeywordsCTEQuery` 两段式 CTE（内层 BM25 索引扫描放大 `innerLimit`，外层精准执行 `NOT` 过滤），确保不触发 ParadeDB 规划器反连接报错且 `TopK` 满额返回有效现行文档。
- **工作流 LLM 节点在途配额释放**：
  - 将 `resolveChatModel` 签名升级为返回 `(chat.Chat, string, context.Context, func(), error)`：当本层新触发 `budgetService.Evaluate` 时，先确保 `ctx` 注入唯一 `RequestID`（若为空则生成 `wf-<uuid>`），并返回幂等 `sync.Once` 包装的 `localDec.ReleaseInflight`；`execLLMNode` 立即 `defer releaseBudget()`，无论模型调用成功、报错或提前退出均确保释放（与 `RecordUsageDelta` 按 `reqID` 去重冲销天然兼容，绝不双扣）。
- **三端 IM 回调验签与握手**：
  - `DingTalkCallbackConfig` 新增 `VerifyAndDecryptRequest(querySig, queryTS, queryNonce string, body []byte, now time.Time)` 与 `BuildEncryptedAck(msg string, now time.Time) (map[string]string, error)`（AES-256-CBC PKCS#7 封装 `16B random + 4B len + "success" + corpId` 并计算返回签名）。`DingTalkDirectoryWebhookHandler` 合并 `c.Query("signature")`/`c.Query("msg_signature")`、`c.Query("timestamp")`、`c.Query("nonce")`，校验 `±5m` 时间窗；若事件仅含 `check_url` 则不触发全量同步防抖，统一返回加密 `"success"` JSON。
  - `feishu/adapter.go` 在配置了 `EncryptKey` 且收到加密回调时强制校验 `X-Lark-Request-Timestamp`（`±5m`）与 `X-Lark-Signature` 恒时比对；`wecom/webhook_adapter.go` 对 `timestamp` 增加 `±5m` 防重放校验。
- **外源数据库 TLS、全表 `EXISTS` 探针与词法加固**：
  - `openMySQL` 使用进程内幂等注册的 `fengfan-require`（`tls.Config{MinVersion: tls.VersionTLS12, ServerName: ds.Host}`）与 `fengfan-skip-verify`（`InsecureSkipVerify: true`）映射 `tls_mode`；`openSQLServer` 在 `tls_mode="require"` / `"verify-full"` 时设 `encrypt=true` 且 `TrustServerCertificate=false`，仅 `"skip-verify"` 设 `TrustServerCertificate=true`。
  - `checkPostgresPrivileges` 与 `checkSQLServerPrivileges` 将 `LIMIT 50` 逐表循环改为数据库内单条 `SELECT COALESCE((SELECT quote_ident(n.nspname)||'.'||quote_ident(c.relname) FROM pg_class c ... WHERE has_table_privilege(current_user, c.oid, 'INSERT, UPDATE, DELETE, TRUNCATE') LIMIT 1), '')`（SQL Server 同理使用 `HAS_PERMS_BY_NAME` 子查询 `TOP 1`），实现 O(1) 往返全表零遗漏探针；`checkMySQLGrants` 补充拦截 `"EXECUTE"`，且当 `SHOW GRANTS` 报错时进一步探测 `SELECT @@global.read_only OR @@global.super_read_only OR @@session.tx_read_only`，无法证实时 fail-closed。
  - `external_sql_checker.go` 的 `lexSQL` 新增 Postgres `$tag$...$tag$` 美元引号扫描分支，确保美元引号内部内容按字符串字面量剥离且外部禁令照常生效，同时扩展 `sqlForbiddenKeywords` 拦截 `SET_CONFIG`、`PG_LS_DIR`、`PG_STAT_FILE`、`LO_IMPORT`、`LO_EXPORT`、`PG_READ_BINARY_FILE`。
- **凭据加密、CAS 刷新令牌与运行时稳定性**：
  - `mcpOAuthRepository` 读取 `SYSTEM_AES_KEY`（未配置开发态平滑透传，生产态 `enc:v1:` AES-GCM 封装），在 `SaveClient`/`GetClient`/`SaveTokenForPrincipal`/`GetTokenForPrincipal` 透明加解密敏感字段。
  - `user.go` `RefreshToken` 使用事务内原子 `Where("token = ? AND token_type = ? AND is_revoked = ? AND expires_at > ?", refreshTokenStr, "refresh", false, time.Now()).Updates(...)` 判断 `RowsAffected == 1` 后再签发新对；`Logout` 在存在 `revocationStore` 时记录用户令牌吊销水位。
  - `cmd/server/main.go` 补齐 `ReadHeaderTimeout: 10 * time.Second`、`IdleTimeout: 120 * time.Second`；`MemoryStreamManager` 为流对象维护 `updatedAt` 并在读写时惰性清理超过 30 分钟未活跃的已完成流；`qdrant/repository.go` 用 `uuid.NewSHA1(uuid.NameSpaceOID, []byte(sourceType+":"+sourceID))` 生成幂等点位主键。

### D3 前端安全隔离、状态清理与生产反代/持久化/CI 跨平台收口（对应 A119）
- **画布沙箱与 DOMPurify**：
  - `CanvasPanel.vue` 将 `sandbox="allow-scripts allow-same-origin allow-forms"` 收紧为 `sandbox="allow-scripts allow-forms"`，新增 `isSafeExternalHttpUrl(raw)` 守卫（`new URL(raw)` 校验 `protocol === 'http:' || protocol === 'https:'`）保护 `window.open` 与 `.url` 快捷方式生成。
  - `markdownDomPurify.ts` 与 `security.ts` 补充 `ADD_TAGS: ['think']`，并增加单测验证 `<think>推理内容</think>` 经过 `DOMPurify.sanitize` 后完整保留而 `<script>`/`onerror` 仍被剥离。
- **前端流缓冲、登出清理与 SSE 恢复**：
  - 删除 `streame.ts` 无消费者读取的 `buffer` 数组写入；`auth.ts` 登出时重置 `officeCollaboration`（断开活跃 SSE 并清空人员/指令缓存）与 `chatCanvas`；`officeCollaboration.ts` 与工作流运行流在 `res.status === 401` 时调用 `refreshAccessToken()` 成功后自动重连。
- **反代、容器持久化、运维脚本与跨平台 CI**：
  - `frontend/nginx.conf`、`deploy/nginx-ssl.conf.example`、`deploy/Caddyfile.example` 增加 `/v1/` 反代段（关闭缓冲），`nginx-ssl.conf.example` 与 `Caddyfile.example` 对 `/embed/*` 单独拆分无 `X-Frame-Options` 的处理块并同步扩展 `verify-enterprise.py` 反代契约检查。
  - `.env.example` 注释默认 `LANGFUSE_*`；`docker-compose.yml` 为 `redis` 挂载 `redis-data:/data` 与健康检查、`minio` 默认回环绑定；`helm/templates/secrets.yaml` 移除静默 `randAlphaNum` 回退以免 GitOps 每次模板渲染产生新密钥，改为优先 `secrets.systemAesKey` 或集群 `lookup`，缺失时 `fail` 明确指引；`scripts/prod-backup.sh` 改用受控正则行解析加载 `.env` 并增加可选 `FILES_DATA_DIR` 归档打包。
  - 锁定 `docker-image.yml` 第三方 Action Commit SHA、扩充 `app.yml` Go 测试包、`check-trace.py` 支持 `\bA\d{1,3}\b`，并为 Windows 下因 `/bin/bash`、`os.Symlink`、`filepath.ToSlash` 失败的 Go 测试补齐平台适配，确保 Windows 与 Linux 双端 `go test` 一致全绿。
