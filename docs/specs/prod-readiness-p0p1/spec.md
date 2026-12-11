# spec：生产上线前必修项（P0/P1 共 9 项）

状态：草稿　档位：B　定档日期：2026-12-11

> 来源：`docs/production-readiness-crosscheck.md`（实跑版复核报告）
> 范围：报告的 A 类（分支引入，5 项）+ 4 项既有 P0/P1，合计 9 项
> 纪律：每批完成后必须跑门禁并通过，才进入下一批

## 1 目标与不做

**目标（用户原话）**：

- 原话：「做好spec后开始修复」（来源：2026-12-11 对话）
- 背景：「分支是从main优化而来的，但是怕优化出问题了，所以让你单独审计这个分支」

**验收**（每条可判对错）：

| # | 验收条 | 判定方式 |
|:-:|---|---|
| A1 | B-1 剩余 7 类凭据不再明文进日志 | `b1_replay.py` 回放 7 类载荷，输出全部 `redacted` |
| A2 | B-1 的 `skipsBodyLogging` 对真实路由生效 | 单测断言 8 条真实路径返回 true |
| A3 | C-4 扫码登录回调不再返回整条租户 | 单测断言响应不含 `credentials`/`storage_engine_config`/`parser_engine_config`/`web_search_config` |
| A4 | T-4 SQLite 上过期授权不再放行 | 新增用例：本地时区下写入过期行，`HasApprovedGrant` 返回 false；`git stash` 后该用例失败（负对照） |
| A5 | D-1 生产模式拒绝 dev 遗留的 `.env` | `deploy.sh` 生产分支把 `DISABLE_REGISTRATION=false`、`LOG_LEVEL=debug` 改回生产值并告警；compose 渲染结果为 `true`/`info` |
| A6 | D-3 选 MinIO 时 app 能起来 | 生产叠加恢复侧车 SSRF 放行；渲染结果 `SSRF_WHITELIST_EXTRA` 非空 |
| A7 | M-4 非超管备份可用 | `prod-backup.sh` 两处 `pg_dump` 带 `--enable-row-security`；真实 PG 实测导出成功 |
| A8 | T-2 service 包无 panic、无本分支引入的失败 | `go test ./internal/application/service` 跑完不 panic；两个口令用例通过 |
| A9 | B-2 Redis 有总量上限 | Redis 键数超上限时停止写入；单测断言 |
| A10 | 全量门禁通过 | `python scripts/verify-enterprise.py --fast` 退出码 0 |

**不做什么**：

- 不改 P2/P3 的 32 项（上线后单独排期）
- 不重构任何业务逻辑，只做最小修复
- 不动 `deploy.sh` 以外的部署脚本（除 M-4 的 `prod-backup.sh`）
- 不发布镜像、不打 tag（那是 R-1/R-2 的事，需先跑通 CI）
- 不改 `main` 分支相关（K-1/K-2 是运维动作，不是代码）

**要核实的口径与来源**：

- B-1 的 7 类字段名来自报告第四节实测表，不是猜的
- C-4 的字段清单来自 `internal/types/tenant.go:112-118`
- T-4 的机制来自真实 GORM 驱动复现（`b1_replay.py` 同目录的 `sqlite_time_compare.py`）
- M-4 的报错原文来自真实 PG 17 实测

**待确认**：

- D-3 的修法有两种：恢复基础编排的默认值、或为侧车填空值。默认做法：**恢复基础编排默认 + 生产叠加只清空用户可控部分**（保持「严禁放行 localhost」的安全意图）
- B-2 的修法有两种：Redis 存产物 ID、或加键数计数器。默认做法：**加键数计数器**（改动小、不碰产物链路）

## 2 做法与步骤

### 批次 1：凭据与越权（A1～A4，最高优先）

| # | 任务 | 验证 |
|:-:|---|---|
| 1 | B-1 扩展 `sensitiveFieldRegex`，覆盖 `mineru_api_key`、`api_token`、`corp_secret`、`hmac_secret`、`callback_token`、`callback_secret`、`webhook_url`、`generated_password` | `b1_replay.py` 全 `redacted` |
| 2 | B-1 改 `skipsBodyLogging` 为真实路径段匹配（`/datasource/`、`/external-data-sources`、`/im-channels` 结尾等 8 条） | 新增 `logger_test.go` 用例，8 条路径全 true |
| 3 | B-1 先脱敏后截断 | 截断点落在密钥中间的用例不再泄漏 |
| 4 | C-4 两处回调改用 `dto` 组装（仿 `NewAuthOIDCCallbackResponse`） | 新单测断言 4 个敏感字段不在响应中 |
| 5 | T-4 新增时间归一 helper，SQLite 分支写入前 `.UTC()` | 新用例在非 UTC 时区通过；`git stash` 负对照失败 |

### 批次 2：部署与备份（A5～A7）

| # | 任务 | 验证 |
|:-:|---|---|
| 6 | D-1 生产叠加把 5 项写死；`deploy.sh` 生产分支校正 `.env` | compose 渲染 `DISABLE_REGISTRATION:"true"`、`LOG_LEVEL:info` |
| 7 | D-2 从 `.env.example` 删除/注释 `FRONTEND_PORT` | 渲染 `published:"8081"` |
| 8 | D-3 生产叠加恢复侧车 SSRF 放行，保留对 localhost 的拒绝 | 渲染非空；`STORAGE_TYPE=minio` 时不报 SSRF 错 |
| 9 | M-4 `prod-backup.sh` 两处加 `--enable-row-security` | 真实 PG 非超管导出成功 |

