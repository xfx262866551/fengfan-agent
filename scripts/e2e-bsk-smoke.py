#!/usr/bin/env python3
"""
Repeatable live browser smoke harness using browser-skill (`bsk`) (Task 144).

Examples:
  python scripts/e2e-bsk-smoke.py --base-url http://localhost:18080 --out-dir /tmp/bsk-smoke
  python scripts/e2e-bsk-smoke.py --base-url http://127.0.0.1:18080 --skip-login --authenticated --session-url http://127.0.0.1:18080/platform/chat/<id>
"""

from __future__ import annotations

import argparse
import json
import re
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path

RAW_I18N_RE = (
    r"(?:agentStream\.tools\.|externalDataSources\.|common\.saved|marketingImage\."
    r"|organization\.|automation\.|documentWorkflows?\.|operations\.|evalPanel\."
    r"|toolbox\.|integrations\.|chat\.canvas\.)"
)


def _bsk(*args: str, timeout: int = 45) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        ["bsk", *args],
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        timeout=timeout,
    )


def _detect_browser(explicit: str) -> str:
    if explicit:
        return explicit
    p = _bsk("browsers")
    if p.returncode != 0:
        raise RuntimeError(f"bsk browsers failed: {p.stderr or p.stdout}")
    for line in p.stdout.splitlines()[1:]:
        parts = line.split()
        if parts:
            return parts[0]
    raise RuntimeError("No connected browser found in `bsk browsers` (open Chrome + extension first).")


def _sync_obs(sid: str) -> str:
    p = _bsk("sync", "--session", sid, "--json")
    if p.returncode != 0:
        raise RuntimeError(f"bsk sync failed: {p.stderr or p.stdout}")
    data = json.loads(p.stdout)
    return str(data["observation_id"])


def _eval_json(sid: str, expr: str) -> dict:
    p = _bsk("evaluate", "--session", sid, "--unverified", expr, "--json")
    if p.returncode != 0:
        raise RuntimeError(f"bsk evaluate failed: {p.stderr or p.stdout}")
    return json.loads(p.stdout).get("value")


def _open_session(url: str, browser_id: str, width: int = 1440, height: int = 900) -> str:
    _bsk("session", "stop", "--all")
    time.sleep(0.3)
    p = _bsk("open", url, "--browser", browser_id, "--width", str(width), "--height", str(height))
    m = re.search(r"session=([a-z0-9]+)", p.stdout)
    if not m:
        sl = _bsk("session", "list")
        m = re.search(rf"^([a-z0-9]+)\s+{re.escape(browser_id)}", sl.stdout, re.M)
    if not m:
        raise RuntimeError(f"Failed to open bsk session at {url}: {p.stdout} {p.stderr}")
    return m.group(1)


def _check_console_clean(sid: str) -> list[dict]:
    p = _bsk("debug", "console", "--session", sid)
    if p.returncode != 0:
        raise RuntimeError(f"bsk debug console failed: {p.stderr or p.stdout}")
    items = json.loads(p.stdout).get("console", [])
    return [
        c
        for c in items
        if c.get("level") in ("error", "warning") and "Autofocus" not in str(c.get("text", ""))
    ]


def _verify_login_smoke(base_url: str, browser_id: str, out_dir: Path) -> None:
    sid = _open_session(f"{base_url.rstrip('/')}/login", browser_id, 1440, 900)
    try:
        _bsk("debug", "start", "--session", sid)
        time.sleep(2.0)
        _sync_obs(sid)
        state = _eval_json(
            sid,
            """(() => ({
              path: location.pathname,
              imgs: Array.from(document.querySelectorAll('.swiper-slide img')).map(i => ({ alt: i.alt, complete: i.complete, nw: i.naturalWidth })),
              rawKeys: document.body.innerText.match(/"""
            + RAW_I18N_RE
            + """/g) || []
            }))()""",
        )
        if state.get("path") != "/login":
            raise AssertionError(f"Expected /login (unauthenticated origin), landed on {state.get('path')}")
        if state.get("rawKeys"):
            raise AssertionError(f"Raw i18n keys leaked on /login: {state['rawKeys']}")
        if not state.get("imgs") or any((not i["complete"] or i["nw"] <= 0) for i in state["imgs"]):
            raise AssertionError(f"Login SVG images failed to load: {state.get('imgs')}")

        svg_check = _eval_json(
            sid,
            """(async () => {
              const srcs = [...new Set(Array.from(document.querySelectorAll('.swiper-slide img')).map(i => i.src))];
              const hits = [];
              for (const u of srcs) {
                const t = await (await fetch(u)).text();
                if (/weknora|bm25|tf-idf/i.test(t)) hits.push(u);
              }
              return { count: srcs.length, hits };
            })()""",
        )
        if svg_check["count"] < 4 or svg_check["hits"]:
            raise AssertionError(f"Login SVG brand/count check failed: {svg_check}")

        def snap_viewport(width: int, height: int) -> None:
            obs = _sync_obs(sid)
            _bsk("window", "resize", "--session", sid, "--observation", obs, "--width", str(width), "--height", str(height))
            time.sleep(0.5)
            for idx in range(4):
                _eval_json(
                    sid,
                    f"(() => {{ const s = document.querySelector('.swiper')?.swiper; if (s) {{ s.autoplay?.stop(); s.slideToLoop({idx}, 0); }} return s ? s.realIndex : -1; }})()",
                )
                time.sleep(0.4)
                _sync_obs(sid)
                png = out_dir / f"login_{width}x{height}_slide{idx + 1}.png"
                p = _bsk("screenshot", "--session", sid, "--out", str(png))
                if p.returncode != 0 or not png.is_file():
                    raise RuntimeError(f"Screenshot failed at {width}x{height} slide {idx+1}: {p.stderr}")

        snap_viewport(1440, 900)
        snap_viewport(1280, 720)
        errs = _check_console_clean(sid)
        if errs:
            raise AssertionError(f"Console errors/warnings on /login: {errs[:5]}")
        print(f"[PASS] Login SVG 4-slide smoke at 1440x900 & 1280x720 -> {out_dir}")
    finally:
        _bsk("debug", "stop", "--session", sid)
        _bsk("close", "--session", sid)


