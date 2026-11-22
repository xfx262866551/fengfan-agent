# tasks：知识库隔离与权限（阶段 1b）

状态：草稿　档位：C　来源 PRD：企业agent平台-PRD.md（7.2-30~39）
前置：阶段 1a（底座与知识问答）已交付租户模型、access 包、审计、租户角色体系

> 本 spec 从「阶段1-底座与知识问答」拆出（原任务 48 项，超 TierSpec 40 条上限）。
> 任务编号沿用原 M5 的 31–42 段，**不与阶段 1a 的 1–30 冲突**。

## 1 任务概览

| 编号段 | 主题 | 任务数 |
|:------ |:---- |:------ |
| 31–34 | 个人库隔离与写权限 | 4 |
| 35 | agent 检索范围 | 1 |
| 36–37 | 存储额度 | 2 |
| 38–39 | 总览页与审批可见 | 2 |
| 40 | 并发超额（文档交付） | 1 |
| 42 | 底层查询编译期强制 | 1 |
| 49 | 收尾 | 1 |
| 50 | 品牌与开源致谢（跨阶段插入） | 1 |
| 51 | 产品改名「风帆」（跨阶段插入） | 1 |
| 52 | 模型接入网络前置核对（跨阶段插入） | 1 |
| **合计** | | **15** |

> 编号 41 属阶段 1a 的收尾任务，不在本 spec。任务 50/51/52 是 7.2-46/7.2-47 与模型接入前置的跨阶段插入，不属原 31–42 号段。

## 2 任务表

**建议执行顺序 31 → 32 → 35 → 36 → 33 → 34 → 37 → 50 → 51 → 38 → 39 → 40 → 42 → 49**
（先小后大，每步可独立验证；35 与 33 是大风险，放中间，前面先跑通小的）

