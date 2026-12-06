# 阶段 B（阶段 13）：极致性能、信创离线构建与生产可观测 — 架构设计

## 1. 设计原则

1. **零功能退化的极限减重**：图标精简复用本地已内置的 `/tdesign-icons/0.4.1/fonts/index.js` SVG Sprite，多语言懒加载保持 `LOCALE_BUNDLES` 离线静态审计链路不变，确保离线部署与 6 语言零缺词。
2. **多副本无状态但 Lite 单机无缝兼容**：所有 Redis Pub/Sub 总线（态势、工作流事件/取消、聊天流唤醒）均在无 Redis（Lite 模式）下自动无损回退进程内通道，零外部强依赖破坏。
3. **隐私掩码与低基数可观测红线**：办公室 SSE 快照合并必须在共享底座之上按订阅者 `viewerUserID` 动态克隆施加 `AvatarVariant` 掩码，严禁把 A 员工的自定义手办透给 B 员工；Prometheus `/metrics` 标签严禁携带 `user_id`、`session_id` 或查询文本，防止时间序列高基数爆炸。

## 2. 核心设计决策

### D1 前端首屏瘦身 70%+、3D 核显帧率调控器与冗余资产清理（对应 A120）
- **TDesign 图标树摇与离线 Sprite 桥接**：
  - 根因定位：`tdesign-vue-next` 组件内部及个别页面从 `tdesign-icons-vue-next` 导入具名图标时，会连带拉入 `tdesign-icons-vue-next/esm/manifest.js` 等全量 1,400+ 图标 JS 定义（编译后 `tdesign-icon-offline-*.js` 达 `5,073.82 kB`），而 `index.html` 与 `embed.html` 实际已加载本地离线 SVG Sprite，`<svg class="t-icon"><use href="#t-icon-xxx"/></svg>` 即可渲染任意 TDesign 图标。
  - 方案：构建轻量兼容层 `frontend/src/utils/tdesignIconsLite.ts`（导出 `<t-icon>` 兼容 `Icon` / `IconFont` 组件及高频 `*Icon` 具名函数式组件，直接渲染 `<svg class="t-icon t-icon-${name}"><use href="#t-icon-${name}"/></svg>`），在 `vite.config.ts` 中将 `tdesign-icons-vue-next` 别名指向该轻量层，瞬间砍掉 **5.07 MB** 冗余 JS 且全部图标保持像素级一致。
- **多语言异步按需加载**：
  - `frontend/src/i18n/index.ts` 首屏仅静态导入 `zh-CN.ts`（默认主语言与回退基底），导出异步 `loadLocaleMessages(locale)`：当初始 `savedLocale !== 'zh-CN'` 或运行时切换语言时，通过 `import('./locales/en-US.ts')` 等动态分块加载对应词典并执行 `applyBrandOverrides(applyEnterpriseOverrides(...))` 后调用 `i18n.global.setLocaleMessage`。`localeKeyAudit.ts` 保持静态扫描 6 份词典文件，确保 `npm run check-i18n` 零改动通过。
- **代码高亮子集化与 Mermaid 单例懒加载**：
  - 新增 `frontend/src/utils/hljsCore.ts`：基于 `highlight.js/lib/core` 注册 26 种主流开发/配置语言（`bash`, `c`, `cpp`, `csharp`, `css`, `diff`, `dockerfile`, `go`, `graphql`, `ini`, `java`, `javascript`, `json`, `kotlin`, `less`, `lua`, `makefile`, `markdown`, `nginx`, `php`, `plaintext`, `python`, `rust`, `scss`, `shell`, `sql`, `typescript`, `xml`, `yaml`），替换 `markdown.ts`、`doc-content.vue`、`document-preview.vue`、`SkillFilesPanel.vue` 的全量 `highlight.js` 导入。
  - 将 `doc-content.vue` 顶层 `import mermaid from 'mermaid'` 改为调用 `mermaidShared.ts` 的异步按需加载接口。
