# 任务96：界面隐藏 WeKnora Cloud（代码保留）

状态：✅ 完成（2026-11-19）　档位：C　来源：用户 2026-11-19「保留只是为了合并代码，但是不要在界面中出现行不行」
前置：任务95（WeKnora 产品名清理，两者都碰 i18n/provider 相关）

## 1 目标

**代码一行不删，界面上看不到 WeKnora Cloud。**

原因分层：

| 目标 | 说明 |
|---|---|
| **为什么要保留代码** | 它是上游功能。删了 → 上游每次更新这个文件都冲突；改后端 provider 注册表 → 同样冲突 |
| **为什么要隐藏界面** | 我们用自己的模型（AI Work 网关 + glm），不用腾讯托管服务。界面上摆着一个用不上的选项，用户会困惑「这是什么东西、要不要配」 |
| **为什么隐藏而不是删** | 隐藏是显示层的事，合并成本接近零；删功能要动后端注册、模型解析、文档解析引擎接线，冲突面很大 |

## 2 现状

WeKnora Cloud 是什么（已查证）：

| 项 | 内容 |
|---|---|
| 地址 | `https://weknora.weixin.qq.com`（腾讯域名） |
| 提供 | chat / embedding / rerank / vlm 四类模型 + 文档解析引擎 |
| 用法 | 设置页填 APPID + APPSECRET |
| 当前状态 | **从未配置过**，走的是本地 AI Work 网关 |

界面出现位置：

| 位置 | 文件 |
|---|---|
| 模型编辑器服务商下拉 | `frontend/src/components/ModelEditorDialog.vue:778`（`providerOptions`） |
| 服务商数据源 | `frontend/src/stores/modelProviders.ts:74`（`providersFor`） |
| 设置页 WeKnora Cloud 凭证区 | `frontend/src/views/settings/ModelSettings.vue` |
| 内置助手问答文案 | `i18n/locales/*.ts` 的 `assistant.*`（讲了「Cloud 能提供哪些模型」等） |

## 3 改法

### 3.1 主改动：在 store 层过滤（一处生效）

改 `frontend/src/stores/modelProviders.ts` 的 `providersFor`：

```ts
// 任务96：WeKnora Cloud 是上游的腾讯托管服务，我们用自己的网关模型，
// 界面上不展示。代码与后端注册表保留（删改会与上游冲突），只在显示层过滤。
// 若将来要恢复，删掉这个常量与下面的 filter 即可。
const HIDDEN_PROVIDER_IDS = new Set(['weknoracloud'])

const providersFor = (modelType?: string): ModelProviderOption[] =>
  (byType.value[normalizeType(modelType)] || [])
    .filter(p => !HIDDEN_PROVIDER_IDS.has(String(p.value)))
```

**为什么改这里**：`providersFor` 是所有服务商列表的唯一出口（`ModelEditorDialog`、`ModelSettings` 都走它）。改一处，全站下拉都过滤掉。

**同时改 `providerById`**：如果已存在一个 `provider=weknoracloud` 的模型行（当前没有），`providerById` 仍要能查到它——否则编辑老行会显示空。所以 `providerById` **不加过滤**。

### 3.2 凭证入口：确认是否还有独立入口要隐藏

`ModelSettings.vue` 里若有独立的「WeKnora Cloud 凭证」卡片/区块，一并隐藏（条件：服务商下拉已过滤后，该区块是否仍有入口）。**先查再改，不要凭猜**。

### 3.3 i18n 文案：保留但不再被引用

`assistant.*` 里讲 WeKnora Cloud 的问答（如「我可以说明 WeKnora Cloud 能提供哪些模型」）**保留原文**，不删。

理由：这些是上游文案，删了会在 i18n 文件上产生 diff，与上游合并冲突。隐藏界面后这些 key 不再被渲染即可。

**但要注意**：如果这些 key 在「内置助手能力列表」里被遍历渲染（而不是硬编码引用），需要确认过滤是否也要作用于那里。**动手前先查引用方式**。

## 4 验收

| # | 验收条 | 判定 |
|:-- |:--- |:--- |
| ① | 新建模型时，服务商下拉里**看不到** WeKnora Cloud | 浏览器实测（四种模型类型各看一次：chat/embedding/rerank/vlm） |
| ② | 设置页**没有** WeKnora Cloud 的凭证输入区 | 浏览器实测 |
| ③ | 后端 provider 注册表**未改动** | `git diff internal/models/providers/` 为空 |
| ④ | 上游 i18n 语言文件**未删 key** | `git diff frontend/src/i18n/locales/` 为空（或只有任务95 的品牌改动） |
| ⑤ | 若库里**手动插入**一条 `provider=weknoracloud` 的模型行，模型列表能正常显示它（不崩、不显示空白） | 插入测试行，看列表 |
| ⑥ | 既有 `modelEditorFlow.test.ts` 全部通过（它测了 weknoracloud 的模型目录行为） | `node --test` |