def _verify_authenticated_smoke(
    base_url: str,
    browser_id: str,
    session_url: str,
    out_dir: Path,
    workbench: bool = False,
) -> None:
    base = base_url.rstrip("/")
    sid = _open_session(f"{base}/platform/creatChat", browser_id, 1440, 900)
    try:
        _bsk("debug", "start", "--session", sid)
        time.sleep(2.5)
        _sync_obs(sid)

        def nav_and_check(url: str, expr: str) -> dict:
            obs = _sync_obs(sid)
            p = _bsk("navigate", "--session", sid, "--observation", obs, url)
            if p.returncode != 0:
                raise RuntimeError(f"Navigate to {url} failed: {p.stderr}")
            time.sleep(2.5)
            _sync_obs(sid)
            return _eval_json(sid, expr)

        cc = _eval_json(
            sid,
            """(() => ({
              path: location.pathname,
              canvasOpen: !!document.querySelector('.chat-canvas-panel'),
              rawKeys: document.body.innerText.match(/"""
            + RAW_I18N_RE
            + """/g) || []
            }))()""",
        )
        if cc.get("path") == "/login":
            raise RuntimeError("Browser not logged in on target origin; log in manually in Chrome first.")
        if cc.get("canvasOpen"):
            raise AssertionError("/platform/creatChat must keep right canvas collapsed")
        if cc.get("rawKeys"):
            raise AssertionError(f"Raw i18n keys on creatChat: {cc['rawKeys']}")

        art = nav_and_check(
            f"{base}/platform/artifacts",
            """(() => ({
              path: location.pathname,
              hasHeading: document.body.innerText.includes('产物'),
              rawKeys: document.body.innerText.match(/"""
            + RAW_I18N_RE
            + """/g) || []
            }))()""",
        )
        if not art.get("hasHeading") or art.get("rawKeys"):
            raise AssertionError(f"Artifacts smoke failed: {art}")

        ds = nav_and_check(
            f"{base}/platform/external-data-sources",
            """(() => ({
              path: location.pathname,
              rawKeys: document.body.innerText.match(/"""
            + RAW_I18N_RE
            + """/g) || []
            }))()""",
        )
        if ds.get("rawKeys"):
            raise AssertionError(f"ExternalDataSources raw i18n keys: {ds['rawKeys']}")

        if workbench:
            workbench_routes = [
                ("organizations", f"{base}/platform/organizations", ["/platform/organizations"]),
                ("automations", f"{base}/platform/automations", ["/platform/automations"]),
                ("document_workflows", f"{base}/platform/document-workflows", ["/platform/document-workflows"]),
                ("marketing_redirect", f"{base}/platform/marketing", ["/platform/creatChat"]),
                ("operations", f"{base}/platform/operations", ["/platform/operations"]),
                ("toolbox", f"{base}/platform/toolbox", ["/platform/toolbox", "/platform/toolbox/skills"]),
                ("settings_api_integration", f"{base}/platform/settings?section=integration-api", ["/platform/settings"]),
            ]
            for slug, route_url, expected_paths in workbench_routes:
                obs = _sync_obs(sid)
                p = _bsk("navigate", "--session", sid, "--observation", obs, route_url)
                if p.returncode != 0:
                    raise RuntimeError(f"Navigate to {route_url} failed: {p.stderr}")
                time.sleep(1.5 if slug == "settings_api_integration" else 2.0)
                _sync_obs(sid)
                res = _eval_json(
                    sid,
                    """(() => {
                      const txt = (document.body.innerText || '').trim();
                      return {
                        path: location.pathname,
                        search: location.search,
                        textLen: txt.length,
                        stuckApiLoading: txt.includes('正在加载 API 集成设置'),
                        rawKeys: txt.match(/"""
                    + RAW_I18N_RE
                    + """/g) || []
                      };
                    })()""",
                )
                _bsk("screenshot", "--session", sid, "--out", str(out_dir / f"workbench_{slug}.png"))
                if res.get("path") not in expected_paths:
                    raise AssertionError(f"Workbench {slug} landed on {res.get('path')}, expected {expected_paths}")
                if (res.get("textLen") or 0) < 20:
                    raise AssertionError(f"Workbench {slug} rendered empty body: {res}")
                if res.get("stuckApiLoading"):
                    raise AssertionError(f"Workbench {slug} still stuck on API integration loading state: {res}")
                if res.get("rawKeys"):
                    raise AssertionError(f"Workbench {slug} raw i18n keys: {res['rawKeys']}")

        if session_url:
            sess = nav_and_check(
                session_url,
                """(() => {
                  const aside = document.querySelector('.chat-canvas-panel');
                  const cImg = aside ? aside.querySelector('img.canvas-image') : null;
                  const cardImgs = Array.from(document.querySelectorAll('.marketing-image-card img, img[alt="生成营销图片"]')).map(i => ({ complete: i.complete, nw: i.naturalWidth }));
                  return {
                    path: location.pathname,
                    canvasOpen: !!aside,
                    asideX: aside ? Math.round(aside.getBoundingClientRect().x) : null,
                    cImgNw: cImg ? cImg.naturalWidth : 0,
                    cardImgs,
                    rawKeys: document.body.innerText.match(/"""
                + RAW_I18N_RE
                + """/g) || []
                  };
                })()""",
            )
            _bsk("screenshot", "--session", sid, "--out", str(out_dir / "auth_session_replay.png"))
            if not sess.get("canvasOpen") or (sess.get("asideX") or 9999) >= 1400:
                raise AssertionError(f"Session replay canvas check failed: {sess}")
            if sess.get("cImgNw", 0) <= 0 and not any(i["nw"] > 0 for i in sess.get("cardImgs", [])):
                raise AssertionError(f"Session replay images failed to load: {sess}")

        errs = _check_console_clean(sid)
        if errs:
            raise AssertionError(f"Authenticated smoke console errors: {errs[:5]}")
        print(f"[PASS] Authenticated platform smoke -> {out_dir}")
    finally:
        _bsk("debug", "stop", "--session", sid)
        _bsk("close", "--session", sid)