| # | 任务 | 验证 | 验收 |
|:-- |:---- |:---- |:---- |
| 31 | 个人空间自动建默认个人库（幂等，密码注册 + 钉钉 SSO 两路） | 新用户登录后个人空间有「我的知识库」；部门空间列表无此库 | A30 |
| 32 | 个人库共享拦截（服务层拒 + 审计，非前端隐藏） | 对个人库发起共享/组织共享/共享链接全部被拒并留痕 | A31 |
| 33 | 层级写权限判定 + 接 `RequireKBWrite`（开关 `enterprise.tier_write_gate`） | 三层负对照各一条 + 管理者正对照 | A32 |
| 34 | 企业库共享强制降为 viewer（任意 editor 输入改写并记审计） | 传入 editor 被改写；共享后员工仍不可写 | A32③ |
| 35 | **agent 检索清单改由权限计算**（`buildSearchTargets` 取交集 + `getKnowledgeBaseInfos` 二次校验，开关 `enterprise.agent_scope_by_permission`） | A35 全部四条负对照 + 两条正对照 | A35 |
| 36 | 个人存储额度：`user_storage_quotas` 表 + 记账 + 拦截 + 后台可查 + **按人调控接口（含降额不删内容）+ 调整审计** | 个人额度耗尽仅拦本人，部门额度不受影响；默认 3 GiB；调高调低均即时生效并留审计；降额后已有内容保留但阻止上传 | A36②③④ |
| 37 | 知识库上限字段（只存不判）+ 单文件上限纳入验收 | 字段保存回显；超 `MAX_FILE_SIZE_MB` 被拒 | A36⑤⑥ |
| 38 | 知识库总览聚合接口 + 前端页面（四类来源角标、有效期） | 一页看全且标注来源；过期卡片自动消失 | A33 |
| 39 | 审批结果自查接口 + 可见目录直接发起申请 | 申请人可查状态/有效期/意见；无需手输库 ID | A34 |
| 40 | 并发超额已知行为写入 runbook + 压测记录 | 超额不超过一个最大文件量，下次上传即拦 | A37 |
| 42 | **底层查询改编译期强制**：旧函数收为同包私有 + 两个表态入口，75 处调用点逐个声明 | 不表态编译失败；新增未表态调用 `go build` 报错 | A38 |
| 49 | 收尾：A30–A39 验收自查对照表 + 阶段 1a/1b 联合复核（含 A1–A20 因权限改动而需重跑的用例） | 自查表全绿 + 重跑证据 | 全部 |
| 50 | 登录页去品牌化（logo/GitHub/官网/文案/页面标题）+ SystemInfo 开源致谢区块（项目链接/MIT/二次开发说明），六语言同步 | 登录页无 WeKnora 与 Tencent/WeKnora 链接；系统信息页致谢可见；六语言切换成立；登录/注册正对照 | A46 |
| 51 | 产品改名「风帆」：动态页面标题/meta、登录页项目名、内置助手名与描述（i18n + builtin_agents.yaml）、Makefile 二进制、前端包名、compose 容器名 | 六语言标题与助手名正确；`make build` 产出 fengfan；About 致谢保留；登录/问答/建库冒烟 | A47 |
| 52 | 模型接入网络前置核对：确认 app 容器可访问宿主机（extra_hosts）并修正《模型配置说明》 | `docker compose config` 中 app 含 `host.docker.internal:host-gateway`；文档与实际一致 | — |
| 53 | 主界面内页残留品牌清理（侧栏 `weknora.png` 位图 → 风帆透明底图形）+ 六语言 `createChat.title` 去 WeKnora + CSS 尺寸与深色主题适配 + 前端重建同步 `web/` | 侧栏无 WEKNORA 字样、主标题为风帆；浅/深主题 logo 均可见；折叠不破版；登录→建库→提问四步正常 | A48 |
| **49** | **（缺陷）内置智能体的模型绑定与「设为默认」入口**：①`session_agent_qa.go:162` 在 `model_id==""` 时直接报错、无兜底（快速问答有 `PickChatModel` 三级兜底，两条路径不一致）→ 内置智能体 `builtin-*` 改为走兜底，**自定义智能体仍报错**；②后端 `PUT /models/:id` 不支持写 `is_default`/`default_for`，前端模型管理也无「设为默认」→ 补齐，且同类型设新默认时自动取消旧的；③设默认落审计、仅公司管理员可操作 | 见 [任务49-内置智能体模型绑定.md](任务49-内置智能体模型绑定.md)：部门成员选内置「智能推理」能直接用；自定义智能体空 model_id 仍报错；设默认后同类只有一个默认；员工调设默认 API → 403 | — |
| 86 | **知识资产端到端跑通一路（A39）**：本地文件上传 → 解析 → 索引 → 可被问答检索命中，一次真实命中作为证据。先确认 `.txt` 能解析（若不能，说明原因并修） | 见 [任务86-知识资产端到端.md](任务86-知识资产端到端.md) §4 的 8 条：上传后 `parse_status=completed`、`chunks` 有记录、提问命中且回答正确、带 citation、部门成员也能检索、负对照（问没有的内容说查不到） | A39 |
| 88 | **CLI 集成页删除 + 用户菜单 GitHub 跳转删除**：摘掉设置里的 CLI 页签（保留 `cli/` 代码与 `CliIntegrationLanding.vue` 文件）；删用户菜单的 GitHub 项与 `openGithub`；分块示例的 `git clone` 改通用占位 | 见 [任务88-CLI页与GitHub跳转删除.md](任务88-CLI页与GitHub跳转删除.md) §3 的 8 条：**SystemInfo 致谢必须保留**（MIT 法律要求）、构建产物除致谢外无 Tencent/WeKnora 链接、六语言成立、前端重建同步 `web/` | A48 |
| 89 | **品牌文案集中化（A48 补遗②）**：品牌词散在 6 语言包 × 13 key × 79 处，改名要全文替换且易漏；上游拆 i18n 懒加载时还可能被当未引用 key 裁掉。做运行时覆盖层：新建 `src/i18n/brand.ts` 存 6 语言品牌覆盖表，`index.ts` 的 `messages` 外包一层合并，**上游 6 个语言包一个字符都不动** | 见 [任务89-品牌文案集中化.md](任务89-品牌文案集中化.md) §5 的 5 条：改 `brand.ts` 一处全站跟随、6 语言全覆盖、覆盖后无旧品牌残留、既有 i18n 测试全绿、构建无新 warning | A48 |
| 95 | **清掉 WeKnora 作为产品名的残留（任务89 补遗③）**：89 只覆盖了「风帆」系列词，漏了旧产品名 `WeKnora`——六语言包仍有 60–62 处（settings 29、integrations 9、assistant 9 等）。**关键：不能全文替换**，因为 61 处里混着三类东西——A 纯产品名（该改成 `{brand}`）、B 上游第三方服务名 `WeKnora Cloud`/`WeKnora REST API`（不该改，改了是错误归属）、C 法律致谢 `本项目基于 Tencent/WeKnora 构建`（MIT 要求必须保留）。做法：逐条分类后只改 A 类，B/C 加白名单注释；同时把 `brand.test.ts` 第 1 条断言扩成「含 WeKnora 且不在白名单也未覆盖 → 失败」，防以后再漏 | 见 [任务95-清掉WeKnora产品名残留.md](任务95-清掉WeKnora产品名残留.md) §4 的 6 条：A 类六语言全改、B 类原样保留、C 类原样保留、删覆盖项测试变红（负对照）、设置页与集成页看不到 WeKnora 产品名、致谢仍可见 | A48 |
| 96 | **界面隐藏 WeKnora Cloud（代码保留）**：WeKnora Cloud 是上游的腾讯托管服务（`weknora.weixin.qq.com`，提供 chat/embedding/rerank/vlm + 文档解析），我们用自己的 AI Work 网关，从未配置过它。用户要求「保留代码只为合并，别在界面出现」。做法：**只改前端存储层一处**——`stores/modelProviders.ts` 的 `providersFor` 加 `HIDDEN_PROVIDER_IDS = new Set(['weknoracloud'])` 过滤；`providerById` **不过滤**（否则编辑老行会空白）。后端 provider 注册表、i18n 语言文件**一律不动**（动了就与上游冲突）。 | 见 [任务96-界面隐藏WeKnoraCloud.md](任务96-界面隐藏WeKnoraCloud.md) §4 的 6 条：四种模型类型下拉都看不到、设置页无凭证区、后端注册表零 diff、i18n 零删 key、**手动插一条 weknoracloud 模型行仍能正常显示（负对照，证明只是不主动展示而非搞坏功能）**、既有 modelEditorFlow 测试全过 | A48 |
| 97 | **白名单错放 A 类（任务95 补遗）**：`WEKNORA_ALLOWED_PATHS` 里的 `settings.sandbox.backendDescriptions.docker` 其实是产品名，不是上游服务名。六语言交叉比对才看得出：中文省略了品牌词（「在本机 Docker 上…」），英/日/韩/俄都写了 `WeKnora host`。任务95 按中文判断时自然归成 B 类。**不改文案**（覆盖层按 key 覆盖，这里只有部分语言需要改，硬塞模板会让中文变别扭），只把它从 B/C 白名单移到「上游翻译不一致」的独立例外并加注释 | 见 [任务97-白名单错放A类.md](任务97-白名单错放A类.md) §6：不再出现在 B/C 白名单、brand.test.ts 六语言全绿、新增例外条目有注释说明 | A48 |
| 107 | **品牌 logo 换成正式设计稿方案一「领航双帆」**（A48① 的延续：当年是占位抽象帆，现换成用户指定的正式设计稿）。用户指定 `C:\Users\Administrator\Desktop\fengfan-logo\concept-1-linghang`。三处接入：①`menu.vue` 侧边栏展开态——内联 `stroke=currentColor` 旧图形换 `icon.svg`（32px），**删掉深浅主题的 `color` 覆盖**（图是渐变填充，不吃 `currentColor`）；②`Login.vue` 登录页抬头加图形标（40px）+ i18n 品牌名横排——**不用 `lockup-light.svg`**，因为那把「风帆」两字写死在 SVG 里，本站品牌名走 `brand.ts` 的 `BRAND_NAMES`（六语言不同）；③`index.html` favicon 换 `favicon.svg`，旧的 `public/favicon.ico` 是上游跟踪文件**保留不删**。资源放 `frontend/public/logo/`，路径用 `import.meta.env.BASE_URL` 拼接以兼容 `VITE_BASE_PATH` 子路径部署。 | 见 [批量交付单-任务107-品牌logo.md](../../批量交付单-任务107-品牌logo.md) §2 的 6 条：①侧栏图形标 32px；②深浅主题渐变都正常（不丢色不变黑）；③登录页中文/外文切换时品牌名跟着变（**这条专门防「用 lockup 把中文写死」**）；④favicon 是深底徽章版且 HTTP 200；⑤产物里是 `${BASE_URL}logo/icon.svg` 而非硬编码；⑥**负对照：构建产物里旧 logo 路径 `M176 96` 计数必须为 0** | A48 |
| 121 | ✅ 已交付并验收（2026-11-21，`b95949c`+`fd2a36b`+`f25cc9c`+`d88bce6`） **登录页视觉重塑（深海蓝背景 + 4 张风帆企业场景 SVG 轮播图 + 企业宣传文案 + 钉钉扫码登录按钮接入）**：①`Login.vue` 主背景改为风帆深海蓝渐变并补 `:deep(.swiper-slide)` 防叠影；②重绘 `frontend/src/assets/img/screenshot-1..4.svg` 为四张深海蓝中文企业场景插画（清除 `WeKnora`/`BM25`/`TF-IDF`）；③`frontend/src/i18n/enterpriseOverrides.ts` 替换 6 语言登录/注册 `platform.*` 与 `auth.subtitle`；④接入 `/api/v1/auth/dingtalk/config\|url\|callback`（兼容 `authorize_url \|\| authorization_url`）展示「使用钉钉扫码登录」按钮 | `git grep -i "WeKnora\|BM25\|TF-IDF" frontend/src/assets/img/screenshot-*.svg` 为 0；`brand.test.ts` 与 `check-i18n`(16/16) 全绿；Chrome(`bsk`) 实测 `verify_login.png` / `verify_login_zh.png` 深海蓝背景无重影、4 张中文企业插画、企业宣传词与钉钉扫码登录按钮 | A48 |
| 128 | ✅ 已交付（2026-11-21，`8128ee2`） **全站主题色从原版「微信绿（`#07c05f`）」统一升级为「风帆深海蓝/领航蓝（`#1D4ED8/#2563EB`）」设计令牌 + 清理二开页面 `styleGuard` 违规**：①将 `frontend/src/assets/theme/theme.css` 浅色/深色模式的 `--td-brand-color-1..10` 与焦点环全面替换为风帆深海蓝色板；②将 6 个二开页面中的裸 `font-size` 与 `border-radius` 替换为 `var(--app-text-*)` 与 `var(--app-radius-*)` | `npx vitest run src/__tests__/styleGuard.test.mjs` 10/10 全绿；Chrome(`bsk`) 实测主界面浅/深色主按钮、侧栏高亮与焦点框均为风帆蓝 | A48 |
| 129 | ✅ **补齐「单个知识库容量上限（`knowledge_bases.storage_quota`）」与「部门级存储额度（`tenants.storage_quota`）」真正上传拦截 + 拣入上游 2 个 Lite 进度修复（`c0ad1d0`, `5dec105`）**：①在 `knowledge_create.go` 上传前同时校验单知识库上限（非空且 >0 时拦截并记 `kb.quota_exceeded` 审计）、部门级总额度（`dept.quota_exceeded`）与个人 3 GiB 额度，把任务 37 的"只存不判"升级为真拦截；②按任务 42 规范安全拣入上游 `c0ad1d0` 与 `5dec105` | 单测覆盖单库超限被拒/未超放行/部门超限被拒/降额不删旧内容；标准与 `desktop` 双构建全绿 （2026-11-21 交付：`knowledge_quota_layers.go` 三层判定 + 3 条上传路径接入 + `kb.quota_exceeded`/`dept.quota_exceeded` 审计；实机 :18096 单库/部门两层均按可读文案拦截且已有文档不删；拣入 c0ad1d0/5dec105） | A36 |
| 133 | ✅ 已交付（2026-11-21）**移除用户菜单「帮助与文档」+ 会话标题 UTF-8 乱码守卫与历史乱码清理**：①`UserMenu.vue` 删除「帮助与文档」与多余分隔线；②`session/handler.go` 的 `CreateSession`/`UpdateSession` 对非法 UTF-8 或含 `\uFFFD` 的标题返回 400；③清理 PG 遗留的 2 条 GBK 乱码历史会话 | `session` 乱码拦截单测全绿、`type-check`/`check-i18n`/`styleGuard` 全绿、实机浏览器确认无「帮助与文档」且会话栏无乱码 | A48 |
| 142 | 🔬 已实现待真机目检（2026-11-22）**修复登录页企业场景插图文字与徽章重叠排版**：①`frontend/src/assets/img/screenshot-2.svg` 三层卡片右侧胶囊徽章（`全员可读`/`跨部门借调 · 7天`/`禁止转授 ✓`）统一抬高至与标题同行（`y=16..42`、文字 `y=33`），部门卡徽章加宽为 `width=124`（`x=466..590`），标题基线 `y=35`、正文 `y=66`（公司/个人）与 `y=65`/`89`（部门，左图标 `y=25..81`），彻底消除徽章与第二行描述压字；②逐张复核 `screenshot-1..4.svg`，微调 `screenshot-3.svg` 海报标签胶囊留白（`width=98, height=24`, `fill="#FFFFFF" fill-opacity="0.2"`）与输入框文字居中（`y=501`）；③前端构建并同步 `web/` | 4 张 SVG `xml.etree.ElementTree.parse` 合法且 `WeKnora`/`BM25`/`TF-IDF` 为 0；微软雅黑与 `1.05×fontSize` 宽裕 CJK 静态包围盒 0 重叠；`type-check`、`check-i18n`（18/18）、`styleGuard`（10/10）、`brand.test.ts`（10/10）、`vite build` 及 `web/` SHA256 同步全绿；待真机 1440×900 / 1280×720 浏览器截图目检签 `✅` | A48 |