- **非阻塞挂载、Settings 异步子面板与 3D 帧率调控器**：
  - `main.ts`：若 `localStorage` 已存在 `weknora_token` 且 `weknora_user` 非空，先直接读取缓存水合 Pinia 并执行 `router.isReady()` + `app.mount('#app')`，同时后台异步触发 `authStore.refreshFromAuthMe()`；仅当缺 `weknora_user` 时阻塞等待。
  - `Settings.vue`：将 20+ 个非首屏子设置组件（`EvalPanel`、`ModelSettings`、`ModelPoolSettings`、`McpSettings`、`WebSearchSettings`、`VectorStoreSettings`、`StorageBackendSettings`、`SandboxSettings`、`TenantMembers`、`Departments` 等）改为 `defineAsyncComponent`。
  - `OfficeLightingPipeline.ts`：抽离纯函数状态机 `AdaptiveQualityGovernor`（18 帧采样滑窗，连续 2 个窗口 `< 35 FPS` 降级 `high -> balanced -> saver`：先将 GTAO 降采样/减采样数，再停用 `GTAOPass` 并钳制 `pixelRatio <= 1.0`，带 8 秒冷却滞回防闪烁），在 `render()` 中驱动。
  - 删除 `frontend/public/office-assets/textures/{carpet-texture.png,outdoor-greenery.png}`（释放 `11.23 MB`）与未引用的 `diorama-corner-garden.glb`、`diorama-side-planter.glb`、`REAL_WEATHER_INTEGRATION_GUIDE.md`。

### D2 `docreader` 百页扫描 PDF 无锁分批光栅化与 Go 多副本 Redis 总线（对应 A121）
- **百页扫描 PDF 锁外分批单次光栅化**：
  - `pdf_parser.py`：在 `_extract_pdf_locked` 内不再调用 `_render_page_jpeg_for_ocr` 或 `_render_scanned_pages`，仅收集 `scanned_indices`、原生页文本、几何信息与内嵌图后立即释放 `_PDFIUM_LOCK`。
  - 在锁外新增 `_process_scanned_pages_batched`：以 `batch_size = 12` 打开临时 `PdfDocument` 分批光栅化扫描页（受 `parser_worker_limit` 控制），每页只光栅化一次得到 JPEG bytes：若启用本地 OCR 则送入 `ScannedOCRRunner` 生成结构化文本，若 `include_scanned_images=True` 则直接编码复用同一份 JPEG bytes 进 `images`（且对本地 OCR 已成功提取 `≥ 30` 有效字符的纯扫描页标记 `image_source_types[ref] = "scanned_page_ocr_done"` 供下游跳过重复远端 OCR）。
  - `ScannedOCRRunner` 扩展 `max_workers = max(1, min(8, CONFIG.scanned_ocr_max_workers))` 信号量与空闲池，等待超时扩至 `min(30.0, deadline)`，遇繁忙或超时打印 `logger.warning("ScannedOCRRunner skipped page=%s reason=%s", ...)`。
  - 新增 `docreader/utils/ooxml_guard.py`（校验 ZIP 条目数 `≤ 10000`、累计未压缩大小 `≤ 256 MiB`、大条目压缩比 `≤ 200:1`），在 `docx2_parser.py`、`excel_parser.py`、`pptx_parser.py` 入口前置拦截 ZIP 炸弹；在 `server.py` 每完成 16 次中小文档解析补充触发一次 `maybe_trim_Idle_heap()`；`helm/values.yaml` 将 `docreader` 内存 requests/limits 更新为 `512Mi` / `3Gi`。
