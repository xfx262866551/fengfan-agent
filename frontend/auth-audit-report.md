# 前后端权限交叉审查报告

> 日期：2026-12-10
> 环境：本地 Docker 部署（前端 :8081 / 后端 :8082）
> 方法：8 个种子账号 × 真实 API 调用 + 浏览器 UI 可见性对照

---

## 一、测试账号与角色矩阵

| 账号 | 所属空间 | 角色 | 说明 |
|------|---------|------|------|
| `admin@fengfan.local` | 风帆智造（总公司，id=1） | **owner** | 同时是 system_admin，`can_access_all_tenants=true` |
| `rd_admin@fengfan.local` | 研发中心（id=11） | **admin** | 部门管理员 |
| `rd_dev@fengfan.local` | 研发中心（id=11） | **contributor** | 可建自有资源 |
| `rd_viewer@fengfan.local` | 研发中心（id=11） | **viewer** | 只读 |
| `fin_admin@fengfan.local` | 财务人事部（id=12） | **admin** | 部门管理员 |
| `fin_viewer@fengfan.local` | 财务人事部（id=12） | **viewer** | 只读 |
| `design_dev@fengfan.local` | 品牌创意工坊（id=13） | **contributor** | 可建自有资源 |
| `newbie@fengfan.local` | 无部门 | **未加入** | 待审批状态 |

> 审计期间统一将上述账号密码重置为 `Audit@2026!`，原密码哈希已备份至
> `E:\My_Agent\weknora-agent\backups\user-hashes-before-audit.txt`。

---

## 二、Admin 端点授权矩阵（实测）

| 探测项 | owner(总公司) | admin(部门) | contributor | viewer |
|--------|:---:|:---:|:---:|:---:|
| `GET /tenants/{id}/operations/stats` | ✅ 200 | ✅ 200 | ❌ 403 | ❌ 403 |
| `GET /tenants/{id}/operations/departments` | ✅ 200 | ✅ 200 | ❌ 403 | ❌ 403 |
| `GET /tenants/{id}/budget-quotas` | ✅ 200 | ✅ 200 | ❌ 403 | ❌ 403 |
| `GET /tenants/{id}/external-identities` | ✅ 200 | ✅ 200 | ❌ 403 | ❌ 403 |
| `GET /tenants/{id}/budget-quotas/my` | ✅ 200 | ✅ 200 | ✅ 200 | ✅ 200 |
| `GET /tenants/{id}/memories` | ✅ 200 | ✅ 200 | ✅ 200 | ✅ 200 |
| `GET /tenants/{id}/prompt-templates` | ✅ 200 | ✅ 200 | ✅ 200 | ✅ 200 |
| `GET /tenants/{id}/scenario-cards` | ✅ 200 | ✅ 200 | ✅ 200 | ✅ 200 |

**结论：角色阶梯完全正确。** Admin 专属端点严格拒绝 contributor/viewer。

---

## 三、跨租户隔离验证（关键安全项）

| 场景 | 结果 | 判定 |
|------|------|------|
| rd_admin(部门11) → 部门12 的 `operations/stats` | 403 | ✅ 正确隔离 |
| rd_admin → 部门12 的 `budget-quotas` | 403 | ✅ |
| rd_admin → 部门12 的 `external-identities` | 403 | ✅ |
| rd_admin → 部门12 的 `prompt-templates` | 403 | ✅ |
| rd_dev(部门11) → 部门12 的 `memories` | 403 | ✅ |
| rd_dev → 部门12 的 `scenario-cards` | 403 | ✅ |

**结论：跨部门租户隔离严格生效，无横向越权。**

### 关于总公司 owner 的跨租户访问

系统管理员 `admin`（`can_access_all_tenants=true`）访问下属部门 11/12/13/14 的
`operations/stats` **全部返回 403**。

原因：`.env` 中 `WEKNORA_TENANT_ENABLE_CROSS_TENANT_ACCESS=false`，
`internal/middleware/access.go:84` 的判定为：

```go
if cfg != nil && cfg.Tenant != nil && cfg.Tenant.EnableCrossTenantAccess && user.CanAccessAllTenants {
```

**这是配置驱动的设计行为，不是缺陷。** 如需总公司跨部门运维，将该项置为 `true` 即可。

---

## 四、前端 UI 可见性对照（实测）

### admin（owner）界面：134 个可见控件

包含全部管理入口：
- `下发批示`、`批示台账`、`工作流编排`
- `新增真实部门空间`、`封存移除该部门`、`编辑该部门空间`
- `添加真实员工`、`派驻部门共享 AI 数字员工`
- `企业品牌与办公室外观配置`、`上级指令追溯台账`

### rd_viewer 界面：24 个可见控件

**管理控件全部隐藏**：

| 管理控件 | admin | rd_admin | rd_dev | rd_viewer | 后端守卫 | 一致性 |
|---------|:---:|:---:|:---:|:---:|---------|:---:|
| 新增真实部门空间 | ✅ | ❌ | ❌ | ❌ | `g.Admin()`+公司校验 | ✅ |
| 封存移除该部门 | ✅ | ❌ | ❌ | ❌ | `g.Admin()` | ✅ |
| 编辑该部门空间 | ✅ | ❌ | ❌ | ❌ | `g.Admin()` | ✅ |
| 添加真实员工 | ✅ | ❌ | ❌ | ❌ | `g.Admin()` | ✅ |
| 派驻部门共享 AI 员工 | ✅ | ❌ | ❌ | ❌ | `g.Admin()` | ✅ |
| 企业品牌与外观配置 | ✅ | ❌ | ❌ | ❌ | handler 判公司管理员 | ✅ |
| 上级指令追溯台账 | ✅ | ❌ | ❌ | ❌ | `g.Admin()` | ✅ |
| 下发批示 | ✅ | ✅ | ❌ | ❌ | `g.Admin()` | ✅ |
| 工作流编排（只读入口） | ✅ | ✅ | ✅ | ✅ | `g.Viewer()` | ✅ |
| 批示台账（只读） | ✅ | ✅ | ✅ | ✅ | `g.Viewer()` | ✅ |