## 3 风险与开关

| 任务 | 风险 | 开关 | 关闭后行为 |
|:---- |:---- |:---- |:---------- |
| 33 层级写权限 | **大**（权限鉴权，收紧现有写行为） | `enterprise.tier_write_gate` | 回到「创建人 OR Admin+」 |
| 35 agent 检索范围 | **大**（收窄 agent 可检索面） | `enterprise.agent_scope_by_permission` | 回到「沿用请求参数」 |
| 42 底层查询编译期强制 | **大**（触 75 处调用点） | 无开关 | 回滚 = 恢复旧函数名（一次提交内可逆） |
| 36 个人额度拦截 | 中（可能阻断上传） | 可加 `enterprise.user_quota_enforce` | 只记账不拦截 |

**33 与 35 动手前必须写清「改法 / 验证 / 回滚」三句并获批**——按 TierSpec 定档规则，大风险任务不能只报四行。

## 4 复核范围

任务 49 的复核**必须包含 A1–A20**：

- 任务 33/34 改了写权限判定 → A1（三层可建可配）、A2（可见不可读）需重跑
- 任务 35 改了 agent 检索入口 → A4（先鉴权后检索）、A12（worker 扩缩）、A13（工具分级）需重跑
- 任务 42 触了 75 处查询调用点 → A9/A10/A18（计量、审计、报表）需回归

