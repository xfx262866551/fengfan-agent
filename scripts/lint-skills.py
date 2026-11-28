#!/usr/bin/env python3
"""内置技能静态 lint：检查 SKILL.md 的结构契约与交付前自检声明。

对应规范：docs/enterprise/技能编写与交付验证规范.md（§4.1 规则集 R1-R13）。

设计原则：
  * 纯静态，不调模型、不联网、不读数据库；单个技能毫秒级。
  * 区别于 Go 侧 internal/agent/skills/skill.go 的 Validate()：那边是运行时
    安装校验（name/description 硬约束），这里是仓库内文档质量检查。R1-R3 与
    Go 侧对齐不放宽，R4-R13 是新增的文档层约束。
  * 默认「错误」才返回非 0；--strict 让警告也返回非 0（门禁用）。

README 里「新技能从第一行起就按契约写，存量技能分三批改造」——
门禁先接上，不阻塞其他开发。所有技能达标后再删基线文件。

基线机制（推荐）：--write-baseline 把当前全部违规冻结进
scripts/skill-lint-baseline.json；之后运行只对**新增**违规判失败。
存量改造每完成一个技能，就从基线里删掉它（或用 --write-baseline 重新冻结）。
这样门禁当天就能接上，且任何新技能/新改动都逃不掉。

用法：
  python scripts/lint-skills.py                 # 报告全部，有错误则退出 1
  python scripts/lint-skills.py --use-baseline  # 只对新增违规判失败（门禁用）
  python scripts/lint-skills.py --write-baseline # 冻结当前状态为基线
  python scripts/lint-skills.py --legacy        # 存量宽限：骨架(R6)降为警告
  python scripts/lint-skills.py --strict        # 警告也算失败（最终门禁模式）
  python scripts/lint-skills.py --json out.json # 机器可读报告
  python scripts/lint-skills.py --skill office-ppt   # 只查一个
"""

from __future__ import annotations

import argparse
import json
import re
import sys
from dataclasses import asdict, dataclass, field
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
SKILLS_DIR = REPO_ROOT / "internal" / "application" / "service" / "builtin_skills"
REGISTRY_FILE = REPO_ROOT / "internal" / "application" / "service" / "builtin_skills.go"
BASELINE_FILE = Path(__file__).resolve().parent / "skill-lint-baseline.json"

# --- 与 Go 侧 skill.go 对齐的硬约束（R2/R3） ---------------------------------
MAX_NAME_LENGTH = 64
MAX_DESCRIPTION_LENGTH = 1024
RESERVED_WORDS = ("anthropic", "claude")
# 名字字符集在 _name_ok() 里逐字符判定：Go 用 \p{L}\p{N}，Python 的 re 无此简写，
# 用 str.isalnum() 等效（对中文、日文、西里尔字母同样成立）。
XML_TAG_RE = re.compile(r"<[^>]+>")

# --- 规范里的文档层约束 -------------------------------------------------------
TRIGGER_MARKERS = ("Use when", "Use this skill when", "适用于", "当…时", "当...时", "用于")
BOUNDARY_MARKERS = ("Do not use", "不要用", "不适用", "Not for", "禁止用于")
DESC_MIN, DESC_MAX = 200, 450

# §3.3 占位符扫描清单
PLACEHOLDER_MARKERS = (
    "【待补", "待补充", "TODO", "TBD", "FIXME", "lorem",
    "占位", "xxx", "XXX", "[insert", "此处填写",
)

# 权限授予语句（R11）
PERMISSION_PHRASES = ("可以访问所有", "拥有全部权限", "可访问任意", "所有知识库都可以")

# 数字可追溯（R12）
TRACE_MARKERS = ("来源", "以…为准", "以...为准", "通用约定", "口径", "出处", "依据")

HEADING_RE = re.compile(r"^##\s+(.+?)\s*$", re.M)
CHECKBOX_RE = re.compile(r"^\s*-\s*\[\s*\]", re.M)
FRONTMATTER_RE = re.compile(r"^---\r?\n(.*?)\r?\n---\r?\n", re.S)

