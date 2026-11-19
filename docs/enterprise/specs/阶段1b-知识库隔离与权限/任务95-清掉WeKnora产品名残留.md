# 任务95：清掉「WeKnora」作为产品名的残留（任务89 补遗）

状态：✅ 完成（2026-11-19）　档位：C　来源：2026-11-19 审计任务89 时发现
前置：任务89（品牌文案覆盖层已交付，`brand.ts` 机制可用）

## 1 问题

任务89 建了 `brand.ts` 覆盖层，把「风帆 / Fengfan / 風帆 / 펑판 / Фэнфань」这六个品牌名收口了。
**但没处理 `WeKnora`。**

实测：六个语言包里 `WeKnora` 还有 **60–62 处**（zh-CN 61、en-US 61、ja-JP 60、ko-KR 62、ru-RU 62、zh-TW 61）。

按顶层 key 分布（zh-CN）：

| 所在区 | 处数 | 用户可见 |
|:--- |---: |:--- |
| `settings.*` | 29 | ✅ 设置页 |
| `integrations.*` | 9 | ✅ 集成页 |
| `assistant.*` | 9 | ✅ 内置助手问答 |
| `system.*` | 3 | ✅ 系统页 |
| `agentStream.*` | 3 | ✅ 对话流 |
| `newUserGuide.*` | 2 | ✅ 新手指引 |
| `kbSettings.*` / `envVarSettings.*` / `embedPublish.*` | 各 2 | ✅ 用户可见 |

**为什么测试没拦住**：`brand.test.ts` 第 1 条断言用的正则是
`new RegExp(Object.values(BRAND_NAMES).join('|'))`，只匹配六个品牌名，
**不含 `WeKnora`**。所以 61 处残留全部通过。

## 2 最关键的一条：不能全文替换

`WeKnora` 在这 61 处里是**三种完全不同的东西**，混在一起改会出事：

| 类型 | 例子（zh-CN 实际内容） | 处理 |
|:--- |:--- |:--- |
| **A. 纯产品名**（该改） | `title: 'WeKnora CLI'`、`title: 'WeKnora Skill'`、`'配合 WeKnora 自建服务使用：…'`、`'使用 WeKnora 桌面版时，…'`、`'怎样安装并登录 WeKnora CLI？'`、`'我可以说明怎样把 WeKnora 作为 MCP 服务提供出去'` | **改成 `{brand}`** |
| **B. 上游第三方服务名**（不该改） | `'使用 WeKnora Cloud 进行文档解析'`、`'WeKnoraCloud 凭据'`、`'WeKnora REST API'` | **保留原样**——这是腾讯家的云服务名，不是我们的产品 |
| **C. 法律致谢**（必须保留） | `'本项目基于 Tencent/WeKnora 构建，感谢上游项目与贡献者。'` | **保留原样**——MIT 许可证要求 |

**改错 B 或 C 的后果**：B 会让用户以为那个云服务是我们的（错误归属）；C 会构成许可证违规（任务88 已明确"SystemInfo 致谢必须保留"）。

## 3 改法

### 3.1 先分类，再动手

1. 逐条打开六个语言包里每一处 `WeKnora`（共约 370 行次，去重后 61 个 key）
2. 按上表 A/B/C 三类标注
3. **只改 A 类**；B、C 在 `brand.ts` 里加注释说明"故意不覆盖"，避免下一个人再来问一遍

### 3.2 技术实现

沿用任务 89 的覆盖层机制，不要新造一层：

- 在 `BRAND_OVERRIDE_PATHS` 追加 A 类的 key
- 在 `BRAND_TEMPLATES` 里把对应文案的 `WeKnora` 换成 `{brand}`
- 六个语言各写一遍（注意：日/韩/俄的语法位置可能不同，不能机翻，要看原句）

### 3.3 加强 `brand.test.ts` 第 1 条断言

把扫描正则从"只查六个品牌名"扩成"品牌名 **或** `WeKnora`"，但要**排除 B、C 两类的白名单**：

```ts
// 白名单：上游服务名与法律致谢，故意不改
const WEKNORA_ALLOWED_PATHS = new Set([
  'about.description',              // 法律致谢
  'system.weknoraCloud.*',          // 上游云服务名（按实际 key 补全）
  // …
])
```

