# 生产上线审核报告

> 分支：`audit/prod-readiness`
> 审核目标：生产环境上线就绪度
> 审核方式：4 个维度并行静态审计 + 真实容器实测
> 日期：2026-12-10

---

## 一、结论速览

| 项 | 数量 |
|---|---|
| 发现的问题 | 21 |
| 已修复并推送 | 11 |
| 核实为非缺陷 / 误报 | 5 |
| 需运维在上线时执行（非代码） | 5 |

**代码侧可以上线。** 但有 3 项必须在部署当天按流程操作（见第四节「上线闸门」），
其中 1 项（迁移 000194）在存量大数据集上需要维护窗口。

---

## 二、已修复的问题

### BLOCKER — 3 项

| # | 问题 | 影响 | 修复 |
|:--:|---|---|---|
| 1 | **请求日志泄漏云存储 / IM 凭据** | `PUT /storage-backends` 的 `secret_access_key`、`access_key_id`、`secret_id`，IM 的 `app_secret`、`encoding_aes_key`、`tenant_access_token`、`webhook_secret` 全部明文进日志，再经 json-file → 日志收集器外流 | 正则补齐 12 个真实字段名；`skipsBodyLogging` 对 7 类凭据路由拒绝缓冲 body（双层） |
| 2 | **`.env.example` 带公开口令且无校验** | `DB_PASSWORD=postgres123!@#`、`REDIS_PASSWORD=redis123!@#`，而 `start_all.sh` 会原样复制该文件。照文档首次部署 = 用公开仓库里的密码连库 | 模板置空；新增 `ValidateProductionDatastoreSecrets` 在 release 拒绝空值和公开字面量；`check_env_file` 提前失败并给出 `openssl rand` 命令 |
| 3 | **迁移 000194 会让 `embeddings` 停机数小时** | `ALTER COLUMN id TYPE BIGINT` 不是二进制兼容转换，触发全表重写 + 重建全部索引（含 ParadeDB BM25、HNSW），全程 ACCESS EXCLUSIVE。CI 只在**空表**上验证过 | 补齐运维前提（备份、2× 磁盘、维护窗口、expand/contract 方案）；加 `SET lock_timeout='30s'` 防止 AX 无限排队把慢迁移变成全表不可用 |

### HIGH — 5 项

| # | 问题 | 影响 | 修复 |
|:--:|---|---|---|
| 4 | **500 响应返回原始内部错误文本** | 131 处 `NewInternalServerError(err.Error())`，SQLSTATE / 表名 / 连接串片段直达浏览器；`i18n` 对未识别消息原样返回，翻译层挡不住 | `ErrorHandler` 对 `ErrInternalServer` 泛化为本地化的「服务器内部错误」，详情只进日志 |
| 5 | **Helm Redis 内存比例不安全** | `maxMemory: 200mb` / `limits.memory: 256Mi`（78%），AOF 开启时 `BGREWRITEAOF` 需要 COW 余量 → 重写期 OOMKill，丢失未 fsync 的 AOF 尾部（即排队中的 Asynq 任务） | limit 提到 512Mi；注释写明真实约束是 50% 而非 80% |
| 6 | **Helm 未暴露数据库连接池参数** | 每个 Pod 回退到 Go 默认 `MaxOpenConns=50`。连接数**按角色倍增**：api 副本 + 2 worker + scheduler + migrationJob 各 ×50，对 `maxConnections=300` 来说 4 个 api Pod 就已耗尽 | 暴露 `DB_MAX_OPEN_CONNS: 25` + idle/lifetime 参数，注释写明计算公式 |
| 7 | **`GIN_MODE` 两处比较方式不一致** | `main.go` 用 `== "release"`，校验器用 `EqualFold`。写 `GIN_MODE=Release` 时：密钥校验按 release 严格执行（运维以为加固已生效），但 gin 停在 DebugMode → **Swagger 开放 + panic 返回堆栈** | 统一为 `EqualFold + TrimSpace` |
| 8 | **Helm 默认给 docreader 关掉鉴权** | compose prod 默认 `DOCREADER_REQUIRE_AUTH=true`，Helm 默认 `false`。K8s 是生产主路径，等于交付了一个**无鉴权、明文 gRPC 的文档解析器** | Helm 默认改 `true`；docreader 会 fail-closed 并给出明确错误 |

### 其他 — 3 项

| # | 问题 | 修复 |
|:--:|---|---|
| 9 | `verify-enterprise.py` 在 docreader 容器内跑测试，但容器没挂 `testdata/`，`test_mhtml_parser` 永久假失败 | 改用挂载整个仓库的一次性容器；实测 19/19 通过 |
| 10 | workflow-run SSE 缺 `Accept-Language`，该流的错误永远返回中文 | 补上，与其他 SSE 面一致 |
| 11 | 启动探针 `5s × 30 = 150s`，长迁移（000194 是小时级）会把 Pod 杀掉，而 golang-migrate 在**执行前**就置 `dirty=true` → 部署卡死待手工 `force` | 提到 `10s × 60 = 600s`，并注明存量库应改用 `migrationJob` + `AUTO_MIGRATE=false` |

