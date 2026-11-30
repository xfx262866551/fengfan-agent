# tasks：知识引擎深度增强与 3D 现代办公协同（阶段 6）

> 配套 `requirements.md` / `design.md` 及《[实施计划指令书](../../实施计划指令书-阶段6-知识引擎增强与3D办公协同.md)》。C 档 spec。
> 视觉标杆：`docs/enterprise/specs/阶段6-知识引擎增强与3D办公协同/assets/office-3d-reference.jpg`
> **当前状态**：开发已启动（2026-11-30 业务方授权，先做轨道一 6a 任务 176）；严格按单任务依次推进。
> **执行纪律**：一次只推进一个任务；本任务全部强制门禁未过，不进入下一个任务。

## 交付批次（双轨独立，可任选其一先行）

- **轨道一 · 知识引擎深度增强（原生吸收 JitKnow 精华）**：
  - **阶段 6a（智能检索与生命周期策略）**：任务 `176` → `A87`，任务 `177` → `A88`
  - **阶段 6b（精准溯源与门户发布）**：任务 `178` → `A89`，任务 `179` → `A90`
- **轨道二 · 现代办公风 3D 数字员工办公室与上级指令追溯**：
  - **阶段 6c（实时态势引擎与指令追溯闭环）**：任务 `180` → `A91`，任务 `181` → `A92`
  - **阶段 6d（对标参考图的 3D 办公室场景与交互收口）**：任务 `182` → `A93`，任务 `183` → `A94`

## 每任务的强制门禁（开工后缺一不可）

1. Windows 构建环境 `source scripts/dev-env.sh` 下双端 Go 构建（`sqlite_fts5` 与 `sqlite_fts5,desktop`）+ 新增/受影响单测（SSE/并发/限流相关必加 `-race`）；新增 SQLite 迁移同步递增 `expectedSQLiteMigrationVersion` 且在迁移测试断言新表存在
2. 严守任务 174 确立的容器装配契约：`internal/container/container.go` 保持 `0` 处匿名接口断言，新依赖全部定义编译期窄接口
3. 前端 `npm run type-check`、`npm run check-i18n`（全通过）、`styleGuard`（全通过）与受影响单元测试；轨道二任务 182/183 额外核验 `three` 仅落入异步懒加载 chunk，主包不引入 3D 依赖
4. `python scripts/verify-enterprise.py` 全 PASS（0 FAIL）+ `python scripts/test_verify_enterprise.py` 全 OK
5. 清空并全量同步 `frontend/dist/*` → `web/`（`python scripts/sync-dist-to-web.py`）
6. `:18080` + `bsk` 真机多角色走查（覆盖 `1440×900` 与 `1280×720`、权限负对照、控制台 0 报错）
7. `python scripts/check-trace.py` 退出码 `0`
8. 同步更新 `docs/enterprise/需求追踪矩阵.md` 与本目录 `验收自查表.md`，按 `feat(scope): ...（任务N/AXX）` 提交，严禁 `--no-verify`

## 阶段 6 任务清单

