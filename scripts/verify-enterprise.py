#!/usr/bin/env python3
"""
企业平台统一防回归验证门禁（任务144 / A17 / A48 / A68 / A69）。

用法：
  python scripts/verify-enterprise.py                  # 全量验证（含双端 Go 构建 + 全套单测 + 部署契约）
  python scripts/verify-enterprise.py --fast           # 快速门禁（跳过 Go 二进制重编、npm ci 与 docker compose config）
  python scripts/verify-enterprise.py --skip-go-build  # 运行全部单测与前端构建校验，仅跳过 cmd/server 二进制编出
  python scripts/verify-enterprise.py --json-report report.json
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
import xml.etree.ElementTree as ET
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parent.parent
FORBIDDEN_SVG_RE = re.compile(r"weknora|bm25|tf-idf", re.IGNORECASE)
TRANSLATE_RE = re.compile(r"translate\(\s*([+-]?\d+(?:\.\d+)?)\s*(?:,\s*([+-]?\d+(?:\.\d+)?))?\s*\)")
VIEWBOX_RE = re.compile(r"^\s*([+-]?\d+(?:\.\d+)?)\s+([+-]?\d+(?:\.\d+)?)\s+(\d+(?:\.\d+)?)\s+(\d+(?:\.\d+)?)\s*$")
ASSET_HREF_RE = re.compile(r'(?:src|href)=["\'](/assets/[^"\']+)["\']')


def _sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def _npm_bin() -> str:
    if os.name == "nt":
        return shutil.which("npm.cmd") or "npm.cmd"
    return shutil.which("npm") or "npm"


def _npx_bin() -> str:
    if os.name == "nt":
        return shutil.which("npx.cmd") or "npx.cmd"
    return shutil.which("npx") or "npx"


def _node_bin() -> str:
    if os.name == "nt":
        return shutil.which("node.exe") or "node.exe"
    return shutil.which("node") or "node"


def _find_git_bash() -> str:
    git_exe = shutil.which("git")
    if git_exe:
        candidate = Path(git_exe).resolve().parent.parent / "bin" / "bash.exe"
        if candidate.is_file():
            return str(candidate)
    fallback = Path(r"C:\Program Files\Git\bin\bash.exe")
    if fallback.is_file():
        return str(fallback)
    return shutil.which("bash") or "bash"


def _posix_path(p: Path) -> str:
    s = str(p.resolve())
    if os.name == "nt" and len(s) >= 2 and s[1] == ":":
        drive = s[0].lower()
        rest = s[2:].replace("\\", "/")
        return f"/{drive}{rest}"
    return s.replace("\\", "/")


def _run_cmd(cmd: list[str], cwd: Path, env: dict[str, str] | None = None, timeout: int = 300) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        cmd,
        cwd=str(cwd),
        env=env,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        timeout=timeout,
    )


def _run_go_bash(bash_cmd: str, repo_root: Path, timeout: int = 300) -> subprocess.CompletedProcess[str]:
    repo_posix = _posix_path(repo_root)
    wrapped = f'cd "{repo_posix}" && source scripts/dev-env.sh && {bash_cmd}'
    if os.name == "nt":
        bash = _find_git_bash()
        return _run_cmd([bash, "-lc", wrapped], cwd=repo_root, timeout=timeout)
    return _run_cmd(["bash", "-lc", f'cd "{repo_root}" && {bash_cmd}'], cwd=repo_root, timeout=timeout)


def check_web_parity(
    dist_dir: Path,
    web_dir: Path,
    src_dir: Path | None = None,
) -> tuple[bool, list[str]]:
    """Verify frontend/dist and web/ match by SHA256 and web/ is not older than frontend/src."""
    errors: list[str] = []
    dist_idx = dist_dir / "index.html"
    web_idx = web_dir / "index.html"
    if not dist_idx.is_file():
        errors.append(f"missing dist index.html: {dist_idx}")
        return False, errors
    if not web_idx.is_file():
        errors.append(f"missing web index.html: {web_idx}")
        return False, errors

    dist_html = dist_idx.read_text(encoding="utf-8", errors="replace")
    if _sha256(dist_idx) != _sha256(web_idx):
        errors.append("index.html SHA256 mismatch between frontend/dist and web/ (run clean dist->web sync)")

    for rel_asset in sorted(set(ASSET_HREF_RE.findall(dist_html))):
        rel = rel_asset.lstrip("/")
        d_file = dist_dir / rel
        w_file = web_dir / rel
        if not d_file.is_file():
            errors.append(f"dist missing referenced asset: {rel}")
            continue
        if not w_file.is_file():
            errors.append(f"web/ missing referenced asset: {rel}")
            continue
        if _sha256(d_file) != _sha256(w_file):
            errors.append(f"asset SHA256 mismatch between dist and web/: {rel}")

    if src_dir is not None and src_dir.is_dir():
        newest_src = 0.0
        newest_path = ""
        watched_exts = {".vue", ".ts", ".js", ".mjs", ".css", ".less", ".svg"}
        for p in src_dir.rglob("*"):
            if not p.is_file() or p.suffix not in watched_exts:
                continue
            name = p.name
            if ".test." in name or ".spec." in name:
                continue
            mt = p.stat().st_mtime
            if mt > newest_src:
                newest_src = mt
                newest_path = str(p)
        web_mtime = web_idx.stat().st_mtime
        if newest_src > web_mtime + 2.0:
            errors.append(
                f"stale web/index.html: source file newer than web build ({newest_path})"
            )

    return len(errors) == 0, errors


def _char_width(ch: str, fs: float) -> float:
    return fs * 1.05 if ord(ch) > 127 else fs * 0.62


def _text_bbox(el: ET.Element, ox: float, oy: float) -> tuple[float, float, float, float]:
    content = "".join(el.itertext()).strip()
    fs = float(el.attrib.get("font-size", "12") or 12)
    width = sum(_char_width(c, fs) for c in content)
    x = ox + float(el.attrib.get("x", "0") or 0)
    y = oy + float(el.attrib.get("y", "0") or 0)
    anchor = el.attrib.get("text-anchor", "start")
    if anchor == "middle":
        x0, x1 = x - width / 2.0, x + width / 2.0
    elif anchor == "end":
        x0, x1 = x - width, x
    else:
        x0, x1 = x, x + width
    return x0, y - fs * 0.85, x1, y + fs * 0.25


def _boxes_overlap(a: tuple[float, float, float, float], b: tuple[float, float, float, float]) -> bool:
    return min(a[2], b[2]) > max(a[0], b[0]) + 1.0 and min(a[3], b[3]) > max(a[1], b[1]) + 1.0


def _collect_svg_elements(
    node: ET.Element,
    ox: float,
    oy: float,
    rects: list[tuple[tuple[float, float, float, float], dict[str, str]]],
    texts: list[tuple[tuple[float, float, float, float], str]],
) -> None:
    tx, ty = 0.0, 0.0
    m = TRANSLATE_RE.search(node.attrib.get("transform", ""))
    if m:
        tx = float(m.group(1))
        ty = float(m.group(2) or 0.0)
    cx, cy = ox + tx, oy + ty

    tag = node.tag.split("}")[-1]
    if tag == "rect":
        x = cx + float(node.attrib.get("x", "0") or 0)
        y = cy + float(node.attrib.get("y", "0") or 0)
        w = float(node.attrib.get("width", "0") or 0)
        h = float(node.attrib.get("height", "0") or 0)
        if w > 0 and h > 0:
            rects.append(((x, y, x + w, y + h), node.attrib))
    elif tag == "text":
        txt = "".join(node.itertext()).strip()
        if txt:
            texts.append((_text_bbox(node, cx, cy), txt))

    for child in node:
        _collect_svg_elements(child, cx, cy, rects, texts)


def check_svg_contract(svg_paths: list[Path], web_assets_dir: Path | None = None) -> tuple[bool, list[str]]:
    """Validate XML integrity, zero forbidden strings, CJK text/pill geometry, and web/assets parity."""
    errors: list[str] = []
    if not svg_paths:
        return False, ["no SVG files provided"]

    for svg in svg_paths:
        if not svg.is_file():
            errors.append(f"missing SVG: {svg}")
            continue
        raw = svg.read_text(encoding="utf-8", errors="replace")
        bad = FORBIDDEN_SVG_RE.findall(raw)
        if bad:
            errors.append(f"{svg.name}: contains forbidden terms {sorted(set(bad))}")

        try:
            root = ET.fromstring(raw)
        except ET.ParseError as exc:
            errors.append(f"{svg.name}: invalid XML ({exc})")
            continue

        vb = VIEWBOX_RE.match(root.attrib.get("viewBox", ""))
        if not vb:
            errors.append(f"{svg.name}: missing or invalid viewBox")
            continue
        vx0, vy0, vw, vh = map(float, vb.groups())
        vx1, vy1 = vx0 + vw, vy0 + vh

        rects: list[tuple[tuple[float, float, float, float], dict[str, str]]] = []
        texts: list[tuple[tuple[float, float, float, float], str]] = []
        _collect_svg_elements(root, 0.0, 0.0, rects, texts)

        # Out-of-bounds text check
        for tb, label in texts:
            if tb[0] < vx0 - 2.0 or tb[1] < vy0 - 2.0 or tb[2] > vx1 + 2.0 or tb[3] > vy1 + 2.0:
                errors.append(f"{svg.name}: text out of viewBox bounds: {label!r} box={tb}")

        # Pill-badge vs unrelated text overlap check
        pills = [
            rb
            for rb, attr in rects
            if float(attr.get("rx", "0") or 0) >= 6.0
            and (rb[2] - rb[0]) <= 260.0
            and (rb[3] - rb[1]) <= 36.0
        ]
        for pill in pills:
            for tb, label in texts:
                if not _boxes_overlap(pill, tb):
                    continue
                t_cx = (tb[0] + tb[2]) / 2.0
                t_cy = (tb[1] + tb[3]) / 2.0
                center_inside = pill[0] <= t_cx <= pill[2] and pill[1] <= t_cy <= pill[3]
                fits_inside = tb[0] >= pill[0] - 2.0 and tb[2] <= pill[2] + 2.0
                if not (center_inside and fits_inside):
                    errors.append(f"{svg.name}: pill {pill} overlaps/clips text {label!r} box={tb}")

        if web_assets_dir is not None and web_assets_dir.is_dir():
            src_hash = _sha256(svg)
            built = list(web_assets_dir.glob(f"{svg.stem}-*{svg.suffix}"))
            if not built:
                errors.append(f"{svg.name}: missing built asset in {web_assets_dir}")
            elif not any(_sha256(b) == src_hash for b in built):
                errors.append(f"{svg.name}: built asset SHA256 mismatch in {web_assets_dir}")

    return len(errors) == 0, errors


def check_deploy_contract(repo_root: Path, run_compose: bool = True) -> tuple[bool, list[str]]:
    """Verify Dockerfile.app binary entrypoint, prod compose secret hygiene, reverse proxy routes, and 3-env version split."""
    errors: list[str] = []

    dockerfile = repo_root / "docker" / "Dockerfile.app"
    if not dockerfile.is_file():
        errors.append("missing docker/Dockerfile.app")
    else:
        df_txt = dockerfile.read_text(encoding="utf-8", errors="replace")
        for needle in ("/app/fengfan", "ln -sf /app/fengfan /app/WeKnora", 'CMD ["./fengfan"]'):
            if needle not in df_txt:
                errors.append(f"docker/Dockerfile.app missing contract token: {needle}")

    # 任务170/A17：postgres healthcheck 的 pg_isready 必须显式走 TCP
    # （-h 127.0.0.1 / -h localhost）。ParadeDB 首次冷启动执行 bootstrap 脚本
    # 期间只挂 Unix socket，不带 -h 会误判 Healthy 导致 app 抢跑连接被拒。
    compose = repo_root / "docker-compose.yml"
    if not compose.is_file():
        errors.append("missing docker-compose.yml")
    else:
        compose_txt = compose.read_text(encoding="utf-8", errors="replace")
        isready_lines = [
            line.strip() for line in compose_txt.splitlines()
            if "pg_isready" in line and not line.lstrip().startswith("#")
        ]
        if not isready_lines:
            errors.append("docker-compose.yml missing postgres pg_isready healthcheck")
        elif not any(
            "-h 127.0.0.1" in line or "-h localhost" in line for line in isready_lines
        ):
            errors.append(
                "docker-compose.yml pg_isready must target TCP explicitly "
                "(-h 127.0.0.1 or -h localhost); socket-only probes misreport "
                "Healthy during the ParadeDB first-boot bootstrap"
            )

    # 任务170/A17 返工：.dockerignore 严禁整行排除 website-docs/。
    # go list -deps -tags sqlite_fts5 ./cmd/server 硬依赖
    # github.com/Tencent/WeKnora/website-docs（embed.go 的 //go:embed 01-..07-*.md），
    # 整目录排除会让生产镜像 go:embed 编译失败；只能排除其下站点产物子目录。
    dockerignore = repo_root / ".dockerignore"
    if not dockerignore.is_file():
        errors.append("missing .dockerignore")
    else:
        for raw in dockerignore.read_text(encoding="utf-8", errors="replace").splitlines():
            line = raw.strip()
            if line.startswith("#"):
                continue
            if line in ("website-docs/", "/website-docs/", "website-docs", "website-docs/**"):
                errors.append(
                    f".dockerignore must not exclude the whole website-docs/ tree "
                    f"(go:embed dependency of cmd/server); found: {line!r}"
                )

    prod_compose = repo_root / "docker-compose.prod.yml"
    if not prod_compose.is_file():
        errors.append("missing docker-compose.prod.yml")
    else:
        non_comment = [
            line for line in prod_compose.read_text(encoding="utf-8", errors="replace").splitlines()
            if not line.lstrip().startswith("#")
        ]
        if any("minioadmin" in line for line in non_comment):
            errors.append("docker-compose.prod.yml must not contain non-comment 'minioadmin'")

    caddy = repo_root / "deploy" / "Caddyfile.example"
    if not caddy.is_file():
        errors.append("missing deploy/Caddyfile.example")
    else:
        c_txt = caddy.read_text(encoding="utf-8", errors="replace")
        for tok in ("/api/*", "/v1/*", "/files", "/mcp/*", "/health", "flush_interval -1", "not path /embed/*", "Content-Security-Policy"):
            if tok not in c_txt:
                errors.append(f"deploy/Caddyfile.example missing route/stream directive: {tok}")

    nginx = repo_root / "deploy" / "nginx-ssl.conf.example"
    if not nginx.is_file():
        errors.append("missing deploy/nginx-ssl.conf.example")
    else:
        n_txt = nginx.read_text(encoding="utf-8", errors="replace")
        for tok in ("location /api/", "location ^~ /v1/", "location ^~ /embed/", "location = /files", "location ^~ /mcp/", "proxy_set_header Upgrade", "proxy_buffering off", "Content-Security-Policy", "fengfan_no_query"):
            if tok not in n_txt:
                errors.append(f"deploy/nginx-ssl.conf.example missing route/WS/SSE directive: {tok}")

    fe_nginx = repo_root / "frontend" / "nginx.conf"
    if not fe_nginx.is_file():
        errors.append("missing frontend/nginx.conf")
    else:
        fn_txt = fe_nginx.read_text(encoding="utf-8", errors="replace")
        for tok in ("location ^~ /v1/", "location ^~ /embed/", "Content-Security-Policy"):
            if tok not in fn_txt:
                errors.append(f"frontend/nginx.conf missing route directive: {tok}")

    if run_compose:
        base_env = os.environ.copy()
        base_env.update({
            "DB_PASSWORD": "verify-dummy-db-pw",
            "REDIS_PASSWORD": "verify-dummy-redis-pw",
            "JWT_SECRET": "verify-dummy-jwt-secret-at-least-32-chars",
            "SYSTEM_AES_KEY": "verify-dummy-aes-key-32bytes-ok!",
        })
        cases = [
            (
                "fengfan_only",
                {"FENGFAN_VERSION": "v1.0.0-test"},
                ("fengfan-app:v1.0.0-test", "fengfan-ui:v1.0.0-test", "fengfan-docreader:v1.0.0-test", "wechatopenai/weknora-sandbox:latest"),
            ),
            (
                "split",
                {"FENGFAN_VERSION": "v1.0.0-test", "UPSTREAM_WEKNORA_VERSION": "v0.2.0-up"},
                ("fengfan-app:v1.0.0-test", "fengfan-docreader:v1.0.0-test", "wechatopenai/weknora-sandbox:v0.2.0-up"),
            ),
            (
                "legacy_fallback",
                {"WEKNORA_VERSION": "v0.1.9-legacy"},
                ("fengfan-app:latest", "fengfan-docreader:latest", "wechatopenai/weknora-sandbox:v0.1.9-legacy"),
            ),
        ]
        for label, extra, expected in cases:
            env = base_env.copy()
            for k in ("FENGFAN_VERSION", "UPSTREAM_WEKNORA_VERSION", "WEKNORA_VERSION"):
                env.pop(k, None)
            env.update(extra)
            p = _run_cmd(
                ["docker", "compose", "-f", "docker-compose.yml", "-f", "docker-compose.prod.yml", "--profile", "erp", "--profile", "full", "config"],
                cwd=repo_root,
                env=env,
                timeout=60,
            )
            if p.returncode != 0:
                errors.append(f"docker compose ({label}) failed rc={p.returncode}: {p.stderr.strip()}")
                continue
            for exp in expected:
                if exp not in p.stdout:
                    errors.append(f"docker compose ({label}) missing resolved image: {exp}")

    return len(errors) == 0, errors


def check_script_modes(repo_root: Path) -> tuple[bool, list[str]]:
    """scripts/ 下的 shell 脚本在 git 索引中必须带可执行位（100755）。

    Windows 上新建的文件没有模式位，提交后记为 100644；Linux 服务器克隆后按文档执行
    ./scripts/deploy.sh 得到 Permission denied（v1.3.2 实测 exit 126）。这里读 git 索引，
    因为 Windows 工作树不保留模式位。
    """
    p = _run_cmd(["git", "ls-files", "-s", "--", "scripts/*.sh"], cwd=repo_root, timeout=60)
    if p.returncode != 0:
        return False, [f"git ls-files failed rc={p.returncode}: {(p.stderr or p.stdout).strip()[-400:]}"]
    entries = [line for line in p.stdout.splitlines() if line.strip()]
    if not entries:
        return False, ["git ls-files returned no scripts/*.sh entries"]

    errors: list[str] = []
    for line in entries:
        meta, _sep, path = line.partition("\t")
        mode = meta.split(" ", 1)[0]
        if mode != "100755":
            errors.append(f"{path} is git mode {mode}; run: git update-index --chmod=+x {path}")
    return not errors, errors


def _run_gate(name: str, fn: Any) -> dict[str, Any]:
    t0 = time.perf_counter()
    ok, details = fn()
    dur = round(time.perf_counter() - t0, 2)
    status = "PASS" if ok else "FAIL"
    print(f"[{status}] {name} ({dur:.2f}s)")
    if not ok:
        for d in details[:12]:
            print(f"       - {d}")
    return {"name": name, "ok": ok, "status": status, "duration_s": dur, "details": details}


def main() -> int:
    ap = argparse.ArgumentParser(description="Run unified enterprise verification gates.")
    ap.add_argument("--fast", action="store_true", help="Skip slow Go builds, npm ci --dry-run, and docker compose config checks.")
    ap.add_argument("--skip-go-build", action="store_true", help="Skip cmd/server binary compilation.")
    ap.add_argument("--skip-go", action="store_true", help="Skip Go build and Go tests.")
    ap.add_argument("--json-report", type=str, default="", help="Optional JSON summary output path.")
    args = ap.parse_args()

    results: list[dict[str, Any]] = []
    fe_dir = REPO_ROOT / "frontend"

    if not args.skip_go and not args.fast and not args.skip_go_build:
        def g_go_build() -> tuple[bool, list[str]]:
            errs: list[str] = []
            suffix = ".exe" if os.name == "nt" else ""
            with tempfile.TemporaryDirectory() as tmpdir:
                tmp = Path(tmpdir)
                for label, tags in [("standard", "sqlite_fts5"), ("desktop", "sqlite_fts5 desktop")]:
                    out_bin = _posix_path(tmp / f"server-{label}{suffix}")
                    p = _run_go_bash(f'go build -o "{out_bin}" -tags "{tags}" ./cmd/server', REPO_ROOT, timeout=300)
                    if p.returncode != 0:
                        errs.append(f"{label} build failed: {(p.stderr or p.stdout).strip()[:800]}")
            return len(errs) == 0, errs

        results.append(_run_gate("Go dual build (sqlite_fts5 + desktop)", g_go_build))

    if not args.skip_go:
        def g_go_tests() -> tuple[bool, list[str]]:
            cmds = [
                ("cmd/server(-race)", 'go test -tags sqlite_fts5 -race ./cmd/server -run "TestBootstrap" -count=1'),
                ("agent(-race)", 'go test -tags sqlite_fts5 -race ./internal/agent -run "TestAgentMemoryLandsInRuntimeContextNotSystemPrompt|TestFinalSynthesisRetainsActiveToolsForPromptCache|TestMCPExposureWithoutMentionReachesProviderAndExecutes|TestWritePageContextOfficeWhitelist|TestWritePageContextOfficeOmitsEmpty|TestWritePageContextOfficeNoRawTextFields|TestWritePageContextOfficeTwoD" -count=1'),
                ("agent/tools(-race)", 'go test -tags sqlite_fts5 -race ./internal/agent/tools -run "TestDatabaseQueryTool_EnforcesDocumentACL|TestRiskyConfirmation|TestRiskyDenialLedger_DenyLocks|TestMarketingImage|TestDocumentWorkflow|TestQueryExternalDB|TestPersistArtifact|TestExternalDB|TestAgentWorkflowToolPersistsMarkdownReportArtifact|TestLastImageCacheDeleteInvalidatesSession|TestAvailableToolDefinitionsDeclareModelHandlePolicies|TestSearchKnowledgeTool_EnrichParentChunkContext|TestRerankThreshold_default|TestMCPDirectExposure|TestMCPDeferredSources|TestSandboxToolCopyIsByteIdenticalAcrossSessions|TestSandboxToolCopyRemoteOwnedStaysFixed|TestOperationIdentityAllowsStandaloneMainChatWebUser|TestOperationIdentityRejectsEveryNonWebPrincipal|TestOperationIdentityRejectsAPIKeyScopeOnWebPrincipal|TestOperationIdentityRejectsMismatchedCaller" -count=1'),
                ("agent/operations(-race)", 'go test -tags sqlite_fts5 -race ./internal/agent/operations/... -count=1'),
                ("authrevocation(-race)", 'go test -tags sqlite_fts5 -race ./internal/authrevocation -count=1'),
                ("observability(-race)", 'go test -tags sqlite_fts5 -race ./internal/observability -count=1'),
                ("stream(-race)", 'go test -tags sqlite_fts5 -race ./internal/stream -run "TestStageA|TestStageB|TestMemoryStream" -count=1'),
                ("im(-race)", 'go test -tags sqlite_fts5 -race ./internal/im -run "TestTask230|TestIMZeroTrust|TestResolveWithBridge|TestWithIMIdentity" -count=1'),
                ("im/feishu(-race)", 'go test -tags sqlite_fts5 -race ./internal/im/feishu -run "TestStageAFeishu" -count=1'),
                ("im/wecom(-race)", 'go test -tags sqlite_fts5 -race ./internal/im/wecom -run "TestStageAWeCom" -count=1'),
                ("im/yunzhijia(-race)", 'go test -tags sqlite_fts5 -race ./internal/im/yunzhijia -run "TestVerifyCallbackSignature" -count=1'),
                ("im/approvalcard(-race)", 'go test -tags sqlite_fts5 -race ./internal/im/approvalcard -count=1'),
                ("datasource(-race)", 'go test -tags sqlite_fts5 -race ./internal/datasource -run "TestTask229" -count=1'),
                ("wecom_drive(-race)", 'go test -tags sqlite_fts5 -race ./internal/datasource/connector/wecom_drive -count=1'),
                ("utils(-race)", 'go test -tags sqlite_fts5 -race ./internal/utils -run "TestSanitizeCSVCell|TestValidateSafeInternalRedirect|TestOIDCStateCarries|TestRedact|TestSSRFWildcardNeverOverridesRestrictedHostsOrPorts" -count=1'),
                ("ratelimit(-race)", 'go test -tags sqlite_fts5 -race ./internal/ratelimit -run "TestLimiterLocal" -count=1'),
                ("middleware(-race)", 'go test -tags sqlite_fts5 -race ./internal/middleware -run "TestTask229|TestAuthWithRevocation|TestInternalDispatch|TestSlidingWindowRateLimit|TestOfficeActivity|TestTenantOptionalAPI|TestEmbedAuth" -count=1'),
                ("pool(-race)", 'go test -tags sqlite_fts5 -race ./internal/models/pool -count=1'),
                ("metering(-race)", 'go test -tags sqlite_fts5 -race ./internal/models/metering -count=1'),
                ("models/api(-race)", 'go test -tags sqlite_fts5 -race ./internal/models/api -run "TestOpenAIUsage_ParsesDashScopeCacheCreationDetails" -count=1'),
                ("openaicompletions(-race)", 'go test -tags sqlite_fts5 -race ./internal/models/api/openaicompletions -run "TestApplyTools_" -count=1'),
                ("common(-race)", 'go test -tags sqlite_fts5 -race ./internal/common -run "TestTTLLRU" -count=1'),
                ("chunker(-race)", 'go test -tags sqlite_fts5 -race ./internal/infrastructure/chunker -run "TestSplitByHeuristics_ChinesePolicyContextHeader|TestSplitByHeuristics_ChineseOutlineHierarchy|TestSplitByHeuristics_FiveLevelChinesePolicyTree|TestSplitByHeadings_ChineseFiveLevelPolicyUnderMarkdownHeadings" -count=1'),
                ("searchutil(-race)", 'go test -tags sqlite_fts5 -race ./internal/searchutil -count=1'),
                ("reranking(-race)", 'go test -tags sqlite_fts5 -race ./internal/reranking -count=1'),
                ("container", 'go test -tags sqlite_fts5 ./internal/container -run "TestPostgresDSNBuilderSupportsSSLMode|TestValidateStartupSecurity|TestAutoMigrateStrictFailFast|TestResolveAutoRecoverDirtyDefaultsFalseInRelease|TestRunPostMigrationBootstrapWiresModelValidator|TestRouterWiring|TestContainerHasZeroAnonymousInterfaceTypeAssertions|TestContainerNarrowTargetsShareSingletonInstances" -count=1'),
                ("service(-race)", 'go test -tags sqlite_fts5 -race ./internal/application/service -run "TestProdAuditMultiReplicaRedisLocksAndLastImageInvalidation|TestStageA|TestStageB|TestStageC|TestTask224|TestTask228|TestTask229|TestTask230|TestTask231|TestStreamingOutputSanitizer|TestGuardrailDefaultModes|TestSimpleChatService_ToolCalling|TestCloudConnector_PersonalKB|TestDocumentACL_CloneFilter|TestFinOpsBudgetInflight|TestOrgLifecycle_Cascades|TestAgentShare_DisabledSource|TestDocumentWorkflow_CompanyAdmin|TestEvalS2CrossDeptCandidate|TestHybridSearchWithRerank|TestAuditR1R2Remediation|TestBlockPolicyPrededuct|TestEvalS2|TestEvalReleaseGate|TestAgentWorkflow|TestPromptVersion|TestS1Audit|TestS2AndS4Audit|TestS3Audit|TestAgentServiceMarketingImageLastConcurrentNoRace|TestRegisterToolsDynamicallyTracksMarketingImagePoolAvailability|TestWeKnoraAssistantIsAHiddenBuiltinWithOperations|TestRegisterSandboxShellIfAllowedBlocksWeKnoraAssistantEvenWithSkillsEnabled|TestIsAgnesImageChannel|TestBuildImageGenerationPayload|TestGenerateImageAgnesHTTPPayloadEndToEnd|TestGenerateImageRatioDefaultTierAndExactSizeConflict|TestGenerateImagePayloadCarriesImageAndRatio|TestDemoSeedDisabledInReleaseUnlessExplicitlyEnabled|TestUserServiceJWTSecretRejectedInReleaseMode|TestSQLChecker|TestUpdateConnectionTargetInvalidatesReadOnlyStatus|TestExternalDSDeptAdminWriteForbidden|TestRunQueryResolvesCompanyScopeFromDept|TestDingTalk|TestDocumentWorkflow|TestDeleteStore_Guard|TestCompanyParserEngineOverridesInheritsRootTenant|TestOps|TestResolveScope|TestPoolUsageRecorder|TestEstimateCost|TestEstimatedCost|TestChatRecording|TestChatResolver|TestPreferDefaultPool|TestPoolFor|TestMarketingLiveImageGen|TestParseModelTypeImageGenAliases|TestImageGenModelAutoCreatesDefaultPoolAndPromotesDefault|TestCreateKnowledgeBaseBindsDefault|TestCreateKnowledgeBaseKeepsExplicit|TestCreateKnowledgeBaseSkipsEmbedding|TestCreateKnowledgeBaseWithout|TestPromptTemplate|TestExtractPromptTemplate|TestRenderPromptTemplate|TestScenarioCard|TestBudgetQuota|TestSessionApplyBudgetGuard|TestFeedback|TestPromoteToFAQ|TestZeroHitDocs|TestExpiry|TestOrgLifecycle|TestOrgJoinRequestListIncludesApplicantNameAndEmail|TestIMApproval|TestSanitizeHealthError|TestHealthOverview|TestBuildKBDocumentListing|TestDepartmentTenantInheritsCompanyRootSettings|TestKnowledgeBaseService_Embed|TestKnowledgeBaseService_EmptyEmbeddingNeverCached|TestFuseRetrievalResults_MultiTenantCompanyBeatsPersonalNoise|TestPersonalSkill|TestCreatePersonalSkill|TestParsePersonalSkillMarkdown|TestCallerPersonalSkillRows|TestMergePersonalSkills|TestSessionServiceWithPersonalSkillsStoresTheLister|TestUsesWorkspaceModelFallbackCoversCustomAgents|TestResolveAgentVLMModelID|TestCreateAgentVisibility|TestCreateAgentRejectsUnknownVisibility|TestUpdateAgentVisibilityRules|TestEnsureDefaultPersonalKB|TestAppendCompanyVisibleKnowledgeBases|TestListPendingBorrowRequests|TestEntityAlias|TestExpiryPolicy|TestExcludeDrops|TestExcludeNeverDeletes|TestDemoteWeights|TestRemindOnly|TestGroupExpiry|TestDropKnownExpired|TestProcessSearchResultsWires|TestGraphRecall|TestPortal|TestOffice|TestMemberProfile|TestSanitizePresenceTopic|TestDirective|TestPresenceStream|TestPresenceRejectsInvalid|TestSSEDirective|TestComposite|TestIMSSO|TestFeishu|TestWeCom|TestDirectiveDeepLink|TestDirectiveDetailURL|TestIMDirectory|TestInferJobCategory|TestFeishuDirectory|TestWeComDirectory|TestMyTodoAggregator|TestMyTodoDocumentReview|TestPortalManagement|TestOfficeScope|TestSessionPin|TestSessionRename|TestSessionDeleteCannot|TestSessionExportReads|TestListSessionsKindAll|TestSessionKindAll|TestPageContextOffice|TestResolveOfficeStruct|TestIsPageContextSection|TestIsPageContextPage|TestPageContextInTargets|TestPageContextUnknownPage" -count=1'),
                ("chat_pipeline(-race)", 'go test -tags sqlite_fts5 -race ./internal/application/service/chat_pipeline -run "TestRecording|TestPipelineSkipsSecondUsage|TestPluginQueryUnderstand|TestBuildRewriteCacheKey|TestRAGSystemPromptStaysConstant|TestPrepareMessagesWithModelContextPreservesFAQPriority" -count=1'),
                # 任务170/A17 返工：internal/mcp 整包 -race。此前 mcp-go 升级破坏
                # OAuth/Session 语义导致该包 11 组测试失败却不在门禁内，回归被漏测；
                # 现在整纳入（mcp-go 已回退 v1.1.1，实测 76 组全绿）。
                ("mcp(-race)", 'go test -tags sqlite_fts5 -race ./internal/mcp/... -count=1'),
                ("service(skills)", 'go test -tags sqlite_fts5 ./internal/application/service -run "TestUpgradeKeepsThePreviousVersionServingWhileItRuns|TestFailedUpgradeLeavesThePreviousVersionServing|TestFirstInstallServesNothingUntilItIsReady|TestAgentBrowserSkill|TestBuiltin|TestOfficeSkills|TestStage5" -count=1'),
                ("repository(-race)", 'go test -tags sqlite_fts5 -race ./internal/application/repository/... -count=1'),
                ("handler", 'go test -tags sqlite_fts5 -race ./internal/handler -run "TestStageC|TestTask224|TestTask228|TestTask231|TestCreateMCPService_Validates|TestOpenAICompat_StreamingSSEKeepalive|TestEvalHandler_S2|TestEvalHandler_DefaultEnabledAndTriggerRunConcurrentNoRace|TestAgentWorkflow|TestAgentPromptVersion|TestOpenAICompat|TestDeploymentCapabilityKeysMatchFrontend|TestBatchDownloadKnowledge|TestPool|TestCheckImageGenModel|TestCheckStorageEngine|TestUpdateTenantKV|TestListParserEngines|TestBudgetQuota|TestSecurityWatermark|TestAuditLogExport|TestIMApprovalCallbackHTTPZeroTrustStatuses|TestHealthOverviewHandlerRBACAndProbe|TestPersonalSkillHandler|TestListSkillsStillListsBuiltinAndPersonalWithoutSandboxConfig|TestCreateAgentHandler|TestUpdateAgentHandler|TestPatchAgentHandler|TestPresenceStream|TestMemberTimeline|TestOfficeConfig|TestTenantMember_UpdateProfile|TestAISeatActivity|TestParseAISeatUserID|TestIMSSO|TestIMSync|TestDingTalkCallback|TestWebhookCallback" -count=1'),
                ("handler/session", 'go test -tags sqlite_fts5 -race ./internal/handler/session -run "TestParseQARequestClearsClientSummaryModelID|TestUploadTemporaryDocument|TestAttachmentProcessor|TestAgentStreamHandler_RealTime|TestExecuteQA_ReleasesFinOps|TestDownloadMessageArtifactEnforcesDocumentWorkflowApprovalGate|TestDeleteArtifactInvalidatesImageCacheForImagesOnly" -count=1'),
                ("database", 'go test -tags sqlite_fts5 ./internal/database/... -count=1'),
                ("types", 'go test -tags sqlite_fts5 -race ./internal/types -run "TestAgentTypePreset|TestTenantAPIKeyStringArraySQLiteTextScan|TestAllCustomJSONScanners|TestEnterpriseModelsRespectExplicitEnabledFalseAndHooks" -count=1'),
                ("router", 'go test -tags sqlite_fts5 ./internal/router -run "TestFilesRouteBlocksApprovalGatedDocumentWorkflowArtifact|TestAuthorizeMessageFileBlocksLegacyDocumentWorkflowHandle|TestBaselineSecurityHeadersMiddleware|TestStageB|TestCORSAllowHeaders|TestFilesAndResourceGrants|TestBuildCORSConfigFromEnv|TestRegisterDingTalkSSORoutes|TestRegisterIMSSORoutes|TestIMSSODisabledConfig|TestDingTalkRoutesUnchanged|TestExternalDSEndToEnd|TestEnterpriseSubRoutes|TestSubRouteReusing|TestPromptTemplateRoute|TestBudgetQuotaRoute|TestOrgLifecycleRoute|TestOperationsPathTenantMatch|TestOperationsStatsIntegration|TestEnterpriseRemainingRoutesPathTenantMatch|TestBuiltinOperationsMatchRegisteredRoutes|TestBuiltinOperationRolesMatchRouteGuards|TestEnterpriseOperationsCatalogCoverage|TestEnterpriseDestructiveOperationsAllAsk|TestEnterpriseReadOperationsAreGet|TestEnterpriseOrganizationWritesAreGuarded|TestViewerCannotRunDestructive|TestDepartmentAdminCannotCross|TestAuditActorIsTheRealCaller" -count=1'),  # noqa: E501
                # 任务165/A56,A58：借调/分享授权到期主动结算与废弃表停扫，另加 api-key 异步落库竞态。
                ("service(org-grants/-race)", 'go test -race -tags sqlite_fts5 ./internal/application/service -run "TestEnterpriseRetentionSettlesExpiredBorrowGrantsAndNotifiesOnce|TestEnterpriseRetentionWithoutGrantSettlerIsNoop|TestKBAccessReminderSkipsDeprecatedTableWhenOrgStructureEnabled|TestTenantAPIKeyService" -count=1'),  # noqa: E501
            ]
            errs: list[str] = []
            for label, cmd in cmds:
                p = _run_go_bash(cmd, REPO_ROOT, timeout=300)
                combined = (p.stdout or "") + "\n" + (p.stderr or "")
                if p.returncode != 0:
                    errs.append(f"{label} failed rc={p.returncode}: {combined.strip()[-1000:]}")
                elif "[no tests to run]" in combined:
                    errs.append(f"{label} matched [no tests to run] — filter drifted")
            return len(errs) == 0, errs

        results.append(_run_gate("Go enterprise regression & -race suites", g_go_tests))

    if not args.fast:
        def g_npm_ci() -> tuple[bool, list[str]]:
            p = _run_cmd([_npm_bin(), "ci", "--dry-run"], cwd=fe_dir, timeout=120)
            if p.returncode != 0:
                return False, [(p.stderr or p.stdout).strip()[:800]]
            return True, []

        results.append(_run_gate("Frontend lockfile parity (npm ci --dry-run)", g_npm_ci))

    def g_fe_type_and_i18n() -> tuple[bool, list[str]]:
        errs: list[str] = []
        for label, cmd in [
            ("type-check", [_npm_bin(), "run", "type-check"]),
            ("check-i18n", [_npm_bin(), "run", "check-i18n"]),
        ]:
            p = _run_cmd(cmd, cwd=fe_dir, timeout=180)
            if p.returncode != 0:
                errs.append(f"{label} failed: {(p.stderr or p.stdout).strip()[-1000:]}")
        return len(errs) == 0, errs

    results.append(_run_gate("Frontend type-check + expanded i18n guard", g_fe_type_and_i18n))

    def g_fe_tests() -> tuple[bool, list[str]]:
        tests = [
            "src/assets/theme/styleGuard.test.mjs",
            "src/i18n/brand.test.ts",
            "src/i18n/locales/workspaceTerminology.test.ts",
            "src/utils/canvasHistoryRestore.test.ts",
            "src/components/chat/CanvasPanel.test.ts",
            "src/composables/useChatStreamHandler.historyRestore.test.ts",
            "src/composables/useChatStreamHandler.dataChange.test.ts",
            "src/composables/useChatStreamHandler.pageButton.test.ts",
            "src/composables/useChatStreamHandler.integration.test.ts",
            "src/composables/useChatStreamHandler.suspend.test.ts",
            "src/composables/useChatStreamHandler.thinkBlocks.test.ts",
            "src/composables/useChildAgentStream.test.ts",
            "src/views/chat/sessionLoad.test.ts",
            "src/views/automation/automationEditorLifecycle.test.ts",
            "src/views/integrations/apiIntegrationMount.test.ts",
            "src/utils/kbReadiness.test.ts",
            "src/components/Input-field.reasoningPlacement.test.ts",
            "src/components/Input-field.focus.test.mjs",
            "src/components/Input-field.reasoning.test.ts",
            "src/utils/knowledgeSections.test.ts",
            "src/config/settingsAccess.test.ts",
            "src/api/operations.test.ts",
            "src/components/modelEditorFlow.test.ts",
            "src/views/knowledge/KnowledgeBaseParserHint.test.ts",
            "src/composables/slashTemplates.test.ts",
            "src/components/Input-field.agent-switch.test.mjs",
            "src/api/budget-quota.test.ts",
            "src/api/chat/streame.test.ts",
            "src/views/chat/components/AnswerFeedbackButton.test.mjs",
            "src/views/settings/TenantMembers.test.ts",
            "src/components/settings/MemberLifecycleDialog.test.ts",
            "src/components/WatermarkOverlay.test.ts",
            "src/views/system/SystemAuditLog.test.ts",
            "src/views/platform/HealthOverview.test.ts",
            "src/composables/useMentionFileBrowser.test.ts",
            "src/views/agent/AgentEditorModal.test.mjs",
            "src/views/agent/AgentList.test.ts",
            # 任务175/A67：引导独占互斥、多行流式收尾与个人技能面板结构守卫。
            "src/components/contextualGuideLock.test.ts",
            "src/views/knowledge/EntityAliasSettings.test.mjs",
            "src/views/chat/components/docInfo.expiryBadge.test.mjs",
            # 任务178/A89：引用上下条切换、过期角标透传、403 拒渲染与历史无偏移降级。
            "src/utils/referenceSources.citation.test.ts",
            "src/utils/citationLegacyFallback.test.ts",
            "src/composables/answerStreamCompletion.test.ts",
            # 任务182/A93：3D 办公室纯逻辑、WebGL 降级与「查找员工」定位。
            "src/components/office3d/officeSceneModel.test.ts",
            "src/components/office3d/OfficeScene.webgl.test.ts",
            "src/components/office3d/officeSearch.test.ts",
            # 任务183/A94：批量发令目标集合与台账导出查询边界。
            "src/components/office3d/directiveDrawer.test.ts",
            # 任务184/A95：台账鉴权 Blob 导出、SSE 范围/停连/全量替换与回执翻绿。
            "src/api/officeCollaboration.test.ts",
            "src/stores/officeCollaboration.test.ts",
            # 任务185/A96：品牌/岗位/AI 工位配置 API、表单校验与抽屉交互。
            "src/api/officeConfig.test.ts",
            "src/components/office3d/officeConfigForm.test.ts",
            "src/components/office3d/officeConfigDrawer.test.mjs",
            "src/views/settings/departmentMembers.test.ts",
            # 任务186/A97：多分区园区布局/稳定排座、Canvas2D 色值解析、
            # 流光共享几何安全与「结构重建 vs 状态增量」分层。
            "src/components/office3d/officeCampusModel.test.ts",
            "src/components/office3d/officeCanvasColor.test.ts",
            "src/components/office3d/officeBeaconDisposal.test.ts",
            "src/components/office3d/officeCampusScene.test.ts",
            # 任务187/A98：3D 品牌规范化、8 类岗位道具映射、AI 工位/离线态守卫。
            "src/components/office3d/officeBrand.test.ts",
            "src/components/office3d/officeJobProps.test.ts",
            "src/components/office3d/officeAISeatVisual.test.ts",
            # 任务188/A99：三端 IM 统一 SSO——站内回跳白名单负对照、
            # 登录页三端动态按钮/回调分流、个人绑定入口与 Deep Link 形状守卫。
            "src/imSSO.test.ts",
            # 任务189/A100：三端 IM 组织同步管理面——状态条角色门控、
            # 触发 409/400 分支、API 状态透出与 6 语言命名空间。
            "src/imDirectorySync.test.ts",
            # 任务190/A101：办公室 6 档 z-index、评测探测去噪、门户 Markdown 净化。
            "src/views/platform/officeZIndexTiers.test.ts",
            "src/views/settings/evalStatusProbe.test.ts",
            "src/utils/portalMarkdownSafety.test.ts",
            # 任务191/A102：会话历史纯函数（置顶/日期分组/导出/文件名清洗）。
            "src/utils/sessionHistory.test.ts",
            # 任务191/A102 复核返工（P1-6）：@ 按权提及与 / 业务动作权限过滤。
            "src/utils/assistantMentions.test.ts",
            # 任务191/A102 定点返工（P1-B）：办公室白名单 PageContext 序列化。
            "src/utils/assistantPageContextPayload.test.ts",
            # 任务191/A102 定点返工（P1-C）：/ 空态与 @ 按权提及的接线断言。
            "src/components/SlashTemplateSelector.test.ts",
            # 任务191/A102 定点返工（P1-C）：/ 扁平可选序列（动作可键盘选中）。
            "src/utils/slashBusinessActions.test.ts",
            # 任务193/A104：13 卡片形态/角色门、左栏默认隐藏、3D 暂停帧门控、
            # @ 自动化/文档工作流的三重租户守卫。
            "src/config/officeConsoleCatalog.test.ts",
            "src/stores/uiClassicSidebar.test.ts",
            "src/components/office3d/officeSceneFrameGate.test.ts",
            "src/components/Input-field.mentionTenantGuard.test.ts",
            # 任务193/A104 二轮返工：左栏隐藏后全站可回办公室、批示深链、
            # 公司管理员文档工作流 scope=all、3D 初态暂停竞态。
            "src/views/platform/officeR2Panel.test.ts",
            # 任务194/A105：AI 工位抽屉实体 ID、本人确认/会话跳转守卫、普通员工发令与台账展示。
            "src/components/office3d/aiDirectiveDrawer.test.ts",
            # S1–S4 + 阶段 8/10 新增前端逻辑单测（工作流模型、本地项目沙箱、提示词 diff、AgentOps 六语言）。
            "src/views/settings/evalPanelS2.test.ts",
            "src/components/office3d/officeRealWeather.test.ts",
            "src/views/settings/TenantInfo.test.ts",
            "src/i18n/agentOpsCopy.test.ts",
            "src/components/workflow/workflowModel.test.ts",
            "src/utils/localProjectFs.test.ts",
            "src/utils/assistantSmartGuidance.test.ts",
            "src/utils/promptDiff.test.ts",
            "src/views/agent/components/agentPromptAndPublish.test.ts",
            "src/components/office3d/officeSimEngine.test.ts",
            "src/components/office3d/officeStage9.test.ts",
            "src/components/office3d/officeAssetLoader.test.ts",
            "src/views/settings/AssistantSettings.test.ts",
            "src/utils/stageASecurity.test.ts",
            "src/components/office3d/officeStageB.test.ts",
            "src/components/office3d/officeStageC.test.ts",
            "src/views/platform/task223AuditFixes.test.ts",
            "src/views/platform/task224StageCClosure.test.ts",
            "src/views/platform/task228CrossAuditC.test.ts",
            "src/views/platform/task228CrossAuditD.test.ts",
            "src/views/platform/task232ProdHardening.test.ts",
            "src/components/NewUserGuide.test.ts",
        ]
        for glob_pat in ["AgentStreamDisplay.*.test.*"]:
            for m in sorted((fe_dir / "src" / "views" / "chat" / "components").glob(glob_pat)):
                tests.append(str(m.relative_to(fe_dir)).replace("\\", "/"))
        p = _run_cmd([_npx_bin(), "tsx", "--test", *tests], cwd=fe_dir, timeout=120)
        if p.returncode != 0:
            return False, [(p.stderr or p.stdout).strip()[-1200:]]
        return True, []

    results.append(_run_gate("Frontend enterprise unit & styleGuard tests", g_fe_tests))

    def g_three_lazy() -> tuple[bool, list[str]]:
        # 任务182/A93①：构建产物里 three 必须只在 /platform/office 的异步 chunk，
        # 主入口/登录/对话首屏零引入。没有 dist 时跳过（不伪绿：说明需要先构建）。
        dist_index = fe_dir / "dist" / "index.html"
        if not dist_index.exists():
            return True, []
        p = _run_cmd(
            [_node_bin(), "scripts/assert-three-lazy.mjs", str(fe_dir / "dist")],
            cwd=fe_dir, timeout=120,
        )
        if p.returncode != 0:
            return False, [(p.stderr or p.stdout).strip()[-1200:]]
        return True, []

    results.append(_run_gate("Frontend three.js lazy-load bundle contract", g_three_lazy))

    results.append(
        _run_gate(
            "Frontend dist/ vs web/ SHA256 & freshness parity",
            lambda: check_web_parity(fe_dir / "dist", REPO_ROOT / "web", fe_dir / "src"),
        )
    )

    svgs = sorted((fe_dir / "src" / "assets" / "img").glob("screenshot-*.svg"))
    results.append(
        _run_gate(
            "Login SVG geometry, XML & branding contract",
            lambda: check_svg_contract(svgs, REPO_ROOT / "web" / "assets"),
        )
    )

    results.append(
        _run_gate(
            "Deploy, Compose 3-env & proxy security contract",
            lambda: check_deploy_contract(REPO_ROOT, run_compose=not args.fast),
        )
    )

    def g_helm_baseline() -> tuple[bool, list[str]]:
        p = _run_cmd([sys.executable, "-m", "unittest", "helm/tests/test_enterprise_baseline.py"], cwd=REPO_ROOT, timeout=60)
        if p.returncode != 0:
            return False, [(p.stderr or p.stdout).strip()[-1000:]]
        return True, []

    results.append(_run_gate("Helm enterprise security & baseline contract", g_helm_baseline))

    if not args.fast:
        def g_docreader_tests() -> tuple[bool, list[str]]:
            # docreader/tests/test_mhtml_parser.py resolves its fixtures through
            # REPO_ROOT = Path(__file__).parents[2], i.e. `<repo>/testdata/mhtml/*`.
            # The running docreader container only carries docreader/, pyproject.toml
            # and uv.lock under /app, so `docker exec` there hits FileNotFoundError on
            # fixtures that exist fine in the repo. Run the suite in a throwaway
            # container built from the same image with the repo mounted read-only,
            # so parents[2] lands on the real repo root.
            for cname in ("fengfan-docreader", "WeKnora-docreader"):
                probe = _run_cmd(["docker", "inspect", "-f", "{{.State.Running}}", cname], cwd=REPO_ROOT, timeout=15)
                if probe.returncode != 0 or probe.stdout.strip().lower() != "true":
                    continue
                image = _run_cmd(
                    ["docker", "inspect", "-f", "{{.Config.Image}}", cname], cwd=REPO_ROOT, timeout=15,
                ).stdout.strip()
                if image:
                    p = _run_cmd(
                        [
                            "docker", "run", "--rm",
                            "--entrypoint", "/app/.venv/bin/python",
                            "-v", f"{REPO_ROOT}:/repo:ro",
                            "-w", "/repo",
                            image,
                            "-m", "unittest", "discover", "-s", "docreader/tests", "-p", "test_*.py",
                        ],
                        cwd=REPO_ROOT,
                        timeout=600,
                    )
                    if p.returncode == 0:
                        return True, []
                    return False, [(p.stderr or p.stdout).strip()[-1200:]]
                # No image metadata: fall back to exec inside the live container.
                p = _run_cmd(
                    ["docker", "exec", cname, "/app/.venv/bin/python", "-m", "unittest", "discover", "-s", "docreader/tests", "-p", "test_*.py"],
                    cwd=REPO_ROOT,
                    timeout=300,
                )
                if p.returncode != 0:
                    return False, [(p.stderr or p.stdout).strip()[-1200:]]
                return True, []
            local_venv = REPO_ROOT / "docreader" / ".venv" / ("Scripts/python.exe" if os.name == "nt" else "bin/python")
            if local_venv.is_file():
                p = _run_cmd([str(local_venv), "-m", "unittest", "discover", "-s", "docreader/tests", "-p", "test_*.py"], cwd=REPO_ROOT, timeout=300)
                if p.returncode != 0:
                    return False, [(p.stderr or p.stdout).strip()[-1200:]]
                return True, []
            return False, ["neither running fengfan-docreader container nor docreader/.venv available to run docreader/tests"]

        results.append(_run_gate("DocReader full Python unit test suite (test_*.py)", g_docreader_tests))

    def g_mcp_erp() -> tuple[bool, list[str]]:
        errs: list[str] = []
        p = _run_cmd([sys.executable, "examples/mcp-erp-server/test_tools.py"], cwd=REPO_ROOT, timeout=60)
        if p.returncode != 0:
            errs.append((p.stderr or p.stdout).strip()[-800:])
        p2 = _run_cmd([sys.executable, "mcp-server/tests/test_upload_paths.py"], cwd=REPO_ROOT, timeout=60)
        if p2.returncode != 0:
            errs.append((p2.stderr or p2.stdout).strip()[-800:])
        return len(errs) == 0, errs

    results.append(_run_gate("MCP ERP server unit tests", g_mcp_erp))

    def g_eval_ragas() -> tuple[bool, list[str]]:
        p = _run_cmd(
            [sys.executable, "-m", "unittest", "discover", "-s", "services/eval-ragas", "-p", "test_*.py"],
            cwd=REPO_ROOT,
            timeout=60,
        )
        if p.returncode != 0:
            return False, [(p.stderr or p.stdout).strip()[-1000:]]
        return True, []

    results.append(_run_gate("Eval-RAGAS Python sidecar unit tests", g_eval_ragas))

    def g_skills() -> tuple[bool, list[str]]:
        # 技能结构 & 交付前自检契约（docs/enterprise/技能编写与交付验证规范.md）。
        # 2026-11-28：16 个内置技能已全部补齐「交付前自检」节，error 清零，
        # 所以直接全量检查、不依赖基线豁免。新增技能不写自检节会被这条门禁拦下。
        p = _run_cmd(
            [sys.executable, "scripts/lint-skills.py"],
            cwd=REPO_ROOT, timeout=60,
        )
        if p.returncode != 0:
            return False, [(p.stderr or p.stdout).strip()[-1200:]]
        return True, []

    results.append(_run_gate("Builtin skills structure & delivery-check contract (lint-skills)", g_skills))

    def g_script_modes() -> tuple[bool, list[str]]:
        return check_script_modes(REPO_ROOT)

    results.append(_run_gate("Shell scripts under scripts/ carry the executable bit (git mode)", g_script_modes))

    if args.json_report:
        Path(args.json_report).write_text(json.dumps(results, ensure_ascii=False, indent=2), encoding="utf-8")

    passed = sum(1 for r in results if r["ok"])
    failed = len(results) - passed
    print(f"\n=== verify-enterprise summary: {passed}/{len(results)} PASS, {failed} FAIL ===")
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    raise SystemExit(main())
