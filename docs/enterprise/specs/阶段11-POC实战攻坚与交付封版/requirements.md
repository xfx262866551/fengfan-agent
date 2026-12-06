# requirements：POC 实战攻坚与私有化交付封版（阶段 11）

状态：已交付并复核通过　档位：C　定档日期：2026-12-06　来源 PRD：企业agent平台-PRD.md（7.2-77、7.2-78、7.2-79、8-67、8-68、8-69）
前置：阶段 1–8、阶段 10（`A1`–`A109`，任务 `1`–`203`）与下一代能力 `S1`–`S4` 已交付并复验签收；阶段 9 预留槽位保持不变。

## 1 背景与目标

针对国内政企客户 POC 试用与私有化试点落地的三大核心关口：
1. **IM 群聊/单聊机器人零信任收口缺口**：审批卡片（任务 159）与三端 SSO（任务 188）已具备零信任拦截，但 IM 问答主链路（`dingtalk_identity_bridge.go` / `service.go`）在外部账号未绑定时仍回退合成用户 `system-<tenantID>`，且已绑定员工被硬编码为 `channel.TenantID` + `TenantRoleContributor`，存在未绑定群成员访问内部知识库、离职员工未即时阻断及普通员工越权获得 `Contributor`/跨部门上下文的安全隐患；
2. **私有化全容器冷启动演练与正式封版缺口**：远端主干已完成全量代码同步与 CI 全绿，但尚缺面向客户实施填表的《私有化交付外部凭据与环境准入清单》、干净卷环境下的 `docker compose` 全容器（`postgres` + `redis` + `docreader` + `app` + `frontend`）冷启动演练记录及正式 `v1.0.0` Release Tag；
3. **复杂中文文档解析压测与 `docreader` 调优缺口**：尚缺 25–30 份覆盖「跨页合并单元格表格、红章水印扫描 PDF、五级中文嵌套制度」的政企 POC 压测基准集，需对表格还原、印章抑制/OCR 兜底、条款边界切分与引用溯源高亮进行量化评测与针对性调优。

**总目标**：按 **11a（任务 `204` / `A110`：IM 零信任身份收口）→ 11b（任务 `205` / `A111`：私有化交付全容器演练与 `v1.0.0` 封版）→ 11c（任务 `206` / `A112`：政企复杂中文文档基准集与 `docreader` 量化调优）** 三步顺序闭环交付。

## 2 非目标（严防膨胀边界）

| 不做 | 理由 |
| :--- | :--- |
| 引入重量级商业 OCR 云服务或破坏离线私有化部署的外部 SaaS 解析接口 | 政企私有化环境要求离线自包含，所有调优基于 `docreader` 本地解析与 RapidOCR/OpenCV 预处理管线 |
| 在 `container.go` 新增任何匿名接口类型断言 `.(interface{...})` | 严守任务 174 建立的编译期命名窄接口装配红线 |
| 破坏现有 `:18080` 本地开发卷数据 | 全容器交付演练使用独立 Compose 项目名与隔离卷验证全新 `users=0` 冷启动，演练后无损清理临时卷 |

## 3 功能需求

### R1 IM 机器人渠道零信任身份收口与实时部门角色映射（任务 204，11a）
- R1.1 **系统级零信任开关与未绑定/离职拦截**：
  - 在 `system_setting.go` 注册布尔开关 `enterprise.im_zero_trust`（环境变量 `ENTERPRISE_IM_ZERO_TRUST`，**生产默认 `true`**；置 `false` 时仅用于兼容回退调试）；
  - 当零信任身份解析器装配且开启时，IM 消息主链路在创建会话、执行斜杠命令（`/search` 等）及下载/入库附件**之前**强制完成零信任核验：
    1. 外部用户 ID 为空或在 `external_identities` 中无对应映射（兼容 `feishu`/`lark`、`wecom`/`wxwork`、`dingtalk` 平台名归一）→ 拒绝访问，回复中文绑定指引并写 `audit_logs`（`action = im.access_denied`，`reason = unmapped_identity`）；
    2. 映射的内部用户不存在或 `users.is_active == false`（已离职/冻结）→ 拒绝访问，回复停用提示并写 `im.access_denied`（`reason = account_inactive`）；
    3. 映射用户在任何启用状态（`status != disabled`）的租户中均无活跃 `tenant_members` 记录（无部门或所属部门已停用冻结）→ 拒绝访问，回复入部指引并写 `im.access_denied`（`reason = no_active_department`）。
- R1.2 **实时 `TenantMember` 部门与角色解析（废除硬编码 `Contributor`）**：
  - 严禁再将已绑定员工硬编码为 `TenantRoleContributor` 或无条件写入 `channel.TenantID`：
    1. 若用户在 `channel.TenantID` 拥有活跃成员关系且该租户未停用（或调用者为公司根租户 `owner`/`admin`），解析为 `(channel.TenantID, member.Role)`；
    2. 若 `channel.TenantID` 为公司根租户（全员公共机器人），且用户在活跃子部门拥有活跃成员关系，解析为该员工真实所属活跃部门 `(deptTenantID, member.Role)`，同时兼容加载绑定在公司根租户上的非 `private` 渠道智能体；
    3. 若 `channel.TenantID` 为特定子部门专属机器人，而非本部门成员且非公司根租户 `owner`/`admin` 发起调用，一律按跨部门越权拒绝（`reason = cross_department_channel`）并落 `im.access_denied` 审计；
  - 解析出的真实 `(TenantID, UserID, Role)` 同步注入 `TenantIDContextKey`、`TenantInfoContextKey`、`UserIDContextKey`、`TenantRoleContextKey` 与 `types.Caller`，驱动下游 `EnterpriseGates.CheckReadableForKB`、`CheckWritableForKB`（如 `Viewer` 发送附件入部门库被写门正常拦截）与 FinOps 预算门禁实时生效。

