#!/usr/bin/env python3
"""
阶段 5 外部真环境（OA/ERP/IM/健康体检面板）非侵入联调自检脚本（任务160/A86）。

设计原则：
  - 零侵入、只读：绝不向业务库写入或修改业务状态；
  - 安全默认：当外部环境凭据环境变量未设置时，优雅 SKIP 并输出明确配置指引，绝不伪造成功；
  - 零泄漏：检查 `/api/v1/system/health-overview` 响应是否包含任何常见敏感凭据模式；
  - IM 回调 Fail-Closed 实测：发送未签名/伪造签名请求验证必拒（401/403）。

用法：
  python scripts/verify-stage5-external.py --base-url http://127.0.0.1:18080 \
    --admin-email admin@fengfan.local --admin-password '...'
"""

from __future__ import annotations

import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
from typing import Any

_SEC_KEY_PAT = (
    r"[a-z0-9_-]*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|"
    r"private[_-]?key|encrypt[_-]?key|aes[_-]?key|authorization|credential|dsn)[a-z0-9_-]*"
)

SECRET_LEAK_RE = re.compile(
    rf'(?i:"{_SEC_KEY_PAT}"\s*:\s*"(?!\*\*\*")(?:[^"\\]|\\.)+(?:"|\\?$))|'
    rf'(?i:\\"{_SEC_KEY_PAT}\\"\s*:\s*\\"(?!\*\*\*\\")(?:[^"\\]|\\[^"])+(?:\\"|\\?$))|'
    rf"(?i:\b{_SEC_KEY_PAT}\s*[=:]\s*'(?!\*\*\*')(?:[^'\\]|\\.)+(?:'|\\?$))|"
    rf'(?i:\b{_SEC_KEY_PAT}\s*[=:]\s*"(?!\*\*\*")(?:[^"\\]|\\.)+(?:"|\\?$))|'
    rf"(?i:\b{_SEC_KEY_PAT}\s*[=:]\s*(?!\*\*\*(?:\s|$|,|;|\"|'|}}|\])|Bearer\b|Basic\b)[^\s,;\"'}}\]]+)|"
    r"[a-zA-Z][a-zA-Z0-9+.-]*://(?:[^\s@\"']*):(?!\*\*\*@)[^\s\"']+@(?:[A-Za-z0-9._-]+(?::\d+)?|\[[0-9a-fA-F:]+\](?::\d+)?)|"
    r"(?:^|[\s\"',;(])(?:[^\s\"',;():]*):(?!\*\*\*@)[^\s\"']+@[a-zA-Z][a-zA-Z0-9_-]*\([^)]*\)|"
    r"\b(?:(?:sk|pk|rk)[-_]|ghp_|xox[bp]-|eyJ)[A-Za-z0-9._-]{6,}\b|"
    r"(?i:\b(?:Bearer|Basic)\s+(?!\*\*\*(?:\s|$))[A-Za-z0-9._~+/=-]{6,})"
)

_SANITIZE_ESC_JSON_RE = re.compile(rf'(?i)(\\"{_SEC_KEY_PAT}\\"\s*:\s*)\\"(?:[^"\\]|\\[^"])*(?:\\"|\\?$)')
_SANITIZE_JSON_RE = re.compile(rf'(?i)("{_SEC_KEY_PAT}"\s*:\s*)"(?:[^"\\]|\\.)*(?:"|\\?$)')
_SANITIZE_SQ_RE = re.compile(rf"(?i)\b({_SEC_KEY_PAT}\s*[=:]\s*)'(?:[^'\\]|\\.)*(?:'|\\?$)")
_SANITIZE_DQ_RE = re.compile(rf'(?i)\b({_SEC_KEY_PAT}\s*[=:]\s*)"(?:[^"\\]|\\.)*(?:"|\\?$)')
_SANITIZE_URL_RE = re.compile(r"([a-zA-Z][a-zA-Z0-9+.-]*://)([^\s'\"`]*):([^\s'\"`]+)@([A-Za-z0-9._-]+(?::\d+)?|\[[0-9a-fA-F:]+\](?::\d+)?)")
_SANITIZE_MYSQL_RE = re.compile(r"(?i)(^|[\s'\"`,;(])([^\s'\"`,;():]*):([^\s'\"`]+)@([a-zA-Z][a-zA-Z0-9_-]*\([^)]*\))")
_SANITIZE_AUTH_RE = re.compile(r"(?i)\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]+")
_SANITIZE_KV_RE = re.compile(rf"(?i)\b({_SEC_KEY_PAT}\s*[=:]\s*)([^\s,;'\"}}\]]+)")
_SANITIZE_PREFIX_RE = re.compile(r"\b(?:(?:sk|pk|rk)[-_]|ghp_|xox[bp]-|eyJ)[A-Za-z0-9._-]{6,}\b")