**断言逻辑**：扫描所有含 `WeKnora` 的路径，凡是不在白名单、也不在覆盖清单里的，一律失败。

**这样以后任何人新增一句带 WeKnora 的文案，测试会立刻拦下。**

## 4 验收

| # | 验收条 | 判定 |
|:-- |:--- |:--- |
| ① | A 类全部改成 `{brand}`，六个语言都改 | 逐条对照清单 |
| ② | B 类（WeKnora Cloud 等上游服务名）保持原样 | `grep` 确认仍在 |
| ③ | C 类（法律致谢）保持原样 | `grep "Tencent/WeKnora"` 有结果 |
| ④ | `brand.test.ts` 扩展后，把 A 类某条从覆盖清单删掉 → 测试**变红** | 负对照 |
| ⑤ | 浏览器实测：设置页、集成页、内置助手问答里看不到「WeKnora」作为产品名 | 逐页看 |
| ⑥ | 致谢页「本项目基于 Tencent/WeKnora 构建」仍可见 | 点开看 |

## 5 风险与注意

- **风险：中**。61 个 key × 6 语言 = 约 370 处判定，容易分类错。
- **绝对不要**用脚本全文替换——B 类和 C 类会被一起改掉。
- 日本语/韩语/俄语的原句要读原文再改，不能把中文措辞直接搬过去。
- 改完必须**逐页浏览器走一遍**设置页和集成页——那里 A 类最密集（29 + 9 处）。

## 6 与任务 89 的关系

任务 89 解决的是"品牌名散落、改名要全文替换"，用覆盖层收口了六个品牌名。
本任务是同一目标的**范围补全**：89 只覆盖了"风帆"系列词，漏了 `WeKnora` 这个旧产品名。

**为什么当时漏了**：89 的 spec 是我按"搜索品牌词"起的范围，搜的是"风帆/Fengfan/風帆/펑판/Фэнфань"，没有把 `WeKnora` 算进"品牌词"。这是定范围时的疏漏，不是开发执行的错误。

## 7 实施记录（2026-11-19）

### 7.1 分类结果（比 spec 的三类多出第四类）

按叶子路径展开后**实际有 76 个含 WeKnora 的 key**（spec 估的 61 是按顶层 key 计）。
逐条判定：

| 类 | 数量 | 处理 | 例子 |
|---|---:|---|---|
| **A 我们的产品名** | 37 | 改成 `{brand}` | `'WeKnora CLI'`、`'配合 WeKnora 自建服务使用'`、`'WeKnora 想要访问以下目录'` |
| **B 上游腾讯托管服务** | 19 | 保留 | `'WeKnora Cloud'`、`'WeKnoraCloud 凭据'` |
| **C 法律致谢** | 3 | 保留 | `'本项目基于 Tencent/WeKnora 构建'` |
| **D 技术标识符**（spec 未列） | 17 | 保留 | 见 §7.2 |

### 7.2 第四类：技术标识符（实施时查证出来的）

spec 只给了 A/B/C 三类，但实查发现有一批 `WeKnora` 是**真实的运行时标识符**，改了功能会坏：

| 形态 | 出处（已核对源码） | 后果 |
|---|---|---|
| `aud=weknora` | `internal/middleware/auth.go:756` `jwt.WithAudience("weknora")` | 改成品牌名 → 嵌入 API 的 JWT 全部校验失败 |
| `X-WeKnora-Signature` | `internal/application/service/embed_webhook.go:98` | 改成品牌名 → 接收方验签失败 |
| `WEKNORA_*` 环境变量前缀 | `internal/sandbox/allocation/gate.go:11` `UserModeEnvVar`，以及 `WEKNORA_BASE_URL` / `WEKNORA_API_KEY` / `WEKNORA_SANDBOX_USER_ALLOCATION` | 改成品牌名 → 用户按文档设的变量不生效 |
| `weknora-docreader` / `weknora-ui` / `weknora-app` | `docker-compose.yml`、`Makefile`（`wechatopenai/weknora-*`） | 改了与真实镜像名对不上 |
| `weknora`（小写）作 CLI 二进制名 / profile 名 | `integrations.cli.*`、`integrations.claw.steps.env.desc` | 用户照抄命令会找不到可执行文件 |
| `@lyingbug/weknora` | ClawHub 包坐标 | 改了就指向不存在的包 |
| `weknora/images` / `weknora` 存储前缀 | 对象存储 key 前缀示例，用户自填 | 与既有数据布局不一致 |

