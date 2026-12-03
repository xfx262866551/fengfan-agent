#!/usr/bin/env python3
"""任务192/A103 前置修复：把 swag 注解里的短名 errors.AppError 换成全限定名。

为什么必须改：仓库 go.mod 锁定 swaggo/swag v1.16.6，该版本的 ParseComment
无法把注释里的 `errors.AppError` 解析到
`github_com_Tencent_WeKnora_internal_errors.AppError`（既有 docs 里的真实
定义名），于是 `swag init` 中途 fatal 退出、docs/docs.go 永不更新——
操作目录是从 docs.go 编译的，不修这条 @x-agent 注解就永远进不了目录。

只改**注释行**（`// @Failure ... errors.AppError`），不动任何代码与 import。
"""

from __future__ import annotations

import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent

OLD = "errors.AppError"
NEW = "github_com_Tencent_WeKnora_internal_errors.AppError"

# 只命中 swag 注解行，避免误改 Go 代码里的 *errors.AppError 类型断言。
ANNOTATION = re.compile(r"^(?P<indent>\s*//.*?)\berrors\.AppError\b(?P<tail>.*)$")


def rewrite(path: pathlib.Path) -> int:
    text = path.read_text(encoding="utf-8")
    out = []
    changed = 0
    for line in text.splitlines(keepends=True):
        stripped = line.lstrip()
        if not stripped.startswith("//") or OLD not in line:
            out.append(line)
            continue
        m = ANNOTATION.match(line.rstrip("\r\n"))
        if not m:
            out.append(line)
            continue
        new_line = f"{m.group('indent')}{NEW}{m.group('tail')}"
        if line.endswith("\r\n"):
            new_line += "\r\n"
        elif line.endswith("\n"):
            new_line += "\n"
        out.append(new_line)
        changed += 1
    if changed:
        path.write_text("".join(out), encoding="utf-8", newline="")
    return changed


def main() -> int:
    total_files = 0
    total_lines = 0
    for path in sorted((ROOT / "internal" / "handler").rglob("*.go")):
        if path.name.endswith("_test.go"):
            continue
        n = rewrite(path)
        if n:
            total_files += 1
            total_lines += n
            print(f"{path.relative_to(ROOT)}: {n}")
    print(f"[fix-swag-apperror] {total_files} files, {total_lines} annotation lines")
    return 0


if __name__ == "__main__":
    sys.exit(main())
