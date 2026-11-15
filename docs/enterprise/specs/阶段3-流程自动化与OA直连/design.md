# 阶段3 设计：流程自动化与 OA 只读直连

> 配套 `requirements.md`。C 档 spec。
> 上级方法论：只读调研 → 报四行 → 定档 → 写 spec → 停等确认 → 执行 → 复核。

## 1 架构定位

模块化单体内部新增一个**外部数据源子系统**，与既有 `internal/datasource/connector/`
平级但语义不同：

| | 既有 connector（SaaS） | 本阶段 externaldb |
|---|---|---|
| 取数方式 | 调 SaaS API，拉文档进知识库 | 直连 SQL，**按需查询** |
| 数据落库 | 落 knowledge/chunk | **不落库**，只用当次结果回答问题 |
| 风险面 | 第三方 API 限流 | 客户生产库 + SQL 注入 + 敏感数据 |

**刻意不落库**：OA 数据每天变，落到本地只会产生陈旧副本和一份新的泄露面。
每次问题实时查、查完即弃。

## 2 复用清单（不造轮子）

| 需要 | 复用什么 | 位置 |
|---|---|---|
| MySQL 驱动 | `go-sql-driver/mysql` v1.10.0 | 已在 go.mod |
| SSRF 防护 | `utils.SSRFSafeDialContext` + `RegisterMySQLSSRFDialer` | `internal/utils/mysql_ssrf.go`（上游已有） |
| 凭据加密 | `utils/crypto.go`（AES-256） | 上游已有；沿用 `SYSTEM_AES_KEY` |
| 连接配置模型 | 参照 `types.ConnectionConfig` 的 Value/Scan 模式 | `internal/types/vectorstore.go` |
| 审计 | 阶段1 的 `AuditLogService` + 新增事件类型 | `internal/types/audit_log.go` |
| 定时任务 | 上游 `datasource.Scheduler`（cron + 去重 + 恢复） | `internal/application/datasource/` |
| 推送渠道 | 阶段1 的 IM 身份桥 + 各渠道 sender | `internal/im/` |

**新引入的唯一依赖**：SQL Server 驱动（若客户需要）。MySQL/PG 已有或可复用。

## 3 关键设计决策

### D1 SQL 安全：三层防御，不引入重型 AST 解析器

备选方案与取舍：

| 方案 | 优点 | 缺点 | 结论 |
|---|---|---|---|
| 引 `vitess sqlparser` | AST 级精确 | 只支持 MySQL 方言；重量级；解析失败即拒绝会误伤 | 否 |
| 引 `pg_query_go` | PG 官方 parser | 只覆盖 PG；CGO 依赖（已有 CGO，但增加构建复杂度） | 否 |
| 三种 DB 各引一个 | 最精确 | 三倍维护 + 依赖膨胀 | 否 |
| **词法级保守白名单 + 数据库只读账号** | 零新依赖；误报即拒绝（fail-safe） | 极端 SQL 可能被误拒 | **采用** |

三层：
1. **第一层（生成约束）**：prompt 只允许 SELECT；生成后剥离代码块/解释文字
2. **第二层（静态检查）**：见 §3.1，词法级保守规则，任何可疑即拒绝
3. **第三层（数据库）**：只读账号是**最终防线**——即使前两层都被绕过，写语句在库侧失败

关键论点：**第二层不必完美**，因为第三层兜底。反过来，如果只有第二层而账号可写，
那就是拿正则对抗 SQL 注入——必然失败。所以 R4.1 的「只读账号校验」是 P0 而非 P1。

#### 3.1 静态检查规则（保守，命中即拒）

