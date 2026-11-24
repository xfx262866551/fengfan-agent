# tasks：企业能力深化与资产运营（阶段 5）

> 配套 `requirements.md` / `design.md`。C 档 spec。
> **前置红线**：必须等 **任务 151 与任务 152 全部验收通过并由复核者签字** 后，方可启动任务 153。
> **执行纪律**：一次只推进一个任务；本任务全部强制门禁未过，不进入下一个任务。

## 交付批次（可独立上线）

- **阶段 5a（资产与日活倍增）**：任务 `153` → `A79`，任务 `154` → `A80`
- **阶段 5b（成本控费与知识闭环）**：任务 `155` → `A81`，任务 `156` → `A82`
- **阶段 5c（人员异动与合规安全）**：任务 `157` → `A83`，任务 `158` → `A84`
- **阶段 5d（IM 交互审批与运维闭环）**：任务 `159` → `A85`，任务 `160` → `A86`

## 每任务的强制门禁（缺一不可）

1. Windows 构建环境 `source scripts/dev-env.sh` 下双端 Go 构建（`sqlite_fts5` 与 `sqlite_fts5 desktop`）+ 新增/受影响单测（并发/限流/调度相关必加 `-race`）；新增 SQLite 迁移同步递增 `expectedSQLiteMigrationVersion`
2. 前端 `npm run type-check`、`npm run check-i18n`（18/18）、`styleGuard`（10/10）与受影响单元测试
3. `python scripts/verify-enterprise.py` 全 PASS（0 FAIL）+ `python scripts/test_verify_enterprise.py` 全 OK
4. 清空并全量同步 `frontend/dist/*` → `web/`
5. `:18080` + `bsk` 真机多角色走查（覆盖 `1440×900` 与 `1280×720`、权限负对照、控制台 0 报错）
6. `python scripts/check-trace.py` 退出码 `0`
7. 同步更新 `docs/enterprise/需求追踪矩阵.md` 与本目录 `验收自查表.md`
8. 按 `feat(scope): ...（任务N/AXX）` 提交，严禁 `--no-verify`

## 阶段 5 任务清单

