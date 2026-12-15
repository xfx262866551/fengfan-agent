# 阶段 5 生产联调验收 Runbook（OA/ERP · 钉钉/飞书/企微 · 平台健康体检）

> 适用范围：风帆（WeKnora Enterprise Platform）阶段 3–5 企业级扩展能力的真环境联调、上线前准入核验与运维排障。
> 实施现场供客户 IT / DBA / IM 管理员填表核对的完整凭据清单见：[私有化交付外部凭据与环境准入清单.md](私有化交付外部凭据与环境准入清单.md)。

---

## 一、OA / ERP 真实只读库接入与验收（阶段 3 / A21–A25 / A86）

### 1.1 客户侧只读账号最小授权模板

在接入真实客户 OA / ERP 数据库前，请由客户 DBA 创建**严格只读**且**隔离 Schema / 视图**的专用账号：

- **PostgreSQL 示例**：
  ```sql
  CREATE ROLE ff_oa_readonly WITH LOGIN PASSWORD 'REPLACE_WITH_STRONG_PASSWORD';
  REVOKE ALL ON SCHEMA public FROM PUBLIC, ff_oa_readonly;
  GRANT USAGE ON SCHEMA oa_readonly_views TO ff_oa_readonly;
  GRANT SELECT ON ALL TABLES IN SCHEMA oa_readonly_views TO ff_oa_readonly;
  ALTER ROLE ff_oa_readonly SET search_path = oa_readonly_views;
  ALTER ROLE ff_oa_readonly SET default_transaction_read_only = on;
  ```
- **MySQL 示例**：
  ```sql
  CREATE USER 'ff_oa_readonly'@'%' IDENTIFIED BY 'REPLACE_WITH_STRONG_PASSWORD';
  GRANT SELECT ON oa_readonly_views.* TO 'ff_oa_readonly'@'%';
  FLUSH PRIVILEGES;
  ```

### 1.2 系统内接入四步流程（仅公司管理员可操作）

1. 登录公司管理员账号 → 进入左侧导航「数据中台」（`/platform/external-data-sources`）；部门管理员调用写接口一律返回 `403`。
2. 新建数据源并填写 Host / Port / DB / ReadOnly 凭据 → 点击 **「测试只读连接」**，确认服务端返回只读认证通过（如检测到可写权限会被物理拒绝启用）。
3. 点击 **「启用」** → 点击 **「Schema 扫描」**，在语义层白名单勾选开放给智能体问答的表，并将工资、身份证号、银行卡等字段标为敏感列或从白名单取消勾选。
4. 使用演练/联调脚本做非侵入式只读验证：
   ```bash
   STAGE5_EXT_PG_DSN="postgres://ff_oa_readonly:***@10.x.x.x:5432/oa?sslmode=require" \
     python scripts/verify-stage5-external.py --base-url https://your-domain.com
   ```

---

## 二、钉钉 / 飞书 / 企微 交互式审批卡片回调联调（任务 159 / A85）

### 2.1 回调地址与认证参数配置

所有渠道统一对接同一个零信任回调入口（挂于全局 JWT 之前，受渠道原生验签与滑窗限流保护）：

`GET / POST https://<WEKNORA_PUBLIC_BASE_URL>/api/v1/im/callbacks/:channel/approval`

| 渠道 (`:channel`) | 必填凭据（DB `im_channels.credentials` 或环境变量） | 验签 / 加解密要点 |
| :-- | :-- | :-- |
| `dingtalk` | `callback_token` + `encoding_aes_key`（加密信封）或 `callback_secret`（或 `DINGTALK_APPROVAL_CALLBACK_SECRET` / `DINGTALK_APP_SECRET`） | 加密信封校验 `msg_signature` SHA1 + `timestamp`（±5 分钟）+ `nonce` + AES-CBC 解密（可选 `corp_id`）；签名模式强制校验 `timestamp`（±5 分钟）、`sign` 与覆盖请求体的 `X-DingTalk-Body-Sign`（缺失即返 `401`） |
| `feishu` | `encrypt_key` / `verification_token`（或 `FEISHU_ENCRYPT_KEY` / `FEISHU_VERIFICATION_TOKEN`） | 校验 `X-Lark-Request-Timestamp`（±5 分钟）+ `X-Lark-Request-Nonce` + `X-Lark-Signature` + AES-256-CBC 解密及 `token`；通过后支持 `url_verification` |
| `wecom` | `token`、`encoding_aes_key`、`corp_id`（三者均必填；或 `WECOM_TOKEN` / `WECOM_ENCODING_AES_KEY` / `WECOM_CORP_ID`） | 校验 URL 参数 `msg_signature` SHA1 + `timestamp`（±5 分钟）+ `nonce` + AES 解密及强制尾部 `corp_id` 校验；支持 `GET` `echostr` 握手明文回显 |