**不能只验新增的 A30–A39。**

## 5 记录

| 日期 | 谁 | 事项 |
|:---- |:-- |:---- |
| 2026-11-15 | agent | 从阶段 1a 拆出（原 M5 十一项 + 收尾），独立成 spec |
| 2026-11-15 | agent | 任务31（A30）完成：`Register` 末尾幂等创建默认个人库；单测 9 用例 + 本地独立实例实测；钉钉 SSO 经受同一路径，真实扫码待 IM 凭据 |
| 2026-11-16 | agent | 任务32（A31）完成：服务层拒绝个人库共享（组织共享/权限变更）并落审计；共享目录读路径批量剔除个人库；单测 7 用例 + 真实 API 正负对照 |
| 2026-11-16 | agent | 任务35（A35）完成：开关 + `buildSearchTargets` 分层门取交集 + `getKnowledgeBaseInfos` 二次校验 + all 模式并入审批授权库；单测 8 用例 + 真实 sqlite 分层门装配集成测试；未跑真实 LLM 对话 |
| 2026-11-16 | agent | 任务36（A36②③④）完成：`user_storage_quotas` 表（PG/SQLite/MySQL DDL）+ 个人库上传拦截 + 解析/删除记账 + 后台按人查询/调控（降额不删内容、审计、默认 3 GiB）；单测 6 + handler 3 用例 + 真实 API 实测；⑤⑥ 属任务37 |
| 2026-11-16 | agent | 任务33（A32 写侧）完成：`CheckWritableForKB` 读门前置 + 三层写角色（个人创建者/部门 Admin/主租户 Admin）；开关 `enterprise.tier_write_gate`；接 KBAccessWrite、RequireKBWrite（task grant 豁免）、kbWritableIDs；单测 8 + 中间件/access 用例 + 真实 API 正负对照；企业库共享降 viewer 属任务34 |
| 2026-11-16 | agent | 任务34（A32③）完成：企业库共享在 `ShareKnowledgeBase` / `UpdateSharePermission` 统一改写为 viewer（含 upsert 路径），落 `kb.share_permission_forced` 审计（requested/effective/operation）；KB 详情返回 `hierarchy`，前端共享面板企业库不提供「可编辑」；单测 6 + 真实 API（创建/更新/部门负对照）+ 真实共享服务与层级门取交集验证 |
| 2026-11-16 | agent | 任务37（A36⑤⑥）完成：`knowledge_bases.storage_quota`（BIGINT NULL，PG/SQLite/MySQL 迁移）+ PatchKBTier 保存/清除/审计 + KB 详情回显；**只存不判**，未接入上传/记账；单文件上限沿用 `MAX_FILE_SIZE_MB`，以 1MB 上限实机拒绝 1.5MB 上传并留下验收证据 |
| 2026-11-16 | agent | 任务50（A46，7.2-46 跨阶段插入）完成：登录页移除 WeKnora logo/官网/GitHub 链接与文案品牌，标题/meta 改中性，左上改项目名文字；SystemInfo 新增「开源声明与致谢」（项目链接/MIT/LICENSE/二次开发说明），六语言同步；vue-tsc、check-i18n、生产构建、注册策略回归与静态验收通过 |
| 2026-11-16 | agent | 任务51（A47，7.2-47 跨阶段插入）完成：产品改名「风帆」——`App.vue` 动态 title/meta、登录项目名、六语言助手名/描述（i18n + builtin_agents.yaml）、`BINARY_NAME=fengfan`、`fengfan-web` 包名、compose 容器名；无头浏览器六语言标题、真实 API 六语言助手名、`make build` 产物、登录/建库烟测通过；问答因新库无模型凭据未完成真实生成（接口可达） |
| 2026-11-16 | agent | 任务52（模型接入网络前置）完成：核对 `docker compose config`，`app` 服务自上游 `cbdceba` 起已含 `extra_hosts: host.docker.internal:host-gateway`，无需改 compose；修正《模型配置说明》中“app 未配”的过期表述，并注明改 compose 后需 `docker compose up -d app` 重建容器 |
| 2026-11-18 | agent | 任务38（A33）完成：知识库列表页即总览——后端 `ListKnowledgeBases` 四类来源有界聚合回填 `access_source`/授权元数据（非持久化字段），前端卡片渲染来源角标与「剩 X 天/永久」；过期授权由 `ListActiveForUser` active 过滤自然消失；浏览器实测四类角标 + 过期消失；单测 2 用例 |
| 2026-11-18 | agent | 任务39（A34）完成：借调审批意见 `review_comment`（PG 000156 / SQLite·MySQL 000064）+ `/mine` 视图回填（库名/有效期/审批人/意见）+ 前端批准弹窗加意见、拒绝改弹窗、列表页新增「我的申请」区；浏览器实测申请→拒绝带理由→可见→再申请→批准 7 天→剩 7 天；单测新增拒绝理由可见链路；顺带修复公司管理员兼任部门管理者时待审批队列重复出队 |
| 2026-11-18 | agent | 任务53（A48）完成：侧栏 logo 位图换风帆内联 SVG（currentColor 主题适配，旧 invert filter 退役）+ `createChat.title` 六语言去 WeKnora + CSS 适配正方形资产；重建并同步 `web/`；浏览器实测浅/深主题可见、折叠不破版、回归四步通过；53.2 内部标识清单逐条未动 |
| 2026-11-19 | agent | 任务86（A39）完成：`.txt` 由 Go 原生 SimpleFormatReader 解析（无需 docreader），公司库（enterprise）传 3 份制度 txt → parse_status 全部 completed、chunks 6 条、embeddings 6 行；部门成员（张三/租户11）knowledge-chat 问「年假多少天」→ 回答「15 天带薪年假」+ `<kb doc="annual-leave.txt">` 引用 + references 事件指向 annual-leave.txt；负对照：问股票代码明确说查不到不编造、无权限库（admin 个人库/市场部库）scope rejected 且 hit_count=0 无内容泄露。**修了链路断点**：检索阶段组织授权失败被 allKBsGranted 短路，分层门（含 A59② 公司库全公司可见）没机会跑——`authorizeKBAccessWithTiers` 改为组织授权失败后一律落到分层门；knowledge/chunk 水合（fetchKnowledgeDataWithShared/listChunksByIDWithShared）的共享判定同样回落 CheckOrgReadable。单测全绿；已知环境问题：ParadeDB 关键词检索报 Unsupported query shape（vector 检索可用，见 runbook） |
| 2026-11-19 | agent | 任务88（A48 补遗）完成：集成设置摘除 CLI 页签（类型/页签表/侧栏预览三处）+ 用户菜单删 GitHub 项（DOM/函数/CSS）+ 分块示例 git clone 改通用占位 + 六语言删 common.github*；CliIntegrationLanding.vue 与 cli/ 代码保留；重建同步 web/；浏览器实测集成导航无 CLI、用户菜单无 GitHub、SystemInfo 致谢三链接完整、settingsRoute 用例更新、vue-tsc/check-i18n 通过 |
| 2026-11-19 | agent | 任务89（A48 补遗②）完成：新建 `src/i18n/brand.ts` 运行时覆盖层——6 语言品牌名 `BRAND_NAMES` + `{brand}` 模板（15 个 key，含 en/ja 已改而 zh/zh-TW/ko/ru 仍写 WeKnora 的新手引导两处），`index.ts` 的 messages 外包 `applyBrandOverrides` 深合并；上游 6 个语言包零改动。`brand.test.ts` 6 断言（扫描上游品牌词防漏网、6 语言跟随、改名一处生效、不污染上游、index 接线）。浏览器实测：zh-CN 临时改「测试品牌」→ 标题+助手按钮跟随、无旧名残留；6 语言标题/助手名逐个正确；设置页真实点击切 English 再切回简体中文。既有 i18n 27 用例、vue-tsc、vite build 全绿 |
| 2026-11-18 | agent | 任务40（A37）完成（纯文档）：运维 runbook 新增「已知行为：并发上传的存储额度超额」——成因（不做并发串行化）、上界（≤1 个最大文件量）、运维判定表、A37 验收入口（并发幅度 + 结束后单线程被拦）、客户不接受时的三个可选方向；同节补 Agent 安全五开关（A40/A41/A42/A44）上线顺序与误杀率算法 |

