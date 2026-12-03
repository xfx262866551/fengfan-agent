#!/usr/bin/env python3
"""任务193/A104：补 officeShell.panel.* 与 officeShell.miniPip.* 的 6 语言键。"""

from __future__ import annotations

import io
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
LOCALES = ["zh-CN", "zh-TW", "en-US", "ja-JP", "ko-KR", "ru-RU"]

COPY = {
    "zh-CN": {"panel": {"empty": "暂时没有需要处理的事项", "openFull": "打开完整页"},
              "miniPip": {"backToOffice": "返回办公室"}},
    "zh-TW": {"panel": {"empty": "暫時沒有需要處理的事項", "openFull": "開啟完整頁"},
              "miniPip": {"backToOffice": "返回辦公室"}},
    "en-US": {"panel": {"empty": "Nothing needs your attention right now", "openFull": "Open the full page"},
              "miniPip": {"backToOffice": "Back to the office"}},
    "ja-JP": {"panel": {"empty": "今のところ対応が必要なものはありません", "openFull": "フルページを開く"},
              "miniPip": {"backToOffice": "オフィスに戻る"}},
    "ko-KR": {"panel": {"empty": "지금 처리할 일이 없습니다", "openFull": "전체 페이지 열기"},
              "miniPip": {"backToOffice": "사무실로 돌아가기"}},
    "ru-RU": {"panel": {"empty": "Сейчас ничего не требует внимания", "openFull": "Открыть полную страницу"},
              "miniPip": {"backToOffice": "Вернуться в офис"}},
}


def quote(v: str) -> str:
    return "'" + v.replace("'", "\\'") + "'"


def main() -> int:
    for locale in LOCALES:
        path = ROOT / "frontend" / "src" / "i18n" / "locales" / f"{locale}.ts"
        text = io.open(path, encoding="utf-8").read()
        if "  officeShell: {" not in text:
            print(f"{locale}: officeShell missing", file=sys.stderr)
            return 1
        idx = text.index("  officeShell: {")
        block = ["    panel: {"]
        for k, v in COPY[locale]["panel"].items():
            block.append(f"      {k}: {quote(v)},")
        block.append("    },")
        block.append("    miniPip: {")
        for k, v in COPY[locale]["miniPip"].items():
            block.append(f"      {k}: {quote(v)},")
        block.append("    },")
        text = text[: idx + len("  officeShell: {")] + "\n" + "\n".join(block) + text[idx + len("  officeShell: {"):]
        io.open(path, "w", encoding="utf-8", newline="").write(text)
        print(f"{locale}: added")
    return 0


if __name__ == "__main__":
    sys.exit(main())