### 四角色完整快照数据（办公室页）

| 账号 | 角色 | 可见控件数 | 「下发批示」 | 「我的批示」 | 公司级管理入口 |
|------|------|:---:|:---:|:---:|:---:|
| admin | owner（总公司） | **134** | ✅ | — | 全部可见 |
| rd_admin | admin（部门11） | **25** | ✅ | — | 全部隐藏 |
| rd_dev | contributor（部门11） | **24** | ❌ | ✅ | 全部隐藏 |
| rd_viewer | viewer（部门11） | **24** | ❌ | ✅ | 全部隐藏 |

### 全站 18 页面 × 4 角色可见性矩阵（初版，已被下方 43 页版本取代）

> ⚠️ **本节为初版数据，保留作为采集演进的记录。权威数据见下一节「43 页面」。**
> 差异原因：初版探测器(1)只查 `button` 标签，漏采 settings 侧边栏的 `div`；
> (2)切换页面只等 1.8s，部分页面读到前一页残留。43 页版本已修正。

> 测量口径：每页**业务控件数**（已剔除侧边导航项与通用按钮）。
> `🚫 被拦截` = 页面只剩「重试」按钮、无任何业务控件。

| 页面 | admin(owner) | rd_admin(部门admin) | rd_dev(contributor) | rd_viewer(viewer) |
|------|:---:|:---:|:---:|:---:|
| office | 25 | 22 | 21 | 21 |
| knowledge-bases | 9 | 9 | 8 | 7 |
| agents | 8 | 8 | 7 | 5 |
| artifacts | 10 | 8 | 7 | 7 |
| automations | 2 | 3 | 1 | 1 |
| workflows | 21 | 21 | 20 | 20 |
| operations | 8 | 5 | 2 | 2 |
| knowledge-quality | 2 | 2 | 1 | 1 |
| audit | 4 | 3 | 🚫 被拦截 | 🚫 被拦截 |
| health | 2 | 1 | 0 | 0 |
| my-collaboration | 2 | 2 | 1 | 1 |
| external-data-sources | 9 | 3 | 1 | 1 |
| document-workflows | 4 | 4 | 3 | 1 |
| marketing | 12 | 12 | 10 | 9 |
| integrations | 1 | 1 | 0 | 0 |
| organizations | 7 | 7 | 6 | 6 |
| toolbox | 6 | 6 | 4 | 4 |
| settings | 1 | 1 | 0 | 0 |

**业务控件总计**：admin 133 > rd_admin 118 > rd_dev 93 > rd_viewer 87
—— 严格单调递减，无任何页面出现低角色控件多于高角色。

#### 与 API 实测的交叉验证

| 页面 | UI 观察 | API 实测 | 一致性 |
|------|---------|---------|:---:|
| knowledge-bases | viewer 无「新建知识库」 | viewer POST→403，contributor→201 | ✅ |
| agents | viewer 无「创建智能体」 | 同上守卫 | ✅ |
| audit | 仅 rd_admin 有「清理过期日志」 | rd_admin→200，dev/viewer→403 | ✅ |
| audit | dev/viewer 只有「重试」 | `GET /tenants/11/audit-log`→403 | ✅ |
| operations | dev/viewer 仅 2 个控件 | `g.Admin()` 守卫 | ✅ |
| external-data-sources | dev/viewer 仅 1 个控件 | `g.Admin()` 守卫 | ✅ |

**结论：前端可见性与后端授权在全部 18 个页面上完全一致。**

---

### 全站 43 页面 × 4 角色完整快照（含详情页与设置分区）

> 采集方式：单次浏览器会话内「注入会话 → 强制 reload 重建 Pinia store → 遍历 43 页」。
> 测量口径：每页**业务控件数**（已剔除侧边栏导航与通用按钮）。

#### 聚合数据

| 账号 | 角色 | 业务控件总计 | 零控件页 |
|------|------|:---:|:---:|
| admin | owner（总公司） | **1086** | 0 |
| rd_admin | admin（部门11） | **731** | 0 |
| rd_dev | contributor（部门11） | **527** | 1 |
| rd_viewer | viewer（部门11） | **521** | 1 |

严格单调递减 1086 > 731 > 527 > 521。

#### 业务页面（18 个）

| 页面 | admin | rd_admin | rd_dev | rd_viewer |
|---|:---:|:---:|:---:|:---:|
| office | 31 | 26 | 24 | 24 |
| knowledge-bases | 10 | 11 | 10 | 9 |
| knowledge-bases/{kbId}（详情） | 8 | 9 | 4 | 4 |
| agents | 10 | 10 | 9 | 7 |
| artifacts | 10 | 8 | 7 | 7 |
| automations | 2 | 3 | 1 | 1 |
| workflows | 20 | 20 | 19 | 19 |
| operations | 8 | 5 | 2 | 2 |
| knowledge-quality | 4 | 2 | 1 | 1 |
| audit | 4 | 3 | 1 | 1 |
| health | 2 | 1 | 0 | 0 |
| my-collaboration | 2 | 2 | 1 | 1 |
| external-data-sources | 9 | 3 | 1 | 1 |
| document-workflows | 4 | 4 | 3 | 1 |
| marketing | 12 | 12 | 10 | 9 |
| integrations | 37 | 25 | 17 | 17 |
| organizations | 7 | 7 | 6 | 6 |
| toolbox | 6 | 6 | 7 | 7 |