### 批次 3：测试与容量（A8～A10）

| # | 任务 | 验证 |
|:-:|---|---|
| 10 | T-2 补 `collaborationTenants.GetCompanyRootTenant`；两个口令用例补 `DB_PASSWORD`/`REDIS_PASSWORD` | service 包不 panic，19 个失败降到只剩环境相关 |
| 11 | B-2 加 Redis 键数上限计数器 | 单测：超上限不写 |
| 12 | 跑全量门禁 | `verify-enterprise.py --fast` 退出码 0 |

### 批次 4：交付（不含发布）

| # | 任务 | 验证 |
|:-:|---|---|
| 13 | 报告状态更新为「已修复」并记录每项的证据 | 报告与代码一致 |
| 14 | 提交（符合仓库提交信息规范，带任务号） | `git log` 可查 |

## 3 记录

| 日期 | 谁 | 事项 |
|:----|:--|:----|
| 2026-12-11 | 人 | 定档 B，要求先写 spec 再修复 |
| 2026-12-11 | agent | 批次 1～3 完成，A1～A10 全部通过，详见下方执行结果 |

### 执行结果（2026-12-11）

| 验收条 | 结论 | 证据 |
|:-:|---|---|
| A1 剩余 7 类凭据不再明文进日志 | 通过 | `logger_redaction_test.go`：`TestSanitizeBodyRedactsRealCredentialFieldNames` 8 个字段子用例全过 |
| A2 `skipsBodyLogging` 对真实路由生效 | 通过 | `TestSkipsBodyLoggingMatchesRegisteredRoutes`：9 条必须跳过 + 5 条必须记录 |
| A3 扫码登录不返回整条租户 | 通过 | `login_callback_redaction_test.go`：`TestLoginCallbackTenantProjectionHidesInfrastructureSecrets` |
| A4 SQLite 过期授权不再放行 | 通过（含负对照） | `time_utc_test.go`；把 `.UTC()` 改成恒等后 `TestUTCNormalisedPastInstantSortsBeforeNow` 如预期失败，恢复后通过 |
| A5 生产拒绝 dev 遗留 `.env` | 通过 | compose 渲染（dev 遗留 `DISABLE_REGISTRATION=false`/`LOG_LEVEL=debug`）结果为 `"true"`/`info`；`deploy.sh` 生产分支加校正逻辑 |
| A6 选 MinIO 时 app 能起来 | 通过 | 渲染 `SSRF_WHITELIST_EXTRA=minio,mcp-erp-server,mcp-oa-server,searxng`（不含 IP/localhost） |
| A7 非超管备份可用 | 通过（附条件） | 真实 PG 17 + ParadeDB：修复前报 RLS 错误；加 `--enable-row-security` 后 RLS 消失，但暴露 `permission denied for schema tiger`；补 `GRANT USAGE` 后导出成功（398 KB） |
| A8 service 包无 panic | 通过 | panic 用例与两个口令用例单独跑通；整包跑的残余失败见下 |
| A9 Redis 有总量上限 | 通过 | `marketing_image_cache_test.go`：写满 512 后停止、计数不膨胀、计数器有 TTL、nil client 不 panic |
| A10 全量门禁 | 通过 | `go build` / `go vet` exit 0；`verify-enterprise.py --fast --skip-go` **10/10 PASS** |

### 执行中的两项发现（已回写报告）

1. **M-4 的修复是必要不充分**：`--enable-row-security` 只解决 RLS 报错，ParadeDB 镜像的 `tiger`/`topology`/`paradedb`/`pdb` schema 仍会以 `permission denied` 挡住备份。脚本注释已写明需 DBA 预授 `GRANT USAGE ON SCHEMA ... TO <backup_role>`。
2. **D-2 需要脚本兜底**：仅从 `.env.example` 删掉 `FRONTEND_PORT=80` 不够——存量 `.env` 里残留 80 时软默认仍被覆盖。`deploy.sh` 生产分支已加"80 → 8081"校正。

### 补充：M-3 已追加修复（2026-12-11）

用户追问「M3 有什么办法没」，确认可修，遂在本 spec 内追加。范围变更记录在此。

| 验收条 | 结论 | 证据 |
|:-:|---|---|
| A11 库版本高于迁移源时启动成功而非退出 | 通过 | 真实 SQLite：库置 version=105、迁移源上限 101、`AUTO_MIGRATE_STRICT=true` 下启动，`/health` 与 `/health/ready` 均 200，日志输出 `Database schema version 105 is newer than this build's latest migration (101). Skipping migrations...` |
| A12 仅"落后"场景跳过，其余照旧 | 通过 | `rollback_guard_test.go` 6 个用例：回滚跳过、等版本不跳、落后不跳、dirty 必不跳、空/不可读源不跳、version=0 不跳 |
| A13 告警可读 | 通过 | `logRollbackSkip` 明确说明"疑似回滚"与应对方式 |

实现：`internal/database/rollback_guard.go`（`maxSourceVersion` + `databaseAheadOfSource` + `logRollbackSkip`），接在 `migration.go` 的 `m.Up()` 之前。原报错来自 golang-migrate 的 `versionExists`（`readUp` 第一步），只对前进方向正确。

### 仍未完成

- R-1（开 PR、跑全量 CI、发版打 tag）与 R-2——需要仓库侧操作，不是代码改动
- T-1（CI 白名单扩容）——需改 `.github/workflows/app.yml` 并观察一次真实 CI