---

## 三、核实为非缺陷 / 误报的 5 项

| # | 报告称 | 核实结论 |
|:--:|---|---|
| A | **release 模式 CORS 会 403 掉整个产品** | **不成立**。生产链路是 浏览器 → nginx（同源代理 `/api/`）→ app，实测同源带 `Origin` 返回 401（正常鉴权），只有**直连后端端口 + 跨源 Origin** 才 403，而 prod 编排把 app 绑在 `127.0.0.1:8080`，外部连不到。桌面版（`wails.localhost`）可能受影响，但不在服务端上线范围 |
| B | **`skills`/`mcp`/`sandbox` 前后端门槛不一致** | **非缺陷**。后端有意分层：skill 子资源全程 `Admin()`（注释放明「上传技能会驱动 root shell」），父级 `sandbox-configs` 列表留 `Viewer()` 供**智能体编辑器的沙箱下拉**使用。收紧会让 contributor 编辑智能体时沙箱选择器消失 |
| C | **部门管理员可见「品牌配置」入口** | **误报**。`Departments.vue:12/18/29/91/115` 五处公司级按钮全部 `v-if="isCompanyAdmin"`；`department-admin` prop 的真实用途是**席位管理**。浏览器实测 rd_admin 的 26 个控件中无品牌入口 |
| D | **前端门槛与后端守卫三处错配** | **非缺陷**。同一页面服务多角色（如部门管理页），页面内按角色分流。路由层强守卫会让部门管理员进不了本部门管理页 |
| E | **3 处端点无路由守卫** | **非缺陷**。`OpsService.ResolveScope` 完整实现（拒 API key、查 memberships、区分公司管理员），有 `ops_service_test.go:136` 覆盖；路由模式表达不了「租户关系」 |

---

## 四、上线闸门（必须在部署当天执行）

### 4.1 部署前

```bash
# 1) 生成全部强密钥（DB_PASSWORD / REDIS_PASSWORD 已从模板清空，必须手工填）
cp .env.example .env
DB=$(openssl rand -base64 24)
REDIS=$(openssl rand -base64 24)
JWT=$(openssl rand -hex 32)
AES=$(openssl rand -hex 16)      # 必须恰好 32 字节
GRPC=$(openssl rand -hex 32)     # docreader 鉴权，Helm 已默认要求
sed -i "s|^DB_PASSWORD=.*|DB_PASSWORD=${DB}|; \
        s|^REDIS_PASSWORD=.*|REDIS_PASSWORD=${REDIS}|; \
        s|^JWT_SECRET=.*|JWT_SECRET=${JWT}|; \
        s|^SYSTEM_AES_KEY=.*|SYSTEM_AES_KEY=${AES}|; \
        s|^GRPC_AUTH_TOKEN=.*|GRPC_AUTH_TOKEN=${GRPC}|" .env

# 2) 初始超管（仅空库首次启动生效）
cat >> .env <<'EOF'
WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL=<你的邮箱>
WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD=<你自己设的强密码>
EOF

# 3) 云 RDS 必须开 TLS（默认 disable）
sed -i "s|^DB_SSLMODE=.*|DB_SSLMODE=require|" .env
```

### 4.2 迁移（存量库重点）

**新库（表为空）**：`000194` 秒级完成，直接跑。

**存量库（`embeddings` 有数据）**：

| 迁移 | 风险 | 处置 |
|---|---|---|
| 000193 | `eval_runs` 上非 CONCURRENTLY 建唯一索引；有数据修复 UPDATE | 低流量窗口 |
| **000194** | **`embeddings` 全表重写 + 全索引重建，ACCESS EXCLUSIVE** | **维护窗口**：停摄入与检索、验证 2× 磁盘余量、单独执行、`activeDeadlineSeconds` 放宽 |
| 000195 | 新建空分区表 | 随时 |
| 000196 | 新建空 outbox 表 | 随时 |
| 000197 | 10 张存量表加 RLS（catalog DDL，AX 锁） | 低流量窗口 + `lock_timeout` |

**不要**用 app Pod 的自动迁移跑 000194——启动探针会在 600s 后杀掉它，而
golang-migrate 在执行前就置 `dirty=true`，DB 会卡在待手工 `force` 的状态。

存量库正确做法：

```bash
helm upgrade --install fengfan ./helm \
  --set migrationJob.enabled=true \
  --set app.env.AUTO_MIGRATE=false \
  --set worker.env.AUTO_MIGRATE=false \
  --set scheduler.env.AUTO_MIGRATE=false \
  --set migrationJob.activeDeadlineSeconds=14400   # 4h，按 embeddings 体量调
```

### 4.3 部署后验证

