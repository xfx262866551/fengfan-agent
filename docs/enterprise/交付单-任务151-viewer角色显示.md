# 交付单：viewer 角色展示改「访客 / Viewer」为「正式员工 / Employee / 正社員」（任务 151）

> 用户 2026-11-23 反馈并最终定案：员工账号 `lisi@fengfan.local` 在侧栏显示「访客」，易被误解为外部人员或账号异常；同时 **en-US / ja-JP 也需同步纠正**，避免中英日语义分裂。
>
> **勘误说明（2026-11-23 核验修正）**：初版交付单存在三处笔误，已全部核对原文纠偏：
> 1. 消费键路径为 `tenantMember.role.viewer`（非 `add.role.viewer`）；
> 2. `en-US` / `ja-JP` 行 4045 的 `'Read-only'` / `'読み取り専用'` 是审计详情 `activity.detailValues.viewer`，真正的 `tenantMember.role.viewer` 在两份文件的 **第 9525 行**，当前值为 `'Viewer'` / `'閲覧者'`（同样需纠正）；
> 3. 补齐 [UserMenu.vue](file:///E:/My_Agent/weknora-agent/weknora-dev/frontend/src/components/UserMenu.vue#L653-L655) 窄侧栏角色文本防折行样式。

## 0 问题

`viewer` 是系统内置的只读员工角色。当前中文显示为「**访客**」，英文成员管理列表显示为 `Viewer`，日文显示为 `閲覧者`，但该角色在风帆组织架构下实际是**本公司正式员工（仅无管理权限）**。

中文企业语境里「访客」= 外部人员 / 非员工 / 临时访问，员工看到会以为账号异常或权限配置错误；若仅改中文而不改英/日文，会导致切换语言后同一角色含义分裂。

## 1 精确改动位置（6 语言全同步 + 1 处侧栏防折行样式）

### 1.1 语言包：`tenantMember.role.viewer`（6 处）

| 文件 | 精准行号（`tenantMember.role.viewer`） | 当前值 | 改为 |
| :-- | :-- | :-- | :-- |
| `frontend/src/i18n/locales/zh-CN.ts` | L780 | `viewer: '访客'` | `viewer: '正式员工'` |
| `frontend/src/i18n/locales/zh-TW.ts` | L780 | `viewer: '訪客'` | `viewer: '正式員工'` |
| `frontend/src/i18n/locales/ko-KR.ts` | L780 | `viewer: '뷰어'` | `viewer: '정식 직원'` |
| `frontend/src/i18n/locales/ru-RU.ts` | L780 | `viewer: 'Наблюдатель'` | `viewer: 'Штатный сотрудник'` |
| `frontend/src/i18n/locales/en-US.ts` | **L9525** | `viewer: 'Viewer'` | `viewer: 'Employee'` |
| `frontend/src/i18n/locales/ja-JP.ts` | **L9525** | `viewer: '閲覧者'` | `viewer: '正社員'` |

### 1.2 侧栏窄屏防折行样式（1 处）

- 文件：`frontend/src/components/UserMenu.vue` L653–655 的 `.user-tenant-meta-role`：
  - 当前只有 `flex-shrink: 0;`；「正式员工」（4 字）及俄文 `Штатный сотрудник` 比原词更长，需补 `white-space: nowrap;`，并核查 `1280×720` 下 `.user-tenant-meta-name` 省略正常、角色徽章不折行不截断。

### 1.3 绝对不要动的位置（负对照清单）

各语言包里另有**三类** `viewer` / 「访客」定义，语义已准确或面向共享空间/外部网页访问者，**严禁改动**：

| 键路径 | 位置 | 当前值 | 用途 |
| :-- | :-- | :-- | :-- |
| `organization.detail.role.viewer`（或组织权限说明 `role.viewer`） | zh/zh-TW L3590、ko/ru L3588、en/ja L6760 | `'只读'` / `'唯讀'` / `'읽기 전용'` / `Viewer` / `閲覧者` | 共享空间权限说明（非企业员工角色） |
| `*.activity.detailValues.viewer` | zh/zh-TW L6351、ko/ru L6350、en/ja L4045 | `'只读'` / `'唯讀'` / `'읽기 전용'` / `'Только чтение'` / `'Read-only'` / `'読み取り専用'` | 审计活动详情权限等级 |
| `embed.*` / `brand.ts:170` / `zh-CN.ts:1857,3041,6494...` | 多处 | 含「访客」 | 嵌入外部网页/分享页的**外部访问者** |

**改动前后用脚本确认只动了 `tenantMember.role.viewer`**：

```python
import re

for f in ['zh-CN', 'zh-TW', 'ko-KR', 'ru-RU', 'en-US', 'ja-JP']:
    p = f'frontend/src/i18n/locales/{f}.ts'
    lines = open(p, encoding='utf-8').read().split('\n')
    for i, l in enumerate(lines):
        if re.match(r"^\s+viewer:\s*'", l):
            parents = []
            cur_indent = len(l) - len(l.lstrip(' '))
            for j in range(i - 1, -1, -1):
                m = re.match(r"^(\s*)([a-zA-Z0-9_]+):\s*\{", lines[j])
                if m and len(m.group(1)) < cur_indent:
                    parents.append(m.group(2))
                    cur_indent = len(m.group(1))
                if len(parents) >= 3:
                    break
            print(f"{f:6} line {i+1:5}: {l.strip():32} <= {' < '.join(reversed(parents))}")
```

期望只有 `tenantMember < role` 这一组（6 个文件各 1 行）发生预期变更，其余 `role` / `detailValues` 行保持原样。

## 2 影响面（三处 UI，改 i18n 即全部生效）

`tenantMember.role.viewer` 经 `frontend/src/composables/useRoleLabel.ts:22` 取值，一处改动同时生效于：

| 文件 | 位置 | 场景 |
| :-- | :-- | :-- |
| `frontend/src/components/UserMenu.vue` | 第 19 行 `user-tenant-meta-role`、第 67 行租户面板 | 侧栏左下角身份区 |
| `frontend/src/views/settings/TenantMembers.vue` | 第 23、237、343、435、679、1356 行 | 成员管理页角色列与下拉 |
| `frontend/src/components/MyInvitationsDialog.vue` | 第 37 行 | 邀请列表 |

## 3 验收

| # | 验收条 | 怎么验 |
| :-- | :-- | :-- |
| ① | `lisi@fengfan.local` 登录后侧栏头像旁显示「正式员工」，窄屏 `1280×720` 无折行 | `bsk` 真机截图 |
| ② | 成员管理页角色列与邀请列表同角色显示「正式员工」 | `bsk` 真机截图 |
| ③ | 共享空间权限说明、审计活动详情仍显示「只读」（或 `Read-only` / `読み取り専用` / `Viewer`），未被误改 | `git diff` + 页面核对 |
| ④ | 英文界面成员角色显示 `Employee`、日文显示 `正社員`；审计详情仍为 `Read-only` / `読み取り専用` | 切语言截图 / grep |
| ⑤ | 嵌入/分享相关文案里的「访客」保持「访客」 | grep `embed.*` / `brand.ts` / `zh-CN.ts` 嵌入键无改动 |
| ⑥ | `npm run check-i18n`（18/18）、`styleGuard`、`type-check`、`verify-enterprise.py` 全绿；`frontend/dist` 已全量同步 `web/` | 门禁 |

## 4 防坑注意

- **后端枚举不动**：后端 DB 与权限判断继续使用 `'viewer'`，**零后端改动、零数据库迁移**。
- **`styleGuard` 与布局**：俄文 `Штатный сотрудник` 与中文 `正式员工` 较长，务必实地在 `1280×720` 下检查侧栏左下角 `.user-tenant-meta` 溢出/换行表现。
- **不退回「访客」**：若任何测试/检查报词长变化，调整布局容器或样式，**不得退回「访客」**。

## 5 提交

- 提交信息：`fix(i18n): viewer 角色六语言统一改为「正式员工 / Employee / 正社員」（任务151/A77）`
- 登记位置：`docs/enterprise/需求追踪矩阵.md` — 任务 151 / A77；`docs/enterprise/specs/阶段4-模型治理与全链路统计/tasks.md` — 批次 5