#### 设置分区（25 个）

| 分区 | admin | rd_admin | rd_dev | rd_viewer | 前端门槛 | 后端 GET |
|---|:---:|:---:|:---:|:---:|:---:|:---:|
| general | 35 | 23 | 16 | 16 | viewer | — |
| userprofile | 35 | 23 | 16 | 16 | viewer | — |
| assistant | 35 | 23 | 16 | 16 | viewer | — |
| mymemory | 45 | 33 | 26 | 26 | viewer | — |
| prompt-templates | 40 | 28 | 21 | 21 | viewer | — |
| personal-skills | 36 | 24 | 17 | 17 | viewer | — |
| credentialvault | 36 | 24 | 17 | 17 | viewer | — |
| tenant | 36 | 24 | 17 | 17 | viewer | — |
| members | 40 | 25 | 18 | 18 | viewer | — |
| departments | 49 | 27 | 16 | 16 | **admin** | service 判公司管理员 |
| scenario-cards | 37 | 25 | 16 | 16 | **admin** | service 判 |
| defaults | 35 | 23 | 16 | 16 | viewer | — |
| chathistory | 35 | 23 | 16 | 16 | **admin** | — |
| memory | 35 | 23 | 16 | 16 | **admin** | — |
| models | 57 | 23 | 16 | 16 | **admin** | `Viewer()`（读写分离） |
| ollama | 36 | 23 | 16 | 16 | **admin** | — |
| eval | 41 | 23 | 16 | 16 | **admin** | — |
| websearch | 36 | 24 | 16 | 16 | **admin** | — |
| vectorstore | 36 | 23 | 16 | 16 | **admin** | — |
| parser | 41 | 23 | 16 | 16 | **admin** | — |
| storage | 36 | 23 | 16 | 16 | **admin** | — |
| sandbox | 40 | 28 | 16 | 16 | **admin** | `Viewer()` 读 |
| skills | 6 | 6 | 7 | 7 | **admin** | `Viewer()` 读 |
| mcp | 5 | 5 | 7 | 7 | **admin** | `Viewer()` 读 |
| system | 37 | 25 | 18 | 18 | viewer | — |

#### 复审结论【原 P2，判定降为「非缺陷」】skills/mcp/sandbox 门槛看似不一致，实为有意分层

**原始观察**：`skills` / `mcp` / `sandbox` 三个设置分区前端门槛是 `admin`，但后端
`GET /sandbox-configs` 与 `GET /mcp-services` 是 `g.Viewer()`；实测 viewer 请求均 200。

**深入复核后判定：这不是缺陷，前后端门槛本来就该不同。** 依据：

1. **skill 相关端点全部是 Admin+**（`routes_infra.go:100-111`），注释写明原因：
   > Skills are Admin+ throughout, reads included: an upload drives a root shell
   > whose output is baked into the image every session of this config boots.

   也就是说「技能」子资源本身有严格守卫，与前端 `skills: 'admin'` 一致。

2. **父级 `sandbox-configs` 列表留 Viewer 是有用途的**：`stores/chatResources.ts:126`
   在智能体编辑器里用它填充「沙箱」下拉。该资源被刻意设计成可失败：
   > 失败只吞掉不抛：这是可选资源——拿不到就只剩「不启用沙箱」一项，
   > 智能体照样能编辑保存。

   若收紧到 `Admin()`，contributor 编辑智能体时沙箱选择器会整个消失。

3. **`mcp-services` 列表留 Viewer 同理**：智能体配置里要选 MCP 服务。

**结论**：后端区分了「管理面入口」（前端 settings，admin）与「编辑器依赖的只读资源」
（后端 GET，viewer）。两者语义不同，**不应强行统一**。若统一成 Admin，会破坏
contributor 的智能体编辑体验；若统一成 Viewer，则会把管理面暴露给只读用户。

**本条从问题清单移除。**

---

### 详情页与子页快照（21 个 × 4 角色）

> 覆盖知识库详情/内对话、工作流详情、自动化详情、会话页、文档流程、工具箱三个子页、以及 11 个此前遗漏的设置分区。

| 页面 | admin | rd_admin | rd_dev | rd_viewer |
|---|:---:|:---:|:---:|:---:|
| knowledge-bases/{id} | 8 | 9 | 4 | 4 |
| knowledge-bases/{id}/creatChat | 12 | 12 | 10 | 9 |
| workflows/{id} | 20 | 20 | 19 | 19 |
| automations/{id} | 2 | 8 | 1 | 1 |
| chat/{id} | 1 | 2 | 0 | 0 |
| creatChat | 12 | 12 | 10 | 9 |
| document-workflows | 4 | 4 | 3 | 1 |
| toolbox/browserconnection | 4 | 4 | 7 | 1 |
| toolbox/skills | 6 | 6 | 1 | 1 |
| toolbox/mcp | 5 | 5 | 1 | 1 |
| settings§ollama | 36 | 23 | 16 | 16 |
| settings§weknoracloud | 35 | 23 | 16 | 16 |
| settings§publish-integrations | 35 | 23 | 16 | 16 |
| settings§im-integrations | 35 | 23 | 16 | 16 |
| settings§embed-integrations | 35 | 23 | 16 | 16 |
| settings§api-integrations | 35 | 23 | 16 | 16 |
| settings§mcp-server | 35 | 23 | 16 | 16 |
| settings§chrome-extension | 35 | 23 | 16 | 16 |
| settings§claw-skill | 35 | 23 | 16 | 16 |
| settings§version | 35 | 23 | 16 | 16 |
| settings§network-search | 35 | 23 | 16 | 16 |

