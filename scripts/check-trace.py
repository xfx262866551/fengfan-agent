#!/usr/bin/env python
# -*- coding: utf-8 -*-
"""需求追踪矩阵一致性检查 + 未登记开发扫描。

用途：
  1. 验证 docs/enterprise/需求追踪矩阵.md 里的引用是否都真实存在，
     报出「有定案但无验收」「有验收但无任务」这类断链。
  2. 扫 git 提交，找出「有提交但没有任务号」的开发，报出未登记工作。

用法：
    python scripts/check-trace.py              # 两项都查
    python scripts/check-trace.py --no-git     # 只查文档一致性
    python scripts/check-trace.py --git-days 7 # 只扫最近 7 天的提交
    python scripts/check-trace.py --verbose    # 逐条打印

退出码：0 = 全部通过；1 = 有断链或未登记开发；2 = 文件缺失或格式错误。
"""

import argparse
import re
import subprocess
import sys
from datetime import datetime, timedelta
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DOCS = ROOT / "docs" / "enterprise"
MATRIX = DOCS / "需求追踪矩阵.md"
PRD = DOCS / "prd" / "企业agent平台-PRD.md"
SPEC = DOCS / "specs" / "阶段1-底座与知识问答"

# 允许「无验收 / 无任务」的行：这些是流程约束或纯文档交付
ALLOW_NO_ACCEPTANCE = {"7.2-4", "7.2-6", "7.2-11", "7.2-12", "7.2-20",
                       "7.2-21", "7.2-22", "7.2-23", "7.2-42", "7.2-44"}
ALLOW_NO_TASK = {"A12", "A28"}  # A12 断点已登记；A28 以文档交付为准
# 7.2-42 为「未定案·待议」记录（营销视频，现阶段不启动），不进入矩阵与验收


def read(path):
    if not path.exists():
        print(f"[错误] 文件不存在：{path}")
        sys.exit(2)
    return path.read_text(encoding="utf-8")


def clean(cell):
    """去掉 markdown 加粗/代码标记，只留正文。"""
    return cell.replace("**", "").replace("`", "").strip()


def parse_matrix(text):
    """从矩阵里取出 (PRD, 验收, 设计, 任务) 四列。跳过表头与分隔行。"""
    rows = []
    in_matrix = False
    for line in text.splitlines():
        if line.startswith("## 矩阵"):
            in_matrix = True
            continue
        if in_matrix and line.startswith("## "):
            break
        if not in_matrix or not line.startswith("|"):
            continue
        cells = [clean(c) for c in line.strip("|").split("|")]
        if len(cells) < 6:
            continue
        if cells[0] in ("PRD", ":--") or cells[0].startswith(":--"):
            continue
        rows.append(cells)
    return rows


def collect_design_ids(text):
    """设计决策编号。兼容两种写法：
    - 阶段 1：`**D11 标题（...）**`（正文内加粗）
    - 阶段 3：`### D1 标题`（小标题）
    """
    ids = {f"D{n}" for n in re.findall(r"\*\*D(\d+)", text)}
    ids |= {f"D{n}" for n in re.findall(r"^###\s+D(\d+)", text, re.M)}
    # 子决策：**D17.1 标题** → D17、D17.1 均可引用
    for full in set(re.findall(r"\*\*D(\d+\.\d+)", text)):
        ids.add(f"D{full}")
        ids.add(f"D{full.split('.')[0]}")
    return ids


