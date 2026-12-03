#!/usr/bin/env python3
"""任务192/A103：清理 swag 注释块里重复的 @Success/@Security 行。

背景：批量补 @x-agent 时用「在 @Router 前插入一段」的方式改写，旧注释里的
`@Success 200 {object} map[string]interface{}` 与 `@Security Bearer` 没删，
于是同一个 godoc 块里出现两次。swag 对重复的响应/安全声明处理不一致（实测
直接把整条 op 的 x-agent 丢掉），因此要逐块去重：保留**最后**出现的
`@Success`（那是新写的真实类型）与一份 `@Security`。
"""

from __future__ import annotations

import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent


def dedupe_block(block: list[str]) -> tuple[list[str], int]:
    """Keep the last @Success per code and one @Security; drop earlier duplicates."""
    success_idx: dict[str, int] = {}
    security_idx: list[int] = []
    for i, line in enumerate(block):
        stripped = line.strip()
        if stripped.startswith("// @Success"):
            m = re.match(r"// @Success\s+(\d+)", stripped)
            code = m.group(1) if m else stripped
            success_idx[code] = i
        elif stripped.startswith("// @Security"):
            security_idx.append(i)

    keep_success = set(success_idx.values())
    keep_security = {security_idx[-1]} if security_idx else set()
    drop: set[int] = set()
    for i, line in enumerate(block):
        stripped = line.strip()
        if stripped.startswith("// @Success") and i not in keep_success:
            drop.add(i)
        elif stripped.startswith("// @Security") and i not in keep_security:
            drop.add(i)
    if not drop:
        return block, 0
    return [line for i, line in enumerate(block) if i not in drop], len(drop)


def main() -> int:
    total = 0
    changed_files = 0
    for path in sorted((ROOT / "internal" / "handler").rglob("*.go")):
        if path.name.endswith("_test.go"):
            continue
        text = path.read_text(encoding="utf-8")
        lines = text.split("\n")
        out: list[str] = []
        block: list[str] = []
        removed = 0

        def flush() -> None:
            nonlocal removed
            if block:
                kept, n = dedupe_block(block)
                out.extend(kept)
                removed += n
                block.clear()

        for line in lines:
            if line.lstrip().startswith("//"):
                block.append(line)
                continue
            flush()
            out.append(line)
        flush()
        if removed:
            path.write_text("\n".join(out), encoding="utf-8", newline="")
            changed_files += 1
            total += removed
            print("%s: %d duplicate annotation lines" % (path.relative_to(ROOT), removed))
    print("[dedupe-swag] %d files, %d lines" % (changed_files, total))
    return 0


if __name__ == "__main__":
    sys.exit(main())