# 三类骨架（§2.1）。顺序即契约顺序。
#
# 2026-11-28 修订：取消对存量技能的强制六节契约。查证 Anthropic 官方 Agent
# Skills 规范原文——"There is no rigid required section layout"，只要求
# SKILL.md < 500 行并提供等效指导。我方 16 个技能正文 39-83 行，远低于上限，
# 强制重排 834 行没有收益且有静默弄坏技能触发的风险（description 是自动调用的
# 唯一依据）。
#
# 因此：只对**新技能**要求最小三节契约；存量 16 个只补「交付前自检」一节。
SKELETONS_NEW = ["适用与不适用", "执行步骤", "交付前自检"]

# 存量技能（2026-11-28 时的 16 个）。不在这个集合里的视为新技能，套最小契约。
# 新增技能请直接按规范写全，不要加进这个集合。
LEGACY_SKILLS = frozenset({
    "agent-browser", "biz-data-briefing", "doc-diff-compare", "erp-analysis",
    "finance-expense-check", "hr-policy-advisor", "legal-contract-review",
    "marketing-copywriting", "marketing-image", "office-email", "office-gongwen",
    "office-meeting-minutes", "office-ppt", "office-report", "office-weekly",
    "project-postmortem",
})


@dataclass
class Finding:
    rule: str
    level: str  # "error" | "warning"
    message: str


@dataclass
class SkillReport:
    name: str
    path: str
    lines: int = 0
    desc_chars: int = 0
    findings: list[Finding] = field(default_factory=list)

    @property
    def errors(self) -> list[Finding]:
        return [f for f in self.findings if f.level == "error"]

    @property
    def warnings(self) -> list[Finding]:
        return [f for f in self.findings if f.level == "warning"]


def _name_ok(name: str) -> bool:
    """Go 侧用 \\p{L}\\p{N}；Python re 无此简写，用 str.isalnum 逐字符判定。"""
    if not name or len(name) > MAX_NAME_LENGTH:
        return False
    return all(ch.isalnum() or ch in "-_" for ch in name)


def _parse_frontmatter(text: str) -> tuple[dict[str, str], str]:
    """极简 frontmatter 解析：只取顶层 `key: value` 标量，够 lint 用。"""
    m = FRONTMATTER_RE.match(text)
    if not m:
        return {}, text
    raw, body = m.group(1), text[m.end():]
    meta: dict[str, str] = {}
    for line in raw.splitlines():
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        if line[0].isspace():  # 缩进行：属于嵌套（R1 会报警）
            continue
        if ":" not in line:
            continue
        k, v = line.split(":", 1)
        v = v.strip()
        if len(v) >= 2 and v[0] == v[-1] and v[0] in "\"'":
            v = v[1:-1]
        meta[k.strip()] = v
    return meta, body


