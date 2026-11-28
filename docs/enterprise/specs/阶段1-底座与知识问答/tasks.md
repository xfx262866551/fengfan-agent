# tasks：底座与知识问答（阶段 1）

状态：草稿　前置：design 已通过（2026-11-14「继续按照你的计划先把项目做出来」）

## 5 任务

### M1 身份与三层库（→ A1–A6、A19）

| # | 任务 | 验证 | 阶段 |
|:-- |:---- |:---- |:---- |
| 1 | 迁移：org_nodes、external_identities、KB 扩展列（org_node_id/hierarchy/data_level）、kb_access_requests、llm_usage | 测试库 up/down 成对跑通；字段与 design D1/D2/D3/D4 一致 | 1 |
| 2 | types 与常量：层级枚举、data_level、OrgMemberRole 扩展 | go build 通过；单测枚举序列化 | 1 |
| 3 | access 包扩展：可见规则/读取规则/层级判定（新增文件组合，不改上游判定函数） | 单测：正例+负对照 ≥10 用例，含可见不可读 | 1 |
| 4 | kb_access_requests 仓储与状态机（pending→approved/rejected/expired） | 单测：流转+过期+未批拦截 | 1 |
| 5 | 审批提醒 job（24h 提醒 / 72h 升级，走渠道推送） | 单测：触发条件与文案 | 1 |
| 6 | 钉钉通讯录同步服务（增量 webhook + 每日对账）→ external_identities | 单测：组织树/成员映射；webhook 签名校验 | 1 |
| 7 | 权限回收消费者（组织变更事件 → 权限失效 ≤1h） | 单测：回收后 Check=false（A19 负对照） | 1 |
| 8 | 敏感库拦截：data_level + 企业协议开关（fail-safe 默认禁用） | 单测：全员不可达（含管理员）+ 开关复现（A5） | 1 |
| 9 | 管理后台 API：建库/层级配置/授权/审批/开关 | handler 单测 + 集成用例（A1 判定） | 1 |
| 10 | 钉钉 SSO OAuth + 飞书/企微身份映射 | 单测：三源映射到同一 user（A6 判定） | 1 |

### M2 问答主链路与渠道（→ A7、A8、A20）

| # | 任务 | 验证 | 阶段 |
|:-- |:---- |:---- |:---- |
| 11 | 检索入口前置鉴权（先鉴权后检索，无权库不进召回集） | 单测：10 条越权负对照（A4） | 2 |
| 12 | 答案标注来源库（引用带 KB 元数据） | 黄金集跑批断言引用标注 100%（A8） | 2 |
| 13 | 无答案兜底 + 无答案登记 | 无命中用例 → 兜底文案 + 记录可查（A8） | 2 |
| 14 | 网页端桌面适配完善 + 登录接入 | 桌面浏览器冒烟清单（A7） | 2 |
| 15 | 钉钉渠道接组织身份（机器人 + SSO 同源） | 渠道联调：身份与权限一致（A6/A7） | 2 |
| 16 | 飞书/企微渠道身份映射 | 渠道联调：映射后权限一致（A6） | 2 |
| 17 | 临时文件问答（不入索引，标注临时会话文件） | 上传→回答→索引无该文件断言（A20） | 2 |

### M3 治理与计量（→ A9、A10、A18、A13）

| # | 任务 | 验证 | 阶段 |
|:-- |:---- |:---- |:---- |
| 18 | llm_usage 落库（tokens + server_tool_use，取自响应 usage） | 记录与 DeepSeek 返回 usage 对账（A9） | 3 |
| 19 | 计量聚合视图 + 部门维度 | 报表数据与明细对账一致（A9） | 3 |
| 20 | 审计事件补齐 + auditor 角色（查看需专门权限） | 事件清单逐类产生记录（A10） | 3 |
| 21 | 运营统计报表页（日活/问答量/点踩率/无答案率/审批时长） | A18 判定全项 | 3 |
| 22 | 工具分级标签 + 场景开关 | 开关即时生效 + 关闭无计费记录（A13） | 3 |

### M4 记忆·评测·试点就绪（→ A11、A14–A17）

