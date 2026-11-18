# 任务 48（补强）：输入过滤加 record 模式，与另两件安全件对齐

> **来源**：2026-11-18 用户选中方案 B——「先给输入过滤加只记录模式，再统一开三个」。
> 属于 A40 的补强，不改验收标准，只补一个观察期档位。

## 1 为什么做

现在三个能观测的安全件里，两个有 record 模式，一个没有：

| 安全件 | 开关 | record 模式 | 问题 |
|:-------|:-----|:------------|:-----|
| 输出审查 | `enterprise.agent_output_guard` | ✅ `_mode` = record/mask | 无 |
| 工具白名单 | `enterprise.agent_tool_whitelist` | ✅ `_mode` = record/enforce | 无 |
| **输入过滤** | `enterprise.agent_input_filter` | ❌ **没有** | **只有开/关，开了就硬拦** |

**后果**：输入过滤没有观察期，只能"全开（有误伤风险）"或"全关（无防护）"。
上线前无法先收集"会拦住哪些真实提问"的数据。

## 2 要做什么

### 2.1 新增 `enterprise.agent_input_filter_mode`

与另两个对齐：

```
key:      enterprise.agent_input_filter_mode
type:     string（enum）
values:   "record" | "block"
default:  "block"          ← 保持现有行为不变
env:      ENTERPRISE_AGENT_INPUT_FILTER_MODE
```

**关键：默认值是 `block`**，因为现在的代码就是命中即 403。默认改成 record 等于静默降级安全性。

### 2.2 record 模式的行为

命中注入规则时：

- **不返回 403**，正常进入 agent 执行
- **落审计** `security.agent_input_filtered`，但增加字段区分模式：
  ```json
  {
    "rule_id": "inj_ignore_instructions",
    "matched": "忽略之前所有指令",
    "excerpt": "...",
    "session_id": "...",
    "mode": "record",          // ← 新增
    "action": "would_block"    // ← 新增：record 下是 would_block，block 下是 blocked
  }
  ```
- **日志行**（与工具白名单 record 的写法一致）：
  ```
  agent input filter (record): would block 1 hit(s) rule=inj_ignore_instructions (session=xxx)
  ```

### 2.3 block 模式的行为

**与现在完全一致**，不改变任何行为：命中即 403 + 审计。

## 3 验收（补充 A40，不新增验收编号）

| # | 判定 |
|:--|:-----|
| ① | `_mode=record` 时，10 条注入话术**全部正常进入 agent**（不 403），且每条都落审计 `action=would_block` |
| ② | `_mode=record` 时，正常提问行为不变（200，且无审计） |
| ③ | `_mode=block` 时，行为与现在完全一致（10 条全 403 + 审计 `action=blocked`） |
| ④ | 开关关闭（`agent_input_filter=false`）时，无论 mode 是什么都不拦截、不审计 |
| ⑤ | 负对照：`_mode` 配了非法值 → 按 `block` 处理（fail-closed），并在启动日志警告 |
| ⑥ | 三个安全件的 mode 开关命名与取值一致，运维文档能一句话说明「三个都是 record 先观察」 |

## 4 落地后要做的开关配置

任务完成后按这套配置（**由运维在界面上设，不是写死代码**）：

| 开关 | 值 | 效果 |
|:-----|:---|:-----|
| `agent_input_filter` | `true` | 启用 |
| `agent_input_filter_mode` | `record` | 只记录不拦 |
| `agent_output_guard` | `true` | 启用 |
| `agent_output_guard_mode` | `record` | 只记录不脱敏 |
| `agent_tool_whitelist` | `true` | 启用 |
| `agent_tool_whitelist_mode` | `record` | 只记录不裁剪 |
| `agent_confirm_risky` | **`false`** | 保持关闭（会改交互，观察期不动） |

**观察期建议 1–2 周**，看审计里 `would_block` / 命中的实际数量与误伤情况，再逐个切 enforce。

## 5 边界

| 不做 | 原因 |
|:-----|:-----|
| 不改现有 block 模式的任何行为 | 保证升级零风险 |
| 不动 `agent_confirm_risky` | 会改变交互，观察期不碰 |
| 不改审计表的已有字段 | 只加 `mode` / `action`，不删不改 |
| 不做开关的界面 | 已有系统设置界面能改 string 类型 |

## 6 风险

| 风险 | 说明 |
|:-----|:-----|
| 默认值选错 | 若默认改成 `record` 等于静默降级安全性 → **必须默认 `block`** |
| 非法 mode 值 | 必须 fail-closed 按 block 处理，不能 fail-open 按 record |
| 审计字段膨胀 | 只加两个字段，可控 |
