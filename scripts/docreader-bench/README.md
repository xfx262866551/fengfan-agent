# 政企复杂中文文档解析压测基准集（Task 206 / A112）

本目录提供面向国内政企客户 POC 场景的可复现 **27 份复杂中文文档样本生成器**与**四维量化评测管线**，直击三大高频解析痛点：

1. **跨页合并单元格表格（9 份：4 DOCX + 5 PDF）**
   - 覆盖双层横向合并表头（`gridSpan`）、首列纵向合并分类（`vMerge`）、窄列中文长词折行、单元格内管道符 `|`、千分位/百分比及无重复表头跨页续表。
2. **红章叠字 / 斜向保密水印 / 扫描倾斜与混合版式 PDF（9 份：6 全扫描 + 3 原生+扫描混排）**
   - 覆盖半透明红色圆形公章（直接叠压在合同金额、文号、签发日期上）、斜向半透明受控水印、`1.4°–2.4°` 扫描倾斜及「第 1 页原生文本 + 第 2 页无文本层盖章批复单」混合 PDF。
3. **五级嵌套中文规章制度（9 份：5 PDF + 4 DOCX）**
   - 覆盖「章 → 节 → 条 → （一） → 1.」五级公文体系、超长条款跨块切分父级面包屑继承、防章标题孤立尾行及页码/`bbox` 原位引用高亮定位。

## 一键复现命令（基于 `docreader` 运行环境）

```bash
# 1. 生成 27 份真实二进制 PDF / DOCX 与 manifest.json 真值表
PYTHONPATH=/app /app/.venv/bin/python scripts/docreader-bench/generate_corpus.py --out-dir /tmp/cn-bench-corpus

# 2. 执行四维量化评测并输出 JSON 报告
PYTHONPATH=/app /app/.venv/bin/python scripts/docreader-bench/evaluate_corpus.py \
  --corpus-dir /tmp/cn-bench-corpus \
  --report-out docs/enterprise/eval/docreader_complex_cn_benchmark_report.json
```

## 调优前后四维量化对比摘要（27 份样本 / 28 处跨页与印章引用探针）

| 评测维度 | 调优前基线 (`v1.0.0`) | 调优后 (`Task 206`) | 绝对提升 |
| :-- | --: | --: | --: |
| 跨页合并表格结构还原率 (`table_structure_fidelity_pct`) | `37.01%` | **`87.11%`** | `+50.10%` |
| 红章/水印/混排扫描关键字段召回率 (`stamped_ocr_keyword_recall_pct`) | `8.33%` | **`100.00%`** | `+91.67%` |
| 五级嵌套制度切分与面包屑挂载率 (`nested_policy_clause_breadcrumb_pct`) | `54.45%` | **`85.19%`** | `+30.74%` |
| 引用溯源页码准确率 (`citation_page_accuracy_pct`) | `60.71%` (17/28) | **`100.00%`** (28/28) | `+39.29%` |
| 引用原位高亮框覆盖率 (`citation_bbox_coverage_pct`) | `64.29%` (18/28) | **`100.00%`** (28/28) | `+35.71%` |
| **四维综合得分 (`overall_score_pct`)** | **`40.48%`** | **`93.07%`** | **`+52.59%`** |