def main() -> int:
    ap = argparse.ArgumentParser(description="Live bsk browser E2E smoke test.")
    ap.add_argument("--base-url", default="http://127.0.0.1:18080")
    ap.add_argument("--browser", default="", help="Browser ID from `bsk browsers` (auto-detected if omitted).")
    ap.add_argument("--out-dir", default="", help="Directory for smoke screenshots.")
    ap.add_argument("--skip-login", action="store_true", help="Skip /login carousel check.")
    ap.add_argument("--authenticated", action="store_true", help="Run authenticated /platform/* smoke checks.")
    ap.add_argument(
        "--workbench",
        action="store_true",
        help="Sweep enterprise workbench routes (organizations, automations, document-workflows, marketing redirect, operations, toolbox, settings/API integration) when --authenticated is set.",
    )
    ap.add_argument("--session-url", default="", help="Optional image session URL to verify canvas + card replay.")
    args = ap.parse_args()

    try:
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        health = opener.open(f"{args.base_url.rstrip('/')}/health", timeout=4).read().decode().strip()
        print(f"[INFO] /health -> {health}")
    except Exception as exc:
        print(f"[FAIL] {args.base_url}/health unreachable: {exc}", file=sys.stderr)
        return 1

    browser_id = _detect_browser(args.browser)
    out_dir = Path(args.out_dir) if args.out_dir else Path(tempfile.mkdtemp(prefix="bsk-smoke-"))
    out_dir.mkdir(parents=True, exist_ok=True)

    if not args.skip_login:
        _verify_login_smoke(args.base_url, browser_id, out_dir)
    if args.authenticated:
        _verify_authenticated_smoke(
            args.base_url,
            browser_id,
            args.session_url,
            out_dir,
            workbench=args.workbench,
        )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