| # | 任务 | 验证 | 覆盖 | 阶段 |
| :-- | :-- | :--- | :--- | :--- |
| 176 | ✅ 复核通过 ①②③④（2026-11-30，复核者独立复验 `f42962c92`）；⑤图谱子图转 176b **企业实体别名归一词表与图谱可控混合检索**。①PG/SQLite 双库新增 `kb_entity_aliases`（同步递增 `expectedSQLiteMigrationVersion`）与词表 CRUD/批量导入接口，权限复用层级写门（越权 `403`）且变更写 `audit_logs`；②混合检索流程在开关 `enterprise.graph_hybrid_retrieval` 开启时，仅加载当前用户 `SearchTargets` 交集内有效别名扩展并调用可控图谱关系检索，RRF 融合且严格走 `(tenant_id, kb_id, knowledge_id)` 三连校验；③补充黄金集回归与图谱防越权回归测试 | 双库迁移与权限 `403` 单测；图谱与父块跨库/个人库隔离 `-race` 单测；34 题中文黄金集 `Recall@5` 零退化且隔离 1/1、负对照 5/5 全过；全量门禁全绿 | A87 | 6a |
| 177 | **文档过期检索降权与隔离策略**。①PG/SQLite 双库为 `knowledge_bases` 增量扩列 `expiry_retrieval_policy`（`remind_only` 默认 / `demote` / `exclude`），仅对该库有写权限的管理者可修改（普通员工 `403`）并记 `audit_logs`；②`demote` 策略在融合排序阶段对过期分块施加降权并透传 `is_expired: true` 与 `expires_at`，前端引用卡片呈现「已过期参考」警告角标；③`exclude` 策略在默认问答与 `search_knowledge` 过滤过期分块，管理列表与原文档保留可查并支持续期恢复（绝不删档） | 三策略（`remind_only`/`demote`/`exclude`）排序与过滤单测 + 续期恢复测试 + 无写权限 `403` 负对照 + 原文不删验证；`:18080` `bsk` 引用过期标示走查与全量门禁全绿 | A88 | 6a ｜ **并入 176b（A87⑤）图谱子图召回**：在 `applyEntityAliasExpansion` 补充召回后追加 `GraphSearchService.Search()`，未配置图库走 `continue` 降级不阻断主检索，图谱分块与词面分块同一 `filterExpansionChunks` 三连校验（图谱服务自身权限校验不作数）；无 Neo4j 环境只能验降级，须标「未验」不得自签 | A87 | 6a |
| 178 | **Citations 页码精准定位与原位片段高亮对照（复用上游底座补齐缺口）**。严禁另建 `page_no`/`char_start` 或重写预览器，直接复用既有 `SourceLocator`、`ChatReferencesDrawer.vue`、`ChatReferenceSourceView.vue`、`PdfSourceViewer.vue` 与 `document-preview.vue`（已挂 `WatermarkOverlay`），补齐 4 项缺口：①在 `ChatReferencesDrawer.vue` 原位对照顶栏新增「上一条 / 下一条（`k / N`）」引用快速切换（保持同文档复用不重载）；②把任务 177 `is_expired`/`expires_at`「已过期参考」角标透传至抽屉列表与 `ChatReferenceSourceView` 顶栏；③补齐无读权限/借调过期知识库引用预览 `403` 防回退泄露（禁回退显示历史 `target.content` 快照）；④补充 6 语言 i18n 与历史无偏移分块降级高亮测试 | 上下条切换、过期角标透传与无权限 `403` 不回退旧文本快照前端单测；无读权限引用 `403` 负对照；`:18080` `bsk` 双分辨率实测 PDF 引用跳页高亮、切换引用、过期提示与水印可见；全量门禁全绿 | A89 | 6b |
| 179 | **Wiki 只读知识门户发布与三档访问门控**。①PG/SQLite 双库新增 `wiki_portals`（`slug`/`access_mode`/`token_hash`/`expires_at`/`status`）；②后端实现发布/下线/令牌轮换接口并严格强制层级规则：**个人库禁发门户（`403`）**、跨部门 `403`、部门停用同步冻结门户，全部操作落 `audit_logs`；③实现前端只读门户页 `/portal/:slug`（目录树、门户内检索、页面与反向链接渲染）及 `company_auth`/`department_auth`/`scoped_token` 三档服务端门控 | 个人库禁发 `403`、跨部门 `403`、部门停用冻结及三档令牌过期/撤销负对照单测；`:18080` `bsk` 门户浏览、搜索与未授权拦截实测；i18n/styleGuard 与全量门禁全绿 | A90 | 6b |
| 180 | **团队实时工作态势聚合、鉴权 SSE 与脱敏推进时间轴**。①新增 `TeamPresenceAggregator`（订阅 `EventBus` 与业务服务事件，输出 7 种标准态 + 显示器看板短标题 + 脱敏任务主题摘要 + 待批示计数，可选 Redis 多实例同步）；②提供 `GET /tenants/:id/office/presence`、SSE `GET /tenants/:id/office/stream`（心跳+350ms 节流合并+单用户连接上限）与 `GET /tenants/:id/office/members/:user_id/timeline`（今日/近 7 日脱敏时间轴与产出计数），接口全挂 `PathTenantMatch()` 与公司/部门/本人三级裁剪；③严格零原文泄露白名单 DTO 与窄接口容器装配（零匿名断言） | SSE 并发安全与断线清理 `-race` 单测；部门越权 `403`+审计、员工查他人 `403` 负对照；响应体零个人库/提问/回复原文断言；全量门禁全绿 | A91 | 6c |
| 181 | **上级交互指令持久化、双向触达与不可篡改追溯闭环**。①PG/SQLite 双库新增 `supervisor_directives` 与只追加表 `directive_events`（禁提供删除或修改正文接口）；②实现单发/本部门群发接口与权限校验（员工与跨部门管理员 `403`，离职/无部门拒绝）及高频发令 `429` 限流；③打通站内 SSE 实时推达 + 可选复用 `im_approval_card_service` 投递钉钉/飞书/企微卡片与回调回执，完成 `sent → delivered → read → replied → completed` 全状态机；④双写 `audit_logs`，交付追溯台账检索与 `SanitizeCSVCell` 防公式注入安全导出 | 双库迁移 + 禁删改与跨部门 `403` 负对照；IM 回调验签/防重放集成测试；CSV 公式中和与限流 `-race` 单测；全量门禁全绿 | A92 | 6c |
| 182 | **对标参考图的现代办公风 3D 数字员工办公室与降级兜底**。①前端新建独立懒加载路由 `/platform/office` 并引入 `Three.js`（MIT），验证主对话首屏 bundle 零增加；②对标 `assets/office-3d-reference.jpg` 构建高角度俯视明亮现代办公室内景（落地窗+浅暖灰地毯+磨砂玻璃门+原木矮柜绿植+网格工位 `InstancedMesh`）；③实现动态 `CanvasTexture` 超宽显示器实时看板（工作中深海蓝高亮状态+脱敏摘要 / 空闲双风格屏保「趣味休息 vs 商务待机」）+ 萌宠/Q版双皮肤 3D 小人 + 白色圆角胶囊状态铭牌；④实现左上角计数/部门切换毛玻璃 HUD、右上角「查找员工」搜索聚焦定位、单视图 ≤24 工位分页与「3D/2D/列表」自动降级兜底，补齐 6 语言 i18n 与 `styleGuard` | 构建 chunk 检验确认 `three` 仅在异步 chunk；WebGL 不可用自动降级与搜索定位单测；`check-i18n` 与 `styleGuard` 全绿；`:18080` `bsk` `1440×900`/`1280×720` 双皮肤/屏保与 2D 切换截图无报错 | A93 | 6d |
| 183 | **点击工位交互抽屉、批示流光动效闭环与全量收口**。①实现 Raycaster 拾取点击工位/小人/显示器（及 2D/列表节点、本部门多选批量模式）滑出的右侧协同抽屉（正在推进、近 7 日脱敏时间轴与待审直达、上级批示/催办/交办下发与往来追溯）；②实现发令 3D 流光信标动画与显示器/胶囊角标琥珀色「待确认批示」高亮、员工站内/IM 回执后 SSE 实时翻绿并刷新计数；③完成普通员工侧栏入口收敛与「我的协同与批示」轻量自查确认面板；④执行双轨全量回归与多角色真机走查收口 | 多角色全链路端到端（管理员发令 → 3D 流光与屏幕角标变更 → 员工确认回复 → 实时翻绿 → 追溯台账与 CSV 导出核对）+ 员工越权看他人负对照；`:18080` `bsk` 双分辨率走查；`verify-enterprise.py` 与 `check-trace.py` 全绿 | A94 | 6d |
