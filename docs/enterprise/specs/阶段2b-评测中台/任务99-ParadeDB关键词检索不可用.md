# 任务99：ParadeDB 关键词检索不可用（根因已定位）

状态：✅ 完成（2026-11-19，实施记录见文末 §11）　档位：C　来源：2026-11-19 真实环境跑评测时暴雷，同日诊断出根因
优先级：**中高**——这不只影响评测，**所有问答的关键词检索都是坏的**

## 1 根因（已实测确认，不是推测）

**`paradedb.score()` 函数与 `NOT (...)` 反连接条件不能共存。**

| 组合 | 实测结果 |
|:--- |:--- |
| `content \|\|\| '年假'` | ✅ 返回 5 条 |
| `content \|\|\| '年假'` + `paradedb.score(id)` | ✅ 正常，score 有值 |
| `content \|\|\| '年假'` + `NOT (...)` 排除条件 | ✅ 返回 5 条（带警告"退化全表扫描"） |
| **`content \|\|\| '年假'` + `paradedb.score(id)` + `NOT (...)`** | ❌ **`Unsupported query shape`** |

**机制**：`paradedb.score()` 要求查询能走 bm25 索引扫描来取分数。一旦加上 `NOT (...)`
这种反连接谓词，ParadeDB 的查询规划器无法从 quals 里提取出搜索谓词
（日志原文：`Aggregate Scan not used: could not extract search query from quals`），
于是 `paradedb.score()` 无处取值，直接报 `Unsupported query shape`。

## 2 谁引入了 `NOT (...)`

`internal/application/repository/retriever/postgres/repository.go:290`：

```go
if exclusion := generatedQuestionExclusionClause(params.ExcludeGeneratedQuestionKBIDs); exclusion != nil {
    conds = append(conds, exclusion)   // → "NOT (knowledge_base_id IN (...) AND <generated_question_predicate>)"
}
```

只有当 `ExcludeGeneratedQuestionKBIDs` 非空时才加。这个值的来源：

```
knowledgebase_search.go:494  questionOffKBIDs ← 遍历 groupKBs，收集 QuestionGenerationDisabled(kb) 为真的库
knowledgebase_search.go:574  ExcludeGeneratedQuestionKBIDs: generatedQuestionKBIDs(docKeywordKBIDs, questionOffKBIDs)
repository.go:290            → 生成 NOT (...) 条件
```

**关键**：`knowledgebase_search.go:574` 这一行是**关键词检索**的参数，而
`knowledgebase_search.go:545` 那一行是**向量检索**的参数，两处都传了同一个排除条件。

所以只要**同组里有一个库关闭了"生成问题"功能**，关键词检索就会整条挂掉。

## 3 现场证据

评测跑批时每次检索都报：

```
ERROR [Postgres] Keywords retrieval failed: ERROR: Unsupported query shape (SQLSTATE XX000)
WARNING [kb_count=1 result_sets=1] knowledgebase_search_fanout.go:172 [retainPartialResults]
        retrieve returned partial results: ERROR: Unsupported query shape
```

`kb_count=1` 说明只有一个库也触发了——那个库恰好是 `QuestionGenerationDisabled` 的。

## 4 影响范围

| 影响 | 说明 |
|:--- |:--- |
| **所有问答的关键词召回** | 只要检索范围内有"生成问题"关闭的库，该组的关键词检索整条失败 |
| 只剩向量检索 | 含精确数字/术语的问题严重吃亏（"90 天"、"医院证明"、"二等座"） |
| 评测通过率 | 3 题因这个原因失败（密码 2 + 病假 1） |
| **不是评测的问题** | 用户实际提问同样受影响，只是一直没人发现"答不准"是因为少了关键词召回 |

## 5 修法（已实测，结论明确）

### 方案 A ❌ 失败（实测）

把 `NOT (...)` 改写成 `OR` 等价形态：

```sql
AND (knowledge_base_id <> 'x' OR NOT (source_type=0 AND ... AND substr(...)=...))
```

**实测：仍然报 `Unsupported query shape`。** 说明 ParadeDB 哪怕 `NOT` 只出现在 OR 的一个分支里，
也无法完成查询规划。

### 方案 B ✅ 成功（实测，推荐）

用 CTE 先算分，外层再过滤：

```sql
WITH scored AS (
  SELECT id, knowledge_base_id, source_type, chunk_id, source_id, paradedb.score(id) AS s
  FROM embeddings
  WHERE content ||| ?
  -- 其余正向条件（kb IN、is_enabled 等）放这里
  LIMIT ?
)
SELECT * FROM scored
WHERE NOT (knowledge_base_id IN (?, ...) AND <generated_question_predicate>)
ORDER BY s DESC
LIMIT ?;
```

