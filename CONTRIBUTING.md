# 参与贡献 / Contributing to Fengfan

感谢你关注 **风帆企业智能助手平台（Fengfan Enterprise Agent Platform）**！无论是修复 Bug、完善文档、新增工作流节点/MCP 工具、改进 3D 数字办公室体验还是补充测试用例，都非常欢迎提交 Issue 或 Pull Request。

---

## 1. 开发环境准备

- **Go**: `1.26+`（需开启 `CGO_ENABLED=1` 以编译 `sqlite_fts5`）
- **Node.js**: `20+`（推荐使用 `npm ci` 锁定依赖）
- **Python**: `3.10+`（用于运行质量门禁脚本 `scripts/verify-enterprise.py` 及 `docreader` / `services/eval-ragas`）
- **基础中间件**: PostgreSQL 16+（ParadeDB `pgvector + BM25`）与 Redis 7+（可直接用 `docker compose up -d postgres redis` 拉起）

```bash
# 1. Fork 仓库并克隆到本地
git clone https://github.com/<your-username>/fengfan-agent.git
cd fengfan-agent

# 2. 复制并配置环境变量（务必填写强口令 JWT_SECRET 与 32 字节 SYSTEM_AES_KEY）
cp .env.example .env

# 3. 安装前端依赖并构建
cd frontend && npm ci && npm run build && cd ..

# 4. 本地启动后端服务（自动执行数据库迁移）
AUTO_MIGRATE=true SERVER_PORT=18080 go run -tags "sqlite_fts5" ./cmd/server
```

---

## 2. 提交前质量门禁

在提交 PR 之前，请确保通过仓库内置的企业级质量与安全门禁：

```bash
# 快速检查（前端类型 / i18n 键一致性 / 前端单测 / 部署契约等）
python scripts/verify-enterprise.py --fast --skip-go

# 完整门禁（含 Go 双模式编译 sqlite_fts5 + desktop 与竞态单测）
python scripts/verify-enterprise.py
```

你也可以启用仓库自带的 Git Hooks：

```bash
git config core.hooksPath .githooks
```

---

## 3. 代码与提交规范

- **分支命名**：推荐使用 `feat/<topic>`、`fix/<topic>`、`docs/<topic>`、`chore/<topic>`。
- **Commit Message**：遵循 Conventional Commits，例如：
  - `feat(workflow): add retry backoff option for HTTP node`
  - `fix(auth): handle OIDC callback state expiry cleanly`
  - `docs(readme): clarify GHCR image registry override`
- **数据库迁移**：所有 schema 变更必须成对提供 PostgreSQL（`migrations/versioned/`）与 SQLite（`migrations/sqlite/`）迁移脚本，详见 [migration-guidelines.md](./docs/enterprise/migration-guidelines.md)。
- **安全与隐私底线**：
  - 严禁提交真实密钥、个人邮箱、内网 IP 或本机绝对路径；
  - 涉及跨租户、审批流、外部 HTTP/DB 调用或沙箱执行的改动，必须附带权限隔离与负向安全测试用例。

---

## 4. 漏洞披露

如发现安全漏洞，请勿直接公开提交 Issue，请参阅 [SECURITY.md](./SECURITY.md) 通过私密渠道反馈。