### 2.2 四步零信任门禁状态码与排障对照

1. **`401 Unauthorized`**：凭据未配置（Fail-Closed，绝不跳过验签）、时间戳偏差超过 ±5 分钟或签名校验失败。请核对服务器时钟同步（NTP）与各平台回调 Secret。
2. **`403 Forbidden`**：外部用户在 `external_identities` 中未绑定、绑定用户已被离职停用（`is_active=false`）、或该用户实时已无权审批当前单据。**注意：未授权点击不会消耗 `action_nonce`，合法审批人仍可正常审批。**
3. **`409 Conflict`**：卡片 `action_nonce` 已被消费（防重放命中）、并发重复点击败者、或卡片超过 7 天有效期已过期。
4. **`429 Too Many Requests`**：触发 `IMApprovalCallbackRateLimit`（默认 60 次/分钟/IP，可通过 `RATE_LIMIT_IM_APPROVAL_MAX` 调优）。

---

## 三、平台健康体检面板（`/platform/health`）日常运维与应急回滚（任务 160 / A86）

### 3.1 权限与脱敏契约

- `/platform/health` 与后台接口 `GET /api/v1/system/health-overview`、`POST /api/v1/system/health-overview/probe` 严格限定**公司根管理员 / 系统管理员**访问（均受 `HealthProbeRateLimit()` 滑窗限流保护）；部门管理员与普通员工访问一律返回 `403`。
- 服务端内建 `SanitizeHealthError`：所有数据库连接串 `://user:pass@`、`password=`、`api_key=`、`token=`、`Bearer ...` 均强制替换成 `***`，前端响应体零明文凭据。

### 3.2 七大组件状态排查与回滚指引

| 组件 Key | 状态判定说明 | 优先排查点 |
| :-- | :-- | :-- |
| `database` | 主 PG / SQLite `PingContext` 失败即标红 `down` | 检查 `DB_*` 连通性与连接池上限 |
| `redis` | `unconfigured`（Lite 模式）或 `Ping` 失败标红 `down` | 检查 `REDIS_ADDR` / `REDIS_PASSWORD` 及网络防火墙 |
| `vector_store` | 按 `RETRIEVE_DRIVER` 与 `vector_stores` 测试连接 | 检查 ParadeDB / ES / Qdrant / Milvus 地址与白名单 |
| `doc_parser` | 检测 DocReader / MinerU 连接状态 | 检查 `DOCREADER_ADDR`、容器健康检查或重启 docreader |
| `model_pool` | 汇总公司默认模型池成员健康与 Redis 冷却态。数值越大优先级越高（如 10 主力、1 备用），同级按权重分配。停用主力或主力进入冷却后使用健康备用，主力恢复可用后新请求优先使用主力。续接请求保留模型亲和策略。 | 若部分成员冷却标黄 `degraded`；全部成员冷却标红 `down`，需检查上游 Key/配额或等待冷却到期 |
| `im_channels` | 仅展示钉钉/飞书/企微配置就绪布尔标志与启用通道数 | 若未配置显示 `unconfigured`，按第 2 节补齐凭据 |
| `external_datasources` | 并发轻探已启用外部数据源 `PingContext`（不改写库状态） | 部分不可用标黄 `degraded`、全部不可用标红 `down` |