def lint_skill(skill_dir: Path, legacy: bool = False) -> SkillReport:
    rep = SkillReport(name=skill_dir.name, path=str(skill_dir))
    md = skill_dir / "SKILL.md"

    # 存量宽限：R6（骨架 section 重排）降级为警告。R7/R8 不宽限——「交付前自检」
    # 与「红线」是本次规范的核心产出，且都是追加式改动，不涉及 834 行正文重排。
    skeleton_level = "warning" if legacy else "error"

    if not md.exists():
        rep.findings.append(Finding("R1", "error", "SKILL.md 不存在"))
        return rep

    text = md.read_text(encoding="utf-8")
    rep.lines = len(text.splitlines())

    # R1 frontmatter
    if not FRONTMATTER_RE.match(text):
        rep.findings.append(Finding("R1", "error", "缺少 --- 包围的 YAML frontmatter"))
        meta, body = {}, text
    else:
        meta, body = _parse_frontmatter(text)
        raw_fm = FRONTMATTER_RE.match(text).group(1)
        for line in raw_fm.splitlines():
            if line and line[0].isspace() and ":" in line:
                rep.findings.append(Finding(
                    "R1", "error",
                    f"frontmatter 存在缩进键（会被 YAML 解析成嵌套）: {line.strip()[:50]}",
                ))
                break

    name = meta.get("name", "")
    desc = meta.get("description", "")
    rep.desc_chars = len(desc)

    # R2 name
    if not name:
        rep.findings.append(Finding("R2", "error", "name 缺失"))
    else:
        if len(name) > MAX_NAME_LENGTH:
            rep.findings.append(Finding("R2", "error", f"name 长度 {len(name)} > {MAX_NAME_LENGTH}"))
        if not _name_ok(name):
            rep.findings.append(Finding("R2", "error", f"name '{name}' 含非法字符（仅允许字母/数字/-/_）"))
        low = name.lower()
        for w in RESERVED_WORDS:
            if w in low:
                rep.findings.append(Finding("R2", "error", f"name 含保留词 '{w}'"))
        if XML_TAG_RE.search(name):
            rep.findings.append(Finding("R2", "error", "name 含 XML 标签"))

    # R3 description 硬约束
    if not desc:
        rep.findings.append(Finding("R3", "error", "description 缺失"))
    else:
        if len(desc) > MAX_DESCRIPTION_LENGTH:
            rep.findings.append(Finding("R3", "error", f"description 长度 {len(desc)} > {MAX_DESCRIPTION_LENGTH}"))
        if XML_TAG_RE.search(desc):
            rep.findings.append(Finding("R3", "error", "description 含 XML 标签"))

    # R4 三件俱全
    if desc:
        if not any(m in desc for m in TRIGGER_MARKERS):
            rep.findings.append(Finding(
                "R4", "warning", "description 缺触发条件（应含 Use when / 适用于 / 当…时）"))
        if not any(m in desc for m in BOUNDARY_MARKERS):
            rep.findings.append(Finding(
                "R4", "warning", "description 缺不适用边界（应含 Do not use / 不适用 / 禁止用于）"))

    # R5 长度区间
    if desc and not (DESC_MIN <= len(desc) <= DESC_MAX):
        rep.findings.append(Finding(
            "R5", "warning",
            f"description 长度 {len(desc)} 不在建议区间 {DESC_MIN}-{DESC_MAX}（超长需豁免注释）",
        ))

    # R6 section 契约：仅对**新技能**要求最小三节。存量技能不检查（2026-11-28
    # 修订，理由见 SKELETONS_NEW 注释）。
    headings = HEADING_RE.findall(body)
    is_legacy = skill_dir.name in LEGACY_SKILLS
    if not is_legacy:
        missing = [s for s in SKELETONS_NEW if s not in headings]
        if missing:
            rep.findings.append(Finding("R6", skeleton_level, f"新技能缺必备 section: {', '.join(missing)}"))

    # R7 交付前自检
    # 用前缀匹配："## 交付前自检（不要嘴上说完成）" 这类带括号补充说明的标题
    # 同样算命中——技能作者常在同一行补一句语气强调，不该因此判失败。
    # 英文技能（如 agent-browser）用 "Before delivering (self-check)"，一并认。
    SELF_CHECK_HEADINGS = ("交付前自检", "Before delivering", "Self-check", "Pre-delivery")
    self_check_idx = next(
        (i for i, h in enumerate(headings) if any(h.startswith(p) for p in SELF_CHECK_HEADINGS)),
        None,
    )
    self_check_present = self_check_idx is not None
    if not self_check_present:
        rep.findings.append(Finding("R7", "error", "缺 '## 交付前自检' section"))
    else:
        # 用实际命中的标题定位，不能硬编码中文名——英文技能（agent-browser）
        # 用 "Before delivering (self-check)"。定位失败时退化为全文计数。
        marker = f"## {headings[self_check_idx]}"
        idx = body.find(marker)
        if idx >= 0:
            section = body[idx:]
            nxt = HEADING_RE.search(section, len(marker))
            if nxt:
                section = section[:nxt.start()]
        else:
            section = body
        boxes = len(CHECKBOX_RE.findall(section))
        if boxes < 3:
            rep.findings.append(Finding(
                "R7", "error", f"交付前自检只有 {boxes} 条可打勾项，至少 3 条（- [ ] 形式）"))

    # R8 红线：业界无强制节名要求（Anthropic 官方「no rigid required section
    # layout」），且我方多数技能已把红线内容写在正文里（只是不叫这个名字）。
    # 降为警告，提示可读性改进，不阻塞。
    if "红线" not in headings:
        rep.findings.append(Finding("R8", "warning", "无 '## 红线' 节（若红线散在正文里可忽略）"))

    # R9 占位符扫描声明
    if self_check_present or "红线" in headings:
        haystack = body
        if not any(m in haystack for m in PLACEHOLDER_MARKERS):
            rep.findings.append(Finding(
                "R9", "warning", "未声明占位符扫描清单（规范 §3.3），交付物可能残留【待补】/TODO"))

    # R10 正文长度
    if rep.lines > 120:
        refs = skill_dir / "references"
        if not refs.is_dir():
            rep.findings.append(Finding(
                "R10", "warning", f"正文 {rep.lines} 行 > 120 且无 references/ 目录"))

    # R11 权限授予语句
    for phrase in PERMISSION_PHRASES:
        if phrase in body:
            rep.findings.append(Finding("R11", "error", f"含权限授予语句 '{phrase}'（技能不得扩权）"))

    # R12 数字可追溯（抽样：只查带单位的精确数字，避免噪声）
    num_pat = re.compile(r"(?<![\w.])(\d{2,}(?:\.\d+)?)\s*(?:天|小时|分钟|万元|元|%|人|页|条|次)")
    for m in num_pat.finditer(body):
        window = body[max(0, m.start() - 200): m.end() + 200]
        if not any(t in window for t in TRACE_MARKERS):
            rep.findings.append(Finding(
                "R12", "warning",
                f"数字 '{m.group(0)}' 附近未声明来源/口径（若属通用约定可忽略）"))
            break  # 每个技能只报一次，避免刷屏

    return rep


