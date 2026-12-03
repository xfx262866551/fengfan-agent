#!/usr/bin/env python3
"""任务192/A103：列出 swagger 里暴露给模型但缺 description 的参数/字段。

操作目录（internal/agent/operations）要求每个 x-agent 暴露项都有描述，
否则 NewCatalog 直接报错。docs 重新生成后会把历史上遗漏的描述一次性暴露
出来；这个脚本把待补清单一次列全，便于成批修，而不是一次跑一个 panic。
"""

from __future__ import annotations

import io
import json
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent


def walk_schema(node: dict, defs: dict, seen: set[str], out: list[str], path: str) -> None:
    if not isinstance(node, dict):
        return
    ref = node.get("$ref")
    if ref:
        name = ref.rsplit("/", 1)[-1]
        if name in seen:
            return
        seen.add(name)
        walk_schema(defs.get(name, {}), defs, seen, out, name)
        return
    for sub in node.get("allOf") or []:
        walk_schema(sub, defs, seen, out, path)
    props = node.get("properties") or {}
    for key, prop in props.items():
        if isinstance(prop, dict) and prop.get("x-agent"):
            if not (prop.get("description") or "").strip():
                out.append(f"{path}.{key}")
        walk_schema(prop, defs, seen, out, f"{path}.{key}")


def main() -> int:
    with io.open(ROOT / "docs" / "swagger.json", encoding="utf-8") as fh:
        doc = json.load(fh)
    defs = doc.get("definitions") or {}
    missing: list[str] = []
    for route, methods in (doc.get("paths") or {}).items():
        for method, op in methods.items():
            if not isinstance(op, dict) or not op.get("x-agent"):
                continue
            for param in op.get("parameters") or []:
                name = param.get("name", "?")
                if param.get("x-agent") and not (param.get("description") or "").strip():
                    missing.append(f"{method.upper()} {route} param {name}")
                schema = param.get("schema")
                if schema:
                    walk_schema(schema, defs, set(), missing, f"{method.upper()} {route}.{name}")
    for line in missing:
        print(line)
    print(f"[audit-x-agent] {len(missing)} exposed items without description")
    return 0


if __name__ == "__main__":
    sys.exit(main())
