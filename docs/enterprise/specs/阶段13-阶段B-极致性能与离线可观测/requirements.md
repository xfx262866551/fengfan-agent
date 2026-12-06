# 阶段 B（阶段 13）：极致性能、信创离线构建与生产可观测 — 需求与验收标准

> 对应 PRD 定案：`7.2-87`、`7.2-88`、`7.2-89`（定案速查 `8-77`、`8-78`、`8-79`）。

## 1. 背景与目标

阶段 A 已完成全部安全与正确性止血加固。面向政企千人并发、集显办公终端、百页扫描标书入库及全内网 K8s 多副本交付场景，当前仍存在四大工程瓶颈：
1. **前端首屏包体偏重与核显渲染负载高**：`tdesign-icon-offline` 单文件高达 `5.07 MB`、6 国语言词典（`~1.6 MB`）同步打入首屏、全量 `highlight.js` 达 `1.06 MB`、`doc-content.vue` 静态引入 `mermaid`、`main.ts` 串行阻塞挂载、`Settings.vue` 同步打包 31 个子面板，且 `OfficeLightingPipeline.ts` 缺少核显自适应降级、`public/office-assets/textures/` 残留 `11.23 MB` 未引用 PNG。
2. **百页扫描 PDF 全局锁阻塞与重复渲染**：`_extract_pdf_locked` 持全局锁 `_PDFIUM_LOCK` 串行光栅化所有扫描页并二次重复渲染，单进程 `ScannedOCRRunner` 繁忙静默丢页，OOXML 缺解压字节上限，Helm `docreader` 内存仅 `512Mi`。
3. **Go 后端单机内存孤岛与高频轮询**：团队实时态势、工作流 SSE 事件与取消信号局限在单进程内存（且 `workflowEventHub` 满槽丢弃最新终态帧），办公室 SSE 每连接独立 350ms 查库，聊天流每 100ms 轮询 Redis，每次 HTTP 请求重复查询 4 张鉴权表。
4. **信创离线构建与生产可观测闭环缺失**：Dockerfile 尚存硬编码外网源且缺少 CJK 中文字体（LibreOffice 转换中文变 `□□□`），缺少 GPU/昇腾 ONNX 构建档位，缺少 Prometheus `/metrics`、JSON 结构化日志、深度就绪探针 `/health/ready` 与配套 `prod-restore.sh`。

## 2. 功能与性能需求

### R1（阶段 13a）：前端首屏瘦身 70%+、3D 核显帧率自适应调控与冗余资产清理
- **R1.1 图标、多语言、代码高亮与图表按需拆包**：
  - 消除 `tdesign-icon-offline` `5.07 MB` 全量图标 AST 打包（通过轻量离线 Sprite 桥接组件承接 TDesign 内部图标与显式具名图标，保持全站与离线无外网环境 100% 图标正常显示）。
  - `frontend/src/i18n/index.ts` 默认仅同步内置中文主词典（`zh-CN`）及回退英文词典核心，当用户切换或配置 `zh-TW` / `en-US` / `ja-JP` / `ko-KR` / `ru-RU` 时动态异步加载语言包并套用品牌与企业术语覆盖层（`ensureLocaleLoaded`），同时保持 `check-i18n` 六语言键对齐门禁 100% 通过。
  - 新增 `frontend/src/utils/hljsCore.ts`（基于 `highlight.js/lib/core` 注册 26 种企业常用语法与别名），替换全量 `highlight.js` 引入，将高亮分块体积压缩 80%+；将 `doc-content.vue` 顶层静态 `mermaid` 改为按需异步加载，确保仅存在一套共享 `vendor-mermaid` 异步块。
- **R1.2 非阻塞首屏挂载与设置面板异步分块**：
  - `main.ts` 在本地存在 `weknora_token` 与已缓存 `weknora_user` 时将 `authStore.refreshFromAuthMe()` 改为后台非阻塞对账（无本地缓存时仍同步拉取防闪屏），缩短首屏 FCP。
  - `Settings.vue` 将重型管理子面板改为 `defineAsyncComponent` 按激活标签异步加载，移除主包冗余体积。
- **R1.3 3D 办公室核显帧率自适应调控器**：
  - `OfficeLightingPipeline.ts` 内置滑动帧率监测器（支持 `auto` / `high` / `balanced` / `saver` 模式，默认 `auto`）：当连续采样窗口平均帧率 `< 35 FPS` 时，自动平滑降级（关闭半分辨率 `GTAOPass`、下调渲染像素比至 `1.0`、收敛景深采样），保障集显轻薄本流畅运行。