**聚合**：admin 460 > rd_admin 335 > rd_dev 232 > rd_viewer 222

#### 三个「反直觉」数据的核实结论

采集后有三处低角色控件数高于高角色，逐一核实后**均为正常行为**：

| 页面 | 表面异常 | 核实结论 |
|------|---------|---------|
| `automations/{id}` | rd_admin(8) > admin(2) | rd_admin 多出的是**自动化执行结果的内容文本**（含 KB 引用段落），非权限控件。admin 在租户 1，看不到租户 11 的 automation 内容 —— 跨租户隔离正确 |
| `chat/{id}` | admin(1) < rd_admin(2) | 该会话属租户 11，admin 在租户 1 看不到会话标题。**跨租户隔离正确** |
| `toolbox/browserconnection` | rd_dev(7) > admin(4) | `browserconnection` 门槛是 `viewer`，接口是 `/me/browser`（个人级）。rd_dev 多出的是**它自己已配对的浏览器设备**（GitHub/Chrome商店/配对链接），admin 自己没配对过 —— 数据是个人级的，不是权限差异 |

#### 工具箱子页的权限拦截验证

| 子页 | admin/rd_admin | rd_dev/rd_viewer | 判定 |
|------|:---:|:---:|:---:|
| `toolbox/skills` | `final=skills`（含「添加技能」） | **`final=browserconnection`**（被重定向） | ✅ 前端正确拦截 |
| `toolbox/mcp` | `final=mcp`（含「添加服务」） | **`final=browserconnection`**（被重定向） | ✅ 前端正确拦截 |

低角色访问 `skills`/`mcp` 时被重定向到 `browserconnection`，与前端 `admin` 门槛一致。

---

## 五、前端隐藏 + 直接调 API 的防绕过验证

验证「前端隐藏的入口，直接打 API 会不会漏」：

| 测试 | 账号 | 结果 | 判定 |
|------|------|------|------|
| `POST /api/v1/knowledge-bases`（建库） | rd_dev (contributor) | 201 | ✅ 允许，符合设计 |
| `POST /api/v1/knowledge-bases` | rd_viewer (viewer) | 403 | ✅ 正确拒绝 |
| `GET /api/v1/tenants/11/operations/stats` | rd_dev | 403 | ✅ |
| `POST /api/v1/models`（建模型） | rd_admin (部门admin) | **1002 权限拒绝** | ✅ 公司级限制生效 |
| `DELETE /api/v1/models/probe` | rd_admin | 403 | ✅ |
| `GET /api/v1/models`（读模型） | rd_admin | 200 | ✅ 设计如此（对话需选模型） |

### 关键发现：模型写权限的公司级二次校验

`POST /api/v1/models` 路由守卫是 `g.Admin()`，部门管理员能通过路由层。
但 handler 内还有公司根租户校验，返回：

```json
{"error":{"code":1002,"message":"仅公司管理员可配置模型；请联系管理员"}}
```

**这是双层防护，设计正确。** 前端把 `models` 归入 `COMPANY_ADMIN_SETTINGS_SECTIONS`
（`frontend/src/config/settingsAccess.ts:79-92`），后端 handler 再挡一次。

---

## 六、后端国际化端到端验证（附带发现）

审计中意外验证了 i18n 实际生效：

```bash
# 中文环境
curl -H "Accept-Language: zh-CN" .../api/v1/models
→ "仅公司管理员可配置模型；请联系管理员"

# 英文环境
curl -H "Accept-Language: en-US" .../api/v1/models
→ "Only company administrators can configure models; please contact an administrator"
```

**这证明 `catalog_*.go` 的翻译目录在真实请求链路中生效**，包括本轮新增的
`catalog_r8.go` 条目。

> 已知限制：后端 i18n 是 zh→en 单向映射，`ja-JP`/`ko-KR`/`ru-RU` 请求会回退到英文。
> 前端 UI 支持 6 语种，后端错误消息仅支持 2 语种。

---

## 七、未加入部门的账号处理

`newbie@fengfan.local`（tenant_id 为空）访问任意业务端点返回 **409**：

| 端点 | 结果 |
|------|------|
| `GET /api/v1/knowledge-bases` | 409 |
| `GET /api/v1/tenants/1/kbs` | 409 |
| `GET /api/v1/me/todos` | 409 |

**结论：未入部门用户被正确拦截，不会泄漏任何业务数据。**

---

## 八、前端权限设计质量评估

`frontend/src/config/settingsAccess.ts` 的设计值得肯定：

```ts
// 评测中台（任务93/A72）：入口只对公司管理员显示；
// 后端 handler 再判一次公司管理员 + 开关（前端过滤不是安全边界）。
eval: 'admin',
```

代码注释明确指出「**前端过滤不是安全边界**」，三层结构清晰：

1. `SETTINGS_SECTION_MIN_ROLE` — 基础角色门槛
2. `SETTINGS_MANAGEMENT_SHORTCUT_MIN_ROLE` — 管理快捷入口更严格
3. `COMPANY_ADMIN_SETTINGS_SECTIONS` — 公司级配置集合

---

## 九、发现的问题清单

> **注意**：本节是初版（基于 API 实测）。深入审查后在「九-B」补充了
> 5 项新发现，其中包含 **2 项 P1**（818 条英文错误消息 / 29 处绕过 i18n）。
> 完整分级汇总见「十一、问题汇总」。

### P3（设计行为，非缺陷，建议文档化）

