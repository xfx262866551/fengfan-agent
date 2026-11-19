# design：评测中台（阶段 2b）

状态：草稿　档位：C　对应 requirements：[requirements.md](requirements.md)

## 1 现状核实（动手前必须成立的四个事实）

| # | 事实 | 怎么核实的 | 结论 |
|:-- |:--- |:--- |:--- |
| S1 | 黄金集跑批能跑通 | `cmd/eval-runner/main.go` 存在，注释写明判定规则（引用 100% 可溯源 + 期望库命中 + 关键短语命中）与退出码约定 | ✅ 有可复用的判定内核 |
| S2 | 黄金集只有 8 题 | `grep -c "^- question:" 黄金集-阶段1.yaml` = 8 | ✅ 需扩容，且 PRD 7.2-27 早定了 ≥20 |
| S3 | 结果只写 JSON、不落库 | `eval-runner` 通过 `-out report.json` 输出；`internal/types/` 下无评测运行相关类型 | ✅ 需新建表 |
| S4 | 没有评测相关前端页面 | `frontend/src/views/` 下无 eval 相关目录 | ✅ 需新建页面 |

## 2 方案决策

### D1 数据怎么存：新建两张表，不塞进审计表

| 方案 | 说明 | 取舍 |
|:--- |:--- |:--- |
| **A. 新建 `eval_runs` + `eval_case_results`**（选） | 运行与逐题结果分开，查询灵活 | 结构清晰；一次 20 题 = 1 行 + 20 行，量小 |
| B. 塞进 `audit_logs` | 复用现成表 | ❌ 审计是"谁做了什么"，评测是"系统表现如何"，混在一起会让审计查询变慢且语义混乱 |
| C. 只留最新一份 JSON 覆盖写 | 最省事 | ❌ 就是现状，正是要解决的问题 |

**选 A。** 表结构见 D2。

### D2 表结构

```sql
-- 一次跑批 = 一行
eval_runs (
  id             BIGSERIAL PRIMARY KEY,
  started_at     TIMESTAMPTZ NOT NULL,
  finished_at    TIMESTAMPTZ,              -- NULL = 进行中
  status         VARCHAR(16) NOT NULL,     -- running | completed | failed
  trigger_kind   VARCHAR(16) NOT NULL,     -- manual | cli
  triggered_by   VARCHAR(64),              -- 用户 ID（CLI 为 'cli'）
  total_cases    INT NOT NULL,
  passed_cases   INT,
  failed_cases   INT,
  duration_ms    BIGINT,
  error_message  TEXT,                      -- status=failed 时填
  created_at     TIMESTAMPTZ NOT NULL,
  deleted_at     TIMESTAMPTZ
);

-- 一题 = 一行
eval_case_results (
  id             BIGSERIAL PRIMARY KEY,
  run_id         BIGINT NOT NULL REFERENCES eval_runs(id),
  case_index     INT NOT NULL,              -- YAML 里的顺序
  question       TEXT NOT NULL,             -- 题目本身（不含答案）
  passed         BOOLEAN NOT NULL,
  failure_reason VARCHAR(32),               -- no_citation | wrong_kb | phrase_miss | unexpected_answer | error
  expected_kb_ids  TEXT,                    -- JSON 数组
  actual_kb_ids    TEXT,                    -- JSON 数组
  duration_ms    BIGINT,
  created_at     TIMESTAMPTZ NOT NULL
);
```

**注意**：`eval_case_results` **没有** 答案文本、模型输出、引用片段这些字段。这是故意的（R2.3）——沿用项目"审计只记元数据"的纪律，避免把公司文档内容复制进评测表。

### D3 代码放哪：抽内核 + 两个入口

```
internal/application/service/eval_runner.go     ← 新增：跑批内核（判定逻辑从 cmd 搬来）
internal/application/service/eval_service.go    ← 新增：读写 run/case 两张表 + 对比
internal/application/repository/eval_run.go     ← 新增：数据访问
internal/types/eval.go                          ← 新增：类型定义
cmd/eval-runner/main.go                         ← 改：只做参数解析 + 调内核（判定逻辑移走）
internal/handler/eval.go                        ← 新增：HTTP 接口
frontend/src/views/settings/EvalPanel.vue       ← 新增：页面
```

**为什么把判定逻辑从 `cmd/` 搬到 `service/`**：
R5.3 要求网页与 CLI 同一份逻辑。如果留在 `cmd/`，网页要么调 CLI（进程内起子进程，脏）要么复制一遍（口径分叉）。搬到 `service/` 后两边都调它，判定规则只有一处。