- **R1.4 清理冗余大体积贴图与代码整洁化**：
  - 物理移除 `frontend/public/office-assets/textures/` 下完全未引用的巨型贴图（`carpet-texture.png` `8.61 MB`、`outdoor-greenery.png` `2.62 MB`）及孤立废弃模型/草稿说明文档；抽离独立纯函数画质调控状态机模块并在 3D 办公室顶部控制栏提供手动/自动画质档位切换开关（`auto`/`high`/`balanced`/`saver`）。

### R2（阶段 13b）：`docreader` 百页扫描 PDF 无锁分批光栅化与 Go 多副本 Redis Pub/Sub 无状态化
- **R2.1 百页扫描 PDF 锁外分批单次光栅化与多进程 OCR 池**：
  - `pdf_parser.py` 在 `_PDFIUM_LOCK` 内仅执行快速页文本提取与扫描页索引判定，不在全局锁内执行整本 PDF 光栅化；锁外按固定批次（默认 `12` 页/批）对扫描页执行**单次光栅化**，同一份 JPEG 字节流既送入本地 `ScannedOCRRunner` 提取行级文本与坐标，又直接复用为页面图像输出（消除二次重复渲染），且当本地扫描页已提取高有效汉字文本时标记 `image_source_types` 避免下游无谓重复远端全页 OCR。
  - `ScannedOCRRunner` 支持 `DOCREADER_SCANNED_OCR_MAX_WORKERS`（默认 `2`，上限 `8`）并发隔离子进程池，繁忙时支持有限退避重试并以 `WARNING` 级别明确记录超时页码（严禁静默 `debug` 吞没）。
  - 新增 OOXML（`.docx`/`.xlsx`/`.pptx`）ZIP 解压安全守卫（`validate_ooxml_zip_safety`：限制解压总字节 `256 MiB`、单包条目数 `10,000` 与异常压缩比防 ZIP 炸弹），并在解析器周期性执行 glibc `malloc_trim(0)` 防止 `<16 MiB` 中型文档长期堆积碎片；同步将 `helm/values.yaml` 中 `docreader.resources.limits.memory` 调升至 `3Gi`（requests `512Mi`）。
- **R2.2 Go 后端多副本 Redis Pub/Sub 总线、SSE 合并查库与短 TTL 鉴权缓存**：
  - `TeamPresenceAggregator` 支持注入 Redis 客户端（通道 `weknora:office:presence:v1`），跨实例广播人员工作态更新与 `org_changed` 信号；`OfficeCollaborationService` 新增按 `(companyID, deptID, scope)` 与单调 `stateSeq` 聚合的短效共享快照器（`singleflight` + `250ms` 窗口），消除多连接并发重复查库（同时严格保留本人专属 `avatar_variant` 隐私掩码不串号！）。
  - `AgentWorkflowService` 的 `workflowEventHub` 满槽时淘汰最旧非终态事件以确保 `run_completed`/`run_failed`/`run_cancelled`/`node_waiting_approval` 终态事件永不丢失，并通过 Redis Pub/Sub 打通跨副本工作流 SSE 事件推送与 `CancelRun` 跨节点取消信号。
  - `RedisStreamManager` 在 `AppendEvent` 时向 `stream:notify:<sessionID>:<messageID>` 发送轻量 Pub/Sub 唤醒通知，新增可选窄接口 `EventNotifyingStreamManager` 供 `handler/session/stream.go` 事件驱动唤醒（辅以 `2s` 兜底轮询防丢通知），将空闲等待期 Redis 轮询频次降低 95%。
  - 新增进程内有界 `15s` 短 TTL Token 验证缓存（绑定在 `userService.ValidateToken`，在 `Logout`、`RevokeToken`、`RefreshToken`、`SetUserActive` 及 `revocationStore.IsRevoked` 命中时瞬时穿透失效），大幅削减每请求数据库往返。

### R3（阶段 13c）：政企内网/信创全离线构建、中文字体、昇腾/GPU ONNX Profile 与可观测/灾备恢复闭环
- **R3.1 全离线容器构建源参数化、中文字体与 ONNX 加速 Profile**：
  - `docker/Dockerfile.app` 与 `docker/Dockerfile.docreader` 支持通过 `--build-arg` 自定义基础镜像仓库（`NODE_IMAGE`、`GOLANG_IMAGE`、`DEBIAN_IMAGE`、`PYTHON_IMAGE`）、`PIP_INDEX_URL`/`UV_INDEX_URL`、`RUSTUP_DIST_SERVER`/`RUSTUP_UPDATE_ROOT` 与 `GRPC_HEALTH_PROBE_URL`（或本地离线二进制回退）。
  - `docker/Dockerfile.docreader` 安装 `fonts-noto-cjk` 并刷新 `fc-cache`，彻底根除 LibreOffice/Playwright 转换公文、Excel、PPT 时中文渲染为方块字（`□□□`）的问题；新增 `ARG ONNX_PROVIDER=cpu`（支持 `cpu` / `cuda` / `cann`）并在 `scanned_ocr_worker.py` 自动按可用 Provider（`CANNExecutionProvider` -> `CUDAExecutionProvider` -> `CPUExecutionProvider`）优雅降级初始化。
