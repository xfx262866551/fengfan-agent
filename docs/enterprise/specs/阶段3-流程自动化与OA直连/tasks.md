# 阶段3 任务：流程自动化与 OA 只读直连

> 配套 `requirements.md` / `design.md`。C 档 spec，执行前需人确认。
> 「阶段」列 = 建议交付批次；每任务一个提交，提交说明带四行。

## 交付批次

- **批次 1（接入与安全基线）**：任务 31–35 → A21、A22
- **批次 2（Schema 与查询）**：任务 36–40 → A23、A24、A25、A26
- **批次 3（流程自动化）**：任务 41–43 → A27

## 批次 1：接入与安全基线

| # | 任务 | 验证 | 覆盖 | 阶段 |
|:-- |:---- |:---- |:---- |:---- |
| 31 | 迁移 `external_data_sources`（versioned 000147 / sqlite 000055）+ 实体 + 仓储；密码用 `utils` AES-256 密文存 | 单测：写入后 DB 里是密文、读出可解密；跨租户查询为空 | A21 | 1 |
| 32 | 连接管理器：MySQL/PG 复用既有驱动；每源 `MaxOpenConns(2)`；DSN 走 `RegisterMySQLSSRFDialer` + `SSRFSafeDialContext` | 单测：配 127.0.0.1 以外的内网地址被拒；正常地址可连 | A22 | 1 |
| 33 | 连接测试端点：连通性 + **只读校验**（尝试 `CREATE TEMPORARY TABLE`/`INSERT` 到临时表，成功则拒绝接入） | 现场：只读账号接入成功；读写账号被拒并给出明确原因 | A21 | 1 |
| 34 | 数据源 CRUD HTTP API（创建/列表/更新/删除/测试）；密码永不回显 | 集成测试：GET 返回 `password:"***"`；日志中无明文密码 | A21 | 1 |
| 35 | 审计事件 `externaldb.connected` / `externaldb.query_failed`；前端管理页（列表+表单+测试按钮） | 现场：接入后 audit_logs 有记录；页面可完成增删改测 | A21 | 1 |

## 批次 2：Schema 与查询

| # | 任务 | 验证 | 覆盖 | 阶段 |
|:-- |:---- |:---- |:---- |:---- |
| 36 | `ScanSchema`：三库方言读取表/列/类型/注释；落 `external_db_tables` / `external_db_columns`（**默认 enabled=false**） | 单测：MySQL/PG 各扫一次，表列数与 information_schema 一致 | A24 | 2 |
| 37 | 白名单管理 API + 前端：勾选可问的表、填业务名、标记敏感列 | 集成测试：默认全部不可问；勾选后才可问 | A24 | 2 |
| 38 | SQL 静态检查器（design §3.1 九条规则）+ 34 个恶意样本测试 | 单测：12+ 注入样本全拒；正常 SELECT 通过；字符串字面量里的 `;`/`--` 不误伤 | A23 | 2 |
| 39 | 查询执行器：超时、行数上限、字节上限、截断标记、结果格式化成紧凑表格 | 单测：慢查询被中断；超行数标记 truncated；结果含数据来源摘要 | A26 | 2 |
| 40 | agent 工具 `query_external_db`（tier=read）+ NL2SQL（prompt 注入白名单 schema）+ 回答标注来源 | 现场：问「上个月报销平均几天」得到带来源的回答；问敏感列被拒 | A25 | 2 |

## 批次 3：流程自动化