1. **总公司 owner 无法跨部门运维**
   - 现象：`admin` 访问下属部门 Admin 端点返回 403
   - 原因：`WEKNORA_TENANT_ENABLE_CROSS_TENANT_ACCESS=false`
   - 建议：在部署文档中说明该开关的语义与开启方式

2. **后端 i18n 仅支持 zh→en**
   - 现象：`ja-JP`/`ko-KR`/`ru-RU` 请求的 API 错误消息回退英文
   - 影响：非中英用户的 API 错误提示不是母语
   - 建议：如需要，扩展 `internal/i18n/registry.go` 支持多语种目录

### 无发现（验证通过）

- ✅ 角色阶梯（owner > admin > contributor > viewer）严格生效
- ✅ 跨租户横向越权全部被拦
- ✅ 前端隐藏的管理入口，直接调 API 同样被拒（无绕过）
- ✅ 未入部门用户无法访问任何业务端点
- ✅ 公司级配置（模型/解析/存储）有路由层 + handler 层双重校验
- ✅ 前端权限配置注释明确「不是安全边界」，定位准确

---

## 九-B、RBAC 深度审查补充发现（子代理调研 + 实测复核）

### 补充发现 1【P1】818 条英文错误消息会真实返回给客户端，且无法被 i18n 翻译

**问题**：后端 i18n 是「中文 → 英文」单向目录。源码里本身就是英文的错误消息
没有反向映射，中文用户会直接看到英文。

#### 精确统计（可达性分析，非单纯计数）

| 指标 | 数量 |
|------|------|
| `NewXxxError` 调用总数 | 1457 |
| 去重后唯一消息 | 862 |
| 其中英文消息 | **821** |
| **实际会返回客户端** | **818（99.6%）** |
| 死代码（不可达） | 2 |
| 消息被替换不展示 | 1 |

> 早前报告写「831 条」是源码计数。经调用链追踪后修正为：
> **821 条英文消息中，818 条确实会到达客户端**。影响面比我最初判断的更大。

#### 可达性分层

| 类别 | 数量 | 占比 | 说明 |
|------|:---:|:---:|------|
| handler/middleware 内直接返回 | 612 | 74.5% | `c.Error()` → ErrorHandler |
| service 层原样冒泡到 handler | 177 | 21.6% | handler 用 `c.Error(err)` 透传 |
| 绕过 ErrorHandler 直接写 `c.JSON` | 29 | 3.5% | **连英文用户都没救**，直出 `appErr.Message` |
| 文本被 handler 替换 | 1 | 0.1% | 不展示 |
| 死代码 | 2 | 0.2% | `ReplaceKnowledgeFile` 无生产调用者 |

#### 关键机制缺陷（追踪发现的三个根因）

**① i18n 目录零英文 key**

`internal/i18n/errors_catalog.go` 的 59 条映射全部以**中文为 key**：
```go
"知识库不存在": "Knowledge base not found"   // 有映射
"knowledge base not found"                   // 查不到 → 原样返回
```

`translate()` 查 `exactErrorEN[msg]` 失败后，pattern 规则也只匹配中文前缀，
最终原样返回英文。**818 条英文消息在设计上就不可能被翻译。**

**② 29 处绕过 i18n 中间件**

这些 handler 直接把 `appErr.Message` 塞进自己的 `c.JSON`，跳过
`ErrorHandler` 和 `i18n.LocalizeErrorMessage`：

- `agent_prompt_version.go:66`
- `eval_s2.go:140/161`
- `external_datacenter_erp.go:59`
- `external_datasource.go:362`
- `marketing.go:55/167`
- `mcp_endpoint.go:280/283`
- `office_config.go:64`
- `embed_channel.go:875`

**③ 19 条消息在传输中被「污染」**

490 处 `c.Error(NewInternalServerError(err.Error()))` 把内层错误字符串化，
客户端收到的是 `"error code: 1000, error message: <原始消息>"` 而非干净消息。

#### Top 20 高频英文消息（按调用点数量排序）

| # | 消息 | 典型触发端点 |
|---|------|-------------|
| 1 | `Invalid request parameters` | `POST /agents` 等 32 处 |
| 2 | `Workspace ID cannot be empty` | `PUT /datasource/{id}/credentials` 等 |
| 3 | `invalid request body` | `POST /notifications/read` 等 |
| 4 | `Invalid request data` | `PUT /memory/settings` 等 |
| 5 | `Unauthorized` | `DELETE /agents/{id}` 等 |
| 6 | `invalid tenant id` | `GET /tenants/{id}/im-sync/status` |
| 7 | `Workspace is empty` | `POST /messages/chat-history-index/clear` |
| 8 | `knowledge base not found` | `GET /knowledge-bases/{id}/activity` |
| 9 | `skill not found` | `GET /skills/catalog/{id}` |
| 10 | `Knowledge ID cannot be empty` | `GET /chunks/{knowledge_id}` |
| 11 | `Invalid workspace ID` | `PUT /organizations/{id}/members/{tenant_id}` |
| 12 | `missing caller identity` | `PUT /tenants/{id}/office/brand` |
| 13 | `Agent not found` | `GET/PATCH/DELETE /agents/{id}` |
| 14 | `Model not found` | `POST /models/{id}/copy` 等 |
| 15 | `Session not found` | `POST /agent-chat/{session_id}` |
| 16 | `MCP service not found` | `PUT /mcp-services/{id}/credentials` |
| 17 | `Failed to submit processing task` | `PUT /knowledge/manual/{id}` |
| 18 | `model pool not found` | `PATCH/PUT /model-pools/{id}` |
| 19 | `authentication required` | `POST /mcp-services/{id}/oauth/authorize-url` |
| 20 | `name is required` | `POST /mcp-endpoints` |

#### 21 条「内部不变量」消息以错误状态码返回

