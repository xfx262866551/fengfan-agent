#!/usr/bin/env python3
"""修复被错误拼接的 JSON tag：json:"x,extensions:"x-agent"" -> json:"x" extensions:"x-agent"."""

from __future__ import annotations

import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
# 匹配 json:"NAME,extensions:"VALUE"" ——NAME 不含引号，VALUE 不含引号。
BROKEN = re.compile(r'json:"([^",]+),extensions:"([^"]+)"' + '"')


def main() -> int:
    total = 0
    for path in sorted((ROOT / "internal" / "types").rglob("*.go")):
        text = path.read_text(encoding="utf-8")
        fixed, n = BROKEN.subn(
            lambda m: 'json:"%s" extensions:"%s"' % (m.group(1), m.group(2)), text
        )
        if n:
            path.write_text(fixed, encoding="utf-8", newline="")
            total += n
            print("%s: %d" % (path.relative_to(ROOT), n))
    print("[fix-json-tags] %d tags repaired" % total)
    return 0


if __name__ == "__main__":
    sys.exit(main())