```bash
curl -fsS https://<host>/health/ready          # 期望 {"status":"ok"}
# 生产基线（已在本地实测通过）
curl -X POST https://<host>/api/v1/auth/register \
  -d '{"email":"x@y.z","password":"P@ssw0rd123","username":"x"}' \
  -H 'Content-Type: application/json'
# 期望 {"message":"Public registration is disabled"}
curl -o /dev/null -w '%{http_code}' https://<host>/swagger/index.html    # 期望 401
```

---

## 五、已知未修（不阻塞上线，需知情）

| 项 | 现状 | 建议 |
|---|---|---|
| **GHCR 包为私有，需先登录** | CI 用 `GITHUB_TOKEN` 推送，GHCR 默认把这类包设为私有。匿名 `manifest` 查询返回 **404**（不是 401），极易误判为「镜像不存在」——本次审计就一度据此下了错误结论。实测 `docker pull ghcr.io/xfx262866551/fengfan-{ui,app,docreader}:v1.3.1` 与 `:latest` 均可拉取，digest 与 CI 日志一致 | 部署前 `docker login ghcr.io`（PAT 需 `read:packages`）。仓库闭源后包仍是私有，登录步骤保留 |
| **`container_name` 硬编码** | `docker-compose.yml` 给服务写死 `fengfan-*` 容器名。同机跑第二套实例会撞名，无法用 `-p` 隔离 | 当前单机单栈场景无影响；多实例需求出现时改为 `name:` 前缀变量 |
| **无备份/恢复 Runbook** | `scripts/prod-backup.sh` 与 `prod-restore.sh` 实现完整（`pg_dump -Fc`、校验、保留策略、钉钉告警），但 `README.md:456` 指向的 runbook **零备份内容**，脚本处于孤儿状态 | 上线前手工确认备份 cron 与 **`SYSTEM_AES_KEY` 的独立保管**（没有 AES key，dump 恢复出来也解不开凭据） |
| **无 PITR** | 只有每日逻辑备份，RPO = 24h | 接受则明确记录，否则开 WAL 归档 |
| **备份与数据同主机** | `/var/backups/fengfan` 与数据同盘 | 上线后补异地/对象存储同步 |
| **RLS 只接了 1 条查询** | `000197` 给 10 张表开了 FORCE RLS，但只有 `audit_logs` 的 List 走 `WithTenantRLSTx` | **不要**在本次部署设 `WEKNORA_DB_RLS_ENFORCED=true`，否则只有极少数路径受保护，容易误判防御面 |
| **日志分区表无写入方** | `000195` 只建了 `*_monthly_archive` 空表，Go 侧无归档写入 | O(1) DROP 的收益尚未兑现；当前真正生效的是 BRIN |
| **outbox 无 GC** | 只有 1 个生产者、1 个消费者，`delivered` 行不清理 | 表会单调增长，需排期加清理任务 |
| **英文错误消息覆盖 14.6%** | 反查表 127 条 / 872 条英文 literal | 中文用户仍会看到大部分英文错误；按本项目定位可接受 |
| **三处 `:latest` 镜像** | searxng / dex / langfuse（均在可选 profile） | 用到时再 pin digest |
| **`govulncheck` 不阻塞构建** | `app.yml:176` 用 `\|\| echo ::warning::` | 建议改为 required |

---

## 六、四个审核维度的关键数字

| 维度 | 覆盖 | 关键发现 |
|---|---|---|
| 生产配置与密钥 | `.env.example`、5 个 compose、17 个 Helm 模板、启动校验、日志、限流、依赖链 | 2 BLOCKER + 3 HIGH；`go.sum`/`package-lock.json` 零漂移，423 个前端包全部有 integrity |
| 部署编排 | 27 个 compose 服务、17 个 Helm 模板、健康检查、迁移执行、备份、反代 | 4 HIGH（Redis 内存、连接池、探针、Helm 鉴权默认）；反代 TLS/HSTS/SSE/WebSocket 全部正确 |
| 前端 ↔ 后端契约 | 775 条后端路由 × 668 个前端调用点，574 条精确匹配 | 3 处真实偏差；auth header/refresh、SSE 事件名、上传限额、5 组权限门禁**全部对齐** |
| 数据库迁移 | 5 组新 PG 迁移 + 5 组 sqlite | 1 HARD BLOCKER（000194）；000193/000197 中风险；000195/000196 安全但 down 有损 |

### 单独说明：迁移的 down 脚本有两个真实缺陷

| 迁移 | 缺陷 |
|---|---|
| `000193.down` | 重建的索引**不带** `deleted_at IS NULL`，等于把刚修好的「软删除 running 行永久卡住租户 409」的 bug 又装回去；且有多条 running 行时**会失败** |
| `sqlite 000098.down` | `DROP INDEX idx_audit_logs_created_at` —— 但这个索引是 `000000_init.up.sql:391` 建的基线索引，不是 00098 引入的。回滚会永久删掉留存清理依赖的索引 |

生产主库走 PG，`000193.down` 只在回滚时触发；sqlite 用于 Lite/桌面。建议下线前修，
但**不阻塞首次上线**。
