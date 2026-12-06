# tasks：POC 实战攻坚与私有化交付封版（阶段 11）

> 配套 `requirements.md`（R1–R3，A110–A112）与 `design.md`（D1–D3）。C 档 spec。
> **当前状态**：已交付并复核通过（2026-12-06 收官签收）。
> **执行纪律**：严格按 **任务 `204`（`A110`）→ 任务 `205`（`A111`）→ 任务 `206`（`A112`）** 顺序闭环推进；保持 `container.go` `0` 匿名接口断言、全量门禁 `verify-enterprise.py` 与 `check-trace.py` 全绿。

## 阶段 11 任务清单

| # | 任务 | 验证 | 覆盖 | 阶段 |
| :-- | :-- | :--- | :--- | :--- |
| 204 | **IM 机器人渠道零信任身份收口与实时部门角色映射**。①在 `system_setting.go` 注册 `enterprise.im_zero_trust`（默认 `true`，环境变量 `ENTERPRISE_IM_ZERO_TRUST`）及 `types/audit_log.go` 新增 `AuditActionIMAccessDenied`（`im.access_denied`）；②升级 `internal/im/dingtalk_identity_bridge.go` 与 `internal/im/service.go`，在会话创建、斜杠命令与附件处理前拦截未映射外部用户、离职停用账号、无活跃部门/停用部门用户及子部门机器人跨部门越权访问，发送友好中文提示并落 `im.access_denied` 审计；③在 `internal/application/service/im_zero_trust_bridge.go` 实现基于真实 `ExternalIdentityRepository`、`UserRepository`、`TenantMemberRepository`、`TenantRepository` 的实时部门与角色解析（废除硬编码 `Contributor`，支持公司根机器人自动落员工活跃部门并兼容加载根共享智能体），经命名接口装配至 `container.go`（`0` 匿名断言）；④补齐正负对照 `-race` 单测并纳入 `verify-enterprise.py` | 未映射/停用账号/无部门/停用部门/跨部门机器人 5 类拦截 + 审计落库 + 在职员工真实 `viewer`/`admin` 角色实时解析与角色变更即时生效 + 公司根机器人路由 `-race` 单测；`wiring_compile_contract_test` 全绿 | A110 | 11a |
| 205 | **私有化交付外部凭据准入清单、干净环境全容器演练与 `v1.0.0` 封版**。①编写 `docs/enterprise/私有化交付外部凭据与环境准入清单.md`（覆盖三端 IM、PostgreSQL/MySQL/SQL Server 只读数据源、容灾模型池、网络证书与两段式首管 SOP 核对表）并关联 Runbook 与 README；②在独立干净卷环境执行 `docker-compose.yml` + `docker-compose.prod.yml` 全容器构建与 `users=0` 冷启动演练，验证 PG TCP 健康检查、188 版自动迁移、首管注册与 `DISABLE_REGISTRATION=true` `403` 封口、健康体检探活、`docreader` 容器解析与问答闭环，记录实测证据并无损清理临时卷；③同步远端 `main` 与 `feat/enterprise-platform`，签发 `v1.0.0` Git Tag 与 GitHub Release | 干净环境全容器 `docker compose` 端到端冷启动实测全通；`v1.0.0` Tag 与 GitHub Release 发布就绪且 GitHub Actions CI 全绿 | A111 | 11b |
| 206 | **政企复杂中文文档压测基准集（25+ 份）与 `docreader` 量化调优**。①构建 `scripts/docreader-bench/` 确定性样本生成器、真值 `manifest.json`（27 份跨页合并表格 PDF/DOCX、红章水印扫描/混合 PDF、五级嵌套中文制度）与四维量化评测脚本；②跑通调优前基线诊断，针对性调优 `docreader` 跨页续表拼接与表头保留、`image_preprocess.py` 红章 HSV 抑制与 `pdf_parser.py` 扫描/盖章混排页 OCR 兜底、`header_hook.py`/`splitter.py` 中文五级章条标题树挂载及 `SourceLocator` 页码与归一化片段高亮定位；③补齐 `docreader/tests/` 专项单测，复跑 27 份基准集产出调优前后量化对比报告，并在 `:18080` 真机验证复杂文档上传解析与引用页码溯源闭环 | `docreader` 全量 Python 单测 + Go 客户端单测零回归；27 份复杂中文样本四维指标显著提升并留存可复现报告；`:18080` 真机上传复杂 PDF/DOCX 问答溯源与 `verify-enterprise.py` 全绿 | A112 | 11c |
