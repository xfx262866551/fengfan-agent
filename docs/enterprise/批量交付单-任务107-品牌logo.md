# 交付单：品牌 logo 换成方案一「领航双帆」（任务107）

> 给开发会话。**这是界面视觉改动，验收由复核者亲手在浏览器里看。**
>
> 需求来源：用户 2026-11-20 指定「logo 换成 `C:\Users\Administrator\Desktop\fengfan-logo` 里面的方案一 concept-1-linghang」。

## 0 资产与设计意图（不要自己重画）

设计稿目录：`C:\Users\Administrator\Desktop\fengfan-logo\concept-1-linghang\`，四个文件：

| 文件 | viewBox | 用途 |
|:--- |:--- |:--- |
| `icon.svg` | 64×64 | 透明底纯图形标（**侧边栏、登录页用这个**） |
| `favicon.svg` | 64×64 | 深色圆角底徽章版（**浏览器标签页用这个**） |
| `lockup-light.svg` | 116×44 | 浅色抬头「图形+风帆」组合，文字写死中文 |
| `lockup-dark.svg` | 116×44 | 深色抬头同上，浅色文字 |

**主色**：领航深海蓝 `#3B82F6 → #1D4ED8` + 科技晴空蓝 `#38BDF8 → #67E8F9`。
设计稿 README 在目录上一级，含尺寸推荐（导航栏 28–36px，默认 32px；Favicon 16/32px）。

**本批只做一件事：把现有 logo 换成方案一。三个概念方案里不选另外两个。**

## 1 要改的位置（已勘察，直接照做）

### ① 侧边栏展开态 logo —— `frontend/src/components/menu.vue`

现状（第 5-16 行附近）：内联 `<svg class="logo-mark" viewBox="0 0 512 512">` 用 `stroke="currentColor"` 画两笔抽象帆，靠 CSS `.logo-mark { color: #0B2545 }` 和深色模式覆盖 `html[theme-mode="dark"] ... { color: #F5F6F8 }` 跟随主题。

**改成**：`<img class="logo-mark" :src="\`${basePath}logo/icon.svg\`" alt="风帆" width="64" height="64" />`

- `basePath` 取 `import.meta.env.BASE_URL || '/'`（`menu.vue` 的 `<script setup>` 里加一行 const）
- 样式改 `.logo-mark { height: 32px; width: 32px; object-fit: contain; display: block; }`（按设计规范导航栏 32px）
- **删掉** `color: #0B2545` 和深色模式那条 `color` 覆盖——图是渐变填充，不吃 `currentColor`
- 保留 `Lite` 角标和 `.logo_box` 的点击跳转

### ② 登录页品牌抬头 —— `frontend/src/views/auth/Login.vue`

现状（第 99-101 行）：只有 `<span class="brand-name">{{ $t('auth.productName') }}</span>`，**没有图形标**。

**改成**：图形标 + 文字横排

```html
<div class="header-logo">
  <img class="brand-mark" :src="`${basePath}logo/icon.svg`" alt="" width="64" height="64" />
  <span class="brand-name">{{ $t('auth.productName') }}</span>
</div>
```

- `.header-logo` 加 `display: flex; align-items: center; gap: 10px;`
- `.brand-mark { height: 40px; width: 40px; object-fit: contain; display: block; flex: none; }`
- `basePath` 同样从 `import.meta.env.BASE_URL` 取

**为什么不用 `lockup-light.svg`**：那把「风帆」两个字**写死在 SVG 里**（中文）。本站品牌名走 i18n（`brand.ts` 的 `BRAND_NAMES`，六语言不同：风帆/風帆/펑판/Фэнфань…），用 lockup 会让非中文界面显示中文。所以**图形标 + i18n 文字**。

### ③ 浏览器标签页 —— `frontend/index.html`

现状第 14-15 行引用 `./public/favicon.ico`（上游的蓝色方块图）。

**改成**：

```html
<link rel="icon" type="image/svg+xml" href="./public/logo/favicon.svg"/>
<link rel="shortcut icon" type="image/svg+xml" href="./public/logo/favicon.svg"/>
<link rel="apple-touch-icon" sizes="120x120" href="./public/logo/favicon.svg"/>
```

保留 `frontend/public/favicon.ico` 文件本身**不要删**——它是上游跟踪文件，按 AGENTS.md「少改上游」原则留着（改完后无引用，无副作用）。

### ④ 放资源

把四个 SVG 复制到 `frontend/public/logo/`。`public/` 下的文件构建时原样复制到产物根，所以运行时路径是 `/logo/icon.svg`（配合 `BASE_URL` 兼容子路径部署）。

## 2 验收（A68 之外的新编号，任务107）

| # | 验收条 | 怎么验 |
|:-- |:--- |:--- |
| ① | 侧边栏展开时显示方案一图形标（蓝色渐变双帆 + 星芒），高度 32px | 浏览器截图，肉眼比对设计稿 |
| ② | 深色/浅色主题下 logo 都正常（渐变不丢、不变黑） | 切换主题各截一张 |
| ③ | 登录页左上角 = 图形标 + 品牌名，且**切换到英文/日文时文字跟着变** | 切语言截图（这条防的正是「用 lockup 把中文写死」） |
| ④ | 浏览器标签页 favicon 是方案一的深底徽章版 | 截图标签页，或 `curl` 确认 `/logo/favicon.svg` 200 |
| ⑤ | `basePath` 拼接正确，子路径部署不 404 | 检查构建产物里是 `${BASE_URL}logo/icon.svg` 而非硬编码 `/logo/...` |
| ⑥ | 负对照：旧内联 SVG 已从产物消失 | 构建后 grep 产物：`M176 96`（旧 logo 路径）出现次数必须为 **0** |

## 3 已知的坑

| 坑 | 说明 |
|:---|:---|
| 图标是 SVG 要按 `<img>` 引 | 内联进来会被 CSS `color` 影响不了，但**渐变 id 会与页面上其他同 id SVG 冲突**，用 `<img>` 最稳 |
| `public/` 路径 | 用 `BASE_URL` 拼；直接写 `/logo/...` 在 `VITE_BASE_PATH` 非根时会 404 |
| 构建产物 `web/` 是未跟踪目录 | 改完要 `npm run build` 再 `cp -r frontend/dist/* web/`，否则服务端起的是旧前端 |
| 别动 `lockup-*.svg` | 本批只用在 ③；若将来做对外品牌页再用，且要先解决中文写死问题 |

## 4 做完汇报什么

1. 六条验收逐条结果 + 截图（侧边栏浅色/深色、登录页中文 + 一个外文、浏览器标签页）
2. `npm run build` 成功 + 产物里 `M176 96` 计数为 0 的 grep 输出
3. `check-trace.py` 退出码
4. 明确说明：`web/` 是否已同步新构建

## 5 与 2a 的关系

**独立任务，不阻塞 A68 收尾**。当前 A68 只差 104（`hostSkillsForRun` 不合并内置 Skill）→ 105 随之待验。logo 归到前端视觉，两件事分开提交、分开验收。