def sanitize_secret_text(text: str, extra_secrets: list[str] | None = None) -> str:
    s = text or ""
    for sec in extra_secrets or ():
        if sec:
            s = s.replace(sec, "***")
            s = s.replace(urllib.parse.quote(sec, safe=""), "***")
            s = s.replace(urllib.parse.quote_plus(sec), "***")
    s = _SANITIZE_ESC_JSON_RE.sub(r'\1\\"***\\"', s)
    s = _SANITIZE_JSON_RE.sub(r'\1"***"', s)
    s = _SANITIZE_SQ_RE.sub(r"\1'***'", s)
    s = _SANITIZE_DQ_RE.sub(r'\1"***"', s)
    s = _SANITIZE_URL_RE.sub(r"\1***:***@\4", s)
    s = _SANITIZE_MYSQL_RE.sub(r"\1***:***@\4", s)
    s = _SANITIZE_AUTH_RE.sub(r"\1 ***", s)
    s = _SANITIZE_KV_RE.sub(r"\1***", s)
    s = _SANITIZE_PREFIX_RE.sub("***", s)
    return s


def _split_pg_dsn_password(pg_dsn: str) -> tuple[str, str, list[str]]:
    """Strip password from PostgreSQL URI/libpq DSN so psql never receives plaintext in argv."""
    secrets: list[str] = []
    if "://" in pg_dsn:
        try:
            parts = urllib.parse.urlsplit(pg_dsn)
            if parts.password is not None:
                raw_pw = parts.password
                dec_pw = urllib.parse.unquote(raw_pw)
                secrets = [s for s in (raw_pw, dec_pw) if s]
                user_part = parts.username or ""
                host_part = parts.hostname or ""
                if ":" in host_part and not host_part.startswith("["):
                    host_part = f"[{host_part}]"
                port_part = f":{parts.port}" if parts.port is not None else ""
                auth_prefix = f"{user_part}@" if user_part else ""
                netloc = f"{auth_prefix}{host_part}{port_part}"
                safe_dsn = urllib.parse.urlunsplit((parts.scheme, netloc, parts.path, parts.query, parts.fragment))
                return safe_dsn, dec_pw, secrets
            return pg_dsn, "", []
        except ValueError:
            m = re.match(r"^([a-zA-Z][a-zA-Z0-9+.-]*://)([^\s@:]*):([^\s@]+)@(.+)$", pg_dsn)
            if m:
                raw_pw = m.group(3)
                dec_pw = urllib.parse.unquote(raw_pw)
                secrets = [s for s in (raw_pw, dec_pw) if s]
                user_prefix = f"{m.group(2)}@" if m.group(2) else ""
                safe_dsn = f"{m.group(1)}{user_prefix}{m.group(4)}"
                return safe_dsn, dec_pw, secrets
            return pg_dsn, "", []

    m = re.search(r"(?:^|\s)password\s*=\s*(?:'([^']*)'|\"([^\"]*)\"|([^\s]+))", pg_dsn, re.IGNORECASE)
    if m:
        pw = next((g for g in m.groups() if g is not None), "")
        safe_dsn = re.sub(r"(?:^|\s)password\s*=\s*(?:'[^']*'|\"[^\"]*\"|[^\s]+)", "", pg_dsn, flags=re.IGNORECASE).strip()
        return safe_dsn, pw, [pw] if pw else []
    return pg_dsn, "", []