**实测结果**：
- 返回 5 条、无报错
- 分数正常（4.99 / 4.59 / 4.23，与不带 NOT 时一致）

**必须注意的副作用**：CTE 里的 `LIMIT` 在**过滤前**生效。原实现是"取 TopK 条"
（已经过滤），改成 CTE 后必须**放大内层 LIMIT**（建议 `TopK × 3` 或更多），
否则被过滤掉的行会白占配额，实际召回变少。

**验证方式**：跑评测，对比通过率是否恢复到预期（配合任务98 修完，应到 18-20/20）。

### 方案 C：放弃 paradedb.score，改用其他排序

如果 CTE 方案在真实场景下有问题（比如内层 LIMIT 放大后性能下降），
退化方案是去掉 `paradedb.score()`，改用 `ts_rank` 或按 id 排序。

**代价**：损失相关性排序质量。要先问清楚能不能接受——关键词精度下降会直接影响答案质量。

## 6 为什么三种方案里只有 B 行

关键实测数据：

| 查询形态 | 结果 |
|:--- |:--- |
| `content \|\|\| ?` | ✅ 5 条 |
| `content \|\|\| ?` + `paradedb.score()` | ✅ 分数正常 |
| `content \|\|\| ?` + 四条件 AND（不带 NOT） | ✅ 0 条但不报错 |
| `content \|\|\| ?` + `NOT (四条件 AND)` | ✅ 5 条（退化全表扫，有警告） |
| `content \|\|\| ?` + `paradedb.score()` + `NOT (四条件 AND)` | ❌ **Unsupported** |
| 上面 OR 改写 + `paradedb.score()` | ❌ **Unsupported** |
| **CTE 分层 + `paradedb.score()`** | ✅ **分数正常** |

**规律**：`paradedb.score()` 要求整个查询能走 bm25 索引扫描取分。
`NOT (...)` 会打断这个提取（日志原文 `could not extract search query from quals`），
导致分数无处可取，直接拒绝。**唯一出路是把"算分"和"过滤"分成两层。**

## 7 动手前必须先做的验证

**不要直接改代码。** 先在 psql 里把这些形态都试一遍，确认哪个能跑通且结果正确：

```sql
-- 形态1：改写成 OR（已实测失败，不用试了）
-- 形态2：CTE 分层（已实测成功）
WITH scored AS (
  SELECT id, knowledge_base_id, source_type, chunk_id, source_id, paradedb.score(id) AS s
  FROM embeddings WHERE content ||| '年假' LIMIT 30
)
SELECT id, s FROM scored
WHERE NOT (knowledge_base_id IN ('x') AND source_type=0 AND chunk_id <> ''
           AND source_id <> chunk_id AND substr(source_id,1,length(chunk_id)+1)=chunk_id||'-')
ORDER BY s DESC LIMIT 3;
```

**判定标准**：返回结果 + 不报错 + 分数不为 NULL。

## 8 验收

| # | 验收条 |
|:-- |:--- |
| ① | 跑一次评测，日志里**没有** `Unsupported query shape` |
| ② | 含精确词的题能命中（密码 90 天、医院证明、二等座） |
| ③ | 关键词检索的排序分数不为 NULL |
| ④ | 用户实际提一个含精确数字的问题，citation 能命中来源文档 |
| ⑤ | **负对照**：构造一个"生成问题开启"的库，确认排除逻辑仍然生效（生成的问句不出现在结果里） |
| ⑥ | **召回量不退化**：同一个查询，改前改后返回条数接近（验证内层 LIMIT 放得够大） |

## 9 风险

- **改检索 SQL 是高危动作**：影响所有问答。改完必须跑评测 + 人工抽查几道题
- **内层 LIMIT 放大有性能代价**：放大 3 倍意味着 bm25 扫更多行。要在真实数据量下测一次耗时
- **不要在生产库上试**：本机库验证通过后再谈
- 如果内层 LIMIT 放大后性能不可接受，要回头考虑方案 C

## 10 备注

**这条是评测中台带来的第一个实际价值**：任务 86 把它记成"已知环境问题（vector 检索可用）"
就绕过去了，一直没追根因。评测跑批把每次都报的 ERROR 摆到台面上，才追出真凶是
`paradedb.score()` + `NOT` 的冲突，而且**已经找到可用的修法**。

## 11 实施记录（2026-11-19）

