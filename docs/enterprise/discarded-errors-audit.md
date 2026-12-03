# 静默错误（`_ = err` / 未检返回值）专项审查台账（#21）

> 审查范围：`internal/handler/` 与 `internal/application/service/`（非测试文件），结合里程碑 4 实改落地。

## 1. 分类规则

| 类别 | 判定标准 | 处置策略 |
| :--- | :--- | :--- |
| **A 类 · 必须修复（本轮已补告警）** | DB 写库、状态翻转、挂起记录清理、预算/告警读取、关键流存储查询的错误被静默吞掉 | 改为捕获 `err` 并以 `logger.Warnf` 记录上下文 ID 与错误原因 |
| **B 类 · 安全忽略（保留现状）** | `c.Error(...)`、`logger.Sync()`、`resp.Body.Close()`、`io.Copy(io.Discard, ...)`、内存 `EventBus.Emit`、`mac.Write`、`strconv.ParseUint` 展示兜底 | 保持现状，不引入冗余噪声日志 |
| **C 类 · 非关键异步旁路（后续随迭代观察）** | SSE 心跳写回、统计埋点、缓存预热失败等 | 维持 fail-open 原则，按需在业务迭代中补指标 |

## 2. 本轮已修复的高价值点位（里程碑 4 提交 `9f2248a70`）

| 文件 | 点位 | 原问题 | 修复方式 |
| :--- | :--- | :--- | :--- |
| `internal/application/service/knowledge_create.go` | `L933` | 手工文档入队失败后 `s.repo.UpdateKnowledge` 返回错误完全未检查 | 捕获 `updErr` 并 `logger.Warnf` 记录 `knowledge.ID` |
| `internal/application/service/knowledge_process.go` | `L1699` | 缺摘要模型时 `_ = s.repo.UpdateKnowledgeColumn(..., SummaryStatusFailed)` 静默丢错 | 改为记录 `logger.Warnf` |
| `internal/application/service/knowledge_summary_refresh.go` | `L96, L132` | 摘要刷新标失败/标待处理两次 `_ = repo.UpdateKnowledgeColumn` 静默丢错 | 统一记录 `logger.Warnf` |
| `internal/application/service/budget_quota_service.go` | `L1636, L1695` | 预算列表 `getMonthlyUsageCached` 与 `ListAlertEvents` 静默吞错导致用量显示 0 难排查 | 捕获并记录 `logger.Warnf` |
| `internal/application/service/automation_runner.go` | `L164, L302, L332` | 自动化暂停写库、`GetLiveRun` 判忙、恢复后删挂起记录静默丢错 | 捕获并记录 `logger.Warnf`（`GetLiveRun` 出错不误判忙碌） |
| `internal/application/service/automation.go` | `L890, L895, L897` | 审批关闭时读挂起记录、关闭 run、删挂起记录均静默丢错 | 分别捕获并记录 `logger.Warnf` |

## 3. 安全保留项说明

- `internal/handler/*` 中大量 `_ = c.Error(...)` 属于 Gin 错误链路标准惯用法（`c.Error` 返回 `*gin.Error` 指针而非可失败操作），保留不改；
- `internal/application/service/automation_runner.go` 中的 `_ = bus.Emit(...)` 与 `internal/application/service/embed_webhook.go` 中的 `_, _ = mac.Write(raw)` / `_, _ = io.Copy(io.Discard, resp.Body)` 属安全忽略项，保留不改。