def _iter_string_leaves(obj: Any):
    if isinstance(obj, str):
        yield obj
    elif isinstance(obj, dict):
        for v in obj.values():
            yield from _iter_string_leaves(v)
    elif isinstance(obj, (list, tuple)):
        for item in obj:
            yield from _iter_string_leaves(item)


def _is_loopback_host(url: str) -> bool:
    host = (urllib.parse.urlparse(url).hostname or "").lower()
    return host in ("127.0.0.1", "localhost", "::1")


def http_json(
    url: str,
    method: str = "GET",
    payload: dict[str, Any] | None = None,
    headers: dict[str, str] | None = None,
    timeout: int = 10,
) -> tuple[int, Any, str]:
    data = json.dumps(payload, ensure_ascii=False).encode("utf-8") if payload is not None else None
    req = urllib.request.Request(url, data=data, method=method)
    if payload is not None:
        req.add_header("Content-Type", "application/json; charset=utf-8")
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    opener = (
        urllib.request.build_opener(urllib.request.ProxyHandler({}))
        if _is_loopback_host(url)
        else urllib.request.build_opener()
    )
    try:
        with opener.open(req, timeout=timeout) as resp:
            raw = resp.read().decode("utf-8", errors="replace")
            try:
                return resp.status, json.loads(raw), raw
            except json.JSONDecodeError:
                return resp.status, None, raw
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", errors="replace")
        try:
            return e.code, json.loads(raw), raw
        except json.JSONDecodeError:
            return e.code, None, raw
    except Exception as e:
        return 0, None, str(e)


def probe_external_db() -> dict[str, Any]:
    pg_dsn = os.environ.get("STAGE5_EXT_PG_DSN", "").strip()
    mysql_dsn = os.environ.get("STAGE5_EXT_MYSQL_DSN", "").strip()
    if not pg_dsn and not mysql_dsn:
        return {
            "name": "external_oa_erp_readonly_probe",
            "status": "SKIP",
            "detail": (
                "未配置 STAGE5_EXT_PG_DSN / STAGE5_EXT_MYSQL_DSN，已跳过外部库直连只读探测。"
                "联调时请设置只读连接串（例如 STAGE5_EXT_PG_DSN='postgres://oa_ro:...@host:5432/oa?sslmode=disable'）。"
            ),
        }

    notes: list[str] = []
    verified_count = 0
    if pg_dsn:
        safe_pg_dsn, pg_password, pg_secrets = _split_pg_dsn_password(pg_dsn)
        psql = shutil.which("psql")
        if not psql:
            notes.append("PG: psql CLI 未在 PATH，跳过直连")
        else:
            run_env = os.environ.copy()
            if pg_password:
                run_env["PGPASSWORD"] = pg_password
            try:
                p = subprocess.run(
                    [psql, safe_pg_dsn, "-v", "ON_ERROR_STOP=1", "-c", "SELECT 1 AS ok;"],
                    capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=10, env=run_env,
                )
            except subprocess.TimeoutExpired:
                return {
                    "name": "external_oa_erp_readonly_probe",
                    "status": "FAIL",
                    "detail": "PG 只读探测超时（>10s）",
                }
            if p.returncode != 0:
                err_msg = sanitize_secret_text((p.stderr or p.stdout or "").strip(), pg_secrets)[:240]
                return {
                    "name": "external_oa_erp_readonly_probe",
                    "status": "FAIL",
                    "detail": f"PG 只读探测失败: {err_msg}",
                }
            verified_count += 1
            notes.append("PG SELECT 1 OK")

    if mysql_dsn:
        notes.append("MySQL DSN 已检出（脚本未内置 mysql CLI 直连探测，请配合系统 DataSources 页面点击「连接测试」验证只读认证）")

    if verified_count == 0:
        return {
            "name": "external_oa_erp_readonly_probe",
            "status": "SKIP",
            "detail": "; ".join(notes),
        }
    return {"name": "external_oa_erp_readonly_probe", "status": "PASS", "detail": "; ".join(notes)}