**关键实现细节：`WeKnora` 与 `weknora` 是两种东西。**
测试用**大小写敏感**的 `/WeKnora/`，正好把「产品名」与「技术标识符」分开。
最初写成 `/WeKnora/i` 时，白名单里 13 条小写标识符变成「永不生效的死条目」，
被「白名单不得失效」那条断言抓了出来。

### 7.3 覆盖层机制的扩展

原 `BRAND_TEMPLATES` 要求「每个语言都写全所有 key」。任务 95 打破了这条：
- `settings.sandbox.backendDescriptions.docker` 的 zh-CN / zh-TW 在上游是**空串**；
- `settings.sandbox.templateLoadHint` 只有 en-US 有值；
- `newUserGuide.steps.*` 的 en-US / ja-JP 已写着品牌名（不含 WeKnora）。

改成 `Partial<Record<...>>`，`buildBrandOverrides` 跳过缺省的条目——
**凭空补一条上游没有的翻译，比留着旧产品名更难排查**。

### 7.4 brand.test.ts 的新断言（4 条）

1. `every WeKnora-bearing upstream string is either overridden or allow-listed`
   —— 扫描六语言所有含 `WeKnora` 的路径，不在覆盖清单也不在白名单 → 失败。
2. `every allow-listed path still exists upstream and still contains WeKnora`
   —— 反向：白名单条目上游已经没有了 → 失败（防止白名单烂成活名单）。
3. `override paths and allow-list never overlap` —— 同一路径不能既覆盖又豁免。
4. `every override path is covered by at least one locale` —— 覆盖清单里不能有拼错的 key。

### 7.5 验收

| # | 验收条 | 结果 |
|---|---|---|
| ① | A 类全部改成 `{brand}`，六语言都改 | ✅ 37 个 key × 6 语言 |
| ② | B 类保持原样 | ✅ `grep -c "WeKnora Cloud\|WeKnoraCloud" zh-CN.ts` = 19 |
| ③ | C 类保持原样 | ✅ `grep "Tencent/WeKnora"` 命中 `system.openSource.description` |
| ④ | 删掉 A 类某条 → 测试变红 | ✅ 删 `integrations.cli.title` 后 6 个语言全报 "neither overridden nor allow-listed"；恢复后 10/10 绿 |
| ⑤ | 浏览器逐页：设置页 / 集成页 / 内置助手无裸 WeKnora | ✅ 设置 7 个 section + 集成 7 个页签 + 助手面板，全部 0 处裸 `WeKnora` |
| ⑥ | 致谢页仍显示「本项目基于 Tencent/WeKnora 构建」 | ✅ `?section=system` 页 `Tencent/WeKnora` 与 `MIT` 均可见 |

**独立复核**（不依赖 brand.test.ts 的第二份脚本）：应用覆盖层后逐语言扫描，
含 `WeKnora` 的可见文案 zh-CN/zh-TW 各 24 条、其余各 25 条，**全部落在白名单内**，0 处未授权残留。

**助手问答实测**（验收⑤的第三条，最容易被漏）：
打开内置助手 → 「我可以说明怎样把 风帆 作为 MCP 服务提供出去，以及会暴露哪些工具。」

### 7.6 上游语言包零改动

`git diff frontend/src/i18n/locales/` 为空。所有改动集中在 `brand.ts` 与 `brand.test.ts`。

### 7.7 已知边界

- `settings.sandbox.backendDescriptions.docker` 的 zh-CN / zh-TW 保持上游的空串状态，
  没有为了「显示中文」而新造翻译。它在界面上表现为该引擎描述为空（上游原本就这样）。
- 若将来真要给 env 前缀、镜像名、CLI 二进制名去品牌化，得连后端常量、compose 文件、
  CLI 打包一起改，属于独立任务，不在文案层解决。
