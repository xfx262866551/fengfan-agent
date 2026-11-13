#!/usr/bin/env python3
"""read-gate.py — 先读后做门槛（ZCode hook）。

接线见 .zcode/config.json（PreToolUse/PostToolUse/SessionStart 三事件）。
铁律:
- 匹配具体动作（git commit/push/merge、prod-readonly 入口），读规则的命令本身永不拦。
- 读规则与动作写在同一行 → 拦（规则要等命令返回才进上下文）。
- 判定器出错放行并告警: 协作层不是硬护栏，坏了不能把人锁死。
- PostToolUse 按输出头尾标记「已读」；SessionStart 压缩/清空后标记作废。
- 输入字段防御式解析，取不到会话或动作就放行。
标记文件: .zcode/read-gate/<session_id>.<topic>（.gitignore 掉，不入库）。
"""
import json
import os
import re
import sys
from pathlib import Path

# 动作 → 必读 topic。改这里就是改门槛范围（属工程任务，需负对照验证）。
GATES = [
    (re.compile(r"\bgit\s+(commit|push|merge)\b"), "git", "提交、推送或合并"),
    (re.compile(r"scripts[/\\]prod-readonly"), "prod-data", "查线上数据"),
]
READ_RULES_RE = re.compile(r"read-rules\.(?:py|sh)\s+([A-Za-z0-9_-]+)")


def root():
    for var in ("ZCODE_PROJECT_DIR", "CLAUDE_PROJECT_DIR"):
        v = os.environ.get(var)
        if v:
            return Path(v)
    return Path(__file__).resolve().parents[2]


def session_id(d):
    raw = d.get("session_id") or os.environ.get("CLAUDE_SESSION_ID") or os.environ.get("ZCODE_SESSION_ID") or ""
    return re.sub(r"[^A-Za-z0-9_-]", "", str(raw))[:64]


def command_of(d):
    ti = d.get("tool_input")
    if isinstance(ti, dict):
        return str(ti.get("command") or "")
    return ""


def deny(reason):
    print(json.dumps({
        "hookSpecificOutput": {
            "hookEventName": "PreToolUse",
            "permissionDecision": "deny",
            "permissionDecisionReason": reason,
        }
    }, ensure_ascii=False))


def state_dir():
    d = root() / ".zcode" / "read-gate"
    d.mkdir(parents=True, exist_ok=True)
    return d


def on_start(d):
    # 压缩或清空上下文后，读过的规则不在了，标记作废。source 取不到就不动。
    if d.get("source") in ("compact", "clear"):
        sid = session_id(d)
        for mark in state_dir().glob(session_id(d) + ".*"):
            try:
                mark.unlink()
            except OSError:
                pass


def on_pre(d):
    sid = session_id(d)
    if not sid:
        return
    cmd = command_of(d)
    if not cmd:
        return
    if READ_RULES_RE.search(cmd) and any(p.search(cmd) for p, _, _ in GATES):
        deny("读规则和动作不要写在同一行: 先单独跑一条读规则的命令，整份读完后再执行动作。")
        return
    for pat, topic, action in GATES:
        if pat.search(cmd) and not (state_dir() / (sid + "." + topic)).exists():
            deny("本会话第一次%s：先单独跑一条 `python scripts/read-rules.py %s`，"
                 "整份读完后再执行（读规则和动作不要写在同一行）。" % (action, topic))
            return


def on_post(d):
    sid = session_id(d)
    if not sid:
        return
    cmd = command_of(d)
    if not cmd:
        return
    try:
        out = json.dumps(d.get("tool_response"), ensure_ascii=False, default=str)
    except Exception:
        out = str(d.get("tool_response"))
    for m in READ_RULES_RE.finditer(cmd):
        topic = m.group(1)
        if ("# topic: " + topic) in out and ("# end-of-topic: " + topic) in out:
            (state_dir() / (sid + "." + topic)).touch()


def main():
    mode = sys.argv[1] if len(sys.argv) > 1 else ""
    try:
        d = json.load(sys.stdin)
        if not isinstance(d, dict):
            d = {}
    except Exception:
        d = {}
    if mode == "pre":
        on_pre(d)
    elif mode == "post":
        on_post(d)
    elif mode == "start":
        on_start(d)


if __name__ == "__main__":
    try:
        main()
    except Exception as e:
        print("read-gate 出错，已放行：", e, file=sys.stderr)