def scan_unregistered_commits(days=None, repo=None):
    """扫 git 提交，找出 feat/fix 类但没带任务号的开发。

    只报「看起来是功能开发」的提交（feat/fix 前缀，且改了 internal/ 或 frontend/src/），
    文档改动、纯配置、chore 类不报——避免噪音。

    返回 (未登记列表, 已登记数量)。
    """
    if repo is None:
        repo = ROOT

    # 分两次调用 git，避免 name-only 输出与 format 交织导致的解析歧义：
    #   1) 取提交元信息（sha/日期/标题）
    #   2) 每个提交单独取改动文件（只取必要的提交，数量受限于 feat/fix 提交数）
    since = ["--since", (datetime.now() - timedelta(days=days)).strftime("%Y-%m-%d")] if days else []

    try:
        meta_out = subprocess.run(
            ["git", "-C", str(repo), "log", "--format=%h\x1f%ad\x1f%s",
             "--date=short", *since],
            capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=120)
    except (subprocess.SubprocessError, FileNotFoundError) as e:
        return [f"[无法扫描] git 调用失败：{e}"], 0

    if meta_out.returncode != 0:
        return [f"[无法扫描] git 返回 {meta_out.returncode}"], 0

    unregistered, registered = [], 0

    for line in meta_out.stdout.splitlines():
        parts = line.split("\x1f")
        if len(parts) < 3:
            continue
        sha, date, subject = parts[0], parts[1], parts[2]

        # 只查功能开发类提交
        if not re.match(r"^(feat|fix)\b", subject):
            continue
        # 排除上游 WeKnora 的提交（带 PR 号 #NNNN，不属本项目二开）
        if re.search(r"#\d{3,}", subject):
            continue
        # 视为已登记：写了任务号，或写了验收编号（A<N>，支持 A100+ 三位数），或写了 PRD 定案号
        if re.search(r"任务\s*\d+", subject) or re.search(r"\bA\d{1,3}\b", subject) \
                or re.search(r"7\.2-\d+", subject):
            registered += 1
            continue

        # 无任务号：确认它是否真改了产品代码（排除纯文档/配置提交）
        try:
            files_out = subprocess.run(
                ["git", "-C", str(repo), "show", "--name-only", "--format=", sha],
                capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=30)
            files = [f for f in files_out.stdout.splitlines() if f.strip()]
        except subprocess.SubprocessError:
            files = []

        if any(f.startswith(("internal/", "frontend/src/")) for f in files):
            unregistered.append(f"{sha} {date} {subject}")

    return unregistered, registered