| # | 任务 | 验证 | 阶段 |
|:-- |:---- |:---- |:---- |
| 23 | 记忆条目元数据（source/timestamp/confirmed）+ 冲突仲裁（写入需确认） | 调岗用例（A14 判定） | 4 |
| 24 | 记忆列表/删除 API（用户自助） | 删除后跨会话不再引用（A14） | 4 |
| 25 | 历史留存清理 job（≥180 天）+ 自助删除/导出 | 软删后审计保留（A15） | 4 |
| 26 | 黄金评测集 YAML + 回归 CLI + 报告 | 跑批出前后对比报告（A16） | 4 |
| 27 | 点踩自动入评测集 | 点踩后集合内出现该题（A16） | 4 |
| 28 | 运维 runbook 四件套 + 一次备份恢复演练 | 演练记录归档（A17） | 4 |
| 29 | DeepSeek 限流降级 + 指数退避 + 渠道兜底文案 | 模拟限流走兜底文案 | 4 |
| 30 | 收尾：A1–A20 验收自查对照表全绿 + 完工验收（派未参与执行的审查员） | 自查表 + 重跑证据附于本文件记录节 | 4 |
| 123 | ✅ 已交付并验收（2026-11-21，`539ef3b`+`88a318d`+`e6bf251`+`066f34d`） 上游 `Tencent/WeKnora` 108 个核心功能与修复提交安全合入（`git merge --no-ff 23ed881` 合入前 106 个提交 + cherry-pick `0831c18`/`fb2afd4` 重解析不断线修复） | 双构建、全套前后端单测、`attack-suite` 12/12、黄金集 20/20 溯源（`passed=15/20`，5 道空部门库既往差异）回归通过 | 4 |
| 132 | ✅ 已交付（2026-11-21）外部登录账号（钉钉/飞书/企微）严格 1 对 1 绑定 + 自助/管理员解绑 + 纯 SSO 用户防锁死（迁移 `000163`/`sqlite 000069`/`mysql 000068`、409 冲突拦截、`/auth/external-identities/mine*`、`/auth/dingtalk/bind`、`UserProfile.vue` 解绑卡片） | 三库迁移与防重、`ExternalIdentityService` 单测 17 例、DingTalk bind handler 7 例、router 409/DELETE/再绑集成测与真实浏览器实测 | 4 |
| 137 | ✅ 已交付（2026-11-22） **（模块 B-1，审计 #1/#2/#3/#4/#6/#10/#14）本地私有化 / 云托管 RDS 通用部署与公网安全基线收口**：①将 `docker/Dockerfile.app` 的 `WeKnora` 修正为 `fengfan`（保留 `/app/WeKnora` 兼容软链），`docker-compose.yml` 改为自有镜像名 `fengfan-ui`/`fengfan-app` 并提供 `docker-compose.prod.yml`、`deploy/nginx-ssl.conf.example`、`deploy/Caddyfile.example` 与 `CORS_ALLOWED_ORIGINS` 白名单；②将 `000160`/`000161` 演练迁移从自动主迁移链剥离为无害空迁移（完整 SQL 保留于 `scripts/seed-oa-datacenter.sql` 并由 `SeedDemoOADataCenter` 按需执行），生产迁移失败 fail-fast 退出，GORM 与 migrate 统一支持 `DB_SSLMODE` 适配云 RDS；③`GIN_MODE=release` 启动与 `user.go` 强制校验 `JWT_SECRET`（非空、非弱占位、≥16 字节）与 32 字节 `SYSTEM_AES_KEY`，生产默认 `LOG_LEVEL=info`、`DISABLE_REGISTRATION=true`、`WEKNORA_AUTH_COMPLEX_PASSWORD_ENABLED=true`，数据中台演练接口与前端按钮受 `ENABLE_DEMO_SEED`（`release` 默认关闭返回 403 并隐藏按钮）控制；④交付宿主机定时 `scripts/prod-backup.sh`（保留 14 天）与 `scripts/prod-healthcheck.sh`（`/health` + >85% 磁盘水位钉钉告警）并更新 `运维runbook.md` | `Dockerfile.app` 含 `/app/fengfan` 且 Compose 配置通过；全新库迁移不含 `000160`/`000161` 超级权限角色且 `DB_SSLMODE` 生效；`security_baseline_test.go`、`cors_config_test.go`、`external_datasource_erp_seed_test.go`、`external_datacenter_erp_test.go` 全绿 | 4 |
| 161 | ✅ 复核通过（2026-11-25，提交 `9325b1e`） **Windows 检出 CRLF 致 Docker 镜像构建失败收口**（任务137 部署链路回归发现）：`.gitattributes` 缺 `*.tsv` 规则，Windows 默认 `core.autocrlf=true` 将 `licenses/sources/modules.tsv` 转为 CRLF，`COPY . .` 带入容器后 `scripts/check-license-bundle.sh:20` 的 64 位十六进制校验因 bash `read` 不剥离 `\r` 而失败（字段 65 字符），`docker build` 止于 `copy-licenses` 步骤。**修复**：`.gitattributes` 补 `*.tsv text eol=lf` 并归一工作区。**复验**：容器内 `od -c` 确认 LF；原失败点两模块均 64 位且匹配 YES；`check-license-bundle.sh` 与 `copy-licenses.sh` 完整跑通（`mysql-v1.10.0.zip: OK` / `go-m1cpu-v0.1cpu.zip: OK`，产物含 2 个源码 zip）；`check-trace.py` 退出码 0。**残留风险**：git 不就地转换已有工作区文件，其他早前检出的开发者需自行 `git add --renormalize` 或重新检出，否则构建仍失败 | 容器内 `od -c` 确认 `modules.tsv` 为 LF；原失败点 `mysql-v1.10.0.zip` / `go-m1cpu-v0.1cpu.zip` 两模块均 64 位且匹配 `YES`；`check-license-bundle.sh` 与 `copy-licenses.sh` 完整跑通（产物 2 个源码 zip）；`python scripts/check-trace.py` 退出码 0 | 1 |
| 138 | ✅ 已交付（2026-11-22） **（模块 B-2，审计 #5/#9）钉钉通讯录同步单根租户唯一索引兼容与 SSO 反代 HTTPS 安全加固**：①修复 `dingtalk_directory_sync.go` 首次同步批量插入 `ParentID = nil` 触发 PostgreSQL `uq_tenants_single_root`（`23505`）唯一约束冲突，同步前先通过 `ensureSingleRootTenant` 锚定唯一公司根租户并以根 ID/父租户 ID 落库；②修复 `dingtalk_sso.go` 忽略 `provisioning` 参数硬编码 `create_personal` 的缺陷，反代 HTTPS 下兼认 `X-Forwarded-Proto: https` / `X-Forwarded-Ssl: on` 标记 OAuth Cookie `Secure`，并将 `state_mode`（`login`/`bind`）纳入 HMAC 签名 `state` 载荷与 `dingtalk_oauth_state_mode` Cookie 双向校验 | 含 `uq_tenants_single_root` 唯一索引的 `dingtalk_directory_sync_test.go`（10/10）全绿；`dingtalk_sso_test.go`（service 10/10 + handler 9/9）覆盖 `provisioning` 透传、`X-Forwarded-Proto: https` `Secure` Cookie 与 `state_mode` 篡改拦截全绿 | 4 |
| 143 | ✅ 已交付并复核验收（2026-11-22） **确认 `sandbox`/`docreader` 上游镜像来源并拆分生产版本变量**：①基于 `git diff --stat 23ed881..HEAD -- docreader/ mcp-server/ docker/ services/ deploy/ internal/sandbox/` 与 `git log` 确认 `docreader/`、`sandbox`、`odl-hybrid`、`mcp-server` 均为 0 二开，有意沿用上游镜像并在 `docker-compose.yml` 补充中文注释；②自有镜像（`fengfan-ui`/`fengfan-app`/`fengfan-mcp-erp`/`fengfan-mcp-oa`）拆用 `${FENGFAN_VERSION:-latest}`，上游 `sandbox`/`docreader` 改用 `${UPSTREAM_WEKNORA_VERSION:-${WEKNORA_VERSION:-latest}}`（保留旧变量兼容未改动上游 `scripts/start_all.sh`/`docker-compose.dev.yml`/`scripts/cloud-image/*`），同步更新 `docker-compose.prod.yml` 与 `.env.example`；③在 `运维runbook.md` 与 `生产部署全盘审计与缺陷优化清单-2026-11-22.md` 写入核查证据、脚本边界与完整「生产镜像来源表」 | 复核实测三组变量（仅 `FENGFAN_VERSION=v1.0.0-test` / 叠加 `UPSTREAM_WEKNORA_VERSION=v0.2.0-up` / 仅旧 `WEKNORA_VERSION=v0.1.9-legacy`）下 `docker compose -f docker-compose.yml -f docker-compose.prod.yml --profile erp --profile full config` 全部 exit 0 且版本隔离/回退正确；`python scripts/check-trace.py --verbose` exit 0 | 4 |
| 144 | ✅ 已交付（2026-11-22） **落地企业级统一验证门禁与 `bsk` 冒烟框架**：①扩展 `localeKeyAudit.test.ts` 至 32 个企业组件/视图零死键直检；②新增 `scripts/verify-enterprise.py` 集成双端 Go 构建、Go `-race` 与零空跑守卫、前端 `npm ci --dry-run`/类型/i18n/画布与样式单测、`dist/` 与 `web/` 一致性及陈旧产物拦截、SVG 包围盒/禁用词检查与部署/Compose 3 环境契约；③新增正负对照单测 `scripts/test_verify_enterprise.py` 及 `scripts/e2e-bsk-smoke.py` 真机冒烟脚手架；④经授权将 `--fast --skip-go` 接入 `.githooks/pre-push` 并固化 `AGENTS.md` DoD 硬规则 | `test_verify_enterprise.py` 7/7（含 6 条负对照）；`verify-enterprise.py` 全门禁 exit 0；`e2e-bsk-smoke.py --base-url http://localhost:18080` 登录 4 图实跑通过；本地 bare 仓库真实 `git push` hook 正/负对照触发验证通过；`check-trace.py --verbose` exit 0 | 4 |
| 145 | ✅ 已交付（2026-11-22） **全仓代码 BUG 清零与失效核心回归防线恢复**：①修 `eval_run.go` 同时间戳对比 BUG 并补单测；②更新 `tenant_skill_served_test.go` 过滤内置技能与 SQLite 测试 DDL `hierarchy`/`data_level`/`storage_quota` 列；③修 `knowledge_download_test.go` 临时目录与 `deployment_capabilities_test.go` CRLF 兼容；④修 `en-US.ts` 术语残留并同步 `web/`，恢复 `sessionLoad.test.ts`（17 条）、`automationEditorLifecycle.test.ts`（14 条）与 6 套 `useChatStreamHandler`/`useChildAgentStream` 核心防线共 84 条用例；⑤扩充写入 `verify-enterprise.py` | 目标 `repository`/`service`/`handler` Go 测例全绿；前端 9 套件 84/84 通过；重编 `web/` 后全量 `verify-enterprise.py` 10/10 PASS；`test_verify_enterprise.py` 7/7 OK；`check-trace.py` exit 0 | 4 |
| 146 | ✅ 已交付并真机实测（2026-11-22） **剩余 7 个工作台页真机 `bsk` 走查收口（不含 OA MCP/真实 IM）**：①`:18080` + `bsk` 全流程实测自助注册/工作台引导、组织架构、自动化 5 步编辑器、公文工作流、营销跳转、运营统计、工具箱 3 标签与设置/评测页及 PNG 目检，并清理走查测试申请；②抓获并修复 `ApiIntegrationSettings.vue` 纯 Web 挂载串行阻塞 Wails 轮询导致 `API 集成` 卡死转圈缺陷，补 `apiIntegrationMount.test.ts` 接入 `verify-enterprise.py` 并零停机镜像 `web/`；③扩展 `e2e-bsk-smoke.py`（`--workbench`、免代理 `/health`、扩充 `RAW_I18N_RE`）实测全过 | `apiIntegrationMount.test.ts` 2/2；`:18080` `bsk` `1.2s` 复测及 `e2e-bsk-smoke.py --authenticated --workbench` exit 0；全量 `verify-enterprise.py` PASS；`test_verify_enterprise.py` 7/7 OK；`check-trace.py` exit 0 | 4 |
| 167 | ✅ 复核通过（2026-11-28，复核者独立复验 `b2afb3eb0`） **精选 cherry-pick 上游 v0.9.1 高价值稳定修复（8 笔，时间序逐笔 `-x` 合入）**：①`f59bc1c` IsImageType 大小写不敏感；②`a73c664` compaction 轮次取消即中止；③`9a762d9` stream GetEvents/GetSteerEvents 负偏移钳制；④`032c67f` client 拒绝 JSON 尾随数据；⑤`71c32af` 提及文件浏览器锚定输入框上方与弹层样式对齐（前端 4 文件）；⑥`fc39b1f` FAQ 库默认索引策略落库（堵任务 156 踩过的 FAQ 零候选坑，保留企业字段零丢失）；⑦`795fc74` JSON 恢复保留转义反斜杠（保留任务 163 单飞缓存与隔离键）；⑧`fea856e` 取消后停止物化知识文件（保留企业权限与租户隔离校验）。**跳过**：`fb18d80`+`89cb4ba`（i18n 拆包懒加载，破坏 brand.ts 覆盖层与 localeKeyAudit，留专项评估）、`4374bf3`（首注册自动提管理员，与企业单根租户组织模型冲突，永久跳过） | 受影响包 `-tags sqlite_fts5 -race` 全绿；前端重建 + `dist→web` 清空同步 + `bsk` 对话页 `@` 提及冒烟（1440×900 & 1280×720，不与任务 154 `/` 面板冲突、控制台 0 报错）；`verify-enterprise.py` 10/10、`test_verify_enterprise.py`、`check-trace.py --git-days 14` exit 0（A1） | 4 |
| 163 | ✅ 复核通过（2026-11-28，复核者独立复验 `c01c035`/`b2afb3eb0`） **LLM 提示缓存计费修复、KV 前缀稳固、查询缓存与遥测（对应 `11914af` / `7e91ee5` / `c01c035`）**：①`EstimateCostMicros` 按未命中输入与 CacheRead/CacheWrite 分项计价防重复计费，并对齐 `pool_usage_recorder` 查价条件；②system/tools 静态化、动态上下文移入当轮 user 消息、MCP 工具 schema/句柄与沙箱工具描述跨会话字节确定性；③新增单飞有界 `TTLLRU` 查询向量缓存与 0 历史改写缓存（隔离租户/模板/日期）；④`/tenants/:id/operations` 补 `PathTenantMatch()` 并在 `/stats` / `/overview` / `/models` 暴露缓存命中率遥测 | `usage_pricing_test`、`TTLLRU`、`query_embed_cache_test`、`query_understand_cache_test`、`TestSandboxToolCopyIsByteIdenticalAcrossSessions`、`TestOperationsPathTenantMatch` `-race` 全绿；`:18080` 实测公司管理员 `/operations/*` 含 `cache_hit_rate`、跨租户与员工均 `403`（A9, A18） | 4 |
| 164 | ✅ 已交付并验证（2026-11-28） **将任务 162/163/167 核心回归测试接入统一门禁、修复验证脚本并刷新企业治理文档**：①`scripts/verify-enterprise.py` 补全 `agent(-race)`、`retriever/postgres(-race)`、`common(-race)`、`chunker(-race)`、`models/api(-race)`、`openaicompletions(-race)`、`reranking(-race)` 与 `service`/`agent/tools`/`chat_pipeline`/`repository`/`router`/`useMentionFileBrowser.test.ts` 回归；②`scripts/test_verify_enterprise.py` 补回归守卫断言；③修复仓外 `verify-scripts/task162_163_live_checks.py` 的 `cache_hit_rate` 字段与双角色 403 断言；④同步刷新 `docs/enterprise/README.md`、`specs/README.md`、`产品全景图.md`、`需求追踪矩阵.md` 进度看板，并清理残留旧二进制/废弃探测脚本/`weknora-verify` 过期 worktree | `test_verify_enterprise.py` 全 OK；`check-trace.py --git-days 14` exit 0；全量 `verify-enterprise.py` PASS（0 FAIL，0 `[no tests to run]`）（A17） | 4 |
| 169 | ✅ 复核通过（2026-11-28，复核者独立复验 `d86391779`） **精选上游 `v0.9.1+` 第 2 批 11 笔高价值稳定修复（承接任务 167）**，按 A/B 两组逐笔 `git cherry-pick -x` 并保留上游来源。**A 组（6 笔，零上游中间依赖）**：`dd0ce098b` PDF.js CMaps 随包发布（中文 PDF 引用预览）、`f2863f2e3` 同名文档引用按已索引段落解析、`6fdd7ec83` 子路径部署下 MCP OAuth 与 IM Webhook 回调 URL 修复、`4764a81a9` 批量建索引跳过空白向量输入、`d2ac2e9c9` 合并批次 embedding 响应索引重映射、`2371b3cb4` embedding 子批首错即取消并发请求。**B 组（5 笔，含历史重叠文件，逐行核验红线）**：`f4d82fcd7` 无文本查询跳过 rerank（仅取 3 个 Go 文件，swagger 视需要最小补 `"no_query"`）、`51c7e66db` stop 后不再追加固定兜底答案（仅补 `consumeFallbackStream` 的 `ctx.Err()` 早退，严禁动 A44 脱敏/预算配额/模型回退）、`ccc510c94` 停止读取已取消的上游流（保留 `think.go` 既有改造）、`00b345672` 数据分析并发运行表隔离（`tableNamespace` UUID 前缀，核验 `authorizeKnowledgeInSearchTargets` 与租户归属原样）、`7e10862c4` FAQ 入口加载重试耗尽后终结（同步对齐 `dd10bc73c` 的 3 行断言）。**跳过**：`66daf0401`（限流同毫秒计数，任务 158 已实现 `seq atomic.Uint64`）、`fbea6e8b2`（飞书 Token 自愈，依赖上游 3 笔重构）、`fb18d80`+`89cb4ba`（i18n 拆包）、`4374bf3`（首注册提管理员）、`dd10bc73c` 其余回滚项 | 11 笔新旧 SHA 对照表；B 组 5 笔冲突与红线逐行核验结论；后端 8 个受影响包 `-race` 全绿（`models/api`/`models/embedding`/`service/retriever`/`chat_pipeline`/`types`/`handler`/`agent`/`agent/tools`）；前端 4 个新增测试 + `type-check`/`check-i18n`/`npm test`/`build` 全过且 `web/` 清空同步后 `cmaps/` 实际存在；`bsk` 冒烟登录/对话/设置控制台 0 报错；`verify-enterprise.py` 11/11、`test_verify_enterprise.py` 全绿、`check-trace.py --git-days 14` exit 0；gofmt 干净且新增行 ≤120（A1） | 1 |