---

## 任务 53（A48，7.2-46 补遗）：主界面残留品牌清理 + 风帆 logo 接入

**背景**：任务 50 只清了登录页。任务 51 改了标题与助手名，但**主界面内页仍有 WeKnora**。
2026-11-16 22:33 用户截图确认两处可见残留：
- 侧栏左上角显示「WEKNORA」字样（位图）
- 主区居中大标题「Hi，我是 WeKnora，让你的知识触手可及」

另有一次「部署产物未重建」的误判：`web/` 停留在 19:30 构建，源码 21:32 才改，
浏览器加载旧产物导致客服认为登录页仍有残留。**该现象不是代码问题，但暴露流程缺口。**

### 53.1 必须改（用户可见）

| # | 位置 | 现状 | 改成 |
|:--|:-----|:-----|:-----|
| ① | `frontend/src/components/menu.vue:6` | `<img class="logo" src="@/assets/img/weknora.png">` 位图含 WEKNORA 字样 | 换风帆图形（**只放图形，不带文字**，用户 22:36 明确选 A 方案） |
| ② | `frontend/src/i18n/locales/{zh-CN,zh-TW,en-US,ja-JP,ko-KR,ru-RU}.ts` 的 `createChat.title` | 六语言均为「Hi，我是 WeKnora…」 | 改为「Hi，我是风帆…」对应六语言译名 |