def probe_im_callbacks_fail_closed(base_url: str) -> dict[str, Any]:
    base = base_url.rstrip("/")
    failures: list[str] = []
    for ch in ("dingtalk", "feishu", "wecom"):
        code, _, raw = http_json(
            f"{base}/api/v1/im/callbacks/{ch}/approval",
            method="POST",
            payload={"external_user_id": "forged-user", "action_nonce": "nonexistent-nonce", "decision": "approve"},
        )
        if code not in (401, 403):
            failures.append(f"{ch}: expected 401/403 on forged/unconfigured callback, got {code} ({sanitize_secret_text(raw)[:120]})")
    if failures:
        return {"name": "im_callbacks_fail_closed", "status": "FAIL", "detail": "; ".join(failures)}
    return {
        "name": "im_callbacks_fail_closed",
        "status": "PASS",
        "detail": "dingtalk / feishu / wecom 伪造或未配置签名请求均严格返回 401/403 拒绝（Fail-Closed）",
    }


def probe_health_overview(base_url: str, token: str, email: str, password: str) -> dict[str, Any]:
    base = base_url.rstrip("/")
    tok = token.strip()
    if not tok and email and password:
        code, data, raw = http_json(
            f"{base}/api/v1/auth/login",
            method="POST",
            payload={"email": email, "password": password},
        )
        if code != 200 or not isinstance(data, dict) or not data.get("token"):
            return {"name": "health_overview_probe", "status": "FAIL", "detail": f"管理员登录失败 rc={code}: {sanitize_secret_text(raw, [password])[:200]}"}
        tok = data["token"]

    if not tok:
        return {
            "name": "health_overview_probe",
            "status": "SKIP",
            "detail": "未提供 --token 或 --admin-email/--admin-password，已跳过 /system/health-overview 探活检查。",
        }

    code, data, raw = http_json(
        f"{base}/api/v1/system/health-overview/probe",
        method="POST",
        payload={},
        headers={"Authorization": f"Bearer {tok}"},
    )
    if code != 200 or not isinstance(data, dict):
        return {"name": "health_overview_probe", "status": "FAIL", "detail": f"POST /system/health-overview/probe rc={code}: {sanitize_secret_text(raw, [tok])[:240]}"}

    if any(SECRET_LEAK_RE.search(leaf) for leaf in _iter_string_leaves(data)):
        return {"name": "health_overview_probe", "status": "FAIL", "detail": "检测到健康体检响应存在疑似明文凭据/密钥泄漏！"}

    comps = (data.get("data") or {}).get("components") or []
    summary = ", ".join(f"{c.get('key')}={c.get('status')}" for c in comps)
    if len(comps) != 7:
        return {"name": "health_overview_probe", "status": "FAIL", "detail": f"期望 7 个组件，实际返回 {len(comps)}: {summary}"}

    return {
        "name": "health_overview_probe",
        "status": "PASS",
        "detail": f"7 组件探活返回且零敏感泄漏: {summary}",
    }


def main() -> int:
    ap = argparse.ArgumentParser(description="Stage 5 non-invasive external environment verification")
    ap.add_argument("--base-url", default=os.environ.get("WEKNORA_BASE_URL", "http://127.0.0.1:8080"))
    ap.add_argument("--token", default=os.environ.get("WEKNORA_ADMIN_TOKEN", ""))
    ap.add_argument("--admin-email", default=os.environ.get("WEKNORA_ADMIN_EMAIL", ""))
    ap.add_argument("--admin-password", default=os.environ.get("WEKNORA_ADMIN_PASSWORD", ""))
    ap.add_argument("--json-report", default="")
    args = ap.parse_args()

    checks = [
        probe_external_db(),
        probe_im_callbacks_fail_closed(args.base_url),
        probe_health_overview(args.base_url, args.token, args.admin_email, args.admin_password),
    ]

    failed = 0
    for c in checks:
        print(f"[{c['status']}] {c['name']}: {c['detail']}")
        if c["status"] == "FAIL":
            failed += 1

    if args.json_report:
        with open(args.json_report, "w", encoding="utf-8") as fh:
            json.dump(checks, fh, ensure_ascii=False, indent=2)

    return 1 if failed > 0 else 0


if __name__ == "__main__":
    raise SystemExit(main())
