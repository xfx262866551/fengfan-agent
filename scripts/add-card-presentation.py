#!/usr/bin/env python3
"""任务193/A104：给 13 张控制台卡片补 presentation 与 assistantPromptKey。

按使用频率与页面轻重分两类：
  - panel：知识库、自动化、文档工作流、我的协同（高频、内嵌）；
  - fullscreen：其余重型管理页（全屏 + 悬浮迷你窗）。
"""

from __future__ import annotations

import io
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
PATH = ROOT / "frontend" / "src" / "config" / "officeConsoleCatalog.ts"

# key -> (presentation, assistantPromptKey, fallbackPrompt)
CARDS = {
    "knowledge-bases": (
        "fullscreen", "officeShell.console.prompts.knowledgeBase",
        "帮我找一下公司制度里关于这件事的规定",
    ),
    "agents": (
        "fullscreen", "officeShell.console.prompts.agents",
        "有哪些智能体能帮我处理这类任务",
    ),
    "document-workflows": (
        "panel", "officeShell.console.prompts.documentWorkflows",
        "列出等我审批的公文",
    ),
    "my-collaboration": (
        "panel", "officeShell.console.prompts.myCollaboration",
        "列出等我处理的事项和待回复的批示",
    ),
    "automations": (
        "panel", "officeShell.console.prompts.automations",
        "列出等我授权的自动化运行",
    ),
    "artifacts": (
        "panel", "officeShell.console.prompts.artifacts",
        "列出我最近生成的产物",
    ),
    "toolbox": (
        "fullscreen", "officeShell.console.prompts.toolbox",
        "看看工具箱里有哪些技能和 MCP 服务",
    ),
    "operations": (
        "fullscreen", "officeShell.console.prompts.operations",
        "看一下本周的运营统计概况",
    ),
    "external-data-sources": (
        "fullscreen", "officeShell.console.prompts.externalDataSources",
        "数据中台现在接了哪些库",
    ),
    "knowledge-quality": (
        "fullscreen", "officeShell.console.prompts.knowledgeQuality",
        "列出最近没人搜到的文档",
    ),
    "health": (
        "fullscreen", "officeShell.console.prompts.health",
        "平台现在健康吗，有没有异常",
    ),
    "organizations": (
        "fullscreen", "officeShell.console.prompts.organizations",
        "列出公司现在的部门与人数",
    ),
    "settings": (
        "fullscreen", "officeShell.console.prompts.settings",
        "我可以在系统设置里配置什么",
    ),
}


def main() -> int:
    text = io.open(PATH, encoding="utf-8").read()
    changed = 0
    for key, (pres, prompt_key, fallback) in CARDS.items():
        # 定位该卡片的 isAllowed 行，在它后面插入两个字段。
        pattern = re.compile(
            r"(key: '" + re.escape(key) + r"',(?:.|\n)*?isAllowed: [^\n]+\n)",
        )
        m = pattern.search(text)
        if not m:
            print(f"{key}: block not found", file=sys.stderr)
            return 1
        block = m.group(1)
        if "presentation:" in block:
            continue
        addition = (
            f"    presentation: '{pres}' as const,\n"
            f"    assistantPromptKey: '{prompt_key}',\n"
            f"    fallbackPrompt: '{fallback}',\n"
        )
        text = text[: m.start(1)] + block + addition + text[m.end(1):]
        changed += 1
    io.open(PATH, "w", encoding="utf-8", newline="").write(text)
    print(f"[add-card-presentation] {changed} cards")
    return 0


if __name__ == "__main__":
    sys.exit(main())