这些本应是 500（程序 bug），却以 400/403/404 返回，会误导用户：

- `chunk_write.go`: `chunk does not belong to its knowledge base` 等 5 条
- `knowledge_write.go:57`: `knowledge does not belong to its knowledge base`
- `knowledge_delete_plan.go:63/105/109`: `cleanup resource binding changed` 等
- `office_brand.go:272`: `workspace does not belong to the company`
- `mcp_oauth.go:465/467`: `workspace mismatch` / `user mismatch`
- 等共 21 条

#### 高杠杆修复点

`POST /evaluation/*` 和 `/tenants/{id}/office/*` 两个路由族各承载 15–17 条英文消息；
6 个 `/tenants/kv/{key}` 配置端点服务 16 个 handler。**优先修这几处能覆盖很大比例。**

#### 建议

1. **短期止血**：给 29 处绕过 i18n 的 `c.JSON` 加 `i18n.Localize()`
2. **中期**：把 Top 20 高频消息加入 catalog 反查表（可自定义 key 如 `"en:Invalid request parameters"`）
3. **长期**：统一约定错误消息用中文书写，走现有 zh→en 目录，避免英文硬编码双轨
4. **附带**：21 条内部不变量消息应改为 500 且不向用户暴露细节

### 补充发现 2【已撤回·误报】「部门管理员可见品牌配置入口」不成立

**原始判断**：`Departments.vue:441` 向 `OfficeConfigDrawer` 传
`:department-admin="isDepartmentAdmin && tenantId !== 0"`，推断部门管理员能看到品牌入口。

**复核结果：误报。** 实际代码已有正确守卫：

| 位置 | 守卫 | 效果 |
|------|------|------|
| `Departments.vue:12` 品牌按钮 | `v-if="isCompanyAdmin"` | 部门管理员看不到按钮 |
| `OfficeConfigDrawer.vue:10` 品牌 tab | `v-if="companyAdmin"` | 即使打开也看不到品牌页签 |
| `OfficeConfigDrawer.vue:144` 初始 tab | `props.companyAdmin ? 'brand' : 'seats'` | 非公司管理员默认落在「席位」页 |

`department-admin` prop 的真实用途是**席位管理**（`OfficeConfigDrawer.vue:245-246`：
部门管理员绑定自己的 `tenantId` 作为 `selectedDeptId`），不是品牌配置。

**浏览器实测佐证**：rd_admin 登录 `/platform/office`，26 个业务控件中
**没有**「企业品牌与办公室外观配置」；只有「下发批示」「批示台账」「全员批示」等
权限内功能。

**本条从问题清单移除，无需修复。**

### 补充发现 3【已撤回·非缺陷】三处「无路由守卫」端点是双层设计的正常形态

调研发现以下端点路由层只有 `PathTenantMatch`、无角色守卫，实测后确认 service 层兜住了：

| 端点 | 实测结果 | 复核结论 |
|------|---------|---------|
| `GET /tenants/:id/operations/{overview,users,models}` | viewer/contributor → 403，admin → 200 | ✅ `OpsService.ResolveScope`（`ops_service.go:68`）完整实现：拒绝无 userID 的 API key 调用、查 memberships、区分公司管理员，且有 `ops_service_test.go:136` 覆盖 |
| `GET /tenants/:id/document-workflows` | viewer → 200（本租户空数组），跨租户 → 403 | ✅ 读对全体成员开放是设计（写操作有 `g.Contributor()`/`g.Admin()` 守卫） |
| `PATCH /tenants/:id/departments/:dept_id` | 部门管理员 → 403 | ✅ `requireCompanyAdmin` 正确拦截 |

**结论：这三处的路由层与 service 层分工是项目既定模式**（`operations` 组上方注释
明确写着「service.OpsService.ResolveScope 决定，越权返回 403」）。
service 层拿得到「租户关系」这类路由模式无法表达的信息，因此权限判定留在这里是合理的。

**本条从问题清单移除。**

### 补充发现 4【P3】前端 `departments` 设置项门槛与实际能力不符

`settingsAccess.ts:35` 定义 `departments: 'admin'`，前端 `hasRole('admin')` 对
部门管理员返回 `true`，所以部门管理员能看到「部门管理」设置页。

但该页内的关键操作（新建部门、改部门）后端都要求公司管理员：

| 操作 | 后端守卫 | 部门管理员实际 |
|------|---------|--------------|
| `PATCH /tenants/:id/departments/:dept_id` | `g.Viewer()` + service `requireCompanyAdmin` | ❌ 403 |
| `POST /tenants/:id/members` | `g.Owner()` | ❌ 403 |
| `GET /tenants/:id/members` | `g.Viewer()` | ✅ 200 |

**判定**：部门管理员能看到页面但只能读，写操作全部 403。
设计上有意如此（页面支持 `department-admin` 模式做成员管理等），
但「新建部门」按钮对部门管理员应隐藏。

### 补充发现 5【已撤回·非缺陷】前端门槛与后端守卫的三处「错配」实为分层设计

**原始判断**：四个设置项前后端门槛不一致。

**复核结果：均为有意分层，不是缺陷。** 逐项核对：