**①的约束**：
- 源文件 `docs/brand/fengfan-logo.svg`（512×512，深海底 `#0B2545` + 起航青 `#2EE6C5`）
- 现有位图 400×126（横排图文），`.logo { width:108px; height:auto }`
- **只放图形 = 正方形**，108px 宽会把高度撑到 108px，破坏 `.logo_row { height:39px }`
  → 必须同时把 `.logo { width:108px }` 改为适配正方形（建议 `height:28px; width:auto`），
    或生成一个透明背景的风帆图形资产（去掉深海底色的圆角方块版，见 53.3）
- 侧栏顶部是浅色背景，**深海底色方块会显得突兀** → 优先用「透明底 + 单色描边」版本

**②的译名**（与任务 51 的 `productName` 一致）：

| 语言 | title |
|:-----|:------|
| zh-CN | `Hi，我是风帆，让你的知识触手可及` |
| zh-TW | `Hi，我是風帆，讓你的知識觸手可及` |
| en-US | `Hi, I am Fengfan — your knowledge, within reach` |
| ja-JP | `こんにちは、風帆です。あなたのナレッジを、すぐそばに` |
| ko-KR | `안녕하세요, 펑판입니다 — 당신의 지식을 손끝에` |
| ru-RU | `Привет, я Фэнфань — ваши знания всегда под рукой` |