- **Go 多副本 Redis Pub/Sub 总线与热路径减负**：
  - **团队态势与办公室 SSE 合并**：`TeamPresenceAggregator` 新增 `SetRedisClient(rdb *redis.Client)` + `StartRedisBridge(ctx)`（发布/订阅 `weknora:office:presence:v1` JSON 事件并带 `instanceID` 去自环）；`OfficeCollaborationHandler` 使用 `singleflight.Group` 与 `250ms` 内存快照缓存按 `(companyID, deptID, scope, callerRole, deptScopeID)` 合并底层 `Presence` 查询（普通 `self` 范围仍带 `userID` 隔离，共享快照在写出前按当前连接 `caller.UserID` 克隆掩码 `AvatarVariant`）。
  - **工作流事件保终态与跨副本广播**：`workflowEventHub.Publish` 当订阅者缓冲满时，循环弹出 1 条非终态旧事件腾出槽位后再写入新事件（终态事件 `run_completed`/`run_failed`/`run_cancelled`/`node_waiting_approval` 绝不丢弃）；`AgentWorkflowService` 新增 `SetRedisClient(rdb)` 打通跨实例运行事件转发与 `weknora:workflow:cancel:v1` 取消广播。
  - **聊天流 Pub/Sub 唤醒**：`RedisStreamManager.AppendEvent` 在 `RPush` 后执行 `Publish(ctx, notifyChannel, nextHint)`（最佳努力，失败不影响主存）；实现 `SubscribeEvents(ctx, sessionID, messageID) (<-chan struct{}, func())`；`handler/session/stream.go` 检测到该接口时用 `notifyCh` + `2s` 兜底 Ticker 替代原 `100ms` 轮询。
  - **15s 短 TTL 鉴权缓存**：在 `userService` 内置线程安全分片/LRU 短缓存 `authTokenCache`（TTL `15s`，上限 `4096` 条，缓存 `(userSnapshot, activeTenantID)`），每次命中后仍过 `s.revocationStore.IsRevoked`（本地内存纳秒级 + 250ms Redis 负缓存），并在 `Logout`、`RevokeToken`、`RefreshToken`、`SetUserActive` 时即时淘汰对应 Token/User 条目。

### D3 政企内网/信创全离线构建、中文字体、ONNX Profile 与可观测/灾备恢复（对应 A122）
- **全离线 Dockerfile 参数化与 CJK 字体 / ONNX Profile**：
  - `docker/Dockerfile.app`：顶层声明 `ARG NODE_IMAGE=...`、`ARG GOLANG_IMAGE=...`、`ARG DEBIAN_IMAGE=...`、`ARG PIP_INDEX_URL=""`、`ARG RUSTUP_DIST_SERVER=""`、`ARG RUSTUP_UPDATE_ROOT=""`。
  - `docker/Dockerfile.docreader`：顶层声明 `ARG PYTHON_IMAGE=python:3.10.18-bookworm`、`ARG UV_INDEX_URL=""`、`ARG GRPC_HEALTH_PROBE_URL=""`、`ARG ONNX_PROVIDER=cpu`；runner 阶段安装 `fonts-noto-cjk` 并运行 `fc-cache -fv`；当 `ONNX_PROVIDER=cuda` 时切换 `onnxruntime-gpu`，`ONNX_PROVIDER=cann` 时预留昇腾 `onnxruntime-cann` wheel 安装钩子，`scanned_ocr_worker.py` 运行时探测 `ort.get_available_providers()` 自动选优。
- **Prometheus `/metrics`、JSON 日志与 `/health/ready`**：
  - 新增 `internal/observability/metrics.go`：基于标准 `prometheus/client_golang`（`go.mod` 已内置依赖！）或零外部依赖标准 Exposition 渲染器注册 HTTP 中间件与业务计数器，`GET /metrics` 支持 `METRICS_BEARER_TOKEN` 鉴权或默认仅允许 Loopback/RFC1918 内网抓取（`METRICS_PUBLIC=true` 才允许无令牌公网访问）。
  - `internal/logger/logger.go`：当 `WEKNORA_LOG_FORMAT=json` 或 `LOG_FORMAT=json` 时切换 `logrus.JSONFormatter`（统一时间戳 `RFC3339Nano`）。
  - `internal/router/router.go`：保留轻量 `GET /health`（存活探针 `{"status":"ok"}`），强化 `GET /health/ready`（就绪探针：以 `2s` 超时执行 DB `PingContext` 与可选 Redis `Ping`，全部健康返回 `200 {"status":"ok","checks":{...}}`，任一异常返回 `503 {"status":"unavailable","checks":{...}}`），同步更新 `helm/values.yaml` `readinessProbe.httpGet.path: /health/ready` 与反代模板。
- **`scripts/prod-restore.sh`**：
  - 复用 `prod-backup.sh` 的 `load_env_safely` 安全解析器，支持 `--dump <file.dump>`、`--files-tar <files.tar.gz>`、`--check-only`（只校验归档头与清单不写库）与 `--confirm-restore`（强确认防误操作，执行 `pg_restore --clean --if-exists --no-owner` 并核验 `tenants`/`users`/`schema_migrations` 状态）。