- **R3.2 Prometheus `/metrics`、JSON 结构化日志与 `/health/ready` 深度探针**：
  - 新增轻量标准 Prometheus 文本格式指标收集器与 `GET /metrics` 端点（默认仅允许回环/私网抓取或校验 `METRICS_BEARER_TOKEN`，公网未授权请求返回 `403`），暴露 `fengfan_http_requests_total`、`fengfan_http_request_duration_seconds`、`fengfan_sse_active_streams`、`fengfan_llm_calls_total`、`fengfan_llm_tokens_total`、`fengfan_workflow_runs_total` 等核心生产指标（标签严格不含用户 ID 或原文防高基数与隐私泄露）。
  - `internal/logger` 支持 `WEKNORA_LOG_FORMAT=json`（或 `LOG_FORMAT=json`）输出标准单行结构化 JSON 日志（含 `timestamp`、`level`、`request_id`、`caller`、`message`）。
  - 新增 `GET /health/ready` 深度就绪探针（带 `2s` 超时校验主数据库 `Ping` 与 Redis `Ping`，异常返回 `503 Service Unavailable`，与轻量存活探针 `GET /health` 解耦），并同步更新 `helm/templates/app.yaml` 的 `readinessProbe`、反代模板与部署契约。
- **R3.3 配套 `scripts/prod-restore.sh` 灾备恢复演练脚本**：
  - 交付与 `scripts/prod-backup.sh` 成对的 `scripts/prod-restore.sh`：支持 `--check-only` 归档包完整性校验（`pg_restore --list` + `tar -tzf`）与显式 `--confirm-restore` 全量恢复（自动兼容容器 `fengfan-postgres` 与云 RDS，恢复后自动核验核心业务表与 `schema_migrations` 版本并输出验收摘要）。

## 3. 可判定验收标准

| 编号 | 验收条款 | 判定方法 |
| :--- | :--- | :--- |
| A120 | **前端首屏瘦身 70%+、3D 核显帧率自适应调控与冗余资产清理（13a）**：①构建产物不再包含 `5MB` `tdesign-icon-offline` 巨包，`index.html` 首屏预加载 JS 总量较基线下降 `≥ 65%`，`highlight.js` 子集块 `< 220 KB`，仅单份异步 `vendor-mermaid` 且 `assert-three-lazy.mjs` 全绿；②非默认语言切换按需加载且 `check-i18n` 全绿；③`OfficeLightingPipeline` 自适应帧率调控器单测覆盖 `<35 FPS` 自动降级；④`11.23 MB` 未引用贴图清理完毕，`type-check` 与全套前端单测全绿 | `npm run build` 体积量化对比 + 前端单测 |
| A121 | **百页扫描 PDF 无锁分批光栅化与 Go 多副本 Redis Pub/Sub 无状态化（13b）**：①`pdf_parser` 扫描页仅单次锁外分批光栅化，`ScannedOCRRunner` 支持多进程池与超时 `WARNING` 日志，OOXML ZIP 炸弹拦截单测全绿，Helm `docreader` 内存调至 `3Gi`；②Go 多实例模拟单测（`miniredis`）验证跨实例团队态势同步、工作流 SSE 终态事件零丢失广播与跨实例 `CancelRun` 取消生效、办公室 SSE `singleflight` 合并查库不串本人 `avatar_variant`、聊天流 Pub/Sub 实时唤醒及 15s 鉴权缓存在 `Logout`/冻结时瞬时失效 | Linux 容器 `docreader` 单测 + Go `-race` 多实例模拟单测 |
| A122 | **政企内网/信创全离线构建、中文字体、ONNX Profile 与生产可观测/灾备恢复（13c）**：①`Dockerfile.app`/`Dockerfile.docreader` 具备完整离线镜像/包源 `ARG`、`fonts-noto-cjk` 与 `ONNX_PROVIDER` 支持；②`GET /metrics` 输出合法 Prometheus 文本指标且公网未授权请求 `403`、`LOG_FORMAT=json` 输出合法 JSON、`GET /health/ready` 在 DB/Redis 正常返 `200`、断连返 `503`；③`scripts/prod-restore.sh` 通过 `bash -n` 与 `--check-only` / 临时归档校验单测，独立子代理盲审清零 | Go `-race` + 脚本/Dockerfile 契约单测 + 独立子代理盲审 |
