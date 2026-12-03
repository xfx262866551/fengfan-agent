#!/usr/bin/env python3
"""任务192/A103：给 6 语言补 officeActions 新增条目。

新增的动作与后端 @x-agent 目录一一对应（见 utils/assistantMentions.ts）。
每条都提供 label 与 prompt 两个键，保持 localeKeyAudit 的严格对齐。
"""

from __future__ import annotations

import io
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
LOCALES = ["zh-CN", "zh-TW", "en-US", "ja-JP", "ko-KR", "ru-RU"]

# 每个 locale: {itemKey: (label, prompt)}
COPY = {
    "zh-CN": {
        "myCollaboration": ("看我的协同与批示", "列出等我处理的事项和待回复的批示"),
        "knowledgeQuality": ("看零命中文档", "列出最近没人搜到的文档，我看看该补什么"),
        "myUsage": ("看我的本月用量", "我这个月用了多少 token"),
        "organization": ("看组织架构", "列出公司现在的部门与人数"),
        "auditLog": ("查审计日志", "看一下最近的审计事件"),
    },
    "zh-TW": {
        "myCollaboration": ("看我的協同與批示", "列出等我處理的事項和待回覆的批示"),
        "knowledgeQuality": ("看零命中文件", "列出最近沒人搜到的文件，我看看該補什麼"),
        "myUsage": ("看我的本月用量", "我這個月用了多少 token"),
        "organization": ("看組織架構", "列出公司現在的部門與人數"),
        "auditLog": ("查稽核日誌", "看一下最近的稽核事件"),
    },
    "en-US": {
        "myCollaboration": ("My to-dos and directives", "List what is waiting for me and the directives I owe a reply to"),
        "knowledgeQuality": ("Documents nobody finds", "List the documents nobody retrieved recently so I can improve them"),
        "myUsage": ("My usage this month", "How many tokens have I used this month"),
        "organization": ("Organisation structure", "List the company's departments and headcounts"),
        "auditLog": ("Audit log", "Show the recent audit events"),
    },
    "ja-JP": {
        "myCollaboration": ("自分の対応待ちと指示", "自分の対応待ちと返信待ちの指示を一覧にして"),
        "knowledgeQuality": ("ヒットゼロの文書", "最近誰も検索していない文書を一覧にして"),
        "myUsage": ("今月の利用量", "今月どれだけトークンを使ったか"),
        "organization": ("組織構成", "会社の部門と人数を一覧にして"),
        "auditLog": ("監査ログ", "最近の監査イベントを見せて"),
    },
    "ko-KR": {
        "myCollaboration": ("내 할 일과 지시", "내가 처리할 일과 답변할 지시를 나열해 줘"),
        "knowledgeQuality": ("검색되지 않는 문서", "최근 아무도 검색하지 않은 문서를 나열해 줘"),
        "myUsage": ("이번 달 사용량", "이번 달 토큰을 얼마나 썼는지"),
        "organization": ("조직 구조", "회사의 부서와 인원을 나열해 줘"),
        "auditLog": ("감사 로그", "최근 감사 이벤트를 보여 줘"),
    },
    "ru-RU": {
        "myCollaboration": ("Мои задачи и поручения", "Перечисли, что меня ждёт и на какие поручения нужен ответ"),
        "knowledgeQuality": ("Документы без находок", "Перечисли документы, которые давно никто не находил"),
        "myUsage": ("Мой расход за месяц", "Сколько токенов я израсходовал в этом месяце"),
        "organization": ("Структура организации", "Перечисли отделы компании и число сотрудников"),
        "auditLog": ("Журнал аудита", "Покажи последние события аудита"),
    },
}


def quote(value: str) -> str:
    # 统一用单引号；内部单引号转义。
    return "'" + value.replace("'", "\\'") + "'"


def main() -> int:
    for locale in LOCALES:
        path = ROOT / "frontend" / "src" / "i18n" / "locales" / f"{locale}.ts"
        text = io.open(path, encoding="utf-8").read()
        anchor = "      opsOverview: {"
        if anchor not in text:
            print(f"{locale}: anchor missing", file=sys.stderr)
            return 1
        block = []
        for key, (label, prompt) in COPY[locale].items():
            block.append(f"      {key}: {{")
            block.append(f"        label: {quote(label)},")
            block.append(f"        prompt: {quote(prompt)},")
            block.append("      },")
        insertion = "\n".join(block) + "\n"
        # 插在 opsOverview 块之后（其结束是 "      },\n"）。
        idx = text.index(anchor)
        close = text.index("      },\n", idx) + len("      },\n")
        if f"{locale}-myCollaboration" in text:
            continue
        text = text[:close] + insertion + text[close:]
        io.open(path, "w", encoding="utf-8", newline="").write(text)
        print(f"{locale}: added {len(COPY[locale])} actions")
    return 0


if __name__ == "__main__":
    sys.exit(main())
