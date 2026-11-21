# migrations/mysql —— 已归档清理（主库仅支持 PostgreSQL 与 SQLite）

> **状态（任务 140 / 2026-11-22 生产部署审计 #16）**：本目录下历史遗留且从未接线的 19 个 `.sql` 文件已清理归档。

## 为什么清理

1. **WeKnora / 风帆主数据库仅支持 PostgreSQL 与 SQLite**：
   `internal/container/container.go` 的 `initDatabase()` 中，`DB_DRIVER` 仅支持：
   - `postgres` → `migrations/versioned/`（生产主库，含 pgvector 与 ParadeDB BM25 全文检索）
   - `sqlite` → `migrations/sqlite/`（桌面 Lite 模式，含 FTS5）

   配置 `DB_DRIVER=mysql` 会在启动期直接返回 `unsupported database driver`。

2. **避免维护误导与静态审计噪音**：
   原先保留的 `00-init-db.sql`（仅 10 张早期表）与零散的 `000060..000068` 脚本既无 `000001..000059` 基础表迁移，也无任何 Go 代码、测试或构建脚本引用。清理后后续新增表结构变更只需维护 `migrations/versioned/`（PostgreSQL）与 `migrations/sqlite/`（SQLite）。

3. **与数据中台外部数据源（`query_external_db`）的区别**：
   本目录仅针对**平台自身主库**。企业数据中台的外源只读直连（`internal/application/service/external_datasource_connector.go`）完整支持直连客户侧的 **MySQL**、**PostgreSQL** 与 **SQL Server（金蝶 K/3 Cloud 等）** 业务只读库，无需也不使用本目录迁移脚本。
