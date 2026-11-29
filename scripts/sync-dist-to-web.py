"""一次性工具：把 frontend/dist 完整同步到仓库 web/（保留 .git 等非产物文件）。

行为等价于 `rsync -a --delete frontend/dist/ web/`：
  1. 删除 web/ 下所有不在 dist 里的文件/目录；
  2. 复制 dist/ 下所有文件到 web/，内容不同才覆盖。

只在 web/ 里本来就只有构建产物时使用；同步后会由 verify-enterprise.py 的
SHA256 一致性门禁复核。
"""

from __future__ import annotations

import shutil
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DIST = ROOT / "frontend" / "dist"
WEB = ROOT / "web"

KEEP = {".gitkeep"}


def main() -> int:
    if not (DIST / "index.html").is_file():
        print(f"missing dist index.html: {DIST / 'index.html'}", file=sys.stderr)
        return 1
    if not WEB.is_dir():
        print(f"missing web dir: {WEB}", file=sys.stderr)
        return 1

    dist_files = {
        p.relative_to(DIST).as_posix()
        for p in DIST.rglob("*")
        if p.is_file()
    }

    removed = 0
    for path in sorted(WEB.rglob("*"), reverse=True):
        rel = path.relative_to(WEB).as_posix()
        if path.is_file():
            if rel in dist_files or rel in KEEP:
                continue
            path.unlink()
            removed += 1
            continue
        if path.is_dir():
            try:
                if not any(path.iterdir()):
                    path.rmdir()
            except OSError:
                pass

    copied = 0
    for rel in sorted(dist_files):
        src = DIST / rel
        dst = WEB / rel
        if dst.is_file() and dst.stat().st_size == src.stat().st_size:
            if dst.read_bytes() == src.read_bytes():
                continue
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src, dst)
        copied += 1

    print(f"sync dist -> web: {copied} copied, {removed} removed, {len(dist_files)} total")
    return 0


if __name__ == "__main__":
    sys.exit(main())
