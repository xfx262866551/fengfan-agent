#!/usr/bin/env python3
"""read-rules.py: 按 topic 读取 docs/rules/ 规则文件（先读后做门槛的数据源）。

用法:
  python scripts/read-rules.py <topic>                整份读（首尾 # topic 标记）
  python scripts/read-rules.py <topic> --toc          章节: 行号/字节数/标题
  python scripts/read-rules.py <topic> --section <词>  输出标题含词的节（围栏内 ## 不算标题，节选无标记）
超限文件拒绝整份读，提示打在第一行。根目录锚定脚本位置；TIER_RULES_ROOT 可覆盖。
"""
import os
import sys
from pathlib import Path

ROOT = Path(os.environ["TIER_RULES_ROOT"]) if os.environ.get("TIER_RULES_ROOT") else Path(__file__).resolve().parent.parent
RULES_DIR = ROOT / "docs" / "rules"
MAX_FULL_CHARS = int(os.environ.get("READ_RULES_MAX_CHARS", "25000"))


def available():
    return sorted(p.stem for p in RULES_DIR.glob("*.md"))


def read_topic(topic):
    safe = topic.replace("..", "").replace("/", "").replace("\\", "")
    target = RULES_DIR / (safe + ".md")
    if not target.is_file():
        print("read-rules: 没有 topic「%s」。可用的: %s" % (topic, ", ".join(available())), file=sys.stderr)
        raise SystemExit(1)
    return target.read_text(encoding="utf-8", errors="replace")


def split_sections(text):
    """不在代码围栏里的 ## 标题切节 -> [(标题, 起始行, 文本)]"""
    out = []
    fence = False
    head = None
    start = 0
    buf = []
    for i, line in enumerate(text.splitlines(), 1):
        s = line.lstrip()
        if s.startswith("```") or s.startswith("~~~"):
            fence = not fence
        if not fence and s.startswith("## "):
            if head is not None:
                out.append((head, start, "\n".join(buf)))
            head = s[3:].strip()
            start = i
            buf = [line]
        elif head is not None:
            buf.append(line)
    if head is not None:
        out.append((head, start, "\n".join(buf)))
    return out


def main(argv):
    if not argv:
        print("用法: python scripts/read-rules.py <topic> [--toc | --section <词>]", file=sys.stderr)
        return 1
    topic = argv[0]
    text = read_topic(topic)
    if "--toc" in argv:
        print("# toc: " + topic)
        for head, ln, body in split_sections(text):
            print("L%5d %6dB  %s" % (ln, len(body.encode("utf-8")), head))
        return 0
    if "--section" in argv:
        i = argv.index("--section")
        key = argv[i + 1] if i + 1 < len(argv) else ""
        hits = [x for x in split_sections(text) if key.lower() in x[0].lower()]
        if not hits:
            print("read-rules: %s 里没有标题含「%s」的节。用 --toc 看目录。" % (topic, key), file=sys.stderr)
            return 1
        for head, ln, body in hits:
            print("<!-- %s §%s (L%d, 节选) -->" % (topic, head, ln))
            print(body)
        return 0
    if len(text) > MAX_FULL_CHARS:
        print("⚠️ 规则「%s」共 %d 字符，超过整份读取上限 %d。" % (topic, len(text), MAX_FULL_CHARS))
        print("   本次输出不完整，不代表读完全文。请改用 --toc / --section 或精简该文件。动作门槛不认这次读取。")
        return 2
    print("# topic: " + topic)
    print(text)
    print("# end-of-topic: " + topic)
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
