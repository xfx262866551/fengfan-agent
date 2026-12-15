# 生产上线复核报告（实跑版）

> **修复状态（2026-12-11 更新）**：本报告列出的 A 类 5 项与 4 项既有 P0/P1 已修复并通过验收，
> 明细见 `docs/specs/prod-readiness-p0p1/spec.md`「执行结果」。已验证：
> `go build` / `go vet` exit 0，`verify-enterprise.py --fast --skip-go` **10/10 PASS**，
> 新增 7 个回归测试文件（含 1 个负对照）。**M-3 也已修复**（回滚兼容，见 `internal/database/rollback_guard.go`）。
>
> **发版状态（2026-12-12 更新）**：R-1、R-2、K-1、K-2 由 `v1.3.2` 发版处理，过程与实测见第十二节。
> 同节记录四项新发现及其修复（N-3 脚本可执行位、N-4 `.env` 镜像前缀、N-5 依赖未就绪时的回退、N-6 升级时拉取被跳过），
> 修复随 `v1.3.3`、`v1.3.4` 发布，`v1.3.4` 已通过全新克隆首次部署与升级流程两项终验。
> 未修的发现两项：N-1 GHCR 拉取吞吐、N-7 镜像标签发布不是原子操作。
> N-2 docreader 镜像源与 `uv.lock` 冲突已在 `docker/Dockerfile.docreader` 修复（`supply-chain-checksums.json` 同步更新），待完整双源 Docker 构建实测。
> T-1 已在 `.github/workflows/app.yml` 部分处理：补齐 74 个包，`handler` / `router` / `container` 改为全包运行，详见 12.13。

> 分支：`audit/prod-readiness`（HEAD `25995ca4c`，基于 `fe6762fd4` 演进 **68 个提交**，该基线领先发布 tag `v1.3.1` 7 个提交）
> 复核日期：2026-12-11
> 前提：复核时 **`main` 仅作参照**（`fe6762fd4`）。`v1.3.2` 发版后 `main` 快进到与本分支同一提交，见第十二节。对照基准见下方"归因口径"。
> 本文件替换上一版同名文档：上一版第 4/5/6 节的结论中，凡本次实跑能验证的都已重跑；有出入的在第六节逐条列出。

> **本分支的来历**：从 `main`（`fe6762fd4`）优化而来。因此本报告的核心问题不是"能不能上线"一句话，而是**"优化有没有改坏东西"**——每条问题都标注了来源，见第二节。

---

## 一、这次和上一版的区别

上一版是**读代码 + 容器外推断**；本次**每一项都在本机实跑**，环境：

| 能力 | 版本 / 状态 |
|---|---|
| Go | go1.26.0 windows/amd64 + mingw-w64 UCRT（`scripts/dev-env.sh`，`CGO_ENABLED=1`） |
| Node / npm | 24.21.0 / 11.19.0（前端依赖已装） |
| Docker | 29.9.2，Linux 容器 |
| Helm | helm 3.16.3（容器内实跑 `template` / `lint`） |
| gh | 2.101.0，已登录 `xfx262866551` |
| PostgreSQL | ParadeDB v0.25.11-pg17（PG 17.11），真实建库跑迁移 |
| golang-migrate | v4.19.1（与 go.mod 一致的原版 CLI） |

**上一版说"没有在真实库上跑迁移"，本次跑了**；上一版说"本机未装 helm，未实际渲染"，本次渲染了。

本次的主要产出有三项：新增 **T-4**（上一版完全没发现的真 bug）、把所有问题按**来源**重新归类（第二节）、以及修正上一版关于 B-1 的定性（它其实是既有问题，分支反而修好了 9 个字段）。

---

## 二、结论：按「来源」归类

### 归因口径

因为本分支是**从 `main` 优化而来**，每条问题都按 git 实证标注来源，避免把历史债算到这次优化头上：

- **A 类 · 分支引入**：`git cat-file -e fe6762fd4:<file>` 显示文件为分支新增，或该代码行只在本分支出现
- **B 类 · main 既有**：同一文件/同一行在 `fe6762fd4` 上已存在
- **C 类 · 流程/交付**：分支新增的部署脚本或缺失的 CI 环节，不影响运行时代码逻辑

### 一句话结论

**不能直接上线，但"优化改坏了东西"这个担心没有成立。**

分支真正引入的问题只有 **5 项**，其中**没有一个是核心业务逻辑写错**——3 个是新增部署/编排脚本的配置缺陷（D-1、D-3、M-4），1 个是测试夹具没跟上（T-2），剩下 1 个（B-2）虽然也是新增代码，但**它是为了修一个真实缺陷才引入的**，风险只在于容量上限（详见第四节）。**运行时代码本身没有发现被改坏的地方**：能编译、能过 vet、前端能类型检查与打包、迁移在真实 PG 17 上全量成功。

同时这次优化**确实修好了** main 上的若干问题：日志脱敏补了 9 个字段且无回归；`web_fetch` 的并发分支在 main 上**完全没有 recover**（任一 goroutine panic 会直接崩进程），分支加了 recover（虽然处理方式仍不够好，见 B-6）；另外新增了 CI 门禁脚本与 preflight。

剩下的问题多数在 main 上就有（12 项，含上一版漏掉的 T-4），属于历史债，不该算到这次优化头上。

**关于"个人控制台里的功能正不正常"**：我实际起了一套服务（本分支源码 + SQLite + 真实注册登录）跑过，**控制台 4 个数据区和 15 张功能卡片对应的接口全部返回 200**，迁移 0→101、135 张表、零缺表错误。详见第六节。但视觉/交互、AI 生成、3D 渲染与写操作**未验证**。

**这个结论的边界（必须说清楚）**：我验证的是**构建、静态检查、类型检查、打包、数据库迁移**这几个层面，全部通过；分支新增 78 个 Go 文件、改动 53 个测试文件，这些代码**能编译、能过 vet**。但我**没有做业务功能回归测试**——没有逐个点前端的 142 个改动文件、没有跑端到端业务流程、没有验证新增的企业功能（借调、保留期、办公室协同等）在真实数据下是否正确。

所以准确的表述是：**"没有发现优化把功能改坏"，而不是"已验证功能都正常"**。后者需要一轮真实的功能验收（AGENTS.md 里要求的 `verify-enterprise.py` 全量门禁 + `e2e-bsk-smoke.py` 真机冒烟）才能下结论。

### A 类：分支引入（5 项，重点）

分支真正新引入的只有 **5 项**。注意：**T-4 不在此列**——它的查询在 main 上已存在，属既有缺陷（已归入 B 类），详见第四节说明。