def _registry_stems() -> set[str]:
    """从 builtin_skills.go 提取已登记的技能目录名。"""
    if not REGISTRY_FILE.exists():
        return set()
    text = REGISTRY_FILE.read_text(encoding="utf-8")
    return set(re.findall(r"builtin_skills/([A-Za-z0-9_-]+)/SKILL\.md", text))


def _baseline_key(rep: SkillReport, f: Finding) -> str:
    """基线条目身份：技能名 + 规则号。不锁消息文本——消息措辞会随规则细化
    变动，锁住它会让基线频繁失效；同一技能同一规则出现在基线里即视为存量。"""
    return f"{rep.name}::{f.rule}"


def _load_baseline() -> dict[str, list[str]]:
    """返回 {key: [消息...]}，仅用于报告提示。"""
    if not BASELINE_FILE.exists():
        return {}
    try:
        data = json.loads(BASELINE_FILE.read_text(encoding="utf-8"))
    except (json.JSONDecodeError, OSError):
        return {}
    return {k: list(v) for k, v in data.get("entries", {}).items()}


def _write_baseline(reports: list[SkillReport]) -> int:
    entries: dict[str, list[str]] = {}
    for rep in reports:
        for f in rep.findings:
            if f.level != "error":
                continue
            entries.setdefault(_baseline_key(rep, f), []).append(f.message)
    payload = {
        "_comment": "技能 lint 存量基线。只冻结 error 级违规；新增违规会让门禁失败。"
                    "改造完成后用 --write-baseline 重新冻结，全部清零后删除本文件。",
        "entries": entries,
    }
    BASELINE_FILE.write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding="utf-8")
    return len(entries)