### 53.2 不许改（改了会坏）

| 位置 | 原因 |
|:-----|:-----|
| `web/assets/*.js` 里的 `search_weknora_docs` / `read_weknora_doc` | 内置工具 ID，agent 按名字调用 |
| `localStorage` key（`WeKnora_*`、`weknora_current_kb` 等） | 改了用户偏好与草稿全部丢失 |
| `aud=weknora`（JWT 声明） | 改了外部签发方验签失败 |
| `WEKNORA_PUBLISH_TOKEN`、`WEKNORA_WEB_DIR`、`WEKNORA_CHAT_*` 等环境变量 | 改了部署配置失效 |
| `BUILTIN_WEKNORA_ASSISTANT_ID = 'builtin-weknora-assistant'` | 内置助手主键，改了关联数据断链 |
| `go.mod` 模块路径 | 任务 51 已定案不改 |
| `SystemInfo.vue` 的开源致谢（`Tencent/WeKnora`、MIT） | PRD 7.2-46 要求保留 |

### 53.3 需要先产出的资产

`docs/brand/` 下现有 `fengfan-logo.svg` 是**深底方块版**（适合 favicon / 应用图标）。
侧栏顶部是浅色背景，需要**透明底单色版**：

```svg
<!-- 建议新增 docs/brand/fengfan-mark.svg -->
<!-- 无 <rect> 背景，描边色 #0B2545（深色界面时用 #F5F6F8） -->
<svg viewBox="0 0 512 512">
  <path d="M176 96L176 404" stroke="#0B2545" stroke-width="34" stroke-linecap="round"/>
  <path d="M176 150C320 190 398 300 406 402C330 366 248 356 176 360"
        fill="none" stroke="#0B2545" stroke-width="34"
        stroke-linejoin="round" stroke-linecap="round"/>
</svg>
```