```
1. 去掉首尾空白后必须以 SELECT 或 WITH 开头
2. 长度上限 8KB
3. 禁止出现（大小写不敏感，词边界匹配）：
   INSERT UPDATE DELETE DROP ALTER TRUNCATE CREATE REPLACE MERGE
   GRANT REVOKE CALL EXEC EXECUTE DO HANDLER LOAD OUTFILE DUMPFILE
   INTO OUTFILE INTO DUMPFILE FOR UPDATE LOCK
   xp_cmdshell sp_executesql OPENROWSET OPENQUERY
4. 禁止多语句：去掉字符串字面量与标识符引用后，不允许出现 ';'
   （唯一例外：末尾单个 ';'）
5. 禁止注释：-- / # / /* */ 一律拒绝（注释是最常见的绕过手段）
6. 禁止 UNION（客户场景不需要；UNION 是注入常用手段）
7. 表名白名单：正则提取 FROM/JOIN 后的标识符，必须在管理员标注的白名单内
8. 敏感列：提取到的标识符不得命中敏感列集合
9. 强制 LIMIT：无 LIMIT 则追加；有 LIMIT 且大于上限则改写为上限
```

第 4/5 条要正确处理字符串字面量（`'a;b'` 里的分号不是语句分隔符），
用一个小状态机而不是正则。

### D2 凭据存储

```go
type ExternalDBConfig struct {
    Driver   string // mysql | postgres | sqlserver
    Host     string
    Port     int
    Database string
    Username string
    // 密码只以密文形态存在；读取时解密，不写日志、不回显
    PasswordCipher string
    // TLS 参数（按驱动不同）
    TLSMode string
}
```

- 加密用 `utils` 既有 AES-256（`SYSTEM_AES_KEY`）；与阶段1 的 SYSTEM_AES_KEY 共用
- `Value()/Scan()` 实现 `driver.Valuer`/`sql.Scanner`，仿 `ConnectionConfig`
- **接口永不回显密码**：GET 返回 `"password": "***"`（已设置时）
- 日志脱敏：复用 `utils/log_sanitize.go`

### D3 Schema 探测与白名单

探测（`ScanSchema`）：
- MySQL：`information_schema.tables/columns`（含 `COLUMN_COMMENT`）
- PG：`information_schema` + `pg_description`（含注释）
- SQL Server：`INFORMATION_SCHEMA` + `sys.extended_properties`

落库（新表 `external_db_tables` / `external_db_columns`）：
- 默认 `enabled=false`：**探测到的表默认不可问**，管理员显式打勾
- `sensitive=true` 的列：不进 prompt、生成的 SQL 里出现即拒
- `business_name`：管理员填的业务名，注入 prompt 提升准确率

### D4 查询执行

```go
type ExternalDBQuery struct {
    Driver     string
    DataSourceID string
    SQL        string        // 已通过静态检查
    MaxRows    int           // 默认 200
    Timeout    time.Duration // 默认 15s
}
```

- `context.WithTimeout` 传到底层 driver（三种驱动都支持）
- `db.SetMaxOpenConns(2)` 每数据源：防止一个数据源吃满连接
- 结果集读取时计数，超 `MaxRows` 立即停止并标记 `truncated`
- 结果转成 `[]map[string]any`，再序列化成紧凑表格给模型（省 token）

### D5 与 Agent 集成

新增只读工具 `query_external_db`（tier=read）：
- 入参：`question`（自然语言）+ 可选 `datasource_id`
- 内部：NL2SQL（用小模型或主模型）→ 静态检查 → 执行 → 结果格式化
- 返回：`{answer_data, source: {db, tables, sql_digest}, truncated}`

**为什么是工具而不是新端点**：复用既有 agent 的权限、审计、只读分级（阶段1 的
`policy.Offered` + `FilterByTiers` 已覆盖）；且用户可以在一次对话里先问知识库
再问 OA，由 agent 自己决定调用顺序。

`sql_digest` 而非完整 SQL：完整 SQL 可能含字面量（如身份证号做等值查询），
摘要 = 表名列表 + 操作类型 + SHA-256 前 12 位。

### D6 流程自动化（R5）