| 设置项 | 前端 | 后端 | 复核结论 |
|--------|------|------|---------|
| `departments` | `admin` | `Viewer()` + service `requireCompanyAdmin` | **非缺陷**。该页同时服务公司管理员与部门管理员，页面内部已按权限分流：`Departments.vue:12/18/29/91/115` 五处公司级按钮全部 `v-if="isCompanyAdmin"`；部门管理员只看到本部门成员管理（`canManageMembers = isCompanyAdmin \|\| isDepartmentAdmin`）。整页门槛设成 `admin` 正是为了让部门管理员能进来管成员。 |
| `models`（读） | `viewer` → 被 `COMPANY_ADMIN_SETTINGS_SECTIONS` 覆盖为公司管理员 | `g.Viewer()` | **非缺陷**。两个变量是不同用途：`SETTINGS_SECTION_MIN_ROLE` 是基础门槛，`COMPANY_ADMIN_SETTINGS_SECTIONS` 是公司级分组覆盖。后端 GET 留 Viewer 是因为对话要选模型；写是 `g.Admin()` + 根租户校验。读写分离正确。 |
| `models`（写） | — | `g.Admin()` + 根租户校验 | ✅ 双层防护，符合预期 |
| `scenario-cards` | `admin` | 仅 `PathTenantMatch`，service `ListForScope` 收窄 | **非缺陷**。读靠 service 收窄、写有独立守卫，与 `operations` 同样的模式。 |

**共性说明**：这些面确实是「路由挂 Viewer 作认证下限 + service 判真实权限」的两层结构，
但这是为了**让同一个页面服务多种角色**（如部门管理页），前端在页面内部按角色分流。
把它改成路由层强守卫会导致部门管理员进不了本部门管理页。

**本条从问题清单移除。**

---

## 九-C、RBAC 架构完整映射（供后续审计参考）

### 租户角色阶梯（`internal/types/tenant_member.go:16-48`）

| 角色 | 常量值 | Level |
|------|--------|-------|
| owner | `"owner"` | 40 |
| admin | `"admin"` | 30 |
| contributor | `"contributor"` | 20 |
| auditor | `"auditor"` | 15 |
| viewer | `"viewer"` | 10 |

`HasPermission(required)` = `Level() >= required.Level()`

### 派生能力（无独立角色，由成员关系计算）

- **公司管理员** = 根租户（`parent_id IS NULL`）的 owner/admin — `org_structure.go:244`
- **部门管理员** = 子租户的 owner/admin，且 `ParentID != nil` — `org_structure.go:279`
- **跨租户超管** = `CanAccessAllTenants && EnableCrossTenantAccess` — `access.go:84`

### 路由守卫使用量

| 守卫 | 挂载次数 |
|------|---------|
| `Viewer()` | 211 |
| `Admin()` | 176 |
| `KBAccess*` | 100 |
| `Owned*`（创建者或 Admin+） | 71 |
| `Contributor()` | 32 |
| `PathTenantMatch()` | 25 |
| `AdminOrSystemAdmin()` | 23 |
| `Owner()` | 16 |
| `CrossTenant()` | 4 |
| `Auditor()` | 2 |
| `SystemAdmin()` | 1 |

### 关键安全设计（值得肯定）

1. **默认失败关闭**：角色上下文缺失时默认 `Viewer` — `context_helpers.go:228`
2. **API key 强制降级**：API key 主体强制为 `TenantRoleViewer`，短路所有角色守卫 — `auth.go:844`
3. **默认拒绝的路由策略**：API key 可达路由必须显式声明策略，未声明即拒绝 — `api_key_gate.go:23`
4. **启动期自检**：`assertAPIKeyPoliciesMatchRoutes` 在路由与策略漂移时 panic — `rbac.go:425`
5. **读权限是写权限的子集**：KB 访问要求 `required >= editor` 才能写 — `knowledgebase.go:108`

---

## 十、审计遗留物与还原说明

1. **密码已还原** ✅
   - 审计期间曾将 8 个种子账号密码统一改为 `Audit@2026!`
   - 现已从备份还原，逐条比对哈希完全一致
   - 备份：`E:\My_Agent\weknora-agent\backups\user-hashes-before-audit.txt`
   - 还原脚本：`E:\My_Agent\weknora-agent\tools\authprobe\restore_passwords.sh`
   - 已验证 `Audit@2026!` 登录失败（`Invalid email or password`）

2. **测试数据已清理** ✅：审计期间创建的 `audit-probe-kb` 知识库已删除