### R2 私有化交付外部凭据准入清单、干净环境全容器演练与 `v1.0.0` 封版（任务 205，11b）
- R2.1 **《私有化交付外部凭据与环境准入清单》**：
  - 在 `docs/enterprise/私有化交付外部凭据与环境准入清单.md` 输出面向客户 IT/DBA/IM 管理员的结构化填表清单（三端 IM 应用/SSO/加密回调凭据、PostgreSQL/MySQL/SQL Server 只读视图最小授权与敏感列清单、主备大模型容灾池凭据、服务器/端口/TLS 与首次建管核对项），并在 `阶段5-生产联调验收Runbook.md` 与 `README.md` 建立互链。
- R2.2 **干净环境全容器 `docker compose` 冷启动演练与 `v1.0.0` 封版**：
  - 基于独立隔离卷执行 `docker-compose.yml` + `docker-compose.prod.yml` 全容器构建与冷启动（`postgres` + `redis` + `docreader` + `app` + `frontend`），实测验证空库 `users=0` 自动迁移、两段式 `DISABLE_REGISTRATION` 首管创建与 `403` 封口、`/api/v1/system/health-overview` 探活、知识库文档经 `docreader` 解析入库与问答命中；
  - 将变更合入并同步远端 `main` 与 `feat/enterprise-platform`，签发 `v1.0.0` Git Tag 与 GitHub Release。

### R3 政企复杂中文文档压测基准集与 `docreader` 量化调优（任务 206，11c）
- R3.1 **25–30 份复杂中文文档基准集与量化评测管线**：
  - 提供确定性样本生成器与真值标注清单（≥25 份多页中文 PDF/DOCX，均衡覆盖：①跨页表头与纵横向合并单元格表格；②红色圆形公章叠字、斜向半透明保密水印与轻微倾斜扫描/混合版式 PDF；③「章/节/条/款/项」五级嵌套政企规章制度）；
  - 提供自动化评测脚本，输出调优前后四维量化指标：表格还原完整率、印章水印关键字段召回率、制度条款边界完整率与面包屑挂载率、引用溯源页码与高亮定位命中率。
- R3.2 **`docreader` 针对性调优与端到端回归**：
  - 调优跨页续表拼接与合并单元格还原、扫描/印章页面红章通道抑制及无文本层 PDF 页面自动 OCR 回退、中文多级「第X章/节/条」标题树挂载与防条款截断、以及 `SourceLocator` 页码与空白/标点归一化原位片段定位；
  - 补齐 `docreader/tests/` 回归单测并通过本地 `:18080` 真机上传复杂 PDF/DOCX → 解析分块 → 问答引用页码定位闭环验证。

## 4 验收标准（A110–A112）

- A110（任务 204，11a）— **IM 机器人渠道零信任身份收口与实时部门角色映射**：①注册 `enterprise.im_zero_trust`（默认 `true`），容器经命名窄接口装配零信任身份解析器（`container.go` 保持 `0` 匿名断言）；②未绑定外部成员、已停用离职账号（`is_active=false`）、无活跃部门/部门停用成员以及非本部门成员调用部门专属机器人时，均在创建会话、执行 `/search` 斜杠命令和附件入库前被拦截，收到清晰中文提示并写入 `im.access_denied` 审计（含具体 `reason`）；③已绑定在职员工实时按 `tenant_members` 解析真实部门与真实角色（`viewer`/`contributor`/`admin`/`owner`/`auditor`，零硬编码 `Contributor`），角色变更或离职后下一条 IM 消息立即生效；公司根租户机器人自动映射员工真实部门并兼容根租户共享智能体；`go test -race ./internal/im/... ./internal/container/...` 全绿。
- A111（任务 205，11b）— **私有化交付外部凭据准入清单、干净环境全容器演练与 `v1.0.0` 封版**：①交付《私有化交付外部凭据与环境准入清单》并与 Runbook/README 互链；②在干净隔离卷环境下跑通 `docker-compose.yml` + `docker-compose.prod.yml` 全容器构建与 `users=0` 冷启动演练（PG TCP 健康检查、自动迁移、两段式建管与二次注册 `403`、健康体检探活、`docreader` 文档解析与带引用问答全通）；③远端 `main` 与 `feat/enterprise-platform` 同步并成功发布 `v1.0.0` Release Tag。
- A112（任务 206，11c）— **政企复杂中文文档压测基准集（25+ 份）与 `docreader` 量化调优**：①交付可一键复现的 ≥25 份复杂中文文档样本集（跨页合并表格、红章水印扫描/混合 PDF、五级嵌套制度）与四维量化评测脚本；②完成 `docreader` 跨页续表还原、红章抑制/混合页 OCR 兜底、中文「章/节/条/款」标题树切分与 `SourceLocator` 页码片段定位调优，量化报告给出调优前后真实指标提升且原有 `docreader` Python/Go 单测零回归；③真机 `:18080` 上传复杂样本完成解析、检索问答与引用页码溯源闭环，全量门禁 `verify-enterprise.py` 与 `check-trace.py` 全绿。
