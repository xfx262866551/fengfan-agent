# 交付单：viewer 角色中文显示改「访客」为「正式员工」（任务 151）

> 用户 2026-11-23 指出：员工账号 `lisi@fengfan.local` 在侧栏显示「访客」，容易被误解为外部人员或账号异常。
>
> 复核者已核清影响面，开发照做即可。

## 0 问题

`viewer` 是系统内置的只读员工角色。当前中文显示为「**访客**」，但该角色实际是**本公司正式员工，只是无管理权限**。

在中企业语境里「访客」= 外部人员 / 非员工 / 临时访问，员工看到会以为账号异常或权限配置错了。

## 1 精确改动位置（已核，只有一处）

**只改 `add.role.viewer`**，即各语言包中的**行 780 附近**：

| 文件 | 当前值（行 780） | 改为 |
|:--|:--|:--|
| `frontend/src/i18n/locales/zh-CN.ts` | `viewer: '访客'` | `viewer: '正式员工'` |
| `frontend/src/i18n/locales/zh-TW.ts` | `viewer: '訪客'` | `viewer: '正式員工'` |
| `frontend/src/i18n/locales/ko-KR.ts` | `viewer: '뷰어'` | `viewer: '정식 직원'` |
| `frontend/src/i18n/locales/ru-RU.ts` | `viewer: 'Наблюдатель'` | `viewer: 'Штатный сотрудник'` |
| `frontend/src/i18n/locales/en-US.ts` | `viewer: 'Read-only'` | **不改**（语义已准确） |
| `frontend/src/i18n/locales/ja-JP.ts` | `viewer: '読み取り専用'` | **不改**（语义已准确） |

### 绝对不要动的位置

各语言包里还有**另外两处** `viewer` 定义，它们已经是「只读」语义，正确：

| 位置 | 值 | 用途 |
|:--|:--|:--|
| `detail.role.viewer`（约 3590 行） | `'只读'` / `'唯讀'` / `'읽기 전용'` | 权限详情说明 |
| `activity.detailValues.viewer`（约 6351 行） | `'只读'` / `'唯讀'` / `'읽기 전용'` | 审计活动详情 |

**改动前后用 grep 确认只动了 `add.role` 那一处**：

```bash
python - <<'PY'
import re
for f in ['zh-CN','zh-TW','ko-KR','ru-RU']:
    p=f'frontend/src/i18n/locales/{f}.ts'
    lines=open(p,encoding='utf-8').read().split('\n')
    for i,l in enumerate(lines):
        if re.match(r"^\s+viewer:\s*'", l):
            parent=[]
            for j in range(i,-1,-1):
                m=re.match(r"^(\s{2,8})([a-zA-Z_]+):\s*\{", lines[j])
                if m: parent.append(m.group(2))
                if len(parent)>=2: break
            print(f"{f:6} line {i+1:5}: {l.strip():28} <= {' < '.join(reversed(parent))}")
PY
```

期望输出（只有行 780 那条变了）：
```
zh-CN  line   780: viewer: '正式员工'          <= add < role      ← 改
zh-CN  line  3590: viewer: '只读'             <= detail < role   ← 不动
zh-CN  line  6351: viewer: '只读',            <= activity < detailValues ← 不动
```

## 2 影响面（三处 UI，改一处全变）

`tenantMember.role.viewer` 被以下位置消费，**改 i18n 即全部生效**：

| 文件 | 位置 | 场景 |
|:--|:--|:--|
| `frontend/src/components/UserMenu.vue` | 第 19 行 `user-tenant-meta-role`、第 67 行租户面板 | 侧栏头像旁（用户看到的地方） |
| `frontend/src/views/settings/TenantMembers.vue` | 第 23、237 行 | 成员管理页角色列 |
| `frontend/src/components/MyInvitationsDialog.vue` | 第 37 行 | 邀请列表 |

取值路径：`useRoleLabel.ts:22` 的 `tenantMember.role.${role}`。

## 3 不要混淆的地方

`embed.ts`、`brand.ts`、`zh-CN.ts:1857/3041` 里的「访客」指的是**嵌入到外部网页、通过分享链接进入聊天窗口的外部访问者**，那个「访客」是**正确**的，不能改成「正式员工」。

## 4 验收

| # | 验收条 | 怎么验 |
|:--|:--|:--|
| ① | `lisi@fengfan.local` 登录后侧栏头像旁显示「正式员工」 | `bsk` 真机截图 |
| ② | 成员管理页角色列同账号显示「正式员工」 | `bsk` 真机截图 |
| ③ | 权限详情页、审计活动详情仍显示「只读」（未被误改） | 截图或 grep |
| ④ | 英文界面仍为 `Read-only`、日文仍为 `読み取り専用`（未被误改） | 切语言截图 |
| ⑤ | 嵌入/分享相关文案里的「访客」保持「访客」 | grep `embed.ts`/`brand.ts` 无改动 |
| ⑥ | `check-i18n` 18/18 通过；`verify-enterprise.py` 全绿 | 门禁 |

## 5 特别注意

- **`check-i18n` 的死键审计可能对四个语言的值变更有感知**：若它只校验键名一致性（不校验值内容），则不会失败；若失败，按它的报错调整，**不要为了过门禁而回退改法**。
- **`styleGuard` 对文字长度敏感**：改成「正式员工」（4 字）比「访客」（2 字）长，注意侧栏 `user-tenant-meta-role` 是否有 `nowrap`/`text-overflow`。若窄侧栏换行，加 `white-space: nowrap` 或改用更短的同义词（如「员工」），但**不得回退到「访客」**。
- 这是纯文案改动，**无后端、无数据库变更，回滚只需 revert 一个提交**。

## 6 提交

提交信息：`fix(i18n): viewer 角色中文显示改为「正式员工」（任务151/A77）`

登记位置（复核者已预留）：
- `docs/enterprise/需求追踪矩阵.md` — 任务 151 / A77
- `docs/enterprise/specs/阶段4-模型治理与全链路统计/tasks.md` — 批次 5
