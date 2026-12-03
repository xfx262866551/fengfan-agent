#!/usr/bin/env python3
"""任务193/A104：补 commandPalette.quick.office / console（6 语言）。"""

from __future__ import annotations

import io
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
LOCALES = ["zh-CN", "zh-TW", "en-US", "ja-JP", "ko-KR", "ru-RU"]

COPY = {
    "zh-CN": ("返回数字办公室", "展开个人控制台"),
    "zh-TW": ("返回數位辦公室", "展開個人控制台"),
    "en-US": ("Back to the digital office", "Open my console"),
    "ja-JP": ("デジタルオフィスに戻る", "個人コンソールを開く"),
    "ko-KR": ("디지털 오피스로 돌아가기", "개인 콘솔 열기"),
    "ru-RU": ("Вернуться в цифровой офис", "Открыть мою консоль"),
}


def quote(v: str) -> str:
    return "'" + v.replace("'", "\\'") + "'"


def main() -> int:
    for locale in LOCALES:
        path = ROOT / "frontend" / "src" / "i18n" / "locales" / f"{locale}.ts"
        text = io.open(path, encoding="utf-8").read()
        if "      office: '" in text and "      console: '" in text:
            continue
        anchor = "    quick: {"
        idx = text.find(anchor)
        if idx < 0:
            print(f"{locale}: quick missing", file=sys.stderr)
            return 1
        office, console = COPY[locale]
        block = f"\n      office: {quote(office)},\n      console: {quote(console)},"
        insert_at = idx + len(anchor)
        text = text[:insert_at] + block + text[insert_at:]
        io.open(path, "w", encoding="utf-8", newline="").write(text)
        print(f"{locale}: added")
    return 0


if __name__ == "__main__":
    sys.exit(main())