**交给前端前必须确认**：在 `#F5F6F8`（侧栏浅底）与 `#0B2545`（深色主题）两种背景下都能看清。
深色主题下 `#0B2545` 描边会看不见 → 需按主题切换颜色，用 `currentColor` 或 CSS 变量。

### 53.4 部署（本次教训）

**前端改完必须重建并同步 `web/`，否则浏览器仍加载旧产物。**

```bash
cd frontend && npm run build
cd .. && rm -rf web && cp -r frontend/dist web
```

- `web/` 是外挂目录（`internal/router/static.go` 用 `http.FileServer` 从磁盘读），
  **不需要重新编译 Go 二进制**，但需要重启进程或确认无缓存
- 重启前先确认无进行中的问答会话（查 `sessions`/`messages` 最近 10 分钟）

### 53.5 验收

1. **代码层**：`grep -c 'WeKnora' frontend/src/i18n/locales/zh-CN.ts` 中 `createChat.title` 行不再命中；
   `menu.vue` 不再引用 `weknora.png`
2. **构建层**：`web/assets/Login-*.js` 与主 chunk 中 `createChat.title` 对应文案为「风帆」；
   `grep -o 'Hi[^"]*' web/assets/*.js` 无 WeKnora
3. **界面层**（无头浏览器截图或人工）：
   - 侧栏左上角显示风帆图形，无 WEKNORA 字样
   - 主区大标题为「Hi，我是风帆…」
   - 浅色/深色主题下 logo 均可见
   - 折叠侧栏时 logo 不破版
4. **回归**：登录 → 进入主界面 → 建知识库 → 提问，四步不因本次改动失败

### 53.6 风险

| 风险 | 说明 |
|:-----|:-----|
| logo 尺寸破版 | 正方形资产放进原本为横排位图设计的 108px 宽容器，需同步改 CSS |
| 深色主题看不见 | 深蓝描边在深蓝底上消失，需主题适配 |
| 又改了内部标识 | 见 53.2 清单，逐条比对 |
| 前端未重建 | 见 53.4，这是本次误判的根因 |