| # | 任务 | 验证 | 覆盖 | 阶段 |
|:-- |:---- |:---- |:---- |:---- |
| 41 | 迁移 `automation_tasks` / `automation_runs` + 实体 + 仓储 | 单测：CRUD + 跨租户隔离 | A27 | 3 |
| 42 | 定时执行：复用 `datasource.Scheduler`，cron 触发 → 走任务 40 的查询链路 → 落 `automation_runs` | 现场：cron 到点执行，runs 表有记录 | A27 | 3 |
| 43 | 结果推送（钉钉/飞书/企微，复用阶段1 IM sender）+ 阈值条件（满足才推）+ 失败告警 | 现场：阈值满足时推送成功；不满足时不推；失败有审计 | A27 | 3 |
| 111 | ✅ 已修复（2026-11-21，`c009ffe`；PG 建连 SSRF+只读 fail-closed+sqlserver 置灰，真实 PG 探针正负实测） **（安全审计修复）PostgreSQL 外部数据源 SSRF 防护与只读探测补洞**：①`openPostgres` 接入 `utils.SSRFSafeDialContext`（自定义 `pq` Dialer），堵死 PG 数据源直连 `169.254.169.254`/内网端口绕过 A22；②`checkPostgresPrivileges` 拼 `quote_ident(nspname)\|\|'.'\|\|quote_ident(relname)` 并对列举失败/0 表做显式告警或拒绝；③前端隐藏未启用驱动的 `sqlserver` 选项 | 单测：`Driver=postgres` + `169.254.169.254` 主动拦截（非超时）；非 `public` schema 写权限可检出 | A22 | 1 |
| 112 | ✅ 已修复（2026-11-21，`4781abc`；connChanged 六元组重置，六类字段单测全过） **（安全审计修复）外部数据源 `Update` 变更连接目标强制重置只读认证**：`external_datasource_service.go:178-196` 将 `Enabled=false` / `LastTestOK=nil` 移出 `if in.Password != ""`，任一连接参数（Driver/Host/Port/Database/Username/TLSMode/Password）变化均失效原只读结论 | 单测：已启用数据源调用 `Update` 仅改 `Host`（密码留空）→ `Enabled` 自动变 `false`、`LastTestOK` 变 `nil`，未重测前 `Enable` 拒绝 | A21 | 1 |
| 113 | ✅ 已修复（2026-11-21，`bd6de6f`；统一分析流+逗号 JOIN+通配投影拒绝，83 子测试全过） **（安全审计修复）NL2SQL 静态检查器三类绕过封堵**：①`extractTables` 与 `checkSensitiveColumns` 同时检查 `segQuotedIdent`（堵死 ``SELECT `salary` FROM `forbidden` ``）；②`extractTables` 解析 `FROM a, b` 逗号连接的所有表（或直接拒绝逗号隐式 JOIN）；③当配置了敏感列时拒绝 `SELECT *` / `table.*` | 单测：引号包裹未授权表名被拒、引号包裹敏感列名被拒、`FROM users, salaries` 被拒、含敏感列时 `SELECT *` 被拒 | A23, A24 | 2 |
| 114 | ✅ 已修复（2026-11-21，`0a73d53`；与任务72 同构，部门写 403+公司 scope 查询，单测全过） **（架构对齐）外部数据源适配「公司→部门」组织模型**：对齐任务72 模型归属口径——外部 OA 数据源统一挂在公司根租户（仅公司管理员可增删改测与配白名单，部门管理员写操作 403）；全公司员工调 `query_external_db` 时自动解析公司根租户下已启用的数据源 | 单测+实测：公司管理员在租户 1 配数据源 → 研发部员工（租户 11）可调用 `query_external_db` 查询；部门管理员调 `POST /external-data-sources` 返回 403 | A21, A25 | 2 |
| 118 | ✅ 已修复（2026-11-21，`aafba66`；占位符替换前先对 `segQuotedIdent` 剥引号校验敏感列，`TestSQLChecker` 全过） **敏感列检查被"非法引号标识符占位符"绕过**：引号内容含空格等非法字符时（`SELECT "salary " FROM allowed` / `" salary"` / `"x salary"`），此前 `sqlAnalysisText` 占位符替换使敏感列名消失；现改为占位符替换前对每个 `segQuotedIdent` 先剥引号比对，并保留大小写与未引用变体负对照拦截 | `"SALARY"`/`"Salary"`/`"salary "`/`"forbidden "` 全部拦截 | A24 | 2 |
| 124 | ⬜ **「风帆轻量数据中台」本地只读 OA 演练库 + 一键初始化语义层 + 在线问数试运行台（Query Playground）**：①在 PG 创建隔离 `oa_center` Schema（4 张核心 OA 表：`oa_departments_view`/`oa_attendance_records`/`oa_expense_claims`/`oa_employees` 含高敏列 `base_salary`/`id_card_no`/`bank_account`）与只读角色 `oa_readonly`（`search_path=oa_center`、无 `public` 权限），`scanPostgres` 改用 `current_schema()`；②新增 `POST /external-data-sources/seed-demo` 与 `POST /external-data-sources/playground` 接口；③升级 `ExternalDataSources.vue` 为「数据中台 · 业务数据源与语义字典」（4 张概览指标卡 + 一键装载按钮 + 在线问数试运行抽屉） | 一键装载后只扫出 4 张 OA 表；Playground 正常问数返回结构化表格+来源+SQL指纹，问 `base_salary` 触发 A24 拦截 | A21, A24, A25 | 2 |
| 125 | ⬜ **打通默认「智能推理」对话问数全链路 + 问数结果自动推入右侧画布表格视图 + A41 白名单安全兼容**：①`ExternalDBQueryOutput` 透出 `Columns`/`Rows` 并在 `RunQuery` 增加平台账号/敏感词前置守卫；②将 `query_external_db` 装配进 `builtin-smart-reasoning` 的 `allowed_tools`；③前端 `useChatStreamHandler.ts` 监听 `query_external_db` 自动推入右侧 `CanvasPanel.vue` 渲染结构化数据透视表、来源徽标、SQL 指纹与一键导出 UTF-8 BOM CSV | 点击首页第 4 张场景卡「📊 查询 OA 审批与考勤数据」→ 右侧画布自动弹出 OA 数据表并可导出 CSV；`attack-suite` 12/12（含 `EXT-01/02`）全绿 | A25 | 2 |

