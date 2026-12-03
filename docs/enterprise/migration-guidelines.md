# 数据库迁移工程规范（#28 / #30 / #36）

> 适用目录：`migrations/versioned/`（PostgreSQL 主库，当前最新 `000181`）与 `migrations/sqlite/`（SQLite Lite/桌面与单测，当前最新 `000086`）。

## 1. 大表索引必须使用 `CREATE INDEX CONCURRENTLY`（#28）

在可能超过 **10 万行**的核心表（`chunks`、`messages`、`llm_usage`、`audit_logs`、`knowledges`、`embeddings`、`auth_tokens`）上新增索引时：

1. 必须使用 `CREATE INDEX CONCURRENTLY IF NOT EXISTS ...`，避免 `ACCESS EXCLUSIVE` / 写锁阻塞线上读写；
2. 因为 PostgreSQL 禁止在事务块内执行 `CONCURRENTLY`，若同一变更同时需要 `ALTER TABLE ADD CONSTRAINT`（如基于该索引建唯一约束），**必须拆分为两条迁移**：
   - 第一条迁移仅执行 `CREATE UNIQUE INDEX CONCURRENTLY ...`（无外层 `BEGIN/COMMIT`）；
   - 第二条迁移执行 `ALTER TABLE ... ADD CONSTRAINT ... USING INDEX ...`。
3. 已有已发布迁移严禁事后改写（生产库已跑过），本规则约束所有后续新增迁移。

## 2. 版本号连续性与历史断档 `000139–000141` 说明（#30）

- `migrations/versioned/` 中存在历史遗留断档：**`000139`、`000140`、`000141`**（`000138` 后直接跳至 `000142`）。
- **明确不回填占位文件**：生产与开发主库 `schema_migrations.version` 均已推进至 `181+`，`golang-migrate` 仅执行高于当前版本的迁移，事后往 `181` 之前插入 `000139–000141` 既不会在存量库执行，又易干扰版本排查。特此在文档登记 `000139–000141` 为**永久保留号段**，后续新迁移一律从最大版本号 `+1` 顺延。

## 3. 不可逆数据清洗迁移纪律（#36）

- 凡包含 `DELETE` / `DROP COLUMN` / 不可逆数据改写的 `up.sql`（例如 `migrations/versioned/000170_feedback_unique_user_message.up.sql` 清洗 `message_feedback` 重复行），必须在文件顶部注明 `-- ⚠️ IRREVERSIBLE:` 警示头，说明不可逆影响范围与上线前备份要求；
- 对应的 `down.sql` 需诚实标注仅回退结构（如 `DROP INDEX`），不伪造数据恢复。

## 4. 双库成对迁移与枚举约束纪律（#37）

- 任何业务表/列变更均须成对提供 PG 与 SQLite 迁移并更新 `internal/database/migration_sqlite_versioned_schema_test.go` 的 `expectedSQLiteMigrationVersion`（PG 专属约束如 `000181_enum_check_constraints` 无需改动 SQLite 版本）；
- 新增 `CHECK` 约束前必须核对 `internal/types/` 与全部 `service`/`repository` 写入路径的完整枚举集合，并在 `up.sql` 中先做存量异常值归一化与幂等 `IF NOT EXISTS` 保护。
