# 任务 88：CLI 集成页删除 + 用户菜单 GitHub 跳转删除

> **来源**：2026-11-19 用户要求「操作界面中的 weknora 的 logo、github 跳转之类的替换或者删除」。
> 用户决定：**CLI 页面删除，以后单独交付文档**。

## 1 要做的事

### 1.1 删除 CLI 集成页

**位置**：`frontend/src/views/integrations/IntegrationSettingsSection.vue:49`

```vue
<CliIntegrationLanding v-if="tab === 'cli'" />
```

**要做**：
1. 删除上面这行挂载
2. 删除 import（同文件 `:63`）
3. **找到并移除侧栏/设置导航里的「CLI」页签入口**（需在实际界面确认位置）
4. 保留 `CliIntegrationLanding.vue` 文件本身（不删，只是不挂载；以后单独交付文档时可能复用）

**理由**：
- 页面上写着「WeKnora CLI」+ `git clone github.com/Tencent/WeKnora`，是品牌残留
- CLI 是真正的功能，但**面向技术人员**，用界面说明不如单独交付文档
- 用户明确：以后单独交付文档

### 1.2 删除用户菜单的 GitHub 跳转

**位置**：`frontend/src/components/UserMenu.vue`

```vue
<!-- :139-143 -->
<div class="menu-item" :title="$t('common.githubStarTip')" @click="openGithub">
  <t-icon name="logo-github" class="menu-icon" />
  <span>{{ $t('common.github') }}</span>
  <t-icon name="star-filled" class="menu-github-star-icon" size="16px" aria-hidden="true" />
</div>

<!-- :516-520 -->
const openGithub = () => {
  menuVisible.value = false
  window.open('https://github.com/Tencent/WeKnora', '_blank')
}
```

**要做**：
1. 删除菜单项 DOM（`:139-143` 附近）
2. 删除 `openGithub` 函数
3. 删除相关 CSS（`.menu-github-star-icon` 等）
4. 清理不再使用的 i18n key（`common.github` / `common.githubStarTip`，六语言同步）

**理由**：用户菜单是客户每天看到的地方，跳向腾讯开源仓库既无功能价值、又是品牌露出。

## 2 必须保留（不能删）

| 位置 | 内容 | 为什么保留 |
|:-----|:-----|:-----------|
| **`views/settings/SystemInfo.vue:221/232/308`** | 开源致谢、LICENSE 链接、问题反馈 | **MIT 许可的法律要求**（必须保留版权声明）；PRD 7.2-46 明确定案「WeKnora 致谢只放在设置 → 系统信息」 |
| `views/knowledge/settings/chunkingSamples.ts:63` | 分块示例里的 `git clone` 文本 | 纯技术示例占位，不是真指令。**但建议改成通用占位** `git clone <你的仓库地址>`，去掉具体项目名 |

**注意**：如果误删 SystemInfo 的致谢，会违反 MIT 许可。验收时要专门核对这一条。

## 3 验收

| # | 判定 |
|:--|:-----|
| ① | 设置里**找不到 CLI 页签**（导航和内容都不出现） |
| ② | 用户头像菜单里**没有 GitHub 项** |
| ③ | 全局搜索构建产物：除了 SystemInfo 的致谢，**没有指向 `github.com/Tencent/WeKnora` 的链接** |
| ④ | **SystemInfo 的致谢区块仍在**（项目链接、MIT、LICENSE 都可点） |
| ⑤ | 分块示例里的 `git clone` 改成通用占位（不含 Tencent/WeKnora） |
| ⑥ | 六语言下 ①② 都成立（至少抽查 zh-CN / en-US） |
| ⑦ | 正对照：登录 → 知识库 → 设置 → 系统信息，四步正常；CLI 功能本身不受影响（`cli/` 代码未动） |
| ⑧ | 前端重建并同步 `web/`（`web/` 是外挂目录，必须重建否则浏览器还是旧产物） |

## 4 边界

| 不做 | 原因 |
|:-----|:-----|
| 不删 `cli/` 目录的代码 | CLI 是真功能，只是不在界面露出；以后单独交付文档 |
| 不删 `CliIntegrationLanding.vue` 文件 | 保留代码，以后做独立文档站时可复用 |
| 不改 SystemInfo 的致谢 | 法律要求 |
| 不改 CLI 程序本身的品牌名（`weknora` 二进制） | 用户决定 CLI 最后单独搞 |

## 5 风险

| 风险 | 说明 |
|:-----|:-----|
| **误删 SystemInfo 致谢** | 违反 MIT 许可。验收④专门拦这条 |
| 残留 i18n key | 六语言文件里的 `integrations.cli.*` 和 `common.github*` 会变成死 key，建议一并清理；但**不影响功能**，可以先留着 |
| 导航入口漏删 | 只删内容不删导航，会出现空页签。必须两处都改 |
| 构建产物未更新 | 改完必须重建前端并同步 `web/`，否则用户看到的还是旧的 |

## 6 与既有任务的关系

| 既有 | 关系 |
|:-----|:-----|
| 任务 50（登录页去品牌） | 已完成 |
| 任务 51/52（改名风帆） | 已完成 |
| 任务 53（主界面内页品牌清理） | 已完成（侧栏 logo + 欢迎语） |
| **本任务** | **补最后两处**：CLI 集成页 + 用户菜单 GitHub |

做完这条，**界面上的品牌残留就清干净了**（除了 SystemInfo 的法定致谢）。

## 7 归属

属 1b 任务 53 的延续（A48 的补遗）。
**用户已决定 CLI 整体放到最后**，本任务只是**把界面上的入口摘掉**，不涉及 CLI 本身。
