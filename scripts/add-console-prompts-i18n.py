#!/usr/bin/env python3
"""任务193/A104：给 6 语言补 officeShell.console.prompts.* 引导词。"""

from __future__ import annotations

import io
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
LOCALES = ["zh-CN", "zh-TW", "en-US", "ja-JP", "ko-KR", "ru-RU"]

COPY = {
    "zh-CN": {
        "knowledgeBase": "帮我找一下公司制度里关于这件事的规定",
        "agents": "有哪些智能体能帮我处理这类任务",
        "documentWorkflows": "列出等我审批的公文",
        "myCollaboration": "列出等我处理的事项和待回复的批示",
        "automations": "列出等我授权的自动化运行",
        "artifacts": "列出我最近生成的产物",
        "toolbox": "看看工具箱里有哪些技能和 MCP 服务",
        "operations": "看一下本周的运营统计概况",
        "externalDataSources": "数据中台现在接了哪些库",
        "knowledgeQuality": "列出最近没人搜到的文档",
        "health": "平台现在健康吗，有没有异常",
        "organizations": "列出公司现在的部门与人数",
        "settings": "我可以在系统设置里配置什么",
    },
    "zh-TW": {
        "knowledgeBase": "幫我找一下公司制度裡關於這件事的規定",
        "agents": "有哪些智慧體能幫我處理這類任務",
        "documentWorkflows": "列出等我審批的公文",
        "myCollaboration": "列出等我處理的事項和待回覆的批示",
        "automations": "列出等我授權的自動化執行",
        "artifacts": "列出我最近產生的產物",
        "toolbox": "看看工具箱裡有哪些技能和 MCP 服務",
        "operations": "看一下本週的營運統計概況",
        "externalDataSources": "資料中台現在接了哪些庫",
        "knowledgeQuality": "列出最近沒人搜到的文件",
        "health": "平台現在健康嗎，有沒有異常",
        "organizations": "列出公司現在的部門與人數",
        "settings": "我可以在系統設定裡配置什麼",
    },
    "en-US": {
        "knowledgeBase": "Find the company policy about this",
        "agents": "Which agents can handle this kind of task",
        "documentWorkflows": "List the documents waiting for my review",
        "myCollaboration": "List what is waiting for me and the directives I owe a reply to",
        "automations": "List the automation runs waiting for my approval",
        "artifacts": "List my recent artifacts",
        "toolbox": "What skills and MCP services are in the toolbox",
        "operations": "Show this week's operations summary",
        "externalDataSources": "Which databases is the data hub connected to",
        "knowledgeQuality": "List the documents nobody retrieved recently",
        "health": "Is the platform healthy right now",
        "organizations": "List the company's departments and headcounts",
        "settings": "What can I configure in system settings",
    },
    "ja-JP": {
        "knowledgeBase": "これに関する社内規程を探して",
        "agents": "この種の作業を任せられるエージェントは",
        "documentWorkflows": "承認待ちの文書を一覧にして",
        "myCollaboration": "自分の対応待ちと返信待ちの指示を一覧にして",
        "automations": "承認待ちの自動化実行を一覧にして",
        "artifacts": "最近生成した成果物を一覧にして",
        "toolbox": "ツールボックスにどんなスキルと MCP サービスがあるか",
        "operations": "今週の運用統計の概要を見せて",
        "externalDataSources": "データハブは今どのデータベースに接続しているか",
        "knowledgeQuality": "最近誰も検索していない文書を一覧にして",
        "health": "プラットフォームは今正常か、異常はあるか",
        "organizations": "会社の部門と人数を一覧にして",
        "settings": "システム設定で何を設定できるか",
    },
    "ko-KR": {
        "knowledgeBase": "이 일에 관한 사내 규정을 찾아 줘",
        "agents": "이런 작업을 처리할 수 있는 에이전트는",
        "documentWorkflows": "승인 대기 중인 문서를 나열해 줘",
        "myCollaboration": "내가 처리할 일과 답변할 지시를 나열해 줘",
        "automations": "승인 대기 중인 자동화 실행을 나열해 줘",
        "artifacts": "최근에 생성한 산출물을 나열해 줘",
        "toolbox": "툴박스에 어떤 스킬과 MCP 서비스가 있는지",
        "operations": "이번 주 운영 통계 개요를 보여 줘",
        "externalDataSources": "데이터 허브가 지금 어떤 DB에 연결되어 있는지",
        "knowledgeQuality": "최근 아무도 검색하지 않은 문서를 나열해 줘",
        "health": "플랫폼이 지금 정상인지, 이상은 없는지",
        "organizations": "회사의 부서와 인원을 나열해 줘",
        "settings": "시스템 설정에서 무엇을 구성할 수 있는지",
    },
    "ru-RU": {
        "knowledgeBase": "Найди внутренний регламент по этому вопросу",
        "agents": "Какие агенты могут взяться за такую задачу",
        "documentWorkflows": "Перечисли документы, ожидающие моего согласования",
        "myCollaboration": "Перечисли, что меня ждёт и на какие поручения нужен ответ",
        "automations": "Перечисли запуски автоматизаций, ожидающие подтверждения",
        "artifacts": "Перечисли мои недавние результаты",
        "toolbox": "Какие навыки и MCP-сервисы есть в инструментарии",
        "operations": "Покажи сводку по эксплуатации за неделю",
        "externalDataSources": "К каким базам подключён дата-хаб",
        "knowledgeQuality": "Перечисли документы, которые давно никто не находил",
        "health": "Платформа сейчас в порядке, есть ли сбои",
        "organizations": "Перечисли отделы компании и число сотрудников",
        "settings": "Что можно настроить в системных настройках",
    },
}


def quote(v: str) -> str:
    return "'" + v.replace("'", "\\'") + "'"


def main() -> int:
    for locale in LOCALES:
        path = ROOT / "frontend" / "src" / "i18n" / "locales" / f"{locale}.ts"
        text = io.open(path, encoding="utf-8").read()
        if f"{locale}-prompts" in text:
            continue
        anchor = "      allHistory:"
        idx = text.index(anchor)
        block = ["      prompts: {"]
        for key, val in COPY[locale].items():
            block.append(f"        {key}: {quote(val)},")
        block.append("      },")
        text = text[:idx] + "\n".join(block) + "\n" + text[idx:]
        io.open(path, "w", encoding="utf-8", newline="").write(text)
        print(f"{locale}: prompts added")
    return 0


if __name__ == "__main__":
    sys.exit(main())
