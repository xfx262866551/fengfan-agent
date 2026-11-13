#!/usr/bin/env python3
"""merge-hooks.py: 把 config.hooks.json 的 hooks 块合并进目标仓库的 .zcode/config.json。

幂等：已含 read-gate.py 的接线先移除再追加，重复安装不叠加；其他键与第三方接线保留。
"""
import json
import sys
from pathlib import Path


def main():
    if len(sys.argv) != 3:
        print("用法: python merge-hooks.py <目标 .zcode/config.json> <config.hooks.json>", file=sys.stderr)
        return 1
    target_p, frag_p = Path(sys.argv[1]), Path(sys.argv[2])
    frag = json.loads(frag_p.read_text(encoding="utf-8"))
    ours = json.loads(json.dumps(frag["hooks"]))
    ours["enabled"] = True

    cfg = json.loads(target_p.read_text(encoding="utf-8")) if target_p.exists() else {}
    existing = cfg.get("hooks", {})
    events = existing.setdefault("events", {})
    for ev, entries in ours.get("events", {}).items():
        lst = events.setdefault(ev, [])
        lst[:] = [x for x in lst if "read-gate.py" not in json.dumps(x, ensure_ascii=False)]
        lst.extend(entries)
    cfg["hooks"] = existing
    cfg["hooks"]["enabled"] = True

    target_p.parent.mkdir(parents=True, exist_ok=True)
    target_p.write_text(json.dumps(cfg, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print("hooks 已合并进 %s（read-gate 三事件接线，enabled=true）" % target_p)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