| 编号 | 严重度 | 问题 | 归因实证 |
|---|:--:|---|---|
| **B-2** | P2（已下调） | 多副本共享「上一张图」缓存放进 `noeviction` Redis，单条上限 8 MiB、无总量上限 | 分支新增（`b32ff8d49`），但**目的是修复真实缺陷**；风险规模见第四节 |
| **D-1** | P1 | `deploy.sh --dev` 写入 `DISABLE_REGISTRATION=false`，生产叠加是软默认挡不住 | `scripts/deploy.sh` 是**分支新增文件**；渲染实测 `"false"` 生效 |
| **M-4** | P1 | 000197 的 RLS 让非超管 `pg_dump` 失败 | `000197_*.up.sql` 是**分支新增**（main 迁移止于 000192） |
| **T-2** | P1 | 2 个口令校验用例夹具未补 `DB_PASSWORD` | 校验函数 `ValidateProductionDatastoreSecrets` 在 main 为 **0** 处，分支新增；夹具未同步 |
| **D-3** | P2（条件性） | 生产叠加把 `SSRF_WHITELIST_EXTRA` 清空，选 MinIO 时 app 起不来 | 分支新增。**但注释写明「严禁放行 localhost/*.svc.cluster.local」是有意的安全设计**；且 `STORAGE_TYPE` 默认 `local`，只有显式选 `minio` 才触发 |

### B 类：main 既有，本次优化未引入（12 项，含上一版漏掉的 T-4）

| 编号 | 严重度 | 问题 |
|---|:--:|---|
| **T-4** | **P1** | SQLite 上 `expires_at > now` 按字符串比较，过期借调授权被判有效（查询在 main 已有；上一版未发现，本次实跑确认） |
| B-1 | P0 | 日志脱敏仍漏 7 类凭据（**但分支已修好另外 9 类**，见第四节 B-1） |
| C-4 | P1 | IM 扫码登录返回整条租户记录（main `im_sso.go:214`、`dingtalk_sso.go:283` 同样存在） |
| D-2 | P1 | `.env.example` 的 `FRONTEND_PORT=80`（main 该文件第 136 行同样） |
| D-4 | P2 | compose Redis 768mb/1g（main 只设 `mem_limit` 未设 `maxmemory`，分支加剧） |
| C-2 | P2 | 500 统一脱敏丢弃可操作前缀（main 同样只返回通用文案） |
| C-5 | P2 | embed 聊天附件上限远超 nginx（main `upload_limit.go` 同样） |
| C-6 | P2 | `WEKNORA_LANGUAGE` 覆盖界面语言（main `language.go` 同样 env 优先） |
| B-3 | P2 | SSRF 白名单 CIDR 条目放行（main `security.go` 已有 `cidrNets` 逻辑） |
| B-4 | P2 | 数据库口令校验不区分驱动（校验函数为分支新增，但不区分驱动的写法沿用既有风格；Lite 起不来是新增后果） |
| B-5 | P2 | 45 处 handler 返回 `err.Error()`（main `wiki_page.go` 单文件即有 56 处） |
| C-1 | P3 | 前端死代码调用不存在接口（main 已有 `getCurrentTenant`） |

### C 类：流程与交付（5 项，不影响运行时逻辑）

| 编号 | 严重度 | 问题 |
|---|:--:|---|
| R-1 | P0 | 分支未经 CI、无对应镜像（`deploy.sh` 为分支新增，但从未发布） |
| T-1 | P1 | CI 只跑白名单用例 |
| M-3 | P1 | 应用 000193–197 后回滚旧镜像失败（迁移为分支新增） |
| R-2 | P2 | 手动发布会覆盖 `v1.3.1` |
| K-1/K-2 | P2 | 当前 `:latest` 镜像 commit 不在 tag 里；main 是默认分支（第十一节） |

### 其余（D-5～D-12、M-1/M-2/M-5/M-6、C-3/C-7、R-3/R-4、B-6）

`docker-compose.prod.yml`、`helm/**` 等文件在 main 上均已存在，其中 D-5（长迁移被健康检查判死）、D-8～D-10（Helm NetworkPolicy/PVC/默认值）属于**既有编排文件的既有问题**，分支只是沿用；`D-7`（gRPC TLS 权限）的 `gen-grpc-tls.sh`、`D-11/D-12` 的相关脚本为分支新增。`B-6` 需单独说明：main 的并发分支**完全没有 recover**（panic 直接崩进程），分支加了 recover 但把 panic 值交给模型——**是改善，只是没做全**。

### 严重度汇总（按全部问题计）

| 严重度 | 总数 | 其中分支引入（A 类） |
|---|:--:|:--:|
| P0 | 2 | **0**（R-1 属流程问题，B-1 是既有） |
| P1 | 9 | **2**（D-1、M-4）+ T-2 夹具 |
| P2 | 17 | **2**（D-3、B-2） |
| P3 | 12 | **0** |
| **合计** | **41** | **5**（D-1、D-3、M-4、T-2、B-2） |

按领域分：R 4 项（R-1～R-4）、D 12 项（D-1～D-12）、C 7 项（C-1～C-7）、B 6 项（B-1～B-6）、M 6 项（M-1～M-6）、T 4 项（T-1～T-4）、K 2 项（K-1、K-2），合计 **41 项**。其中 T-3（其余失败包的归因）内容已并入 T-2，不再单列，但编号保留以便与上一版对照。

### 建议处理顺序

1. **先修分支引入的 5 项**：D-1、M-4 → D-3 → T-2 夹具 → B-2（只需补总量上限，不必推翻设计）
2. **再修 T-4**（既有缺陷，但后果是越权，且本分支把它带上了线，建议同批修）
3. **开 PR 跑全量 CI**（T-1、M-5）——这个分支从未被 CI 跑过，这正是上述问题一直没人发现的原因
4. **升 `VERSION` 打 `v1.3.2` 发布**（R-1、R-2），用新镜像重做部署验证
5. B 类其余 11 项单独排期，**不应阻塞本分支合入**

---

## 三、本次实跑清单（可复现）

| # | 项 | 命令要点 | 结果 |
|---|---|---|---|
| 1 | Go 构建 | `source scripts/dev-env.sh; go build -tags sqlite_fts5 ./...` | **通过**（exit 0） |
| 2 | Go 静态检查 | `go vet -tags sqlite_fts5 ./cmd/... ./internal/...` | **通过**（exit 0） |
| 3 | 前端类型检查 | `npx vue-tsc --build` | **通过**（exit 0） |
| 4 | 前端生产构建 | `npx vite build`（输出到仓库外） | **通过**，4 分 25 秒 |
| 5 | CI 未覆盖的 4 个包 | `go test ./internal/i18n/... ./internal/outbox/... ./internal/jobs/... ./internal/runtime/...` | **全部通过**（但 CI 从不跑，T-1） |
| 6 | `internal/application/service` 全量 | `go test -count=1 ./internal/application/service` | **panic**（26.1s 时崩在 `collaborationTenants.GetCompanyRootTenant`） |
| 7 | 跳过 datasource 用例后全量 | `-skip "(?i)datasource"` | **19 个失败**，归因见 T-2 |
| 8 | 日志脱敏回放 | Python 复刻 `sensitiveFieldRegex` + 真实字段名 | **7 类明文泄漏**，见 B-1 |
| 9 | compose 合并渲染 | `docker compose -f docker-compose.yml -f docker-compose.prod.yml config`（`.env.example`） | 前端 `published: "80"`，D-2 成立 |
| 10 | dev 遗留 `.env` 渲染 | 同上，`.env` 改 `GIN_MODE=debug`、`DISABLE_REGISTRATION=false` | `GIN_MODE: release`（写死）但 `DISABLE_REGISTRATION: "false"`、`LOG_LEVEL: debug` → D-1 成立 |
| 11 | Helm 渲染 | `helm template`（补 4 个必填密钥） | 成功；`image: fengfan-app:1.3.1`、`BOOTSTRAP_SYSTEM_ADMIN_EMAIL: ""`、`DISABLE_REGISTRATION: "true"` → D-10 成立 |
| 12 | Helm lint | `helm lint` | 0 failed；但缺密钥时 `template` 直接 fail（见第五节 D-10 更正） |
| 13 | 分支迁移全量 | `migrate -path <branch> up`（空库） | **000000→000197 全部成功** |
| 14 | M-3 回滚 | 同一库上换用止于 000192 的迁移源 `up` | `error: no migration found for version 197: file does not exist` |

> 第 14 项的说明：实跑时用的是 `fe6762fd4` 的迁移源。已核对 `git ls-tree` 结果——`v1.3.1` 与 `fe6762fd4` 的 `migrations/versioned/` 文件集合**逐字节相同**（均为 190 个 up.sql，上限都是 000192），所以回滚到 `v1.3.1` 的结果与实跑完全一致。
| 15 | M-4 备份 | 非超级用户 + RLS/FORCE 下 `pg_dump` | `ERROR: query would be affected by row-level security policy for table "audit_logs"` |
| 16 | 镜像 revision | `docker image inspect ... org.opencontainers.image.revision` | app/ui/docreader 全为 `fe6762fd4`（未打 tag 的提交） |
| 17 | 远端 CI / PR | `gh run list --branch audit/prod-readiness` / `gh pr list` | **0 次运行，0 个 PR** |
| 18 | SQLite 时序缺陷 | 真实 GORM + sqlite 驱动写入「已过期」行后按 `expires_at > now(UTC)` 计数 | **count=1（应为 0）**，见 T-4 |

---

## 四、P0 / P1 详情（重点项，已实测）

### R-1【P0】分支无 CI、无镜像，默认部署路径部署的是 v1.3.1 之后的旧代码

证据（本次实测）：`gh` 查 `audit/prod-readiness` 的 workflow 运行与 PR 均为空；三个本机 `:latest` 镜像 revision = `fe6762fd4`（这是 `v1.3.1` 之后 7 个**未打 tag** 的提交，所以既不对应任何发布版本，也早于本分支 68 个提交）；分支 HEAD = `25995ca4c`，`VERSION` 仍是 `1.3.1`。`scripts/deploy.sh` 无 `--build` 时 `FENGFAN_VERSION` 默认 `latest`。

顺带查到一个之前没记录的细节：同一次构建产出的三个镜像，version 标签不一致——`fengfan-app:latest` 与 `fengfan-docreader:latest` 的 `org.opencontainers.image.version` 是 `main`，而 `fengfan-ui:latest` 是 `v1.3.1`。`docker-image.yml` 的三段（app/ui/docreader）都用 `scripts/get_version.sh` 取版本，这里的差异说明该次构建时 ui 段与其余两段走的分支/输入不同。**在只靠 tag 部署的方案下，这会让"三个镜像是否同一版本"变成靠猜**，这正是 K-1 要处理的那类问题。

新增的缓解（`25995ca4c` 引入，确已生效）：`print_summary` 现在会读镜像 `org.opencontainers.image.revision`（CI 构建）或 `ENV COMMIT_ID`（本地 `--build`）并与 HEAD 比对，不一致时告警；`--build` 也会自动注入当前 commit。**但它只告警不阻断**，默认路径仍会部署旧代码。

修改方案：PR 触发全量 CI → 升 `VERSION` 到 `1.3.2` → 打 tag 发布 → 生产锁 `FENGFAN_VERSION=v1.3.2`（或 digest）；把上述 revision 比对在生产模式下改为**直接中止**而非仅告警；三个镜像用同一个 version 输入构建，并在 CI 里断言三者 version 标签一致。

### B-1【P0，B 类既有问题】凭据仍写入日志——**但分支已修好其中一半**

**先看定性**：把 main（`fe6762fd4`）与分支的正则分别对同一批字段回放，结论是分支**只改善、无回归**：

| 指标 | main | 分支 | 变化 |
|---|:--:|:--:|---|
| 已脱敏字段数 | 3 | 12 | **+9** |
| 仍明文泄漏的字段数 | 16 | 7 | −9 |
| 从脱敏变成泄漏的字段 | — | — | **0 个** |

分支**修好的 9 个字段**：`app_secret`、`encoding_aes_key`、`secret_access_key`、`access_key_id`、`secret_id`、`bot_token`、`webhook_secret`、`verification_token`、`session_token`。

**剩下仍泄漏的 7 类**（main 上同样泄漏，非本次优化引入）：

| 载荷字段 | 结果 |
|---|---|
| `mineru_api_key` | **LEAK** |
| `credentials.api_token` | **LEAK** |
| `corp_secret` | **LEAK** |
| `hmac_secret` | **LEAK** |
| `callback_token`、`callback_secret` | **LEAK** |
| `webhook_url`（含 `?key=` 的机器人地址） | **LEAK** |
| `generated_password`（`data.generated_password`） | **LEAK** |
| 截断点落在 `"hmac_secret":"…` 中间 | **LEAK**（前半段明文） |

代码侧同时确认（这些在 main 上也一样，分支未改）：`skipsBodyLogging` 里的 `/api/v1/datasources`（真实路由是单数 `/datasource/validate-credentials`、`/:id/credentials`）、`/api/v1/external-data-sources`（真实前缀是 `/tenants/:id/external-data-sources`）、`/api/v1/im-channels`（真实路由是 `/agents/:id/im-channels`，无尾斜杠）三组前缀都对不上；响应体 2xx 以 Info 级落日志，而 `CreateSystemUserResponse.GeneratedPassword`（`internal/handler/system.go:1887`）就在响应里；先截断再脱敏（`logger.go:167-177`），跨截断点必然漏。

**所以 B-1 的正确定性**：不是"分支的 P0 缺陷"，而是"**分支把既有 P0 修了一半**"。它仍应在上线前修完（凭据外泄的后果不变），但不该算作优化的失败——相反，这次优化在脱敏方向上是对的。

修改方案（继续沿分支已有思路）：按真实路径段改写跳过规则；实现注释承诺的后缀规则（`(?i)"[a-z0-9_-]*(password|secret|api[_-]?key|access[_-]?key|private[_-]?key|token|credential|webhook[_-]?url)"`，对 `max_tokens`/`*_tokens` 计数白名单）；先脱敏后截断；对 2xx 响应体不记录或单独过一遍更强的脱敏。

### T-4【P1，B 类既有缺陷 / 上一版完全未发现】SQLite 上「过期即失效」的判定整体失效

**实测**（真实 GORM + `gorm.io/driver/sqlite`，Windows 本地时区 UTC+9）：写入一行 `expires_at = now-1h`（`2026-12-11T17:31:19+09:00`），用 `WHERE status='approved' AND (expires_at IS NULL OR expires_at > ?)` 绑定 `time.Now().UTC()`（`2026-12-11T09:31:19Z`）查询，`COUNT(*) = 1`——**过期授权被判为有效**。

**机制**：SQLite 无原生时间类型，GORM 把 `time.Time` 写成带偏移的 TEXT；查询绑定 UTC 的 `Z` 结尾串。SQLite 对 TEXT 用字典序比较，`"2026-12-11T17:…+09:00" > "2026-12-11T09:…Z"` 按字符比就成立，真实时刻（17:31+09:00 = 08:31Z）早已过去。凡是"写入用本地时间、比较用 UTC"的机器都会错，与具体时区无关（把 TZ 设成 UTC 仍失败，因为写入侧与查询侧仍是不同格式串）。

**影响面**：仓库里同一模式的查询至少还有 `kb_borrow.go:57/163`（借调授权）、`knowledge.go:188/192/387`、`knowledge_expiry.go:38`（文档保留期/过期清理）、`agent_prompt_repository.go:86`（引导提示过期）。在 SQLite 部署（Lite 包、macOS 桌面版、`DB_DRIVER=sqlite`）上：过期借调仍可读他人知识库；过期文档不被清理也不被检索层过滤。Postgres 上是真正的 `timestamptz` 比较，不受影响。

**修改方案**：SQLite 分支统一在写入前 `.UTC()` 归一（或在 DSN 加 `_loc=UTC` 并确保 GORM 会话时区一致）；把「过期判活」收敛到一个 helper，禁止各仓储各写一份 `expires_at > ?`；补一条默认时区非 UTC 的 CI 用例（现在这类用例本地能过、时区一变就错）。

**为什么上一版没发现**：它只看到这两条用例在另一棵工作树上也失败，便归为"旧用例失效"，没做机制复现。实测表明是产品缺陷，不是用例缺陷。

**归因**：这些查询（`kb_access_requests.go:132`、`kb_borrow.go`、`knowledge.go`、`knowledge_expiry.go`）在 `fe6762fd4` 上**全部已存在**，所以是既有缺陷，不是本次优化写坏的。但本分支新增了大量依赖这些查询的企业功能（借调、保留期、引导提示），使这个潜伏缺陷的影响面明显变大——**上线前修掉，收益比在 main 时代高得多**。

### T-2【P1】`internal/application/service` 全量不可信（panic + 19 个失败）

panic 已在 26.1s 复现：`TestCreateDatasourceAutomationValidation` → `(*collaborationTenants).GetCompanyRootTenant` 空指针（测试桩内嵌 nil 接口，`automation.go:461` 调用了它）。

`-skip "(?i)datasource"` 后的 19 个失败，按实测原因分类：

| 类别 | 用例 | 实测原因 |
|---|---|---|
| **产品缺陷（T-4）** | `TestKBAccessGrantAdapter`、`TestTraceabilityExpiredGrantStillUntraceable` | SQLite 时间戳字符串比较，过期授权被判有效 |
| **本分支引入** | `TestValidateProductionSecretsRejectsMinIODefaultsInReleaseMode`、`TestValidateProductionMultiReplicaStorage` | 夹具未设 `DB_PASSWORD`，新口令校验先触发（已单独跑出原文 `DB_PASSWORD must be set…`） |
| **环境：Windows 无 docker npipe** | `TestSanitizeSandboxConfigRefusesSecretsWithoutAESKey`、`TestCreateAcceptsDockerNamedSandboxBackend` | `sandbox: unsupported docker host scheme "npipe"` |
| **环境：Windows 不保留 unix 权限位** | `TestWriteHostSkillFilesRejectsEscapes` | `expected 0o755, actual 0o666`（`os.FileMode` 权限位） |
| **环境：PATH 无 python** | 5 个 `TestSkillPythonVerifier*`、`TestSeededSkillHelperIsDirectlyExecutable`、`TestRuntimePrerequisitesResolveSkillLocalCLI` | `exit status 9009`（命令找不到） |
| 待确认（产品口径） | `TestAssistantListAlwaysScopesOwner` | viewer 列 api/embed/feishu 来源助手会话被 1002 拒绝 |
| 其他待查 | `TestDeleteMarksBuildingSnapshotsWhenProviderHasNoSnapshotClient`、`TestProcessSync*`、`TestSchedulerRestartsAfterOversizedFiles` | 需逐个看，当前未定性 |

结论比上一版更糟：**不只是"2 个失败 + 顺序污染"，实测是 19 个失败，其中 2 个是真产品缺陷（T-4），4 个是本分支夹具问题，其余多为 Windows 环境**。CI 的白名单把整包挡在视野外，所以一直没人知道。

修改方案：给桩补 `GetCompanyRootTenant`；两个口令用例补 `DB_PASSWORD`/`REDIS_PASSWORD`；先修 T-4；把环境相关用例改成显式 skip（检测 docker scheme / 平台 / python）；CI 上跑全量并禁止 `[no tests to run]`。

### C-4【P1】IM 扫码登录回调返回整条租户记录

代码确认：`internal/handler/dingtalk_sso.go:283`、`im_sso.go:214` 直接 `"tenant": resp.Tenant`；其余登录路径走 `dto.NewTenantResponseWithRole` 或 OIDC 的 DTO（`auth.go:487` 仅此一处用 `NewAuthOIDCCallbackResponse`）。`types.Tenant` 的 `credentials`/`storage_engine_config`/`parser_engine_config`/`web_search_config` 带 `json` 标签且加载时解密。前端 `Login.vue` 只读 `id/name/created_at/updated_at`。

修改方案：两处改用与 OIDC 一致的 DTO 组装；加测试断言回调响应不含上述字段。

### D-1 / D-2 / M-3 / M-4 / B-2

- **D-1**：渲染实测——`.env` 带 `DISABLE_REGISTRATION=false` + `LOG_LEVEL=debug` 时，合并结果是 `GIN_MODE: release`（写死，有效）但 `DISABLE_REGISTRATION: "false"`、`LOG_LEVEL: debug`（软默认被覆盖）。`deploy.sh --dev` 正是把这些写进同一个 `.env`。

  **意图核实**（回应"是不是也像 B-2 一样是必要改动"）：不是。`--dev` 分支本身就明确写着"开发模式：GIN_MODE=debug，开放注册"，这是**故意**的。问题在于生产分支的注释写"由 docker-compose.prod.yml 强制"，而实际上 prod 叠加用的是 `${DISABLE_REGISTRATION:-true}` 软默认——**注释与实现不符**，且没有任何代码在切回生产时把 `.env` 里的 `false` 改回来。它是纯粹的疏漏，不是权衡。
- **D-2**：`.env.example:140` `FRONTEND_PORT=80`；合并渲染 `published: "80"`；`deploy/nginx-ssl.conf.example` 5 处 `proxy_pass 127.0.0.1:8081` 且自身 `listen 80`。`deploy.sh` 的健康等待也读同一个 `FRONTEND_PORT`，所以它和端口映射一起错，仍然报成功——这是上一版没点透的地方：**检查与被检对象用了同一个错值**。
- **M-3**：实测 `no migration found for version 197`。应用侧 `migration.go:218` 直接 `m.Up()`，release 下 `handleAutoMigrateError` 返回致命错误（`container.go:445-457`、`:595-597`），进程退出。**这条与实际回滚到哪个分支无关**：无论回到 `v1.3.1` 还是 `fe6762fd4`，迁移上限都是 000192（`git ls-tree` 已核对两者文件集合逐字节相同），旧镜像一样起不来。也就是说 M-3 不依赖 `main` 是否存在。
- **M-4**：实测 `pg_dump`（非超管）报 RLS 错误；`scripts/prod-backup.sh:171/178` 两处都没有 `--enable-row-security`（`grep -c` = 0）。**新补充**：即使加上 `--enable-row-security`，在带 `tiger` 等扩展 schema 的托管库上仍会因 `permission denied for schema tiger` 失败——修复时需配合 `--no-owner`/限制 schema 或给备份角色相应 USAGE。

  **意图核实**：000197 的文件头明确写着 RLS 是"defense in depth"、默认 permissive、"Enforcement requires the application to connect as a NOBYPASSRLS, non-superuser role"。也就是说**启用 RLS 本身是有意为之的安全加固**，方向正确。缺陷只在于：加固上线时没同步更新备份脚本。这和 B-2 属于同一类——**改动本身是对的，配套没跟上**。
- **B-2（已重新定性）**：`b32ff8d49` 把「上一张图」缓存同步到 Redis，**目的是让多副本/滚动发布下 `reference_image="last"` 仍能命中**——这是个真实缺陷修复（原本只有进程内存，跨 Pod 必然 miss）。改动本身是对的。剩下的风险只有容量：`marketing_image.go:180-186` 单条上限 8 MiB、2h TTL，`rdb.Set` 存整张 base64，**没有条数或总量上限**；Helm Redis `maxMemory: 200mb`、compose 生产 768mb，均 `noeviction`。按单图 1.5–4 MB 估算，Helm 部署下 **50–133 个出过图的会话**就能写满，写满后 Asynq 队列、SSE、分布式锁全部失效。

  **建议**：不要撤掉这个改动。它已经具备两层回退（进程内存 → Redis → `message_artifacts` 落库），Redis 只是中间那层。修复只需加一个共享令牌/键数上限（如固定 `lastImageCacheMaxSessions` 个键的 Redis 侧计数器），或把 Redis 里存**产物 ID 而不是整张图**（`LoadLastSessionImage` 已能按 ID 取回）。这样多副本能力保留，容量风险消除。

---

## 五、其余项（代码/配置已复核，未逐条实跑）

| 编号 | 严重度 | 复核结论 |
|---|:--:|---|
| R-2 | P2 | `VERSION` 仍 `1.3.1`，手动触发 `docker-image.yml` 会覆盖 `v1.3.1`；`helm` 默认 `IfNotPresent` 导致混跑。成立 |
| R-3 | P2 | `deploy_script_contract_test.go:25-27` 无 `T_*` 变量即 skip；`grep` 全部 workflow 无这些变量 → CI 永远 skip。成立 |
| R-4 | P3 | **部分已修**：`25995ca4c` 已删掉"从未打过 tag/404"的错误注释，改为说明包私有 + 版本可能落后。但 README 三处仍建议生产锁 `v1.3.1`（落后 68 个提交）。 |
| D-3 | P2 | 基础编排默认放行 `minio,mcp-erp-server,...`，生产叠加改成空；`minio.go:31-33` 初始化时做 SSRF 校验。成立 |
| D-4 | P2 | compose 生产 `--maxmemory 768mb` / `mem_limit 1g`（75%）未改；Helm 已改。成立 |
| D-5 | P2 | `AUTO_MIGRATE=true` + 健康检查 `30s×3 + 60s` ≈ 150s 判死，迁移在 HTTP 前执行；`stop_grace_period` 60s。成立 |
| D-6 | P2 | **部分改善**：`print_summary` 增加 revision 比对、`--build` 注入 commit。**仍存在**：`FENGFAN_PULL_POLICY` 默认 `missing`；`up` 失败仍回落 20–40 分钟源码构建；`prod-preflight.sh` 仍未被任何部署路径调用（`grep` 全空） |
| D-7 | P2 | 未复跑（需 Linux 宿主机 + 真实 TLS 挂载），维持上一版结论 |
| D-8 | P2 | 渲染确认 `networkPolicy.ingressNamespaceSelector/PodSelector` 默认 `{}`、`allowAllNamespacesFromIngress: false`，模板不报错 |
| D-9 | P2 | `grep resource-policy helm/templates/` 无结果；`pvc.yaml` 是普通 PVC；`secrets.yaml` 无 keep |
| D-10 | P2 | 渲染确认 `image: fengfan-app:1.3.1`（无 registry，解析到 docker.io/library）、`BOOTSTRAP_SYSTEM_ADMIN_EMAIL: ""`、`DISABLE_REGISTRATION: "true"`。**更正**：密钥已改为必填（缺 `systemAesKey`/`dbPassword`/`redisPassword`/`jwtSecret` 时 `template` 直接 fail），所以"默认安装完全不校验"不再成立，但"没人能登录 + 镜像拉不到"仍成立 |
| D-11 | P3 | `.env` 丢失重跑会生成新口令，Postgres 数据卷不重读。成立 |
| D-12 | P3 | `cmd/server/bootstrap.go` 把明文口令写到 `.bootstrap_admin_credentials`；`prod-backup.sh` 打包整个 data-files。成立 |
| C-1 | P3 | `getCurrentTenant()` 请求 `/api/v1/auth/tenant`；后端无此路由；全仓库无调用方（`grep` 仅定义处）。成立 |
| C-2 | P2 | `error_handler.go:31-43` 对 `ErrInternalServer` 一律替换为「服务器内部错误」，丢弃 handler 自写的可操作前缀。成立 |
| C-3 | P3 | Go 侧 `== "true"`，Python 用 `_env_bool`（`1/true/yes/on`）。成立 |
| C-5 | P2 | 前端 5×10MB 图 + 5×20MB 附件；后端 `maxQARequestBodyBytes = 100MiB*4/3+2MiB`；nginx `MAX_FILE_SIZE=$((FILE_MB+1))M`（默认 51M）。`streame.ts` 无 413 映射。成立 |
| C-6 | P2 | `language.go:26-33` 中 `WEKNORA_LANGUAGE` 优先于 `Accept-Language`；`.env.example:105` 写反。成立 |
| C-7 | P3 | 四项均复核：跨标签页刷新锁仅页内；DB 抖动映射 401；前端监听 `directive` 而后端只发 `snapshot/update/org_changed/close`（`office_collaboration.go:249/309/311/283`）；流式 panic 文案 `"Internal streaming error"` 英文硬编码（`chat_completion_stream.go:142`）。成立 |
| M-1 | P3 | `000193.down.sql` 重建唯一索引不带 `deleted_at IS NULL`。成立 |
| M-2 | P3 | compose/Helm 均用 `POSTGRES_USER`（超级用户）连库，绕过 RLS。成立 |
| M-5 | P2 | `pg-migrations.yml` push 仅 `main`/`feat/**`；本分支无 PR → 从未运行。成立（改主干后需同步改触发条件） |
| M-6 | P3 | 6 项运维细节未逐条复跑，维持上一版结论 |
| B-3 | P2 | `security.go:1200-1211` CIDR 命中即放行；`:912-920` 白名单主机按主机名拨号不校验 IP（注释自认放宽 DNS 重绑定防护）。成立 |
| B-4 | P2 | `user.go:166-174` 无条件校验；`isPublishedOrWeakPassword("")` 返回 true → 空口令即拒；`.env.lite.example` 是 `GIN_MODE=release`+`DB_DRIVER=sqlite` 且无口令；`container.go:111-112` `Fatalf`。成立 |
| B-5 | P2 | `grep` 精确统计：非测试代码 **45 处** `StatusInternalServerError` + `err.Error()`。与上一版一致 |
| B-6 | P3 | `web_fetch.go:356-357` `fmt.Sprintf("internal fetch panic: %v", rec)` 进工具输出且不写日志。成立 |

---

## 六、个人控制台实测（真机跑通）

这一节是新增的：靠读代码无法回答"功能正不正常"，所以我**实际起了一套服务**验证。

### 实测环境

| 项 | 值 |
|---|---|
| 后端 | `go build -tags sqlite_fts5 ./cmd/server` 产物，**本分支 HEAD 源码** |
| 数据库 | SQLite（`DB_DRIVER=sqlite`），空库 |
| 端口 | 18099（避开本机 8080 上已有的 `aiwork-server`） |
| 方式 | 注册真实账号 → 登录拿 JWT → 携带 token 逐个打接口 |

### 结果 1：迁移与启动正常

```
Database has no migration history, will start from version 0
Database migrated from version 0 to 101
```

- 迁移 **0 → 101 全量成功**，`dirty=0`
- 建出 **135 张表**，含 `tenants`、`sessions`、`outbox_events`、`agent_collaborations`、`automations`、`tenant_api_keys`、`knowledge_bases`
- 干净启动后日志中 `no such table` 计数 = **0**
- `/health` = 200，`/health/ready` = 200

> 过程中先出现过一批"缺表"错误，经排查是**我的测试目录没有 `migrations/`**，不是产品缺陷。补上迁移目录后完全正常。

### 结果 2：控制台依赖的接口全部可用

| 接口 | 状态 |
|---|---|
| `GET /api/v1/me/todos`（左栏「我的事」） | **200**，返回 `{"data":{"items":[],"counts":{}}}` |
| `GET /api/v1/sessions`（右栏「对话」） | **200**，返回 `{"success":true,"data":[],"total":0}` |
| `GET /api/v1/tenants/{id}/budget-quotas/my`（用量区） | **200** |
| `GET /api/v1/auth/me`（身份铭牌） | **200** |

未认证时这些接口正确返回 **401**，鉴权链路正常。

### 结果 3：15 张功能卡片对应的后端接口逐个验证

用 `/swagger/doc.json`（506 条路由）作为权威对照，逐张卡片验证：

| 卡片 | 后端接口 | 状态 |
|---|---|---|
| agents | `/api/v1/agents` | 200 |
| artifacts | `/api/v1/artifacts` | 200 |
| audit | `/api/v1/tenants/1/audit-log` | 200 |
| automations | `/api/v1/automations` | 200 |
| document-workflows | `/api/v1/tenants/1/document-workflows` | 200 |
| external-data-sources | `/api/v1/tenants/1/external-data-sources` | 200 |
| health | `/api/v1/system/health-overview` | 200 |
| knowledge-bases | `/api/v1/knowledge-bases` | 200 |
| knowledge-quality | `/feedback/pending`、`/analytics/zero-hit-docs` | 200 |
| my-collaboration | `/api/v1/me/todos` | 200 |
| operations | `/api/v1/tenants/1/operations/stats` | 200 |
| settings | —（前端页面） | 路由已注册 |
| toolbox | `/api/v1/agents/tools` | 200 |
| workflows | `/api/v1/workflows` | 200 |

**15/15 全部可用**，且 15 张卡片的路径都能映射到已注册的前端路由。

> 期间我一度以为 `knowledge-quality`、`operations`、`audit` 等"缺接口"，实际是**我猜的路由名不对**（真实路由都带 `/tenants/{id}/` 前缀）。用 swagger 的权威列表重测后全部 200。这说明**读代码猜路径容易误判，必须打真实服务**。

### 结果 4：两个设计行为，不是缺陷

| 现象 | 判定 |
|---|---|
| 新注册用户 `tenant_id=0`，访问业务接口返回 **409 `TENANT_REQUIRED`** | **设计如此**。`middleware/auth.go:420-428` 明确把无空间用户拦在业务 API 外，只放行 `/auth/me` 等身份级路由；控制台正是靠这个码引导用户建空间/入部门 |
| 无空间用户 `POST /api/v1/tenants` 返回 **403** | **设计如此**。`handler/tenant.go:264-270` 的部署级策略（`WEKNORA_TENANT_SELF_SERVICE_CREATION_ENABLED` 默认 false） |
| `/platform/office` 对无部门用户放行（`requiresTenant: false`） | **设计如此**。路由注释写明这是为"无部门/无空间用户"服务的隔离态 |

为验证有空间后的路径，我直接在库里补了 `tenants` + `tenant_members(owner)` 两行，随后所有业务接口转为 **200**。**注意**：JWT 里的 `tenant_id` 在签发时固化，改库后必须重新登录，旧 token 仍走 409——这个行为是合理的，但值得运维知道。

### 这一节的结论边界

- **已验证**：服务能起、迁移能跑、控制台四个数据区与 15 张卡片的接口全部响应 200
- **未验证**：**页面的视觉与交互**（没有跑 `e2e-bsk-smoke.py` 真机冒烟）、**AI 对话实际生成**（没有配 LLM 密钥）、**3D 办公室渲染**、**写操作**（只做了 GET，没做创建/修改/删除的完整业务流）

所以说"控制台接口层正常"是可以的；说"控制台功能都正常"仍需一轮真机冒烟。

---

## 七、上一版需要更正的地方（基于实跑）

| 上一版说法 | 本次实测更正 |
|---|---|
| M-3「旧镜像读到 197 会 `no migration found`」（推断） | **实测成立**，逐字复现 |
| M-4「非超管 `pg_dump` 会失败」（推断） | **实测成立**；并新增：加 `--enable-row-security` 后仍可能因扩展 schema 权限失败 |
| D-10「默认安装没有任何人能登录，默认镜像也拉不下来」 | 前半成立；**"不校验密钥"不成立**——缺 `systemAesKey`/`dbPassword`/`redisPassword`/`jwtSecret` 时 `helm template` 直接 fail |
| D-6「任何失败都转为长时间源码构建」 | 仍成立，但**新增了 revision 比对与 `--build` 版本标记**；preflight 仍未接入 |
| R-4「注释与行为矛盾」 | **已修**（`25995ca4c`）；README 的 `v1.3.1` 建议仍过期 |
| T-2「2 个本分支失败 + 1 个旧失败 + 20 余个顺序相关」 | **不准确**。实测 19 个失败，其中 2 个是真产品缺陷（T-4 时序），4 个是分支夹具，其余多为 Windows 环境。不是"顺序相关" |
| M-3「旧镜像读到 197」（上一版以 main 为例说明） | 举例若写成 main 需改成发布版本；但结论不变。已核对 `v1.3.1` 的迁移上限同为 000192，回滚到任何发布版本都起不来 |
| 五「RLS 只接了 1 条查询」等 | 维持；M-2 的更根本原因（超级用户）仍成立 |
| 六「`sqlite 000098.down` 已修 / `000193.down` 未修」 | 核实一致 |

---

## 八、本次新增 / 加强的风险

1. **T-4（P1，新）** SQLite 时序缺陷，影响借调授权、文档保留期、引导提示过期等多处。这是"过期即失效"语义在上线后静默失灵，属于安全与合规双向问题。
2. **M-4 加强**：RLS 下备份失败的修复不止加 `--enable-row-security`，托管 PG 的扩展 schema 权限也会挡；CI 应加"非超管 + 带扩展 schema"的备份用例。
3. **T-2 加强**：service 包的失败数比上一版记录的多得多，且其中混着真缺陷；在 T-1 修好之前，任何"测试通过"的结论都不覆盖这个最大业务包。
4. **D-2 加强**：健康检查与端口映射共用同一个错值，所以"部署脚本自检成功"不能作为 UI 可用的证据；必须补一条真正打 `https://<host>/` 的探测。

---

## 九、复现提示（给下一位复核者）

```bash
# 构建 / 静态检查 / 前端
source scripts/dev-env.sh && go build -tags sqlite_fts5 ./...
source scripts/dev-env.sh && go vet -tags sqlite_fts5 ./cmd/... ./internal/...
cd frontend && npx vue-tsc --build && npx vite build --outDir /tmp/fe-dist

# service 包（会 panic；跳过 datasource 后仍有 19 个失败）
source scripts/dev-env.sh && go test -tags sqlite_fts5 -count=1 ./internal/application/service
source scripts/dev-env.sh && go test -tags sqlite_fts5 -count=1 -skip '(?i)datasource' ./internal/application/service

# compose 合并（注意用仓库外副本，别污染工作树）
docker compose -f docker-compose.yml -f docker-compose.prod.yml config

# Helm（Git Bash 必须关路径转换）
MSYS_NO_PATHCONV=1 docker run --rm -v "$PWD/helm:/chart" alpine/helm:3.16.3 template t /chart \
  --set secrets.systemAesKey=$(printf 'a%.0s' {1..32}) --set secrets.dbPassword=... \
  --set secrets.redisPassword=... --set secrets.jwtSecret=...

# M-3：空库跑分支迁移到 197，再换用止于 000192 的迁移源 up
migrate -path <branch-migrations> -database "$DSN" up
migrate -path <v1.3.1-migrations>  -database "$DSN" up   # -> no migration found for version 197

# M-4：非超管 pg_dump（RLS/FORCE 已开）
PGPASSWORD=... pg_dump -U <non-superuser> -d <db> -f out.dump
```

> 两个踩坑：Git Bash 会把传给 `docker`/`pg_dump` 的 `/` 开头参数改写成 Windows 路径（用 `MSYS_NO_PATHCONV=1`）；另外 `MSYS` 下 `TZ=` 对 Go 进程生效有限，做时区实验要用真实 GORM 驱动跑，别只改环境变量。

---

## 十、核实无问题的项（本次复跑或复核）

| 项 | 结论 |
|---|---|
| Go 构建 / vet / 前端类型检查 / 前端构建 | 全部通过 |
| `internal/i18n`、`internal/outbox`、`internal/jobs`、`internal/runtime` 单测 | 全部通过（问题是 CI 不跑它们，见 T-1） |
| 分支迁移 000000→000197 在空 PG 17 上全量执行 | 成功，无 dirty |
| 空库扩展创建（vector / pg_trgm / pg_search） | ParadeDB 镜像自带，新库安装不受影响 |
| Helm `lint` | 0 failed |
| Helm 必填密钥校验 | 生效（缺则 fail） |
| `.env.example` 渲染的 `GIN_MODE` | 生产叠加写死 `release`，有效 |
| `CreateSystemUserResponse` 的注释"never logged" | 注释与实际不符（见 B-1），代码本身只返回一次，未持久化 |
| 其余契约项（路由匹配、SSE 帧、分页、鉴权守卫、outbox、迁移锁等） | 维持上一版第五节结论，本次未发现反例 |

---

## 十一、`main` 的定位与两处注意（新增）

> **状态更新（2026-12-12）**：K-1、K-2 已由 `v1.3.2` 发版关闭——`main` 快进到与本分支同一提交，默认分支即发版代码，`fe6762fd4` 是该提交的祖先。以下为发版前的记录，保留作对照。

`main` 最终会被舍弃，**只作参照物**用——本报告不把它当作要维护的主干，也不建议以它为部署目标。删它是早晚的事，因此只需要知道下面两点；不需要为它做迁移规划。

### K-1【P2】当前 `:latest` 镜像对应的 commit 不在任何 tag 里，删 main 后会失去来源

三个 `:latest` 镜像的 revision 是 `fe6762fd4`，`git tag --contains fe6762fd4` 返回空——该提交只在 `main` 上。删掉 main 后这些镜像仍在跑，但新 clone 的人从仓库里找不到它的源码，"线上这版改了什么"就答不上来。

代码本身不会丢（`git merge-base --is-ancestor fe6762fd4 HEAD` 成立，它已是本分支的祖先），丢的只是可追溯性。

处理：既然 main 迟早要删，**在删之前顺手给 `fe6762fd4` 打一个保留 tag**（如 `archive/pre-audit`）即可，一行命令的事。真正的解法是 R-1——发布 `v1.3.2` 并用它重做镜像，`:latest` 从此指向有 tag 的提交。

### K-2【P2】main 是仓库默认分支，删除前需先切走，否则删除直接失败

`gh api repos/... --jq .default_branch` 返回 `main`。GitHub 不允许删除默认分支。本地也会被挡：`git branch -D main` 当前报 `cannot delete branch 'main' used by worktree at E:/My_Agent/weknora-agent/weknora`（那棵工作树是本次做对照用的）。

处理：删的时候先 `git worktree remove` 释放本地占用，再在仓库设置里把默认分支切到新的主干，最后删本地/远端 main。只是操作顺序问题，不影响任何结论。

### 顺带：删 main 会静默关掉一个 CI 工作流

`go-lint-cache.yml` 的触发是 `push: branches: [main]` + `workflow_dispatch`，没有 `pull_request`。它的注释写明缓存只有在默认分支上跑才能被所有 PR 复用（40 秒 vs 约 6 分钟）。main 删掉后它不会报错、不会变红，**只是悄悄不再运行**，每个 PR 的 Go lint 会退化成全量编译。

另外 `app.yml`、`cli.yml`、`docreader.yml`、`frontend.yml`、`mcp-server.yml`、`go-lint.yml` 也带 `branches: [main]`，但它们都有 `pull_request` 触发，PR 流程照常，只是少了合并后的主干验证。

处理：等新的主干定下来，把这些 `branches: [main]` 一次性替换掉。（`scripts/git-hooks/common.sh` 里也有 `origin/main` 引用，但它没有被 `.githooks/` 加载，属于未启用的另一套脚本，无影响。）

### 未验证项（诚实标注）

复核当日 `gh` 的 token 缺 `read:packages` scope，GHCR 远端的标签列表未核实。2026-12-12 改用 registry 匿名接口核实完毕，结果见 12.2。

---

## 十二、发版与拉取链路（2026-12-12）

### 12.1 发版 `v1.3.2`

| 步骤 | 操作 | 结果 |
|---|---|---|
| 1 | 版本号统一为 `1.3.2`（`VERSION`、`frontend/package.json`、`frontend/package-lock.json`、`helm/Chart.yaml`），新增 `CHANGELOG.md` 条目 | `eb11c9daa`。CI 的 Supply-Chain 作业报 `checksum drift for frontend/package-lock.json`：`supply-chain-checksums.json` 记录该文件的哈希，版本号变更后需重新生成，已在 `65901f2e3` 补上 |
| 2 | PR #1 全量 CI（`65901f2e3`） | 除 Go Lint 外全部通过；Go Lint 剩余条目均为 `main` 既有 |
| 3 | `main` 快进到本分支同一提交（`git merge-base --is-ancestor origin/main HEAD` 成立，无合并提交） | `fe6762fd4..65901f2e3`，PR #1 被 GitHub 标记为 MERGED，K-2 关闭 |
| 4 | 推送注释标签 `v1.3.2`，触发 `docker-image.yml`（run 48838275407） | 成功，17:37–17:51 UTC，amd64 + arm64；发布 `v1.3.2`、`1.3.2`、`1.3`、`latest`、`sha-65901f2` |
| 5 | registry 匿名接口核对 | 三个镜像的 `latest` 与 `1.3.2` 索引摘要相同，revision 均为 `65901f2e`，version 标签均为 `v1.3.2` |
| 6 | 全新克隆后执行 `./scripts/deploy.sh` | 发现 N-3、N-4、N-5（12.4–12.6），全栈结果见 12.7 |
| 7 | GitHub Release | 未为 `v1.3.2` 创建，由 `v1.3.3` 承接（12.8） |

发版过程中另有一次偶发失败：`eb11c9daa` 上 DocReader 的 `test_large_pdf_buffers_are_released_after_rpc` 断言 `46661632 < 33554432` 失败，这是内存回收阈值断言，取决于运行机的回收时机；docreader 目录在 `65901f2e3` 未改动，同一用例通过。

`latest` 随标签推送一起更新：`docker-image.yml` 对 `refs/tags/v*` 且不含 `-` 的引用置 `push_latest=true`。R-1 的成因（默认部署路径拉到 `fe6762fd4` 的镜像）由此消除。

### 12.2 N-1：GHCR 包为公开，直连吞吐不足以完成拉取

**可见性**（2026-12-12 实测，registry 匿名接口）：

| 项 | 结果 |
|---|---|
| 匿名 token + manifest（`fengfan-app` / `fengfan-ui` / `fengfan-docreader`，`latest`） | 均为 HTTP 200 |
| 三个包的标签列表 | `v1.3.1`、`1.3.1`、`latest`、`sha-284ba17`、`sha-fe6762f` |

`25995ca4c` 的提交说明与 `docs/production-readiness-audit.md` 第 140 行记录的是"包私有、匿名返回 404"，与本次实测不符。README（中英文）与 `scripts/deploy.sh` 的登录提示已按实测更正。

**直连吞吐**（本机，系统代理 `127.0.0.1:7897` 关闭）：

| 请求 | 结果 |
|---|---|
| `ghcr.io` token / manifest | 1–2 秒 |
| blob（跳转到 `pkg-containers.githubusercontent.com`），314 MB 层的前 4 MiB | 90 秒内收到 2.0 MB，约 23 KB/s |
| blob，28 MB 层的前 1 MiB | 22 秒，约 47 KB/s |
| Docker 虚拟机网卡 5 秒接收量 | 约 400 字节 |

`fengfan-app` amd64 的层压缩后合计约 454 MiB，`fengfan-ui` 36 MiB，`fengfan-docreader` 1624 MiB，合计约 2.1 GB；按 23–47 KB/s 计需 13–26 小时。同一网络下本地源码构建也不可用：`Dockerfile.app:40` 的 rustup 安装以 exit 128 失败。

**加速站**（同一层）：

| 站点 | manifest | blob |
|---|---|---|
| `ghcr.nju.edu.cn` | 200 | 314 MB 用时 33 秒，约 9.5 MB/s |
| `ghcr.dockerproxy.net` | 200 | 314 MB 用时 40 秒，约 7.8 MB/s |
| `ghcr.m.daocloud.io` | 401 | 未测 |
| `ghcr.linkos.org` | 200 | 404 |
| `ghcr.1panel.live`、`ghcr-proxy.com` | 连接失败 | 未测 |

用法：`.env` 中设置 `FENGFAN_IMAGE_REGISTRY=ghcr.nju.edu.cn/xfx262866551/`，compose 按 `${FENGFAN_IMAGE_REGISTRY}fengfan-app:${FENGFAN_VERSION}` 解析镜像名。`v1.3.2` 的 `deploy.sh` 不读取 `.env` 中的该变量（N-4，12.5），`v1.3.3` 起两种写法均可：写入 `.env`，或以环境变量形式 `FENGFAN_IMAGE_REGISTRY=... ./scripts/deploy.sh` 传入。README 已补充说明。加速站属于第三方服务。

### 12.3 N-2：配置 PyPI 镜像源后 docreader 镜像构建必然失败

**现象**：`.env` 设置 `UV_INDEX_URL` / `PIP_INDEX_URL` / `PYPI_MIRROR` 任一变量后，`docker compose build docreader` 在 `builder 9/11` 失败：

```
error: The lockfile at `uv.lock` needs to be updated, but `--locked` was provided.
  cause: The index for locked package `beautifulsoup4==4.14.2` is no longer configured: <https://pypi.org/simple>
```

**原因**：`docker/Dockerfile.docreader:88` 在配置了镜像源时执行 `UV_INDEX_URL="$RESOLVED_PYPI" python -m uv sync --locked --no-dev`，而 `docreader/uv.lock` 的 103 处 `source = { registry = ... }` 全部指向 `https://pypi.org/simple`。`--locked` 要求锁文件与当前索引配置一致，两者冲突。

**影响**：`deploy.sh --build`，以及默认路径拉取失败后的自动回退（`start_stack` 中 `up` 失败后的分支），在配置了 PyPI 镜像源的机器上都会在 docreader 处失败。`.env.example` 原先只把这三项列为可选项，未说明该后果。中国大陆网络下直连 GHCR 拉取慢（12.2），回退到源码构建时又需要镜像源加速，两条路径因此互相排斥。

**来源**：`main` 既有。该行由 `493b90c13`（2026-12-07）引入，`v1.3.1` 与 `fe6762fd4` 的 `Dockerfile.docreader` 第 88 行相同。

**处理**：已在 `docker/Dockerfile.docreader` 修复。配置镜像源时，构建先去掉 uv 索引环境变量执行 `uv export --locked`，校验 `pyproject.toml` 与 `uv.lock` 一致并导出带 sha256 的依赖清单，再用 `uv pip sync --require-hashes` 从镜像源安装；镜像源文件的哈希不在锁文件中即构建失败。未配置镜像源时仍执行 `uv sync --locked`。`supply-chain-checksums.json` 已同步更新，`.env.example` 与 README 的说明已改为可用镜像源加速。完整的双源（官方源与镜像源）Docker 构建尚未实测。

### 12.4 N-3：`scripts/` 下 10 个脚本没有可执行位，Linux 上按文档执行报 `Permission denied`

**现象**（Linux 容器内克隆 `v1.3.2` 实测）：

| 操作 | 结果 |
|---|---|
| `./scripts/deploy.sh --help` | exit 126，`./scripts/deploy.sh: Permission denied` |
| `bash scripts/deploy.sh --prepare-only`（桩 `docker`） | 正常：5 个密钥长度为 48/48/64/32/64，`.env` 权限 600，重复执行密钥不变 |

**原因**：`git ls-files -s` 显示 `scripts/deploy.sh` 等 10 个脚本的模式为 `100644`，其余 20 个为 `100755`。这些文件在 Windows 上创建并提交，Windows 不记录可执行位。Windows 工作树上该问题不体现，所以在 Windows 上做过的部署验证都未发现。

**影响**：README 以 `./scripts/` 方式调用的 4 个脚本（`deploy.sh` 11 处，`prod-backup.sh`、`prod-restore.sh`、`gen-grpc-tls.sh` 各 1 处）在 Linux 服务器上全部无法按文档执行。

`scripts/` 之外同为 `100644` 的 13 个 `.sh` 未纳入本次修复，已核实的 4 个有各自的执行方式：`frontend/docker-entrypoint.sh` 与 `docker/scripts/wk-browser-sync.sh`、`wk-ua-governor.sh` 在 Dockerfile 中显式 `chmod 0755`；`examples/mcp-erp-server/start.sh` 的 README 要求先 `chmod +x`。其余 9 个（`docker/scripts/tests/` 下 6 个、`docker/sandbox-pty-prompt.sh`、`internal/sandbox/desktopscripts/` 下 2 个）的调用方式未逐个核实，工作流、Makefile 与脚本中均未找到对它们的直接执行。

**来源**：`deploy.sh`、`gen-grpc-tls.sh` 由本分支引入，自加入起即为 `100644`；`prod-backup.sh`、`prod-restore.sh` 在 `main` 与 `v1.3.1` 上即为 `100644`。

**修复**：`scripts/` 下 30 个脚本统一为 `100755`（仅模式变化，无内容差异）。`verify-enterprise.py` 新增门禁，读取 git 索引中 `scripts/*.sh` 的模式，非 `100755` 即失败并给出 `git update-index --chmod=+x` 命令；修复前该门禁在当前仓库报出全部 10 个文件，修复后通过。门禁的负对照与正对照写在 `scripts/test_verify_enterprise.py`，Frontend 工作流新增执行该测试文件。

### 12.5 N-4：`deploy.sh` 不读取 `.env` 中的 `FENGFAN_IMAGE_REGISTRY` 与 `FENGFAN_VERSION`

**现象**：全新克隆的 `.env` 设置 `FENGFAN_IMAGE_REGISTRY=ghcr.nju.edu.cn/xfx262866551/` 后执行 `./scripts/deploy.sh`，输出为

```
[INFO] 镜像来源：ghcr.io/xfx262866551/fengfan-*:latest
 Image ghcr.io/xfx262866551/fengfan-ui:latest Pulled
```

`docker compose config` 的渲染结果是加速站前缀，脚本实际拉取的是 `ghcr.io`。

**原因**：`start_stack` 只判断进程环境变量，未设置时 `export FENGFAN_IMAGE_REGISTRY="ghcr.io/xfx262866551/"`。导出的变量优先于 compose 对 `.env` 的读取，`.env` 的值被默认值覆盖。日志行中的 `${FENGFAN_VERSION:-latest}` 同理，`.env` 锁定版本后日志仍显示 `latest`。

**影响**：README 写明可把该变量指向私有仓库或加速站，用户写入 `.env` 后设置被静默忽略。中国大陆网络下随后以 23–47 KB/s 拉取 2.1 GB 镜像，脚本没有超时，也不会触发回退。

**来源**：本分支引入（`e3585ac8f`），自 `deploy.sh` 加入起即存在。

**修复**：镜像前缀与标签按"进程环境变量 > `.env` > 默认值"取值后再导出，日志输出解析后的来源。运行摘要中镜像提交号与 HEAD 不一致时，分别给出两种处理方式：已发布新版本时先执行 `docker compose pull`，当前代码未发版时用 `--build`。README 新增升级步骤。该步骤中"已发布新版本时先执行 `docker compose pull`"的提示存在 N-6 的问题（12.9），`v1.3.4` 起改为检查镜像拉取输出。

### 12.6 N-5：依赖服务未就绪时回退到源码构建（D-6 的实测触发）

**现象**：全新克隆首次执行 `./scripts/deploy.sh`，镜像拉取成功、容器创建后失败：

```
 Container fengfan-postgres Error dependency postgres failed to start
dependency failed to start: container fengfan-postgres is unhealthy
[WARN] 镜像拉取或启动失败，回退到本地源码构建（约 20–40 分钟）
...
[FAIL] 本地构建也失败了。查看日志：
```

**过程**（容器状态与日志）：

| 时间（UTC） | 事件 |
|---|---|
| 18:04:20 | `fengfan-postgres` 创建并启动，开始 `initdb` 与 ParadeDB 扩展加载 |
| 18:05:41 | 数据库就绪 |
| 18:05:59 | 入口脚本按常规流程关闭临时服务进程；关机检查点的 fsync 在本机磁盘上未在 60 秒内完成，超过 `pg_ctl stop` 的默认等待上限，入口脚本退出 |
| 18:06:59 | 容器退出，`unless-stopped` 重启（`RestartCount=1`） |
| 18:07:05 起 | 进入"未正常关闭"恢复流程，数据目录 fsync 140 秒 |
| 约 18:07:15 | 健康检查连续失败 10 次（`interval` 10 秒 × `retries` 10），判为 unhealthy，`up` 中止 |
| 18:07 起 | 脚本回退到源码构建，`go install .../migrate` 访问 `proxy.golang.org` 失败 |

postgres 恢复为 healthy 后重跑脚本，45 秒内收敛。

**原因**：`start_stack` 对 `up` 的任何失败都执行同一段回退，日志写的是"镜像拉取或启动失败"。依赖服务未就绪与镜像拉取无关，源码构建不解决该问题。

**来源**：本分支引入（`e3585ac8f`）。D-6 已记录"任何失败都转为长时间源码构建"，本次是实测触发。

**修复**：`up` 的输出同时写入临时文件；输出含 `container ... is unhealthy` 时不再回退，改为等待这些容器转为 healthy（上限 `HEALTH_TIMEOUT`）后重新 `up` 一次，超时则输出该容器日志并以退出码 2 结束。其余失败保留原有的源码构建回退。

**触发条件**：60 秒的关机检查点由本机磁盘决定。健康检查预算为 `start_period` 90 秒加 10 次 × 10 秒，Linux 服务器首次初始化耗时取决于磁盘。

### 12.7 `v1.3.2` 全栈部署验证

环境：全新克隆（`HEAD=65901f2`，`main`），Windows Docker Desktop；`.env` 中 `APP_PORT=18080`（本机 8080 被其他容器占用），镜像前缀以环境变量 `FENGFAN_IMAGE_REGISTRY=ghcr.nju.edu.cn/xfx262866551/` 传入。

| 项 | 结果 |
|---|---|
| 容器状态 | app、frontend、docreader、postgres、redis 均 healthy |
| 运行镜像 | 三个镜像 revision 均为 `65901f2`，version 均为 `v1.3.2`，摘要与 GHCR 索引摘要一致（`d1b3833e` / `2fb8cc9d` / `b7aaf31f`） |
| 未登录访问 | `/health` 200；`/health/ready` 返回 `{"checks":{"db":"ok","redis":"ok"},"status":"ok"}`；前端与静态资源 200；受保护接口 401；公开注册 403 |
| 超管登录 | 凭据文件存在（权限 600，密码长度 20），登录返回 token |
| `/api/v1/system/info` | `version=1.3.2`，`commit_id=65901f2`，`docreader_version=1.3.2`，`docreader_commit_id=65901f2`，关键词索引与向量存储均为 `postgres` |
| 业务接口 | `auth/me`、`sessions`、`knowledge-bases`、`agents`、`me/todos`、`workflows`、`artifacts`、`agents/tools`、`automations` 均 200 |
| 日志脱敏 | 已登录 `POST /knowledge-bases` 返回 201，日志中 `api_token`、`hmac_secret` 记为 `***`，`max_tokens` 保留原值，探测值未出现在日志中 |
| 数据库 | `schema_migrations` 版本 197、`dirty=f`，public 下 135 张表 |
| `prod-backup.sh` | 退出码 0，9 秒；转储 488 KB、权限 600，归档含 141 张表的数据（含受 RLS 保护的 `kb_access_requests`、`tenants`、`users`），文件卷归档成功 |

冒烟脚本共 29 项检查，全部通过。未覆盖：页面交互、AI 对话、文档解析、写操作的业务流。

本机运行环境带来两项干扰，Linux 服务器上不存在：Git Bash 把传给 `docker exec` 的容器内路径改写为 Windows 路径；`prod-backup.sh` 的文件卷备份需加 `MSYS_NO_PATHCONV=1`。

### 12.8 发版 `v1.3.3`

`v1.3.2` 的标签与镜像保留。N-3、N-4、N-5 的修复在 `v1.3.3` 发布（`8209636d7`，run 48852557032 成功），应用代码与 `v1.3.2` 相同。三项修复的验证：

| 项 | 结果 |
|---|---|
| N-3，Linux 容器克隆 `v1.3.3` | 4 个文档脚本模式为 755；`./scripts/deploy.sh --help` exit 0（`v1.3.2` 为 126） |
| N-4，克隆上只写 `.env` | 日志显示 `镜像来源：ghcr.nju.edu.cn/xfx262866551/fengfan-*:latest` |
| N-5，隐藏容器内 `pg_isready` 使 postgres unhealthy | `up` 报 `container fengfan-postgres is unhealthy`，脚本等待，恢复后重新启动，exit 0，57 秒 |

`b52a2859e` 中另有一处缺陷在打标签前被测试拦下：`grep` 无匹配时在 `pipefail` 下使脚本以退出码 1 终止，跳过源码构建回退。由 `8209636d7` 修正，未进入标签。

### 12.9 N-6：升级时 `docker compose pull` 跳过三个应用镜像

**现象**：按 `v1.3.3` 的 README 升级步骤（`git checkout v1.3.3`、`docker compose pull`、`./scripts/deploy.sh`）从 `v1.3.2` 升级：

```
 Image busybox:1.36 Pulled
 Image redis:7.0-alpine Pulled
 Image paradedb/paradedb:v0.25.11-pg17 Pulled
 代码版本   : 镜像 65901f2 ≠ 当前 HEAD 8209636
```

应用镜像未更新，栈继续运行 `65901f2`。

**原因**：`docker-compose.prod.yml` 对 `app`、`frontend`、`docreader` 设 `pull_policy: build`，单独执行 `docker compose pull` 时输出为 `Skipped`。`deploy.sh` 通过导出的 `FENGFAN_PULL_POLICY=missing` 覆盖该策略，但 missing 在本地已有 `latest` 时不会重新拉取。

**影响**：升级后仍运行旧镜像。摘要会提示镜像提交号与 HEAD 不一致，但给出的处理命令同样被跳过。

**来源**：升级说明是 `f898c91e8` 新增的，`pull_policy: build` 为 `main` 既有。

**验证**：以 `FENGFAN_PULL_POLICY=missing docker compose pull app frontend docreader` 执行，三个镜像均 `Pulled`，本地摘要更新为 `b321ca52` / `5f8585b4` / `7933f2fe`（`v1.3.3`）。

**修复**：`deploy.sh` 在 `up` 之前显式执行三个应用服务的 `pull`，失败时告警并继续使用本地镜像；升级步骤改为 `git pull` 加 `./scripts/deploy.sh`。随 `v1.3.4` 发布。

### 12.10 发版 `v1.3.4` 与终验

| 步骤 | 结果 |
|---|---|
| 提交 | `e08ecdd98`（N-6 修复）、`d91485181`（版本号 `1.3.4`、CHANGELOG、供应链清单、文档） |
| PR #3 CI（`d91485181`，`pull_request` 事件） | App 12 分 49 秒、Frontend 3 分 05 秒、供应链 46 秒、Helm 19 秒，全部通过 |
| `main` 快进 | `8209636d7..d91485181`，PR #3 标记为 MERGED |
| 标签与镜像 | `v1.3.4` 指向 `d91485181`；run 48861168113 的 `merge-docreader` 在登录 GHCR 时收到 503，重跑失败作业后成功（12.11） |
| registry 核对 | 三个镜像的 `latest` 与 `1.3.4` 索引摘要相同：app `6aec002e`、ui `f14880f6`、docreader `f4bbfccd`；revision 均为 `d914851`，version 均为 `v1.3.4`；加速站摘要一致 |
| Linux 容器克隆 `v1.3.4` | 4 个文档脚本模式为 755，`./scripts/deploy.sh --help` exit 0，`--prepare-only` 正常 |
| GitHub Release | `v1.3.4` 已创建，标记为 Latest |

**升级流程**（现有栈运行 `v1.3.3` 镜像，revision `8209636`）：

```
checked out: v1.3.4 HEAD=d91485181
[INFO] 拉取或校验应用镜像...
 Image .../fengfan-ui:latest Pulled
 代码版本   : d914851（与当前 HEAD 一致）
deploy_exit=0 elapsed=308s
after: running app image=6aec002eba3d revision=d914851
```

操作为 `git checkout v1.3.4` 加 `./scripts/deploy.sh`，未执行单独的 `docker compose pull`。

**首次部署**（Docker 环境清空后全新克隆 `main`，`.env` 设置 `APP_PORT=18080` 与 `FENGFAN_IMAGE_REGISTRY`）：

| 项 | 结果 |
|---|---|
| 脚本输出 | `镜像来源：ghcr.nju.edu.cn/xfx262866551/fengfan-*:latest`；三个镜像 Pulled；`代码版本: d914851（与当前 HEAD 一致）` |
| 耗时 | 296 秒，含约 2.1 GB 镜像拉取 |
| 容器 | app、frontend、docreader、postgres、redis 均 healthy |
| 运行镜像 | 三个镜像 revision 均为 `d914851`，摘要与 GHCR 索引摘要一致 |
| `/api/v1/system/info` | `version=1.3.4`，`commit_id=d914851`，`docreader_version=1.3.4`，`docreader_commit_id=d914851` |
| 冒烟 | 29 项全部通过：容器状态、镜像标识、未登录访问、超管登录、业务接口、日志脱敏 |

### 12.11 N-7：三个镜像的标签由独立作业发布，部分失败时 `latest` 处于混合状态

**现象**：run 48861168113 中 `build-ui`（19:46:58 UTC）与 `merge-app`（19:56:00）成功，`merge-docreader` 在 19:51:34 失败：

```
##[error]Error response from daemon: Get "https://ghcr.io/v2/": received unexpected HTTP status: 503 Service Unavailable
```

重跑失败作业（19:56:44–19:57:10）后成功。

**影响**：`ui` 的 `latest` 在 19:46:58 更新为 `v1.3.4`，`app` 在 19:56:00，`docreader` 在重跑完成的 19:57:10。19:46:58–19:57:10 之间三个镜像的 `latest` 版本不一致，该窗口内以 `latest` 部署的实例混跑两个版本；版本标签 `1.3.4` 在该窗口内同样只覆盖部分镜像。

**来源**：`main` 既有的工作流结构，`.github/workflows/docker-image.yml` 未被本分支修改。

**处理**：本次以重跑解决，未修改工作流。改进方向：各构建作业只推送摘要，三个镜像的标签由一个最终作业在全部摘要就绪后统一创建。

### 12.12 本次关闭的条目

| 编号 | 关闭依据 |
|---|---|
| R-1 | `v1.3.2` 镜像由本分支代码构建，`latest` 同步更新；全新克隆部署的运行镜像 revision 与 `HEAD` 一致（12.7） |
| R-2 | `VERSION` 与 `frontend/package.json`、`package-lock.json`、`helm/Chart.yaml` 一致；手动触发 `docker-image.yml` 发布的是当前版本标签 |
| R-4 | README 三处版本建议更新为当前版本；README_EN 的部署步骤改为 `./scripts/deploy.sh`（原步骤未设置 `DB_PASSWORD`，`POSTGRES_PASSWORD: ${DB_PASSWORD}` 为空，postgres 无法初始化） |
| K-1 | `latest` 指向带标签的提交 |
| K-2 | 默认分支 `main` 即发版代码 |
| N-3 | `scripts/` 下 30 个脚本为 `100755`，门禁已接入 |
| N-4 | `deploy.sh` 按"进程环境变量、`.env`、默认值"的顺序取镜像前缀与标签 |
| N-5 | 依赖服务未就绪时等待并重试，不再回退源码构建 |
| N-6 | `deploy.sh` 启动前显式拉取三个应用镜像，升级步骤为 `git pull` 加 `./scripts/deploy.sh` |

### 12.13 遗留

| 编号 | 内容 |
|---|---|
| T-1 | 部分处理（`.github/workflows/app.yml`）：补齐 74 个原先未运行的包；`handler`、`router`、`container` 改为全包运行；修复 3 个匹配不到用例的白名单条目（`service` 的 `TestEvalReleaseGate`、`TestPromptVersion`，`handler` 的 `TestStageA`）；新增 `run_go_test`，用例零匹配或显式列出的包没有测试文件时失败；`govulncheck` 仅退出码 3 记为告警，其他非零退出码使作业失败。剩余：`service` 受 T-2 阻塞仍用白名单；`handler/session` 全量运行时 `TestProtocolAnswerReplacementOnlyResetsMatchingSegment` panic，仍用白名单；14 个包依赖 Docker、沙箱二进制、外网或真实 Redis/PG，待 Linux CI 定性 |
| Go Lint | 剩余条目均为 `main` 既有，`--new-from-merge-base` 按 git hunk 取范围，改动文件会把相邻既有代码纳入 |
| N-2 | 已在 `docker/Dockerfile.docreader` 修复（12.3），`supply-chain-checksums.json` 已更新；待完整双源 Docker 构建实测 |
| D-6 | `print_summary` 的 revision 比对只告警不阻断；`deploy.sh` 的 GHCR 可见性提示为静态文案，包可见性变更后需同步修改 |
| 升级 | `v1.3.4` 之前的脚本不含自动拉取，从这些版本升级时需先 `git pull` 取到 `v1.3.4` 的脚本；Release 说明已写明 |
| N-7 | 镜像工作流的标签发布不是原子操作，单个合并作业失败会使 `latest` 混合两个版本，未修改工作流 |
| 脚本模式 | `scripts/` 之外 9 个 `100644` 脚本的调用方式未逐个核实（12.4） |
| 测试稳定性 | DocReader 的 `test_large_pdf_buffers_are_released_after_rpc` 为内存回收阈值断言，存在偶发失败（12.1） |
| `deploy.sh` 测试 | 没有自动化测试，验证依赖全新克隆部署 |
