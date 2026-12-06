# 阶段 B（阶段 13）：极致性能、信创离线构建与生产可观测 — 任务清单

| 任务 | 标题 | 关联验收 | 核心交付物 | 状态 |
| :--- | :--- | :--- | :--- | :--- |
| 214 | 前端首屏包体瘦身 70%+、多语言与高亮按需分块、3D 核显帧率自适应调控器与冗余资产清理 | A120 | `tdesignIconsLite.ts`、`plugins/tdesign.ts`、`plugins/tdesignEmbed.ts`、`hljsCore.ts`、`i18n/index.ts`、`vite.config.ts`、`main.ts`、`Settings.vue`、`doc-content.vue`、`OfficeLightingPipeline.ts`、`officeQualityGovernor.ts`、清理 `public/office-assets/textures/` 未引用 PNG 及对应单测 | ✅ 复核通过并签收 |
| 215 | `docreader` 百页扫描 PDF 无锁分批单次光栅化、OOXML 防 ZIP 炸弹与 Go 多副本 Redis Pub/Sub 无状态化 | A121 | `pdf_parser.py`、`scanned_ocr_worker.py`、`ooxml_guard.py`、`docx2_parser.py`、`docx_parser.py`、`excel_parser.py`、`markitdown_parser.py`、`helm/values.yaml`、`team_presence_aggregator.go`、`service/office_collaboration.go`、`agent_workflow_service.go`、`redis_manager.go`、`handler/session/stream.go`、`service/user.go` 及多副本 `-race` 单测 | ✅ 复核通过并签收 |
| 216 | 政企内网/信创全离线构建参数化、中文字体、昇腾/GPU ONNX Profile、Prometheus `/metrics`、JSON 日志、`/health/ready` 与 `prod-restore.sh` | A122 | `docker/Dockerfile.app`、`docker/Dockerfile.docreader`、`internal/observability/metrics.go`、`internal/logger/logger.go`、`internal/router/router.go`、`helm/values.yaml`、`deploy/{nginx-ssl.conf.example,Caddyfile.example}`、`frontend/nginx.conf`、`scripts/prod-restore.sh` 及单测 | ✅ 复核通过并签收 |
