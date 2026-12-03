#!/usr/bin/env python3
"""任务193/A104：补 officeShell.panel.desc* 四类说明文案（6 语言）。"""

from __future__ import annotations

import io
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
LOCALES = ["zh-CN", "zh-TW", "en-US", "ja-JP", "ko-KR", "ru-RU"]

COPY = {
    "zh-CN": {
        "descKnowledgeBase": "看看公司有哪些知识库，以及最近更新的内容。",
        "descAutomations": "定时任务与待授权的运行。",
        "descDocumentWorkflows": "待审批、已审批与已下发的公文。",
        "descMyCollaboration": "本部门同事当前的态势，以及需要你回应的事项。",
    },
    "zh-TW": {
        "descKnowledgeBase": "看看公司有哪些知識庫，以及最近更新的內容。",
        "descAutomations": "定時任務與待授權的執行。",
        "descDocumentWorkflows": "待審批、已審批與已下發的公文。",
        "descMyCollaboration": "本部門同事目前的態勢，以及需要你回應的事項。",
    },
    "en-US": {
        "descKnowledgeBase": "The company's knowledge bases and what changed recently.",
        "descAutomations": "Scheduled tasks and the runs waiting for approval.",
        "descDocumentWorkflows": "Documents awaiting review, approved, and published.",
        "descMyCollaboration": "Your department as it stands, and what needs a reply from you.",
    },
    "ja-JP": {
        "descKnowledgeBase": "会社のナレッジベースと最近の更新内容。",
        "descAutomations": "定期タスクと承認待ちの実行。",
        "descDocumentWorkflows": "承認待ち・承認済み・発信済みの文書。",
        "descMyCollaboration": "所属部門の現状と、あなたの対応が必要な事項。",
    },
    "ko-KR": {
        "descKnowledgeBase": "회사의 지식베이스와 최근 변경 사항.",
        "descAutomations": "정기 작업과 승인 대기 중인 실행.",
        "descDocumentWorkflows": "승인 대기, 승인 완료, 발송된 문서.",
        "descMyCollaboration": "우리 부서의 현재 상황과 내가 응답해야 할 일.",
    },
    "ru-RU": {
        "descKnowledgeBase": "Базы знаний компании и недавние изменения.",
        "descAutomations": "Запланированные задачи и запуски, ждущие подтверждения.",
        "descDocumentWorkflows": "Документы на согласовании, согласованные и опубликованные.",
        "descMyCollaboration": "Текущее состояние вашего отдела и то, что ждёт ответа.",
    },
}


def quote(v: str) -> str:
    return "'" + v.replace("'", "\\'") + "'"


def main() -> int:
    for locale in LOCALES:
        path = ROOT / "frontend" / "src" / "i18n" / "locales" / f"{locale}.ts"
        text = io.open(path, encoding="utf-8").read()
        if "descDocumentWorkflows" in text:
            continue
        anchor = "    panel: {"
        idx = text.index(anchor) + len(anchor)
        block = [""]
        for k, v in COPY[locale].items():
            block.append(f"      {k}: {quote(v)},")
        text = text[:idx] + "\n".join(block) + text[idx:]
        io.open(path, "w", encoding="utf-8", newline="").write(text)
        print(f"{locale}: added")
    return 0


if __name__ == "__main__":
    sys.exit(main())