> 上线/变更前请先执行：`python scripts/verify-stage5-external.py --base-url https://your-domain.com --admin-email ... --admin-password ...`；若升级后出现数据库兼容异常，可通过只读降级开关停用新增外部数据源并回滚至上一稳定版本二进制。

## 四、全新空库首次生产冷启动与建管 SOP（任务170/A17，已实测验证）

> 适用场景：全新的 ParadeDB 卷（`docker-entrypoint-initdb.d` 将首次执行 `10_bootstrap_paradedb.sh`），
> `users=0`、无任何租户。已跑通的任务 165/169 基线与本节步骤一一对应。

### 1. Postgres 健康检查时序（冷启动竞态）

- `docker-compose.yml` 的 postgres healthcheck **必须显式走 TCP**：
  `pg_isready -h 127.0.0.1 -U ${DB_USER} -d ${DB_NAME}`。
- 原因：ParadeDB 首次冷启动会先执行 `docker-entrypoint-initdb.d/10_bootstrap_paradedb.sh`，
  脚本运行期间 Postgres **只挂 Unix socket**；不带 `-h` 的 `pg_isready` 走 socket 探测会
  **误判 Healthy**，`app` 便抢跑连 TCP 5432 被拒，连带中断 `frontend` 依赖启动。
- 该口径由 `scripts/verify-enterprise.py` `g_deploy()` 门禁守卫（缺 `-h 127.0.0.1/-h localhost`
  即 FAIL），正负断言见 `scripts/test_verify_enterprise.py`
  `test_deploy_contract_pg_isready_tcp_required`。

### 2. 首次建管流程（`DISABLE_REGISTRATION` 两段式）

生产 `docker-compose.prod.yml` 默认 `DISABLE_REGISTRATION=true`。全新空库 `users=0` 时直接首启，
注册接口会因找不到任何系统管理员而返回 `403`，且 `WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL`
日志报 `user not found`。正确步骤：

1. **首次启动前（`users=0, tenants=0` 空库）**临时置 `DISABLE_REGISTRATION=false` 与 `ENTERPRISE_ORG_STRUCTURE=false`，并设
   `WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL=<管理员邮箱>`（使首个管理员注册时一步创建公司根工作区 `parent_id=NULL` 并成为 `Owner`）；
2. 启动后打开 `/register` 注册该邮箱的**第一个用户**；
3. **立即改回** `DISABLE_REGISTRATION=true` 与 `ENTERPRISE_ORG_STRUCTURE=true`，执行 `docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --no-build app frontend` 重启（同步激活 `is_system_admin=true` 提权并刷新 Nginx 上游容器 IP；带 `--no-build` 避免重复编译镜像）；
4. 验证：`POST /api/v1/auth/register` 返回 **403**（注册入口已封死），
   用该管理员账号登录 `/platform/settings` 检查成员管理、部门管理可用。

### 3. 生产构建的 Go 版本基线

- Linux 生产镜像构建**必须拉取最新的 `golang:1.26-bookworm` 基础镜像（go1.26.11+）**，
  以清零 `go1.26.0` 标准库的全部已知安全公告（`GO-2025-****` 系列）。
- 本机工具链（`scripts/dev-env.sh`）仍固定 `go1.26.0` + `GOTOOLCHAIN=local`，两者互不影响：
  生产镜像在容器内构建，走基础镜像自带的工具链。

### 4. 国内环境构建镜像与代理说明

无外网代理时，以下资源需要配置镜像源 / HTTP 代理：

| 资源 | 处理方式 |
|:--|:--|
| `node:24-bookworm-slim@sha256`（前端镜像基础层） | Docker 镜像源（如 `docker.m.daocloud.io`）拉取，或在 `~/.docker/config.json` 配 HTTP 代理 |
| `BrowserSkill.git`（构建期 clone） | 配置 Git 代理，或提前把仓库放到构建上下文可达的镜像地址 |
| Go 模块下载 | `--build-arg GOPROXY_ARG="https://goproxy.cn,direct"` |
| npm 依赖 | `--build-arg NPM_REGISTRY="https://registry.npmmirror.com"` |

> `scripts/dev-env.sh` 的本机构建走 `goproxy.cn`，与本节容器内构建参数互不冲突。
