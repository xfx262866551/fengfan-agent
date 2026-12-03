#!/usr/bin/env python3
"""任务193/A104：把经典侧栏开关文案放到 officeShell.console 命名空间。

为什么不用 `general.*`：en-US / ja-JP 的 locale 结构里没有顶层 `general`
（这两个语言的 GeneralSettings 文案本就走别的键），而 localeKeyAudit 要求
**六个语言的键完全对齐**。`officeShell.console` 是阶段 8 新增、6 语言齐备的
命名空间，放这里既对齐又不影响既有页面。
"""

from __future__ import annotations

import io
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
LOCALES = ["zh-CN", "zh-TW", "en-US", "ja-JP", "ko-KR", "ru-RU"]

COPY = {
    "zh-CN": ("经典左侧菜单", "默认隐藏左栏，从数字办公室进入各项业务。打开此项可恢复原来的左侧菜单。"),
    "zh-TW": ("經典左側選單", "預設隱藏左欄，從數位辦公室進入各項業務。開啟此項可恢復原本的左側選單。"),
    "en-US": ("Classic sidebar", "The left sidebar is hidden by default; the digital office is the entry point. Turn this on to bring the classic sidebar back."),
    "ja-JP": ("従来の左メニュー", "左側のメニューは既定で非表示で、デジタルオフィスから各機能に入ります。オンにすると従来の左メニューが戻ります。"),
    "ko-KR": ("클래식 좌측 메뉴", "좌측 메뉴는 기본적으로 숨겨져 있고 디지털 오피스에서 각 기능으로 들어갑니다. 켜면 기존 좌측 메뉴가 돌아옵니다."),
    "ru-RU": ("Классическое боковое меню", "Левая панель по умолчанию скрыта, вход в разделы идёт из цифрового офиса. Включите, чтобы вернуть прежнее меню."),
}


def quote(v: str) -> str:
    return "'" + v.replace("'", "\\'") + "'"


def main() -> int:
    for locale in LOCALES:
        path = ROOT / "frontend" / "src" / "i18n" / "locales" / f"{locale}.ts"
        text = io.open(path, encoding="utf-8").read()
        if "classicSidebarDescription" in text:
            continue
        anchor = "    console: {"
        idx = text.find(anchor)
        if idx < 0:
            print(f"{locale}: officeShell.console missing", file=sys.stderr)
            return 1
        label, desc = COPY[locale]
        block = (
            f"\n      classicSidebar: {quote(label)},\n"
            f"      classicSidebarDescription: {quote(desc)},"
        )
        insert_at = idx + len(anchor)
        text = text[:insert_at] + block + text[insert_at:]
        io.open(path, "w", encoding="utf-8", newline="").write(text)
        print(f"{locale}: added")
    return 0


if __name__ == "__main__":
    sys.exit(main())
