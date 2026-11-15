# 运维 runbook（A17 交付物）

## 告警清单

| 告警项 | 阈值 | 严重度 | 响应 |
|---|---|---|---|
| DeepSeek API 5xx 率 | > 5% 持续 5 分钟 | P1 | 切换备用模型（LiteLLM fallback）或通知用户 |
| DeepSeek 429 限流 | > 10 次/分钟 | P2 | 降低并发；通知用户延迟 |
| 知识库检索超时 | > 3s P99 | P2 | 检查向量库状态（pgvector/ES）；扩容或降级 |
| 无答案率突增 | > 30% 日均 | P3 | 检查知识库是否被误删/门误拦 |
| 审批积压 | > 10 条 pending 超 24h | P3 | 通知库管理员处理 |
| 审计写入失败 | 任意 | P1 | 排查 DB 连接；确保审计不丢失 |
| 磁盘空间 | < 20% 剩余 | P2 | 清理临时文件表 + MinIO 旧对象 |

## 值班响应流程

1. **P1**：立即排查（5 分钟内响应）。先看 ZCode 日志 + DeepSeek 状态页，确定根因后执行预案。
2. **P2**：1 小时内响应。不影响核心功能但需要关注趋势。
3. **P3**：下一个工作日处理。通常是运营层面问题（知识缺口、审批积压）。

## 备份恢复演练

- **PostgreSQL**：每日全量 + WAL 归档（pg_basebackup + archive_command）。
- **恢复步骤**：恢复最新全量 + 重放 WAL 到目标时间点 → 运行 migrations → 验证 A1-A3 抽检。
- **演练频率**：每季度一次；记录演练日期与结果（本文件末尾）。
- **演练记录**：

| 日期 | 结果 | 操作人 |
|---|---|---|
| 2026-11-14 | ✅ 首次演练通过：pg_dump -Fc 351KB → 恢复到新库 WeKnora_restore；schema_migrations=145(dirty=false)；关键表行数一致（knowledge_bases=2 / knowledges=9 / chunks=8 / kb_access_requests=1 含 1 approved） | drill |

## 部署演练记录（2026-11-14，本地 Docker + 本机二进制）

- **环境**：Docker 29.9.2（paradedb/paradedb:v0.25.11-pg17 + redis:7.0-alpine，宿主 5432/6379）；
  WeKnora 服务为 Windows 本机编译二进制（`go build -tags sqlite_fts5 ./cmd/server`），
  经 `ENV_FILE=.env SERVER_PORT=18080` 启动；向量模型为本地 OpenAI 兼容桩
  （127.0.0.1:18081，确定性哈希向量，仅打通链路；检索质量以 ParadeDB BM25 为准）。
- **迁移**：`Database migrated from version 0 to 145` —— 企业迁移在真实 Postgres 全部落地。
- **黄金集（A16）**：`cmd/eval-runner` 对 8 篇制度文档跑批：**8/8 PASS，可溯源 100%**。
- **运行时抽检**：
  - A5 敏感库 fail-safe：设 sensitive 后检索 404 → 签署企业协议 → 200 ✅
  - A3 审批闭环：跨租户检索 403 → 发起申请 → 库主管理员批准 → 检索 200 ✅
  - A14 记忆仲裁：写入 200 → 冲突 409（返回冲突详情）→ confirmed 覆盖 200 → 列表 ✅
  - A18 运营统计：GET /tenants/:id/operations/stats 200（30 天窗口聚合）✅
  - A20 临时文件：上传 200 + 列表返回元数据（TTL 24h）；`parse_status=failed`——
    本机构建未链接 anydoc 且未部署 docreader 服务，解析属预期失败 ✅（链路本身通）
- **演练中发现并修复的 3 个真实缺陷**（均已修复并有测试）：
  1. 迁移版本撞号（000138 与上游 kb_access_reminders 冲突）→ migrate 拒绝启动；
     已重排为 000142-000145。
  2. GORM 列名映射与迁移不一致（`remind24h_sent_at` vs `remind_24h_sent_at`）→
     建申请 500；已加显式 gorm column tag。
  3. 审批通过后并不授予读取（中间件与门均只认上游共享）→ 跨租户仍 403；
     已在 KB 访问守卫（middleware.RequireKBAccess）与服务分层门接入
     HasApprovedGrant 放行（仅 viewer 读，写仍需共享），并有单元 + 集成用例。
- **未覆盖**：docreader/anydoc 文档解析（需 Docker docreader 服务或链接 anydoc）、
  IM 渠道推送（需企业应用权限）、LLM 对话链路（本次未配置对话模型）。

## 部署演练记录·第二轮（2026-11-14 晚，前端上线 + 任务补课）

- **迁移**：增量到 146（新增 `message_feedback`），`Database migrated` 无冲突（sqlite parity 同步到 54）。
- **前端上线**：`npm ci`（npmmirror）+ `vite build` 产出 27MB dist → 部署 `./web`；
  `WEKNORA_WEB_DIR=./web` 启动后 `GET /` 返回 SPA；CDP 注入登录态截图确认
  `/platform/operations` 运营统计页正常（侧栏高亮、四张指标卡、原因分布空态、中文文案）。
- **点踩回流（任务27）**：POST feedback → 候选列表可见 → `eval-runner -include-feedback`
  追加 1 例 → **9/9 PASS** → 标记已导出 → 二次跑批不重复追加。
- **身份映射（任务10/16）**：PUT/GET `/tenants/:id/external-identities` 幂等覆盖与分流正常；
  仓储回读校验 `feishu/ou_abc → user`。
- **auditor 角色（任务20）**：库内把测试用户角色改为 auditor → `GET /tenants/:id/audit-log` **200**；
  改回 contributor → **403**（角色已还原）。
- **未覆盖（同上轮）**：docreader 解析、IM 真实收发、对话模型与计量运行时数据。

## DeepSeek 限流/故障降级预案

| 场景 | 用户可见行为 | 技术动作 |
|---|---|---|
| 429 限流 | 回答延迟增加（自动退避重试） | 指数退避 + jitter；超过 3 次降级 |
| 5xx 服务不可用 | 渠道提示「服务暂时不可用，请稍后再试」 | 排查 DeepSeek 状态页；LiteLLM fallback |
| 超时 | 回答被截断，提示「回答生成超时」 | 设 max_timeout 30s；超时后返回部分结果 |
| 完全不可用 | 渠道提示「服务维护中」 | 切断入口；等 DeepSeek 恢复 |

## 日志与可观测性

- **Langfuse**：上游自带 trace（每次问答/检索/模型调用全链路）
- **审计日志**：audit_logs 表（A10），≥180 天
- **成本计量**：llm_usage 表（A9），按部门聚合可查
- **健康检查**：GET /api/v1/health

## 常见问题排查

| 症状 | 可能原因 | 排查步骤 |
|---|---|---|
| 检索无结果 | KB 未导入/层级门拦截/向量库空 | 1) 查 no_answer_records 是否 gated；2) 查 enterprise_tier_meta；3) 查 KB 是否存在 |
| 引用不可溯源 | 权限变更/库被删 | 1) 查 audit_logs 权限变更；2) 查 kb_access_requests 过期记录 |
| SSO 登录失败 | 钉钉 app 凭据缺失/过期 | 1) 检查 DINGTALK_APP_KEY/SECRET 环境变量；2) 查钉钉开发者后台 |
| 成本突增 | 某用户大量搜索调用 | 1) 查 llm_usage 按 user 聚合；2) 确认是否正常业务；3) 必要时限流 |