（43 个任务，超过 40，但本阶段已按批次拆分 spec，不再细化。）

## 依赖顺序

```
31 → 32 → 33 → 34 → 35
                ↓
36 → 37 → 38 → 39 → 40
                     ↓
                41 → 42 → 43
```

关键路径：31（迁移）→ 32（连接）→ 38（SQL 检查）→ 39（执行器）→ 40（工具）。
**任务 38 与 39 是安全核心**，必须先有完整恶意样本测试再往下走。

## 外部条件（阻塞真实联调）

| 条件 | 影响 | 缺失时怎么办 |
|---|---|---|
| 客户 OA 只读账号 | 任务 33/40 无法真实验证 | 用本地 Docker MySQL + 只读账号模拟 |
| OA 库网络可达 | 同上 | 同上 |
| 允许访问的表清单 | 任务 37 的白名单要人工定 | 先用模拟库的表 |
| IM 推送凭据 | 任务 43 无法验证 | 打桩验证逻辑，推送标「待联调」 |

## 与阶段1 的接口

- 复用 `interfaces.AuditLogService`（新增事件类型）
- 复用 `policy.Offered` / `FilterByTiers`：`query_external_db` 标 read 级，
  只读场景下仍可用（查询本身不改数据）
- 复用 `types.CallerFromContext` 取 tenant/user：**所有查询按 tenant 隔离**
- 复用 IM sender（任务 43）

| 124 | ✅ 已交付（2026-11-21）**数据中台全链路**：迁移 000160/000161 供给 oa_center 只读角色与 4 张 OA 演练表（含 3 个高敏列）；`scanPostgres` 改 `current_schema()`；新增 `POST /external-data-sources/seed-demo`（幂等装载：只读认证→启用→扫描→语义层）与 `/playground`（端到端问数返回 columns/rows/命中表/SQL 指纹）；前端升级为「数据中台」（4 指标卡 + 一键装载 + 问数抽屉）。实机：白名单 4 表/34 业务字段/3 敏感列，正对照命中 oa_attendance_records，负对照索要 base_salary 被拒 | A21, A24, A25 | 1 |
| 125 | ✅ 已交付（2026-11-21）**对话问数打通**：结果透出 Columns/Rows；RunQuery 前置守卫拦截平台凭据/系统表类提问（NOT_ANSWERABLE 补 deny 审计）；`query_external_db` 加入 builtin-smart-reasoning；attack-suite 判定器排除被拒调用（outcome≠success）；前端问数结果自动推画布透视表并可导出 UTF-8 BOM CSV。attack-suite 12/12 保持全绿 | A25, A69 | 1 |
| 134 | ✅ 已交付（2026-11-21）**金蝶/用友口径 ERP 只读数据中台演练库一键装载 + 多源消歧**：`erp_center` 隔离 Schema + `erp_readonly` 只读角色 + 4 张 ERP 业务表（A24 高敏列 `unit_cost_yuan`/`contract_discount_rate` 屏蔽）；新增 `POST /tenants/:id/external-data-sources/seed-erp-demo`；`resolveDataSource` 支持按名称匹配与多源表清单提示；前端增加一键装载 ERP 按钮与 Playground 数据源选择器 | `TestSeedERP*` 单测、`TestRunQueryRequiresExplicitDatasourceWhenAmbiguous`、浏览器实测装载与正负问数 | A21, A24, A25 | 1 |