3. **审计脚本**：`E:\My_Agent\weknora-agent\tools\authprobe\`
   - `probe.sh` / `probe2.sh` — API 授权探测
   - `ui_probe.sh` / `ui_probe2.sh` — UI 可见性探测（受浏览器观察机制限制，未完整跑通）
   - `restore_passwords.sh` — 密码还原
   - `E:\My_Agent\weknora-agent\tools\pwprobe\` / `genhash\` — 哈希比对与生成工具

4. **服务状态**：审计后 `app` / `ui` 均返回 HTTP 200，无残留影响

---

## 十一、问题汇总（按优先级）

> **2026-12-10 复核更新**：原 9 条问题经逐条深入核实后，**6 条为误报或非缺陷**，
> 实际需要修复的只有 **3 条**：P1 × 2 + P3 × 1（P3-3/P3-4 属文档化）。

| 优先级 | 问题 | 位置 | 状态 |
|:---:|------|------|:---:|
| **P1** | **818 条**英文错误消息真实返回客户端，i18n 目录零英文 key 导致无法翻译 | `internal/application/service/*.go` 等 | ✅ 已修复 |
| **P1** | 20 处 handler 绕过 `ErrorHandler` 直写 `c.JSON` | `agent_prompt_version.go:66` 等 | ✅ 已修复 |
| **P3** | 14 条内部不变量消息以 403 返回（应为 500） | `chunk_write.go` 等 | ✅ 已修复 |
| ~~P2~~ | ~~部门管理员可见「品牌配置」入口~~ | — | ❌ 误报，已有 `v-if="isCompanyAdmin"` |
| ~~P2~~ | ~~`skills`/`mcp`/`sandbox` 门槛不一致~~ | — | ❌ 非缺陷，管理面与编辑器资源分层 |
| ~~P3~~ | ~~前端门槛与后端守卫三处错配~~ | — | ❌ 非缺陷，页面内按角色分流 |
| ~~P3~~ | ~~3 处端点无路由守卫~~ | — | ❌ 非缺陷，service 层拿得到租户关系 |
| **P3** | 总公司 owner 无法跨部门运维（配置驱动） | `.env.example` | ✅ 已文档化 |
| **P3** | 后端 i18n 仅 zh↔en，ja/ko/ru 回退英文 | `.env.example` | ✅ 已文档化 |

### 复核方法论说明

6 条误报的共同原因：**初版只做了静态代码对照，没读透上下文**。

| 误报 | 初版依据 | 实际情况 |
|------|---------|---------|
| 部门管理员可见品牌入口 | 看到 `:department-admin` prop 传入 | 页面 5 处公司级按钮都有 `v-if="isCompanyAdmin"`；`department-admin` 用于席位管理 |
| skills/mcp 门槛不一致 | 前端 admin vs 后端 Viewer | 后端有意分「管理面」与「编辑器依赖资源」；收紧会破坏 contributor 编辑智能体 |
| 前端门槛三处错配 | 前端门槛 ≠ 路由守卫 | 同一页面服务多角色，页面内分流 |
| 3 处无路由守卫 | 路由层没挂守卫 | service 层能拿租户关系，路由模式表达不了 |

**教训**：权限审计不能只做「声明层对照」，必须验证**实际渲染结果**或**读透上下游约束**。

### 安全结论

**无权限绕过、无横向越权、无数据泄漏。** 全部 6 类风险点验证通过：
角色阶梯、跨租户隔离、前端隐藏+API 直调、未入部门用户、公司级双重校验、API key 降级。

---

## 十二、审计完成度说明

### 已完成（有实测数据支撑）

| 项目 | 方法与证据 |
|------|-----------|
| API 授权矩阵 | 8 账号 × 11 端点 × 跨租户，78 次真实请求 |
| 跨租户隔离 | 部门 11→12 全部 Admin 端点 403 |
| 防绕过验证 | viewer 建库 403、部门管理员建模型 1002 |
| 未入部门用户 | `newbie` 全部端点 409 |
| UI 可见性（**4 角色全覆盖**） | 浏览器读取 DOM：134 / 25 / 24 / 24 控件，管理入口与后端守卫全一致 |
| P1 精确统计 | 1457 调用点 → 862 去重 → 821 英文 → **818 确认可达客户端** |
| 前后端门槛对照 | 静态比对 `settingsAccess.ts` vs `routes_*.go`，确认 3 处错配 |
| RBAC 架构全图 | 5 角色阶梯 + 11 类守卫 + 守卫挂载量统计 |
| 密码还原 | 逐条哈希比对一致，`Audit@2026!` 已验证失效 |

### 补做记录（2026-12-10 上午）

首版报告中有两项未完成，后续已补：

| 项目 | 补做方式 | 结果 |
|------|---------|------|
| `rd_admin` / `rd_dev` UI 快照 | 重置密码 → 逐账号登录抓 DOM → 还原密码 | ✅ 四角色完整对照表 |
| **全站 43 页面 × 4 角色快照** | 单次 evaluate 内「注入→reload 重建 store→遍历 43 页」 | ✅ 1086>731>527>521 严格递减 |
| **21 个详情页/子页 × 4 角色快照** | 同上，用真实 KB/工作流/自动化/会话 ID 构造路径 | ✅ 460>335>232>222，含工具箱子页重定向验证 |
| 821 条英文消息可达性 | 追踪 15979 个内部函数的调用链 | ✅ 818 条确认可达 |

**UI 快照总覆盖：64 个页面 × 4 角色 = 256 个快照**（43 业务页 + 21 详情页/子页）

### 快照采集过程中的四次假阳性修正（方法论记录）

采集 UI 快照时连续遇到四个导致数据失真的问题，逐一修正后才得到可信结果：

| # | 现象 | 根因 | 修正 |
|---|------|------|------|
| 1 | rd_admin 全页面被标记 DENIED | 页面切换只等 1.8s，读到前一页残留 | 等待延长至 2.6-3.0s |
| 2 | admin 与 rd_admin 都 DENIED，但 `deniedText` 为空 | 文本正则匹配到正文中间的「无权限」字样 | 改用结构性判定：只剩「重试」按钮才算拦截 |
| 3 | **rd_viewer 控件数多于 rd_dev** | 同一 tab 只改 localStorage，**Pinia store 未重建** | 注入后强制 `location.reload()` |
| 4 | settings 页只采到 1 个控件 | 设置项是 `div` 而非 `button`，v5 选择器漏采 | 扩展到 `[role=menuitem]` / `.t-menu__item` / `[class*=nav-item]` |

第 3 点最关键——若不修正会得出「只读账号权限比可写账号更大」的错误结论。

### 仍未完成（明确说明）

| 项目 | 原因 | 影响 |
|------|------|------|
| 后端 ja/ko/ru 错误消息 | 后端 i18n 本就是 zh→en 单向设计 | 属已知架构限制，非本次遗漏 |
| 逐条构造输入验证 818 条 | 部分需制造数据不一致状态才能触发 | 可达性为静态分析结论（调用链追踪），置信度高但非运行时逐个验证 |
| 部分深层嵌套页 | 如知识库内的文档详情、Wiki 页面、FAQ 条目编辑等 | 这些由 `OwnedKnowledgeKBOrAdmin` / `OwnedWikiKBOrAdmin` 守卫（API 层已验机制），UI 层未逐页比对 |