| # | 任务 | 验证 | 覆盖 | 阶段 |
| :-- | :-- | :-- | :-- | :-- |
| 153 | **企业高频内置 Skill 扩充与办公 5 件套闭环升级**。①`internal/application/service/builtin_skills/` 新增 8 个纯指令内置 Skill：`legal-contract-review`（合同审查与红黄灯对照表）、`doc-diff-compare`（双版本制度/合同差异比对）、`office-meeting-minutes`（会议纪要与责任人/DDL 行动项拆解）、`hr-policy-advisor`（HR 制度问答与入转调离清单）、`finance-expense-check`（差旅/报销/采购付款合规预审）、`marketing-copywriting`（多渠道宣发文案矩阵与品牌禁忌自查）、`biz-data-briefing`（经营/考勤/ERP 异常归因简报）、`project-postmortem`（项目/故障 5-Why 复盘）；②同步嵌入 `builtin_skills.go` 的 `officeSkillSources` + `embed.FS`，严控描述长度且保持 `mergeBuiltinSkills` 同名覆盖不破坏；③升级现有 `office-gongwen`/`office-weekly`/`office-report`/`office-ppt`/`office-email`，补全范本库检索、画布 `submit_document_workflow` 一键送审引导，以及需要 `.docx`/`.pptx`/`.xlsx` 真文件导出时在沙箱调用 `python-docx`/`python-pptx`/`openpyxl` 的规范 | Go 单测验证 15/16 个内置 Skill 解析有效（无重复名/非法名）及同名上传覆盖优先级；`:18080` 真机多场景对话实测合同审查、差异对比、会议纪要、公文联动触发对应 Skill 并写入画布/送审；`verify-enterprise.py` 与 `check-trace.py` 全绿 | A79 | 5a |
| 154 | **三级提示词模板库、部门可配场景卡与 6 套岗位样板**。①PG `000166` / SQLite `000072` 新增 `prompt_templates_library`（公司/部门/个人三级，`{{变量}}`）与 `workspace_scenario_cards` 表，同步更新 `expectedSQLiteMigrationVersion`；②后端 CRUD + 严格 RBAC（员工禁写公司/部门模板 `403`、A 部门不可见/改 B 部门 `403`）+ 读取默认回退 `enterpriseOverrides.ts` 4 卡逻辑；③前端主对话与新建对话 `Input-field.vue` 支持 `/` 呼出提示词列表 + `{{变量}}` 参数小窗填空，`creatChat.vue` 动态拉取本级生效场景卡；④`agent_system_prompt.yaml` 与前端智能体创建弹窗补齐 6 套企业岗位样板（法务、HR、财务、行政公文、营销策划、客户支持）一键预填（6 语言 i18n） | 双库迁移 + 部门/员工越权 `403` 单测；`Input-field` `/` 选择器与 `{{变量}}` 解析前端单测；`:18080` + `bsk` 三角色实测部门管理员配场景卡/模板、普通员工 `/` 填入发送与 B 部门不可见负对照；`check-i18n` 与 `verify-enterprise.py` 全绿 | A80 | 5a |
| 155 | **FinOps 月度预算配额、80% 预警与 100% 降级/阻断**。①双库迁移新增 `budget_quotas` 与月度预警去重表，支持公司/部门/个人三层 Token 与微元金额（`monthly_cost_limit_micros`）上限及 `over_limit_action`（`warn_only`/`downgrade_pool`/`block`）；②管理员配额与审计写入（部门管理员不可超公司配额、不可改他部门 `403`，变动写 `audit_logs`）；③问答与模型解析入口接入超限判定（短 TTL 累计缓存不拖慢首字）：80% 当月幂等推站内/IM 告警、100% `block` 拒答并返回可读中文错误、`downgrade_pool` 路由至轻量备池且 `llm_usage` 归因备池真实成员；④运营页补预算配置入口与员工「我的本月额度」展示条（6 语言） | 边界/权限单测 + 80% 同月不重复预警单测 + 三种 100% 策略切换/阻断测试；真机实测设小额预算先放行后降级备池/阻断并核对 `llm_usage` 与 `audit_logs`；`-race` 无竞态 | A81 | 5b |
| 156 | **知识质量点踩运营闭环与文档有效期生命周期治理**。①消息点踩接口/UI 增加结构化原因（`outdated`/`missing_citation`/`wrong_scope`/`irrelevant`）与备注；②运维治理界面新增「待处理点踩队列」与「低命中/零命中文档巡检」，管理员点击「一键转 FAQ」预填问题与修订答案并校验 `CheckWritableForKB` 写入；③`knowledge` 表双库增量扩 `expires_at` 可空列，后台周期扫出即将到期/已过期文档推送管理员提醒，界面支持编辑过期时间与过滤待复核列表（严禁自动删除文档） | 点踩入队、权限受控「一键转 FAQ」（无写权限库 `403`）、到期扫描提醒（边界天数）与零命中统计单测；`:18080` + `bsk` 实测员工点踩 → 管理员待处理转 FAQ 并能在问答命中；文档不过期静默删负对照通过 | A82 | 5b |
| 157 | **人员离职与跨部门调岗一键权限回收与资产交接**。①`users` 表双库增量扩 `tokens_revoked_after`；认证中间件强制比对 `iat < tokens_revoked_after` 拒绝已失效会话（Redis + 内存失效缓存在 1s 内生效）；②事务接口 `POST /company/members/:user_id/offboard` 与 `/transfer-department`（仅公司管理员 `403` 防护）：一键置非活跃或迁目标部门、即时清空 `kb_access_grants` 借调/分享/再分配、将名下个人库及自定义智能体批量移交指定主管或归档只读，并全量记入 `audit_logs`；③成员管理界面接入向导弹窗（选择接收人/归档策略并二次确认，6 语言） | 事务与 `401/403` 会话即刻失效集成测试（旧 JWT 在 1 秒内请求全拒）；授权清零与知识库/智能体归属转移断言；部门管理员调该接口 `403` 负对照；`:18080` + `bsk` 实操交接后接收人可查原个人库、离职号即踢下线 | A83 | 5c |
| 158 | **动态员工水印、审计安全导出、防爆破限流与入部姓名化**。①公司设置增加「安全水印开关」，前端 `WatermarkOverlay.vue` 覆盖对话区、画布与文档预览（SVG 姓名+时间、`pointer-events: none`）；②`/platform/audit` 新增防 CSV 公式注入（`=`, `+`, `-`, `@`, `\t`, `\r` 前置 `'`）导出及 JSONL 归档下载 + 保留策略清理，仅公司管理员可调；③登录/找回/借调/导出端点接入 Redis+内存滑窗限流（超限返回 `429 Retry-After`）；④修复 `Departments.vue` 待审批列表仅展示 `user_id` UUID 问题（后端关联返回真实姓名与邮箱） | 水印开关单测与遮挡无阻断测试；CSV 公式中和全载荷单测 + 越权 `403`；限流连续爆破 `429` + `-race` 并发测试；`:18080` `1440×900`/`1280×720` `bsk` 截屏验水印、导出文件与中文姓名入部审批表 | A84 | 5c |
| 159 | **钉钉/飞书/企微交互式审批卡片闭环**。①入部申请、跨部门借调、文档工作流三类审批推送升级为三渠道交互卡片并持久化 `im_approval_cards`（双库迁移，含 `action_nonce` 防重放）；②新增统一 IM 回调端 `POST /im/callbacks/:channel/approval`：严格校验渠道签名 → `action_nonce` 一次性防重放 → 外部身份映射内部 `UserID` → 二次权限校核 → 执行审批流转并写入真实审批人 `audit_logs`；③保留纯文本消息兼容与配置指引 | 伪造签名拒收 `401/403` 单测、重复回调 `action_nonce` 幂等拒绝单测、权限撤销后点旧卡 `403` 负对照、三类业务审批状态流转 + 审计写入全链路测试 | A85 | 5d |
| 160 | **平台健康体检面板与外部真环境（OA/ERP/IM）联调收口**。①新增仅公司管理员可见 `/platform/health` 与 `GET /system/health-overview` / `POST /system/health-overview/probe`（部门/员工 `403`，响应绝对脱敏不回传密码与 Key），实时探测并呈现 PG/ParadeDB、Redis、向量引擎、解析引擎、模型池及成员冷却、IM 凭据、外源数据源状态；②交付外部真环境（OA/ERP/IM）非侵入验证脚本与《阶段 5 生产联调验收 Runbook》，完成阶段 3 联调收口 | RBAC `403` 负对照 + 断连故障状态精准识别（红/黄标错）单测与接口测试；`verify-enterprise.py` 全项 + `check-trace.py` 全绿；`:18080` + `bsk` 双分辨率真机体检截图与联调验收闭环 | A86 | 5d |