### D4 对比怎么算：按题目文本对齐，不按索引

对比"这次 vs 上次"时，**用问题的文本做 key**，不用 `case_index`。

理由：黄金集加题/删题/调顺序是常事。用索引对齐会导致"第 5 题上次是 A 这次是 B"，对比结果全错。用问题文本对齐，能正确识别"这道题上次过了这次没过"。

**边界**：如果一道题被**改写**（文本变了），会被当成"旧题消失 + 新题出现"，不是"这道题退步了"。这是可接受的——改写题目本就该重新判断。

### D5 并发控制：数据库层唯一约束，不用内存锁

同一时刻只允许一次跑批（R5.3 的隐含要求）。

| 方案 | 取舍 |
|:--- |:--- |
| **A. 插入前查 `status='running'` 是否存在，配合唯一部分索引**（选） | 多进程（CLI + 服务）同时跑也拦得住 |
| B. 进程内 mutex | ❌ CLI 和服务是两个进程，内存锁管不到 |

具体：部分唯一索引 `UNIQUE (status) WHERE status = 'running'` ——不过 PostgreSQL 部分唯一索引不能这样表达"至多一行"，应改为**在 `eval_runs` 上加 `is_running` 生成列的近似方案**，或更简单：**应用层事务内 `SELECT ... FOR UPDATE` 查 running 行 + 插入**。

**定案**：用后者（事务 + `FOR UPDATE`），不引入生成列。理由：跑批是低频运维动作，性能不是问题，事务方案最容易看懂。

### D6 保留 50 次：定时清理，不靠触发器

R2.4 要求保留最近 50 次。

做法：每次**成功完成**跑批后，同步删掉超出 50 的最旧记录（软删 `deleted_at`）。不引入定时任务，不写数据库触发器——一次跑批多一条 DELETE 语句，代价可忽略。

## 3 接口设计

| 方法 | 路径 | 用途 | 权限 |
|:--- |:--- |:--- |:--- |
| POST | `/api/v1/eval/runs` | 触发一次跑批（异步，立即返回 run_id） | 公司管理员 |
| GET | `/api/v1/eval/runs?limit=20` | 历史列表 | 公司管理员 |
| GET | `/api/v1/eval/runs/:id` | 某次详情（含逐题结果） | 公司管理员 |
| GET | `/api/v1/eval/runs/:id/compare` | 与上一次的对比 | 公司管理员 |
| GET | `/api/v1/eval/status` | 当前是否有 running | 公司管理员 |

**异步而非同步**：20 题可能跑几分钟，同步会超时。POST 立即返回 `run_id`，前端轮询 `status` 或 `runs/:id`。

**开关**：`enterprise.eval_console=false` 时这五个接口一律 404（不是 403——不暴露存在性）。

## 4 前端设计要点

- 一个页面（`EvalPanel.vue`），三块：顶部"跑一次"按钮 + 状态区；中部历史列表；点某次展开逐题结果。
- 对比区在详情里，"由绿转红"用红色置顶。
- **不做图表**。历史列表用表格，通过数/总数用文本（如 `18/20`）。
- 轮询：有 running 时每 3 秒查一次 `status`，完成后停止。不用 WebSocket（低频场景不值得）。

## 5 迁移

三套同步（项目纪律）：

| 文件 | 内容 |
|:--- |:--- |
| `internal/database/migrations/versioned/000NNN_*.up.sql` | 建两张表 + 索引 |
| `internal/database/migrations/sqlite/000NNN_*.up.sql` | 同上（SQLite 语法） |
| `internal/database/migrations/mysql/000NNN_*.up.sql` | 同上（MySQL 语法） |

**迁移号必须连号**（历史上撞过号，见任务 41 的教训）。动手前先 `ls` 三套目录确认下一个可用号。

## 6 风险

| 风险 | 应对 |
|:--- |:--- |
| 把判定逻辑搬到 service 时改了行为 | 搬完跑一次 CLI，结果必须与搬家前**完全一致**（同题同结果）；不一致就是搬错了 |
| 20 题跑批超时 | 先在 8 题上测总耗时，按单题耗时估 20 题；超 5 分钟就加并发 |
| 表结构预留不足，后面要加字段 | 本阶段只做 requirements 列的字段，不预设"将来可能要"。加字段是独立迁移，成本低 |
| 评测页被误当成"质量看板" | 页面顶部写一句说明：「本页测的是检索链路能否命中，不代表产品整体质量」 |