复用上游 `datasource.Scheduler`：
- 每个自动化任务 = `{cron, question, datasource_id, 推送目标, 阈值条件}`
- 执行结果落 `automation_runs`（新表），含 SQL 摘要、行数、耗时、成败
- 阈值满足才推送（避免每天刷屏）
- 审计：沿用 `AuditActionToolInvoked` + 新增 `automation.run`

## 4 数据模型

```sql
-- 外部数据源（凭据密文）
CREATE TABLE external_data_sources (
    id            VARCHAR(36) PRIMARY KEY,
    tenant_id     BIGINT NOT NULL,
    name          VARCHAR(128) NOT NULL,
    driver        VARCHAR(16) NOT NULL,      -- mysql | postgres | sqlserver
    host          VARCHAR(255) NOT NULL,
    port          INT NOT NULL,
    database_name VARCHAR(128) NOT NULL,
    username      VARCHAR(128) NOT NULL,
    password_cipher TEXT NOT NULL,
    tls_mode      VARCHAR(32) NOT NULL DEFAULT '',
    -- 探测结果
    schema_scanned_at TIMESTAMPTZ,
    -- 状态
    enabled       BOOLEAN NOT NULL DEFAULT false,
    last_test_at  TIMESTAMPTZ,
    last_test_ok  BOOLEAN,
    last_test_error TEXT NOT NULL DEFAULT '',
    created_at, updated_at, deleted_at
);

-- 表级白名单
CREATE TABLE external_db_tables (
    id            VARCHAR(36) PRIMARY KEY,
    tenant_id     BIGINT NOT NULL,
    data_source_id VARCHAR(36) NOT NULL,
    table_name    VARCHAR(255) NOT NULL,
    table_comment TEXT NOT NULL DEFAULT '',
    enabled       BOOLEAN NOT NULL DEFAULT false,   -- 默认不可问
    UNIQUE (data_source_id, table_name)
);

-- 列级白名单 + 业务名 + 敏感标记
CREATE TABLE external_db_columns (
    id            VARCHAR(36) PRIMARY KEY,
    tenant_id     BIGINT NOT NULL,
    data_source_id VARCHAR(36) NOT NULL,
    table_name    VARCHAR(255) NOT NULL,
    column_name   VARCHAR(255) NOT NULL,
    data_type     VARCHAR(64) NOT NULL,
    column_comment TEXT NOT NULL DEFAULT '',
    business_name VARCHAR(128) NOT NULL DEFAULT '',
    sensitive     BOOLEAN NOT NULL DEFAULT false,
    UNIQUE (data_source_id, table_name, column_name)
);

-- 自动化任务与执行历史
CREATE TABLE automation_tasks (...);   -- 阶段 R5
CREATE TABLE automation_runs (...);
```

迁移编号：接在 000146 之后（**先 `ls migrations/versioned` 确认最大号，避免重号**）。

## 5 安全设计汇总

| 威胁 | 防线 |
|---|---|
| SQL 注入 | 三层（生成约束 / 静态检查 / 只读账号） |
| SSRF（配数据源探测内网） | `SSRFSafeDialContext` + host 白名单 + 禁内网段 |
| 凭据泄露 | AES-256 密文 + 不回显 + 日志脱敏 |
| 敏感列外泄 | 列白名单 + 敏感标记 + 生成 SQL 校验 |
| 拖垮生产库 | 只读账号 + LIMIT + 超时 + 每源连接上限 + 并发上限 |
| 越权（跨租户） | 所有查询按 `tenant_id` 过滤（沿用阶段1 纪律） |
| 审计缺失 | 每次查询/每次自动化执行落审计（元数据） |

## 6 验收映射

见 `requirements.md` §5 的 A21–A27；`tasks.md` 每个任务标注它覆盖哪个 A。

## 7 外部条件（阻塞真实联调）

- 客户 OA 只读账号 + 允许访问的表清单
- 网络可达（防火墙策略）
- 若客户用 SQL Server：确认版本与 TDS 协议兼容

缺失时用本地 Docker MySQL/PG 做模拟验证（可完成 A21–A26 的大部分，
但 A27 的推送需要 IM 环境）。