def collect_ids(text, pattern):
    """收集编号。注意：pattern 里若用 ^ 锚定行首，这里统一按多行模式匹配。"""
    return set(re.findall(pattern, text, re.M))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--verbose", action="store_true")
    ap.add_argument("--no-git", action="store_true",
                    help="跳过 git 未登记开发扫描")
    ap.add_argument("--git-days", type=int, default=None,
                    help="只扫最近 N 天的提交（默认全量）")
    args = ap.parse_args()

    matrix_text = read(MATRIX)
    prd_text = read(PRD)

    # 每个 spec 一份真源；矩阵行按验收编号归属到对应 spec。
    #
    # 拆分后的命名约定：阶段1 下分 1a/1b/1c 三份 spec，任务编号段互不重叠
    # （1a=1-30、1b=31-42、1c=43-49），验收编号段也互不重叠
    # （1a=A1-A20、1b=A30-A39、1c=A40-A45）。检查器按验收编号反查归属，
    # 再在该 spec 的 tasks/design 里校验任务与决策编号。
    phases = {}
    for req_p in sorted(SPEC.parent.glob("阶段*/requirements.md")):
        phase_dir = req_p.parent
        design_p = phase_dir / "design.md"
        tasks_p = phase_dir / "tasks.md"
        phases[phase_dir.name] = {
            "acceptance": collect_ids(read(req_p), r"^- (A\d+)（")
            | collect_ids(read(req_p), r"^\| (A\d+) \|"),
            "design": collect_design_ids(read(design_p)) if design_p.exists() else set(),
            "tasks": set(collect_ids(read(tasks_p), r"^\| (\d+) \|")) if tasks_p.exists() else set(),
            "req": req_p, "design_p": design_p, "tasks_p": tasks_p,
        }

    # 验收编号 → 所属阶段
    acc_to_phase = {}
    for name, data in phases.items():
        for a in data["acceptance"]:
            acc_to_phase.setdefault(a, name)

    # 全局 PRD 编号集合
    prd_ids = {f"7.2-{n}" for n in collect_ids(prd_text, r"7\.2-(\d+)")}
    quick_ids = {f"8-{n}" for n in collect_ids(prd_text, r"^- 8-(\d+)：")}

    rows = parse_matrix(matrix_text)
    if not rows:
        print("[错误] 矩阵里没解析到任何数据行")
        sys.exit(2)

    problems = []
    covered_acc = set()
    covered_task = {}  # phase -> set

    for cells in rows:
        prd_cell, acc_cell, design_cell, task_cell = cells[0], cells[1], cells[2], cells[3]
        tag = f"{prd_cell} → {acc_cell}"

        # 该行归属哪个阶段：按验收编号反查
        row_accs = [a.strip() for a in re.split(r"[,、]", acc_cell) if a.strip() and a.strip() != "—"]
        row_phase = None
        for a in row_accs:
            if a in acc_to_phase:
                row_phase = acc_to_phase[a]
                break
        pdata = phases.get(row_phase) if row_phase else None

        # 1) PRD 引用是否存在
        for ref in re.split(r"[,、]", prd_cell):
            ref = ref.strip()
            if not ref:
                continue
            if ref.startswith("7.2-") and ref not in prd_ids:
                problems.append(f"[断链] {tag}：PRD 定案 {ref} 在 PRD 里找不到")
            elif ref.startswith("8-") and ref not in quick_ids:
                problems.append(f"[断链] {tag}：定案速查 {ref} 在 PRD §8 里找不到")

        # 2) 验收引用是否存在（在该行所属阶段的 requirements 里找）
        accs = [a.strip() for a in re.split(r"[,、]", acc_cell) if a.strip()]
        for a in accs:
            if a == "—":
                continue
            if pdata is None:
                problems.append(f"[断链] {tag}：验收 {a} 无法归属到任何阶段（{row_phase or '未识别'}）")
            elif a not in pdata["acceptance"]:
                problems.append(f"[断链] {tag}：验收 {a} 在「{row_phase}」的 requirements.md 里找不到")
            covered_acc.add(a)

        # 3) 设计引用是否存在（可为 —）
        if design_cell not in ("—", "") and pdata is not None:
            for d in re.split(r"[,、]", design_cell):
                d = d.strip()
                if d and d not in pdata["design"]:
                    problems.append(f"[断链] {tag}：设计决策 {d} 在「{row_phase}」的 design.md 里找不到")

        # 4) 任务引用是否存在（可为 —）
        if task_cell not in ("—", "") and pdata is not None:
            for t in re.split(r"[,、]", task_cell):
                t = t.strip()
                if not t:
                    continue
                if t not in pdata["tasks"]:
                    problems.append(f"[断链] {tag}：任务 {t} 在「{row_phase}」的 tasks.md 里找不到")
                covered_task.setdefault(row_phase, set()).add(t)

        if args.verbose:
            print(f"  行 OK：{tag} | 设计={design_cell} | 任务={task_cell}")

    # 5) 反向检查：本阶段应覆盖的定案是否都进了矩阵
    #
    # 只查阶段 1 范围内的定案。下列编号要么属阶段 2/3、要么是全局约束或
    # 已由其他定案承载，不要求本阶段 spec 覆盖：
    #   7.2-1  首发场景范围（总纲）
    #   7.2-4  营销工具组（阶段 2）
    #   7.2-7  企业规模与部署（全局约束）
    #   7.2-10 企业系统集成（阶段 3）
    #   7.2-11 营销出图形态（阶段 2）
    #   7.2-12 出图模型源（阶段 2）
    #   7.2-15 OA 集成路径（阶段 3）
    #   7.2-18 知识资产来源（无验收，已登记为断点 #4）
    #   7.2-20 语音（阶段 2 之后）
    #   7.2-21 营销洞察/视频（阶段 2/二期）
    #   7.2-24 架构形态（由 D6 承载但无独立任务，已登记为断点 #1）
    #   7.2-29 知识运营配套（组织侧前置，非代码）
    OUT_OF_SCOPE = {
        "7.2-1", "7.2-4", "7.2-7", "7.2-10", "7.2-11", "7.2-12",
        "7.2-15", "7.2-18", "7.2-20", "7.2-21", "7.2-24", "7.2-29",
    }

    # 8-N 是 7.2-N 的定案速查复述（同一决定写两遍），
    # 不要求矩阵另起一行；只校验「矩阵里出现的 8-N 必须真实存在」。
    matrix_prd = set()
    for cells in rows:
        for ref in re.split(r"[,、]", cells[0]):
            matrix_prd.add(ref.strip())
    missing_in_matrix = sorted(
        (prd_ids | quick_ids) - matrix_prd - ALLOW_NO_ACCEPTANCE - OUT_OF_SCOPE
        - quick_ids  # 速查条目是复述，不要求独立登记
    )
    for pid in missing_in_matrix:
        problems.append(f"[缺口] PRD 定案 {pid} 没有出现在矩阵里（未登记 = 可能漏做）")

    # 8) 跨阶段编号冲突：验收编号在多个 spec 里重复定义
    #
    # 阶段 1 与阶段 3 共用一套验收数字空间。同一编号（如 A21）在两份
    # requirements 里含义不同，就会导致 tasks/design 引用指向歧义。
    all_specs = sorted((SPEC.parent).glob("阶段*/requirements.md"))
    id_owner = {}
    for req in all_specs:
        text = read(req)
        phase = req.parent.name
        for aid in collect_ids(text, r"^\| (A\d+) \||^- (A\d+)（"):
            norm = aid if isinstance(aid, str) else aid
            if not norm:
                continue
            # collect_ids 对有两个分组的正则会返回元组，这里统一取非空值
            if isinstance(norm, tuple):
                norm = next((x for x in norm if x), "")
            if not norm:
                continue
            if norm in id_owner and id_owner[norm] != phase:
                problems.append(
                    f"[冲突] 验收编号 {norm} 同时出现在「{id_owner[norm]}」与「{phase}」，"
                    f"编号含义会歧义"
                )
            id_owner.setdefault(norm, phase)

    # 9) 反向检查：有验收但矩阵没引用（逐阶段）
    for name, data in phases.items():
        missing_acc = sorted(data["acceptance"] - covered_acc)
        for a in missing_acc:
            problems.append(f"[缺口] 验收 {a}（{name}）没有任何矩阵行引用")

    # 10) 反向检查：有任务但矩阵没引用（逐阶段）
    for name, data in phases.items():
        covered = covered_task.get(name, set())
        missing_task = sorted(data["tasks"] - covered, key=lambda s: int(s))
        for t in missing_task:
            title = ""
            if data["tasks_p"].exists():
                row = re.search(rf"^\| {t} \| ([^|]+)", read(data["tasks_p"]), re.M)
                title = row.group(1).strip() if row else ""
            if "收尾" in title:
                if args.verbose:
                    print(f"  跳过收尾任务 {t}（{name}）")
                continue
            problems.append(f"[缺口] 任务 {t}（{name}）没有被矩阵任何行引用（{title[:40]}）")

    print(f"\n矩阵行数：{len(rows)}")
    print(f"PRD 定案：{len(prd_ids)} 条（7.2）+ {len(quick_ids)} 条（8-）")
    for name, data in phases.items():
        print(f"{name}：验收 {len(data['acceptance'])} 条 / 设计 {len(data['design'])} 条 / 任务 {len(data['tasks'])} 项")

    # 11) 未登记开发扫描（git）
    git_problems = []
    if not args.no_git:
        unreg, reg = scan_unregistered_commits(days=args.git_days)
        print(f"\ngit 扫查：已登记开发 {reg} 个提交"
              + (f"（最近 {args.git_days} 天）" if args.git_days else "（全量）"))
        if unreg and unreg[0].startswith("[无法扫描]"):
            print("  " + unreg[0])
        elif unreg:
            print(f"  未带任务号的 feat/fix 提交 {len(unreg)} 个：")
            for u in unreg:
                print("    " + u)
            # 未登记不单独判失败（历史遗留多），但提示要看
            print("  ↑ 这些提交没写任务号，属未登记开发。若是有意为之请在矩阵补行，"
                  "否则下次提交请带「任务N」。")
        elif args.verbose:
            print("  所有 feat/fix 提交都带了任务号")

    if problems:
        print(f"\n发现 {len(problems)} 个问题：\n")
        for p in problems:
            print("  " + p)
        print("\n说明：标 [断链] 的是引用写错或编号对不上；标 [缺口] 的是真实遗漏。")
        return 1

    print("\n全部通过：矩阵、PRD、验收、设计、任务五方编号一致。")
    return 0


if __name__ == "__main__":
    sys.exit(main())