（30 条 ≤40，符合 TierSpec 上限。每任务一个提交，提交说明带四行。）
| 170 | ✅ 复核通过（2026-11-29，复核者独立复验 `172e2dd06`） **Batch 2A 收口修补：空库冷启动时序修复、构建瘦身、首次建管 SOP 与 Go/前端高危依赖安全升级**（承接 Batch 2A 审计实测）：①`docker-compose.yml` 的 postgres healthcheck `pg_isready` 补 `-h 127.0.0.1`——避免 ParadeDB 首次执行 bootstrap 脚本期间仅凭 Unix socket 误判 Healthy、`app` 抢跑连 TCP 5432 被拒并中断 frontend 依赖启动；门禁 `g_deploy()` 补该校验断言并在 `test_verify_enterprise.py` 加正负对照；②`.dockerignore` 瘦身（先 `git grep` 核对 `examples/`、`website-docs/`、`web/` 是否被 Dockerfile.app 或非 desktop 构建的 `go:embed` 引用，未引用才排除；`.mimosa/` 405MB 必排）；③`阶段5-生产联调验收Runbook.md` 补「全新空库首次生产冷启动与建管 SOP」（首启临时 `DISABLE_REGISTRATION=false` + `WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL` 注册首个管理员后立即改回并验证 403；Linux 构建须 `go1.26.11+` 基础镜像；国内环境镜像源/代理说明）；④Go/前端高危依赖安全升级：Go A 组直升（excelize/x/net/x/image/x/crypto/x/mod/compress/gobwas-ws/brotli/gorilla-websocket），B 组逐个试升（grpc/mcp-go/otel/etcd，撞 replace 或 breaking 则回退记录）；红线：严禁改 `go 1.26.0` 声明、ollama 与 weaviate 不强改只登记；前端 `npm audit fix`（严禁 `--force`，katex 不跨 major），目标生产依赖 0 critical/0 high/0 moderate | 双构建（标准 + desktop）0 错误；`govulncheck` 前后漏洞数对比（基线 80 项）；`npm audit --omit=dev` 达标对比；`npm run type-check`/`check-i18n`/`test`（对比基线 0 新增失败）/`build` + `dist→web` 清空同步；`verify-enterprise.py` 11/11、`test_verify_enterprise.py` 含新增正负断言、`check-trace.py --git-days 14` exit 0（A17） | 1 |

### M5/M6 已拆出

> 知识库隔离与权限（原 M5，任务 31–42）移至 `../阶段1b-知识库隔离与权限/tasks.md`；
> Agent 安全与执行（原 M6，任务 43–49）移至 `../阶段1c-Agent安全与执行/tasks.md`。
> 本文只保留 M1–M4（任务 1–30）。

## 6 记录