### 11.1 改动

`internal/application/repository/retriever/postgres/repository.go`：

- `KeywordsRetrieve` 加分支：**无排除时保持原单层查询（零改动零开销）**；
  有排除时走 `buildKeywordsCTEQuery`（新增独立函数）生成的两段式 CTE。
- `buildKeywordsCTEQuery` 复用上游 `generatedQuestionExclusionClause` 的产物
  （类型断言取 `clause.Expr`）嵌入外层 WHERE——排除语义单点定义，上游函数零改动。
- 内层 LIMIT：**TopK×10，上限 2000；TopK 超上限时「至少 TopK」优先**
  （内层小于 TopK 会让外层永远拿不满——正是本任务要防的静默退化）。
- SQLite 版**不改**：FTS5 的 `bm25()` 无 ParadeDB 规划器限制，实测确认。

### 11.2 对交付单建议的一处修正

交付单/spec 建议内层 LIMIT 取 **TopK×3**。实测（单库 61 行中 44 行是生成问句，
72% 噪声比）用「全量算分后过滤」为基准对比：

| 内层 LIMIT | Top5 与基准重合 |
|---|---|
| ×3（15） | 4/5，混入错误行、漏掉正解 |
| **×6（30）** | **5/5 完全一致** |

故实现取 ×10 留余量。**×3 在高噪声比库上会让召回悄悄退化——正是本任务警告的那种不可见回归。**

### 11.3 六条验收（pg_search 0.25.x / PostgreSQL 17，真实演练库）

| # | 验收条 | 结果 |
|---|---|---|
| ① | 日志无 `Unsupported query shape` | ✅ 改前一次评测 **108 次**报错 → 改后 **0 次** |
| ② | 精确词题命中 | ✅ 密码 90 天 / 医院证明 / 数据外发三题改前 FAIL → 改后 PASS（评测 11/20 → 15/20）；「二等座」题属任务 98 数据问题，导入后见任务 98 记录 |
| ③ | score 非 NULL | ✅ 日志实测 score=21.85 / 21.08 / 1.89，排序正常 |
| ④ | 真实提问 citation 命中来源 | ✅ 「系统密码多久必须更换一次？」Top1 = 信息安全守则「每 90 天必须更换一次」条款 |
| ⑤ | 排除逻辑仍生效（负对照） | ✅ 两层对照：psql 无排除时构造的生成问句行 Top1 可见（score 14.99）；API（该库生成问题关闭）检索同一问句 **零泄漏**，返回的 4 条全是真实内容 |
| ⑥ | 召回不退化 | ✅ 三层证据，见 11.4 |

### 11.4 验收⑥ 召回不退化（三层证据）

1. **SQL 级**：CTE（内层 ×10）取得的 Top5 与「全量算分后过滤」的基准**完全一致**
   （18,13,25,11,16），×3 时只有 4/5。
2. **调用级**：一次评测 80 次关键词检索，改前 44 成功 / **36 次报错零召回**；
   改后 **80 次全部成功**。
3. **耗时级**（5 万行体量，EXPLAIN ANALYZE）：

| 形态 | 耗时 |
|---|---|
| 原形态（无排除单层，对照） | 3.8 ~ 4.0 ms |
| **CTE 内层=500（实际使用 TopK50×10）** | **3.8 ms** |
| CTE 内层=2000（上限） | 7.3 ms |

实际使用形态与原形态**耗时持平**。顶到上限也只有 7.3 ms，远低于任何超时预算。
评测整轮墙钟：改前 ~9.1 s → 改后 ~3.9 s（改前要等 36 次报错传播 + fanout 降级）。

**诚实注记**：耗时基准的 5 万行是合成数据（`perf-test-kb`，source_id=`perf-*`，可按此清理），
单库最大真实库为 61 行。百万行级未测——但内层 LIMIT 是 bm25 索引扫描的 top-N 堆排序，
耗时随 N 近似对数增长，5 万行下 2000 行扫描仅 +3.5 ms，放大风险有限。

### 11.5 测试

`keywords_cte_test.go`（新增）4 用例：SQL 形态（NOT 只在外层）、占位符与 args
严格一一对应、内层 LIMIT 边界（×10 / 上限 / 至少 TopK）、无排除时不构造 CTE。
`internal/application/repository/retriever/...` 全部 11 个包测试通过。

### 11.6 演练库遗留物（可清理）

- `perf-test-kb`（5 万行合成数据，source_id = `perf-*`）：保留供后续耗时复测，
  不在任何活跃检索范围内（knowledge_bases 表无此库）。
