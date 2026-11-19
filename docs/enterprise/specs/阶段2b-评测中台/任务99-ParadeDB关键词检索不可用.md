# 任务99：ParadeDB 关键词检索不可用（既有缺陷，影响所有检索）

状态：待查　档位：C　来源：2026-11-19 真实环境跑评测时暴雷
优先级：**中高**——这不只影响评测，**所有问答的关键词检索都是坏的**

## 1 问题

每次检索都报：

```
ERROR: Unsupported query shape. Please report at
       https://github.com/paradedb/paradedb/issues/new/choose  (SQLSTATE XX000)

SELECT paradedb.score(id) as score, "id", "content", ... FROM "embeddings"
WHERE "knowledge_base_id" = $1
  AND content ||| $2                                    ← 这一行不支持
  AND ((is_enabled IS NULL OR is_enabled = $3))
  AND (NOT (knowledge_base_id IN ($4) AND ...))
ORDER BY "score" DESC LIMIT $5
```

`|||` 是 ParadeDB 的**匹配查询操作符**（match query）。当前 ParadeDB 版本不接受这个查询形状。

## 2 影响

- **关键词检索整条链路失效**，每题只有向量检索在工作
- 这不只是评测的问题——**用户实际提问时也一样**，只是没人注意到"答得不准"是因为少了关键词召回
- 含精确词的问题（"90 天"、"医院证明"、"二等座"）尤其吃亏：向量检索对精确数字/术语匹配弱

任务86 的验收自查表里记过这一条（"已知环境问题：ParadeDB 关键词检索 Unsupported query shape
（vector 检索可用）"），但**当时当成"环境问题"绕过去了，没有追根因**。

## 3 当前环境

| 项 | 值 |
|:--- |:--- |
| 镜像 | `paradedb/paradedb:v0.25.11-pg17` |
| 检索驱动 | `RETRIEVE_DRIVER=postgres` |
| 报错 SQLSTATE | `XX000`（内部错误） |

## 4 要查什么（按顺序）

### 4.1 先确认是不是版本不匹配

`|||` 操作符和 `paradedb.score()` 函数是 ParadeDB 的 pdb 扩展提供的。
可能的原因：
- pdb 扩展版本与镜像版本不一致
- 索引不是 `bm25` 类型（`|||` 要求对应字段建了 bm25 索引）

**查法**：
```sql
-- 1. 扩展版本
SELECT extname, extversion FROM pg_extension WHERE extname LIKE '%pdb%' OR extname LIKE '%parade%';

-- 2. embeddings 表的索引
SELECT indexname, indexdef FROM pg_indexes WHERE tablename = 'embeddings';

-- 3. 直接试一个最简单的 match 查询
SELECT id FROM embeddings WHERE content ||| '年假' LIMIT 1;
```

### 4.2 如果索引缺失

可能迁移没建 bm25 索引（或建成了普通 GIN/tsvector）。补建：
```sql
CREATE INDEX CONCURRENTLY embeddings_bm25_idx
  ON embeddings USING bm25 (id, content) WITH (key_field = 'id');
```

**注意**：ParadeDB 的 bm25 索引语法与普通索引不同，要按当前版本文档来。

### 4.3 如果版本不兼容

`v0.25.11-pg17` 可能需要升级，或代码里的查询写法要改（`|||` → `@@@` 或新的 match 语法）。

**先查 ParadeDB 官方 changelog 与当前版本的 match 查询语法**，不要凭记忆改。

## 5 验收

| # | 验收条 |
|:-- |:--- |
| ① | 跑一次检索，日志里**没有** `Unsupported query shape` |
| ② | 含精确词的题（密码 90 天、医院证明、二等座）能命中 |
| ③ | 重跑评测，通过数从 11/20 提升（与任务98 合起来应到 18-20/20） |
| ④ | 用户实际提一个含精确数字的问题，答案里能看到关键词召回的痕迹（citation 命中来源文档） |

## 6 风险

- **改索引可能很慢**：`embeddings` 表如果已有大量数据，建 bm25 索引要几分钟到几十分钟，期间检索变慢
- **不要在生产数据上直接试**：先在本机库验证，确认能解决再谈迁移脚本
- 如果根因是版本不兼容，升级 ParadeDB 是**基础设施变更**，要单独评估

## 7 为什么这条重要

评测暴露它，但**问题本身在检索层**。修好之后：
- 用户问答准确率会提升（尤其精确数字类）
- 评测通过率会提升
- 任务 98 的 5 题修完后，剩下那 3 题（密码/病假）也会跟着绿

**这是"评测中台"带来的第一个实际价值**：它把一个一直存在但没人发现的检索缺陷逼出来了。