**第 ⑤ 条是关键负对照**：证明我们只是"不主动展示"，不是"把功能搞坏了"。

**第 ⑥ 条要注意**：`modelEditorFlow.test.ts:1077` 等处直接构造了 `weknoracloud` 的 provider 选项并测其行为。这些测试**测的是 store/组件逻辑，不走 `providersFor` 过滤**——如果它们挂了，说明过滤加错了层（加到了不该加的地方）。

## 5 风险与回滚

- **风险：低**。只改一个 computed + 一个常量。
- **回滚**：删掉 `HIDDEN_PROVIDER_IDS` 与那行 `.filter(...)`，两步恢复。
- **不与任务 95 冲突**：95 改的是 `brand.ts` 覆盖层与 i18n 文案；96 改的是 store 过滤。两者文件不重叠。若同批做，先做 95 再做 96。

## 6 与上游合并的关系

| 改动 | 合并影响 |
|---|---|
| `stores/modelProviders.ts` 加常量 + filter | **小**。改动集中在文件一处、连续几行，上游改这个文件时冲突面小 |
| 不动后端注册表 | **零** |
| 不删 i18n key | **零** |

这是"最小侵入"方案：**唯一有冲突面的地方是 store 里的三行 filter**。

## 7 实施记录（2026-11-19）

### 7.1 落地位置（比 spec 多两处）

spec §3.1 只要求改 `providersFor`。实施时查证发现 **WeKnora Cloud 还有三个独立入口**，只改 store 会漏：

| 入口 | 原状 | 处理 | 文件 |
|---|---|---|---|
| 模型服务商下拉 | `providersFor` 直出全量 | `visibleProviders()` 过滤（`HIDDEN_PROVIDER_IDS`） | `stores/modelProvidersState.ts`、`stores/modelProviders.ts` |
| 设置页导航 + 内容 | `navItems` 含 `weknoracloud`，深链可直达凭证页 | `isSectionSupported` 返回 false；新增 `isSectionUnavailable` 让隐藏页在**能力探测返回前**就拦住（否则深链会先闪出凭证页） | `config/hiddenUpstream.ts`、`views/settings/Settings.vue` |
| 解析引擎卡片（设置页） | `engines` 来自 `/system/parser-engines` | API 层 `hideUpstreamParserEngines()` 收口 | `api/system/index.ts` |
| 解析引擎下拉（知识库设置） | 同一接口 | 同上（一处收口，两处生效） | 同上 |

**为什么解析引擎也要过滤**：spec §3.2 说"先查再改"。查证结果是确实有独立入口——`ParserEngineSettings.vue` 不经过 provider store，直接调 API 渲染卡片。只改 store 会让解析引擎卡片上仍显示「WeKnora Cloud 不可用」并引导用户去设置凭证。

**为什么在 API 层而不是组件层**：`getParserEngines` / `checkParserEngines` 是这条数据仅有的两个出口，收口在这里改动面最小，且不会漏掉后加的消费者。

### 7.2 实测（18096 全新 sqlite 实例 + 无头 Chrome）

```
PASS ① 新建模型(chat/对话) 服务商下拉无 WeKnora Cloud :: 对话: 26 个厂商
PASS ① 新建模型(embedding/Embedding) :: Embedding: 19 个厂商
PASS ① 新建模型(rerank/ReRank) :: ReRank: 16 个厂商
PASS ① 新建模型(vllm/视觉) :: 视觉: 17 个厂商
PASS ② 设置页导航无 WeKnora Cloud :: 52 个导航项
PASS ② 深链 ?section=weknoracloud 回退且无凭证区 :: section=general，凭证区=false
PASS ⑤ 负对照：已有 weknoracloud 模型行仍正常显示 :: task96-probe-model | WeKnora 云服务 | 200K
PASS 解析引擎卡片 :: 8 项 → 7 项（WeKnora Cloud 已去掉）
```

- **③ 后端注册表未改动**：`git diff internal/models/providers/` 为空。
- **④ i18n 未删 key**：`git diff frontend/src/i18n/locales/` 为空。
- **⑥ 既有测试**：`modelEditorFlow.test.ts` 78 例全过；`modelProvidersState.test.ts` 21 例（含新增 2 例）全过；`localeKeyAudit.test.ts` 16 例全过。
- **负对照的做法**：通过 `POST /api/v1/models`（`provider=weknoracloud`）真实建了一行模型，卡片上厂商标签显示「WeKnora 云服务」——证明只是不主动展示，解析链没断。

### 7.3 已知边界

- 后端 `GET /api/v1/models/providers` 仍返回 `weknoracloud`（31 项）。这是**有意的**：接口是上游的，改它等于碰后端契约；过滤只在展示层。
- 深链回退不弹提示（`capabilityUnavailable` 只对部署能力缺失弹），避免用户从旧书签进来时看到一条莫名其妙的警告。