def main() -> int:
    ap = argparse.ArgumentParser(description="Lint builtin SKILL.md structure and delivery-check contract.")
    ap.add_argument("--strict", action="store_true", help="警告也视为失败（最终门禁模式）。")
    ap.add_argument("--legacy", action="store_true",
                    help="存量宽限：骨架 section 契约(R6)降为警告，其余照旧。")
    ap.add_argument("--use-baseline", action="store_true",
                    help="只对不在基线里的新增违规判失败（门禁用）。")
    ap.add_argument("--write-baseline", action="store_true",
                    help=f"把当前 error 级违规冻结写入 {BASELINE_FILE.name}。")
    ap.add_argument("--json", default="", help="输出 JSON 报告路径。")
    ap.add_argument("--skill", default="", help="只检查指定技能目录名。")
    args = ap.parse_args()

    if not SKILLS_DIR.is_dir():
        print(f"找不到技能目录: {SKILLS_DIR}", file=sys.stderr)
        return 1

    dirs = sorted(d for d in SKILLS_DIR.iterdir() if d.is_dir())
    if args.skill:
        dirs = [d for d in dirs if d.name == args.skill]
        if not dirs:
            print(f"未找到技能: {args.skill}", file=sys.stderr)
            return 1

    registered = _registry_stems()
    reports: list[SkillReport] = []

    for d in dirs:
        rep = lint_skill(d, legacy=args.legacy)
        # R13 登记检查
        if d.name not in registered:
            rep.findings.append(Finding("R13", "error", "未在 builtin_skills.go 的 officeSkillSources/go:embed 中登记"))
        reports.append(rep)

    # 反向检查：登记了但目录不存在
    extra: list[str] = []
    on_disk = {d.name for d in dirs}
    for stem in sorted(registered - on_disk):
        if not args.skill:
            extra.append(stem)

    if args.write_baseline:
        n = _write_baseline(reports)
        print(f"已冻结 {n} 条存量违规到 {BASELINE_FILE.name}")
        return 0

    baseline = _load_baseline() if args.use_baseline else {}

    total_err = sum(len(r.errors) for r in reports)
    total_warn = sum(len(r.warnings) for r in reports)

    # 基线过滤：命中的存量违规不判失败，但仍打印（标记 [基线]）以便追踪改造进度。
    new_errors = 0
    for r in reports:
        for f in r.findings:
            if f.level == "error" and _baseline_key(r, f) not in baseline:
                new_errors += 1
    baselined = total_err - new_errors if baseline else 0

    print(f"技能 lint：{len(reports)} 个技能，{total_err} 错误 / {total_warn} 警告"
          + (f"（其中 {baselined} 条为存量基线豁免，新增 {new_errors} 条）" if baseline else "")
          + "\n")
    for r in reports:
        errs = r.errors
        new_errs = [f for f in errs if _baseline_key(r, f) not in baseline]
        flag = "FAIL" if new_errs else ("BASE" if errs else ("WARN" if r.warnings else "ok  "))
        print(f"[{flag}] {r.name:26} {r.lines:>4}行  desc={r.desc_chars:>3}字符")
        for f in r.findings:
            mark = "!" if f.level == "error" else "~"
            tag = ""
            if f.level == "error" and _baseline_key(r, f) in baseline:
                tag = "[基线] "
            print(f"        {mark} {f.rule} {tag}{f.message}")
    if extra:
        print(f"\n登记但目录不存在: {', '.join(extra)}")
        total_err += len(extra)
        new_errors += len(extra)

    print(f"\n=== lint-skills summary: {total_err} error(s), {total_warn} warning(s)"
          + (f", {new_errors} new" if baseline else "") + " ===")

    if args.json:
        payload = {
            "skills": [asdict(r) | {"errors": len(r.errors), "warnings": len(r.warnings)} for r in reports],
            "total_errors": total_err,
            "total_warnings": total_warn,
            "new_errors": new_errors,
            "baselined_errors": baselined,
            "missing_dirs": extra,
        }
        Path(args.json).write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding="utf-8")
        print(f"JSON 报告已写入 {args.json}")

    if baseline:
        if new_errors:
            return 1
        return 1 if (args.strict and total_warn) else 0
    if total_err:
        return 1
    if args.strict and total_warn:
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
