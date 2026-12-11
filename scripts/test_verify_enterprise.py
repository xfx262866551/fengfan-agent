#!/usr/bin/env python3
"""
Negative + positive contract tests for scripts/verify-enterprise.py (Task 144).

Ensures that real regressions (overlapping SVG pill/text, forbidden WeKnora/BM25 terms,
stale or mismatched web/ build, hardcoded minioadmin in prod compose) strictly FAIL the gate.
"""

from __future__ import annotations

import importlib.util
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

_VERIFY_PATH = Path(__file__).resolve().parent / "verify-enterprise.py"
_SPEC = importlib.util.spec_from_file_location("verify_enterprise", _VERIFY_PATH)
assert _SPEC and _SPEC.loader
_MOD = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(_MOD)

REPO_ROOT = _MOD.REPO_ROOT
check_deploy_contract = _MOD.check_deploy_contract
check_script_modes = _MOD.check_script_modes
check_svg_contract = _MOD.check_svg_contract
check_web_parity = _MOD.check_web_parity


class VerifyEnterpriseGateTests(unittest.TestCase):
    def test_svg_overlap_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            p = Path(td) / "screenshot-2.svg"
            p.write_text(
                '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 600">'
                '<g transform="translate(96, 314)">'
                '<rect x="466" y="45" width="124" height="26" rx="13" fill="#E0F2FE"/>'
                '<text x="528" y="62" font-size="12" text-anchor="middle">跨部门借调</text>'
                '<text x="90" y="65" font-size="13">这是一个故意超长碰撞到右侧胶囊徽章的正文说明文本片段用于验证</text>'
                "</g></svg>",
                encoding="utf-8",
            )
            ok, errs = check_svg_contract([p])
            self.assertFalse(ok)
            self.assertTrue(any("overlaps" in e for e in errs), errs)

    def test_svg_forbidden_terms_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            p = Path(td) / "screenshot-1.svg"
            p.write_text(
                '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 600">'
                '<text x="64" y="76" font-size="18">WeKnora BM25 Engine</text>'
                "</svg>",
                encoding="utf-8",
            )
            ok, errs = check_svg_contract([p])
            self.assertFalse(ok)
            self.assertTrue(any("forbidden terms" in e for e in errs), errs)

    def test_svg_malformed_xml_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            p = Path(td) / "screenshot-broken.svg"
            p.write_text('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 600"><rect></svg>', encoding="utf-8")
            ok, errs = check_svg_contract([p])
            self.assertFalse(ok)
            self.assertTrue(any("invalid XML" in e for e in errs), errs)

    def test_web_parity_hash_mismatch_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            dist = root / "dist"
            web = root / "web"
            dist.mkdir()
            web.mkdir()
            (dist / "index.html").write_text('<script src="/assets/app-111.js"></script>', encoding="utf-8")
            (dist / "assets").mkdir()
            (dist / "assets" / "app-111.js").write_text("console.log('new')", encoding="utf-8")
            (web / "index.html").write_text('<script src="/assets/app-old.js"></script>', encoding="utf-8")
            ok, errs = check_web_parity(dist, web)
            self.assertFalse(ok)
            self.assertTrue(any("mismatch" in e for e in errs), errs)

    def test_web_parity_stale_mtime_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            dist = root / "dist"
            web = root / "web"
            src = root / "src"
            for d in (dist, web, src):
                d.mkdir()
            (dist / "index.html").write_text("<html>v1</html>", encoding="utf-8")
            (web / "index.html").write_text("<html>v1</html>", encoding="utf-8")
            import os, time

            old_ts = time.time() - 120
            os.utime(web / "index.html", (old_ts, old_ts))
            (src / "App.vue").write_text("<template>updated</template>", encoding="utf-8")
            ok, errs = check_web_parity(dist, web, src)
            self.assertFalse(ok)
            self.assertTrue(any("stale web/index.html" in e for e in errs), errs)

    def test_deploy_contract_minioadmin_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            shutil.copytree(REPO_ROOT / "docker", root / "docker")
            shutil.copytree(REPO_ROOT / "deploy", root / "deploy")
            prod = root / "docker-compose.prod.yml"
            prod.write_text("services:\n  minio:\n    environment:\n      - MINIO_ROOT_USER=minioadmin\n", encoding="utf-8")
            ok, errs = check_deploy_contract(root, run_compose=False)
            self.assertFalse(ok)
            self.assertTrue(any("minioadmin" in e for e in errs), errs)

    def test_deploy_contract_pg_isready_tcp_required(self) -> None:
        """任务170/A17：postgres healthcheck 的 pg_isready 必须显式走 TCP。

        正对照：带 -h 127.0.0.1 的完整 compose 通过；
        负对照：仅 socket（无 -h）的 compose 被拦，报 TCP 指引。
        """
        compose_body = (
            "services:\n"
            "  postgres:\n"
            "    image: paradedb/paradedb\n"
            "    healthcheck:\n"
            "      test: [\"CMD-SHELL\", \"{probe}\"]\n"
        )
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            shutil.copytree(REPO_ROOT / "docker", root / "docker")
            shutil.copytree(REPO_ROOT / "deploy", root / "deploy")
            compose = root / "docker-compose.yml"
            compose.write_text(
                compose_body.format(probe="pg_isready -h 127.0.0.1 -U weknora -d WeKnora"),
                encoding="utf-8",
            )
            ok, errs = check_deploy_contract(root, run_compose=False)
            self.assertTrue(
                not any("pg_isready" in e for e in errs),
                f"TCP probe must pass: {errs}",
            )

            compose.write_text(
                compose_body.format(probe="pg_isready -U weknora -d WeKnora"),
                encoding="utf-8",
            )
            ok, errs = check_deploy_contract(root, run_compose=False)
            self.assertFalse(ok)
            self.assertTrue(
                any("pg_isready must target TCP" in e for e in errs),
                f"socket-only probe must be rejected: {errs}",
            )

    def test_deploy_contract_dockerignore_websitedocs_rejected(self) -> None:
        """任务170/A17 返工：.dockerignore 不得整行排除 website-docs/。

        go list -deps 硬依赖 website-docs（go:embed 01-..07-*.md），
        整目录排除会让生产镜像编译失败。负对照 + 正对照（只排除子目录）都要。
        """
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            shutil.copytree(REPO_ROOT / "docker", root / "docker")
            shutil.copytree(REPO_ROOT / "deploy", root / "deploy")
            (root / "docker-compose.yml").write_text(
                "services:\n  postgres:\n    image: paradedb/paradedb\n"
                "    healthcheck:\n      test: [\"CMD-SHELL\", \"pg_isready -h 127.0.0.1 -U u -d d\"]\n",
                encoding="utf-8",
            )
            di = root / ".dockerignore"

            di.write_text("node_modules/\nwebsite-docs/\nweb/\n", encoding="utf-8")
            ok, errs = check_deploy_contract(root, run_compose=False)
            self.assertFalse(ok)
            self.assertTrue(
                any("website-docs" in e and "go:embed" in e for e in errs),
                f"whole-tree website-docs/ exclusion must be rejected: {errs}",
            )

            # 正对照：只排除其下站点产物子目录应通过。
            di.write_text("node_modules/\nwebsite-docs/public/\nwebsite-docs/homepage/\n", encoding="utf-8")
            ok, errs = check_deploy_contract(root, run_compose=False)
            self.assertTrue(
                not any("website-docs" in e for e in errs),
                f"subdirectory exclusion must pass: {errs}",
            )

    def test_script_modes_reject_missing_executable_bit(self) -> None:
        """v1.3.2：deploy.sh 以 100644 提交，Linux 上 ./scripts/deploy.sh 报 Permission denied。

        负对照：临时 git 仓库里 100644 的脚本被拦并给出修复命令；
        正对照：git update-index --chmod=+x 后通过；当前仓库的 scripts/*.sh 全部通过。
        """
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            (root / "scripts").mkdir()
            script = root / "scripts" / "deploy.sh"
            script.write_text("#!/usr/bin/env bash\n", encoding="utf-8")
            script.chmod(0o644)

            def git(*args: str) -> None:
                subprocess.run(
                    ["git", "-c", "core.autocrlf=false", *args], cwd=root, check=True, capture_output=True
                )

            git("init", "-q")
            git("add", "scripts/deploy.sh")
            ok, errs = check_script_modes(root)
            self.assertFalse(ok)
            self.assertTrue(any("scripts/deploy.sh" in e and "100644" in e for e in errs), errs)

            git("update-index", "--chmod=+x", "scripts/deploy.sh")
            ok, errs = check_script_modes(root)
            self.assertTrue(ok, errs)

        ok, errs = check_script_modes(REPO_ROOT)
        self.assertTrue(ok, errs)

    def test_current_repo_contracts_pass(self) -> None:
        svgs = sorted((REPO_ROOT / "frontend" / "src" / "assets" / "img").glob("screenshot-*.svg"))
        ok_svg, err_svg = check_svg_contract(svgs, REPO_ROOT / "web" / "assets")
        self.assertTrue(ok_svg, err_svg)

        ok_web, err_web = check_web_parity(REPO_ROOT / "frontend" / "dist", REPO_ROOT / "web", REPO_ROOT / "frontend" / "src")
        self.assertTrue(ok_web, err_web)

        ok_dep, err_dep = check_deploy_contract(REPO_ROOT, run_compose=False)
        self.assertTrue(ok_dep, err_dep)

    def test_go_and_fe_gates_cover_task162_163_167_regressions(self) -> None:
        txt = _VERIFY_PATH.read_text(encoding="utf-8")
        expected_tokens = (
            "TestBuildKBDocumentListing",
            "TestSearchKnowledgeTool_EnrichParentChunkContext",
            "TestTTLLRU",
            "go test -tags sqlite_fts5 -race ./internal/application/repository/... -count=1",
            "TestPluginQueryUnderstand",
            "TestOperationsPathTenantMatch",
            "internal/reranking",
            "TestApplyTools_",
            "TestOpenAIUsage_ParsesDashScopeCacheCreationDetails",
            "TestSandboxToolCopyIsByteIdenticalAcrossSessions",
            "useMentionFileBrowser.test.ts",
            # 任务165 返工：DI 装配顺序回归守卫（container 组）。曾因 Invoke
            # 早于 Provide(KBBorrowService) 导致服务 100% 起不来。
            "TestRouterWiring",
            # 任务170 返工：.dockerignore 不得整行排除 website-docs（go:embed 硬依赖，
            # 曾导致生产镜像编译失败），且 internal/mcp 必须整包纳入 -race 回归。
            "must not exclude the whole website-docs/ tree",
            "./internal/mcp/... -count=1",
            # 任务171-173：无模型/私密智能体、个人指令型 Skill 与接口编译期装配守卫。
            "TestSessionServiceWithPersonalSkillsStoresTheLister",
            "TestPersonalSkillHandler",
            "AgentEditorModal.test.mjs",
            # 任务174：AST 守卫锁死 container.go 不回流匿名接口断言 + 窄接口单例契约。
            "TestContainerHasZeroAnonymousInterfaceTypeAssertions",
            "TestContainerNarrowTargetsShareSingletonInstances",
            # 任务175：个人库按 creator_id 查重与同事个人库列表隔离、借调待审姓名补全，
            # 以及引导独占互斥 / 多行流式收尾两组前端守卫。
            "TestEnsureDefaultPersonalKB",
            "TestAppendCompanyVisibleKnowledgeBases",
            "TestListPendingBorrowRequests",
            "contextualGuideLock.test.ts",
            "answerStreamCompletion.test.ts",
            # 任务176/A87：企业实体别名归一（写门 403 / SearchTargets 越权 0 泄漏 / 租户推导）。
            "TestEntityAlias",
            # 任务177/A88：过期三档策略（默认值/403/exclude 三处过滤/demote 降权/原文不删）。
            "TestExpiryPolicy",
            "TestExcludeNeverDeletes",
            # 任务176b/A87⑤：图谱子图召回降级与三连校验。
            "TestGraphRecall",
            # 前端守卫：引用卡片过期角标 + 策略面板。
            "docInfo.expiryBadge.test.mjs",
            "EntityAliasSettings.test.mjs",
            # 任务178/A89：引用上下条切换、过期透传、403 拒渲染与历史无偏移降级。
            "referenceSources.citation.test.ts",
            "citationLegacyFallback.test.ts",
            # 任务179/A90：门户三档门控与四条红线（个人库禁发/跨部门/冻结/令牌）。
            "TestPortal",
            # 任务180/A91：实时态势范围裁剪、隐私零泄露与 SSE 并发断线。
            "TestOffice",
            # 任务181/A92：指令权限/状态机/禁删改/CSV 中和/限流。
            "TestDirective",
            # 任务227/A133：补齐漏跑的 Stage A/B/C/15 Go 子包、全包 repository/...、Helm 基线契约、前端新套件与全量 DocReader Python 套件。
            "TestStageAFeishu",
            "TestStageAWeCom",
            "./internal/application/repository/... -count=1",
            "TestStageA|TestStageB|TestMemoryStream",
            "TestTenantAPIKeyStringArraySQLiteTextScan",
            "TestStreamingOutputSanitizer",
            "TestTask224",
            "TestTask228",
            "task223AuditFixes.test.ts",
            "task224StageCClosure.test.ts",
            "task228CrossAuditC.test.ts",
            "task228CrossAuditD.test.ts",
            "helm/tests/test_enterprise_baseline.py",
            "test_*.py",
            # v1.3.2：scripts/*.sh 在 git 索引中带可执行位，否则 Linux 上 ./scripts/deploy.sh 报 Permission denied。
            "Shell scripts under scripts/ carry the executable bit",
        )
        for tok in expected_tokens:
            self.assertIn(tok, txt, f"missing regression guard token in verify-enterprise.py: {tok}")


if __name__ == "__main__":
    unittest.main(verbosity=2)
