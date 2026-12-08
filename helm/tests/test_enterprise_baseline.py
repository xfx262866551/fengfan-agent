"""Contract tests for enterprise security, images, resources, and Ingress baseline (Task 226 / P0-14 / A132).

Runs static values.yaml + template structure checks everywhere, and executes full
`helm template` rendering assertions whenever the `helm` CLI is available on PATH.
"""

from __future__ import annotations

import os
from pathlib import Path
import shutil
import subprocess
import unittest

import yaml


CHART = Path(os.environ.get("HELM_CHART_DIR", Path(__file__).resolve().parents[1]))
HELM_BIN = shutil.which("helm")


class EnterpriseBaselineStaticTests(unittest.TestCase):
    def setUp(self) -> None:
        self.values = yaml.safe_load((CHART / "values.yaml").read_text(encoding="utf-8"))

    def test_enterprise_images_and_paradedb_resources(self) -> None:
        self.assertEqual(self.values["app"]["image"]["repository"], "fengfan-app")
        self.assertEqual(self.values["frontend"]["image"]["repository"], "fengfan-ui")
        self.assertEqual(self.values["docreader"]["image"]["repository"], "fengfan-docreader")
        self.assertEqual(self.values["postgresql"]["image"]["repository"], "paradedb/paradedb")
        self.assertEqual(self.values["postgresql"]["image"]["tag"], "v0.25.11-pg17")
        self.assertEqual(self.values["postgresql"]["resources"]["limits"]["memory"], "2Gi")

    def test_dead_minio_and_qdrant_subchart_toggles_removed(self) -> None:
        self.assertNotIn("minio", self.values)
        self.assertNotIn("qdrant", self.values)
        raw_values = (CHART / "values.yaml").read_text(encoding="utf-8")
        self.assertNotIn("minioadmin", raw_values)

    def test_app_values_enforce_enterprise_security_defaults(self) -> None:
        env = self.values["app"]["env"]
        expected = {
            "GIN_MODE": "release",
            "DISABLE_REGISTRATION": "true",
            "WEKNORA_AUTH_COMPLEX_PASSWORD_ENABLED": "true",
            "WEKNORA_TENANT_SELF_SERVICE_CREATION_ENABLED": "false",
            "ENABLE_DEMO_SEED": "false",
            "ENTERPRISE_ORG_STRUCTURE": "true",
            "ENTERPRISE_ORG_STRUCTURE_ENABLED": "true",
            "ENTERPRISE_TIER_WRITE_GATE": "true",
            "ENTERPRISE_AGENT_SCOPE_BY_PERMISSION": "true",
            "ENTERPRISE_IM_ZERO_TRUST": "true",
            "ENTERPRISE_GRAPH_HYBRID_RETRIEVAL": "true",
            "ENTERPRISE_AGENT_INPUT_FILTER": "true",
            "ENTERPRISE_AGENT_INPUT_FILTER_MODE": "block",
            "ENTERPRISE_AGENT_OUTPUT_GUARD": "true",
            "ENTERPRISE_AGENT_OUTPUT_GUARD_MODE": "mask",
            "ENTERPRISE_AGENT_TOOL_WHITELIST": "true",
            "ENTERPRISE_AGENT_TOOL_WHITELIST_MODE": "enforce",
            "ENTERPRISE_AGENT_CONFIRM_RISKY": "true",
            "ENTERPRISE_EVAL_CONSOLE": "true",
        }
        self.assertNotIn("*.svc.cluster.local", str(env.get("SSRF_WHITELIST_EXTRA", "")))
        self.assertNotIn("*.svc", str(env.get("SSRF_WHITELIST_EXTRA", "")))
        for k, v in expected.items():
            self.assertEqual(str(env.get(k)), v, f"values.yaml app.env.{k} mismatch")

    def test_ingress_values_and_template_block_internal_browser_rpc_and_unbuffer_sse(self) -> None:
        annotations = self.values["ingress"]["annotations"]
        self.assertEqual(annotations["nginx.ingress.kubernetes.io/proxy-buffering"], "off")
        self.assertEqual(annotations["nginx.ingress.kubernetes.io/proxy-read-timeout"], "3600")
        self.assertEqual(annotations["nginx.ingress.kubernetes.io/proxy-send-timeout"], "3600")

        ingress_tpl = (CHART / "templates" / "ingress.yaml").read_text(encoding="utf-8")
        self.assertIn("path: /api/v1/local-browser/internal", ingress_tpl)
        self.assertIn("pathType: Exact", ingress_tpl)
        self.assertIn('"nginx.ingress.kubernetes.io/proxy-buffering" "off"', ingress_tpl)

        app_tpl = (CHART / "templates" / "app.yaml").read_text(encoding="utf-8")
        for key in (
            "DISABLE_REGISTRATION",
            "ENTERPRISE_AGENT_INPUT_FILTER",
            "ENTERPRISE_AGENT_INPUT_FILTER_MODE",
            "ENTERPRISE_AGENT_OUTPUT_GUARD",
            "ENTERPRISE_AGENT_OUTPUT_GUARD_MODE",
            "ENTERPRISE_AGENT_TOOL_WHITELIST",
            "ENTERPRISE_AGENT_TOOL_WHITELIST_MODE",
            "ENTERPRISE_IM_ZERO_TRUST",
            "ENTERPRISE_GRAPH_HYBRID_RETRIEVAL",
            "ENTERPRISE_EVAL_CONSOLE",
        ):
            self.assertIn(f"- name: {key}", app_tpl)

        pg_tpl = (CHART / "templates" / "postgres.yaml").read_text(encoding="utf-8")
        self.assertNotIn("$(POSTGRES_USER)", pg_tpl)
        self.assertNotIn("$(POSTGRES_DB)", pg_tpl)
        self.assertIn('pg_isready -h 127.0.0.1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"', pg_tpl)

        redis_tpl = (CHART / "templates" / "redis.yaml").read_text(encoding="utf-8")
        self.assertNotIn("redis-cli -a", redis_tpl)
        self.assertIn('REDISCLI_AUTH="$REDIS_PASSWORD" redis-cli ping | grep -q PONG', redis_tpl)

    def test_infra4_networkpolicy_pdb_probes_and_grace_period_static(self) -> None:
        values = yaml.safe_load((CHART / "values.yaml").read_text(encoding="utf-8"))
        self.assertEqual(values["app"]["terminationGracePeriodSeconds"], 60)
        self.assertEqual(values["app"]["startupProbe"]["httpGet"]["path"], "/health")
        self.assertFalse(values["networkPolicy"]["allowAllNamespacesFromIngress"])

        np_tpl = (CHART / "templates" / "networkpolicy.yaml").read_text(encoding="utf-8")
        self.assertNotIn("{{- else if .Values.ingress.enabled }}\n        - namespaceSelector: {}", np_tpl)
        self.assertIn("allowAllNamespacesFromIngress", np_tpl)
        self.assertIn("ingressPodSelector", np_tpl)

        pdb_tpl = (CHART / "templates" / "pdb.yaml").read_text(encoding="utf-8")
        self.assertIn("(gt $replicas 1)", pdb_tpl)

        app_tpl = (CHART / "templates" / "app.yaml").read_text(encoding="utf-8")
        self.assertIn("terminationGracePeriodSeconds", app_tpl)
        self.assertIn("startupProbe", app_tpl)

        nginx_conf = (CHART.parent / "frontend" / "nginx.conf").read_text(encoding="utf-8")
        self.assertIn("location = /api/v1/local-browser/internal", nginx_conf)
        self.assertIn("location ^~ /api/v1/local-browser/internal/", nginx_conf)
        self.assertIn("location = /api/v1/files/presigned", nginx_conf)
        self.assertIn("location ^~ /api/v1/files/presigned/", nginx_conf)
        presigned_block = nginx_conf[nginx_conf.index("location = /api/v1/files/presigned"):].split("\n    }", 1)[0]
        self.assertIn("api_no_query", presigned_block)
        presigned_prefix_block = nginx_conf[nginx_conf.index("location ^~ /api/v1/files/presigned/"):].split("\n    }", 1)[0]
        self.assertIn("api_no_query", presigned_prefix_block)

        ssl_nginx_conf = (CHART.parent / "deploy" / "nginx-ssl.conf.example").read_text(encoding="utf-8")
        self.assertIn("location = /api/v1/local-browser/internal", ssl_nginx_conf)
        self.assertIn("location ^~ /api/v1/local-browser/internal/", ssl_nginx_conf)
        self.assertIn("location = /api/v1/files/presigned", ssl_nginx_conf)
        self.assertIn("location ^~ /api/v1/files/presigned/", ssl_nginx_conf)

        ingress_tpl = (CHART / "templates" / "ingress.yaml").read_text(encoding="utf-8")
        self.assertIn("path: /api/v1/local-browser/internal/", ingress_tpl)

        base_compose = yaml.safe_load((CHART.parent / "docker-compose.yml").read_text(encoding="utf-8"))
        self.assertIn("stop_grace_period", base_compose["services"]["app"])

        prod_compose_raw = (CHART.parent / "docker-compose.prod.yml").read_text(encoding="utf-8").replace("!override", "")
        prod_compose = yaml.safe_load(prod_compose_raw)
        self.assertIn("stop_grace_period", prod_compose["services"]["app"])


@unittest.skipUnless(HELM_BIN, "helm CLI not installed on PATH")
class EnterpriseBaselineRenderTests(unittest.TestCase):
    def render_docs(self, *extra_args: str) -> list[dict]:
        proc = subprocess.run(
            [
                HELM_BIN,
                "template",
                "audit",
                str(CHART),
                "--namespace",
                "audit",
                "--set",
                "secrets.existingSecret=fixture-secret",
                *extra_args,
            ],
            capture_output=True,
            text=True,
            check=False,
        )
        self.assertEqual(proc.returncode, 0, proc.stderr)
        return [d for d in yaml.safe_load_all(proc.stdout) if d]

    def test_rendered_deployments_and_ingress(self) -> None:
        docs = self.render_docs("--set", "ingress.enabled=true")
        app_dep = next(d for d in docs if d["kind"] == "Deployment" and d["metadata"]["name"] == "audit-weknora-app")
        app_container = app_dep["spec"]["template"]["spec"]["containers"][0]
        self.assertTrue(app_container["image"].startswith("fengfan-app:"))
        env_names = [e["name"] for e in app_container["env"]]
        self.assertEqual(len(env_names), len(set(env_names)), f"duplicate app env keys: {env_names}")
        env_map = {e["name"]: e.get("value") for e in app_container["env"] if "value" in e}
        self.assertEqual(env_map["DISABLE_REGISTRATION"], "true")
        self.assertEqual(env_map["ENTERPRISE_AGENT_OUTPUT_GUARD_MODE"], "mask")
        self.assertEqual(env_map["ENTERPRISE_AGENT_TOOL_WHITELIST_MODE"], "enforce")
        self.assertEqual(env_map["ENTERPRISE_IM_ZERO_TRUST"], "true")
        self.assertEqual(env_map["ENTERPRISE_GRAPH_HYBRID_RETRIEVAL"], "true")
        self.assertEqual(env_map["ENTERPRISE_EVAL_CONSOLE"], "true")
        self.assertEqual(env_map["SSRF_WHITELIST_EXTRA"], "")
        self.assertNotIn("*.svc.cluster.local", env_map["SSRF_WHITELIST_EXTRA"])
        self.assertNotIn("*.svc", env_map["SSRF_WHITELIST_EXTRA"])
        self.assertEqual(env_map["AUTO_RECOVER_DIRTY"], "false")
        self.assertEqual(env_map["REDIS_USE_TLS"], "false")

        doc_dep = next(d for d in docs if d["kind"] == "Deployment" and d["metadata"]["name"] == "audit-weknora-docreader")
        doc_env_map = {e["name"]: e.get("value") for e in doc_dep["spec"]["template"]["spec"]["containers"][0]["env"] if "value" in e}
        self.assertEqual(doc_env_map["SSRF_WHITELIST_EXTRA"], "")
        self.assertNotIn("*.svc.cluster.local", doc_env_map["SSRF_WHITELIST_EXTRA"])

        ing = next(d for d in docs if d["kind"] == "Ingress" and d["metadata"]["name"] == "audit-weknora")
        self.assertEqual(ing["metadata"]["annotations"]["nginx.ingress.kubernetes.io/proxy-buffering"], "off")
        self.assertEqual(ing["metadata"]["annotations"]["nginx.ingress.kubernetes.io/proxy-read-timeout"], "3600")
        self.assertEqual(ing["metadata"]["annotations"]["nginx.ingress.kubernetes.io/proxy-body-size"], "51m")
        skill_ing = next(d for d in docs if d["kind"] == "Ingress" and d["metadata"]["name"] == "audit-weknora-skill-upload")
        self.assertEqual(skill_ing["metadata"]["annotations"]["nginx.ingress.kubernetes.io/proxy-body-size"], "257m")
        self.assertEqual(skill_ing["metadata"]["annotations"]["nginx.ingress.kubernetes.io/use-regex"], "true")
        paths = ing["spec"]["rules"][0]["http"]["paths"]
        internal_rule = next(p for p in paths if p["path"] == "/api/v1/local-browser/internal")
        self.assertEqual(internal_rule["pathType"], "Exact")
        self.assertEqual(internal_rule["backend"]["service"]["name"], "frontend")

    def test_extra_env_passthrough_tls_probes_body_size_and_optional_prod_resources(self) -> None:
        docs = self.render_docs(
            "--set", "ingress.enabled=true",
            "--set", "global.maxSkillBundleSizeMB=320",
            "--set", "app.env.CUSTOM_FINOPS_WEBHOOK=https://hooks.example.com/1",
            "--set", "app.env.WEKNORA_TRUSTED_PROXIES=10.0.0.0/8",
            "--set", "docreader.env.GRPC_TLS_ENABLED=true",
            "--set", "docreader.env.CUSTOM_DOC_FLAG=enabled",
            "--set", "networkPolicy.enabled=true",
            "--set", "podDisruptionBudget.enabled=true",
            "--set", "migrationJob.enabled=true",
        )
        app_dep = next(d for d in docs if d["kind"] == "Deployment" and d["metadata"]["name"] == "audit-weknora-app")
        app_env = app_dep["spec"]["template"]["spec"]["containers"][0]["env"]
        app_names = [e["name"] for e in app_env]
        self.assertEqual(len(app_names), len(set(app_names)))
        app_vals = {e["name"]: e.get("value") for e in app_env if "value" in e}
        self.assertEqual(app_vals["CUSTOM_FINOPS_WEBHOOK"], "https://hooks.example.com/1")
        self.assertEqual(app_vals["WEKNORA_TRUSTED_PROXIES"], "10.0.0.0/8")

        doc_dep = next(d for d in docs if d["kind"] == "Deployment" and d["metadata"]["name"] == "audit-weknora-docreader")
        doc_container = doc_dep["spec"]["template"]["spec"]["containers"][0]
        doc_names = [e["name"] for e in doc_container["env"]]
        self.assertEqual(len(doc_names), len(set(doc_names)))
        doc_vals = {e["name"]: e.get("value") for e in doc_container["env"] if "value" in e}
        self.assertEqual(doc_vals["CUSTOM_DOC_FLAG"], "enabled")
        self.assertIn("-tls", doc_container["livenessProbe"]["exec"]["command"])

        ing = next(d for d in docs if d["kind"] == "Ingress" and d["metadata"]["name"] == "audit-weknora")
        self.assertEqual(ing["metadata"]["annotations"]["nginx.ingress.kubernetes.io/proxy-body-size"], "51m")
        skill_ing = next(d for d in docs if d["kind"] == "Ingress" and d["metadata"]["name"] == "audit-weknora-skill-upload")
        self.assertEqual(skill_ing["metadata"]["annotations"]["nginx.ingress.kubernetes.io/proxy-body-size"], "321m")

        self.assertTrue(any(d["kind"] == "NetworkPolicy" for d in docs))
        app_np = next(d for d in docs if d["kind"] == "NetworkPolicy" and d["metadata"]["name"] == "audit-weknora-app")
        app_np_from = app_np["spec"]["ingress"][0]["from"]
        # INFRA-4: Without explicit ingressNamespaceSelector, never open app:8080 to all namespaces.
        self.assertNotIn({"namespaceSelector": {}}, app_np_from)

        # INFRA-4: Single-replica components must not emit minAvailable=1 PDB (would block node drain).
        self.assertFalse(any(d["kind"] == "PodDisruptionBudget" for d in docs))

        # INFRA-4: App Deployment includes startupProbe and terminationGracePeriodSeconds >= 60.
        self.assertEqual(app_dep["spec"]["template"]["spec"]["terminationGracePeriodSeconds"], 60)
        self.assertEqual(
            app_dep["spec"]["template"]["spec"]["containers"][0]["startupProbe"]["httpGet"]["path"],
            "/health",
        )

        # Multi-replica PDB + combined ingressNamespaceSelector & ingressPodSelector (AND peer)
        ha_docs = self.render_docs(
            "--set", "app.replicaCount=2",
            "--set", "dataFiles.persistence.enabled=false",
            "--set", "ingress.enabled=true",
            "--set", "networkPolicy.enabled=true",
            "--set", "networkPolicy.ingressNamespaceSelector.matchLabels.name=ingress-nginx",
            "--set", "networkPolicy.ingressPodSelector.matchLabels.app=ingress-nginx",
            "--set", "podDisruptionBudget.enabled=true",
        )
        ha_pdbs = [d for d in ha_docs if d["kind"] == "PodDisruptionBudget"]
        self.assertEqual([d["metadata"]["name"] for d in ha_pdbs], ["audit-weknora-app"])
        ha_np = next(d for d in ha_docs if d["kind"] == "NetworkPolicy" and d["metadata"]["name"] == "audit-weknora-app")
        self.assertIn(
            {
                "namespaceSelector": {"matchLabels": {"name": "ingress-nginx"}},
                "podSelector": {"matchLabels": {"app": "ingress-nginx"}},
            },
            ha_np["spec"]["ingress"][0]["from"],
        )

        # Same-namespace podSelector alone vs cross-namespace podSelector + allowAllNamespacesFromIngress=true
        same_ns_docs = self.render_docs(
            "--set", "app.replicaCount=0",
            "--set", "ingress.enabled=true",
            "--set", "networkPolicy.enabled=true",
            "--set", "networkPolicy.ingressPodSelector.matchLabels.app=ingress-nginx",
            "--set", "podDisruptionBudget.enabled=true",
        )
        self.assertFalse(any(d["kind"] == "PodDisruptionBudget" for d in same_ns_docs))
        same_ns_np = next(d for d in same_ns_docs if d["kind"] == "NetworkPolicy" and d["metadata"]["name"] == "audit-weknora-app")
        self.assertIn({"podSelector": {"matchLabels": {"app": "ingress-nginx"}}}, same_ns_np["spec"]["ingress"][0]["from"])

        cross_ns_docs = self.render_docs(
            "--set", "ingress.enabled=true",
            "--set", "networkPolicy.enabled=true",
            "--set", "networkPolicy.allowAllNamespacesFromIngress=true",
            "--set", "networkPolicy.ingressPodSelector.matchLabels.app=ingress-nginx",
        )
        cross_ns_np = next(d for d in cross_ns_docs if d["kind"] == "NetworkPolicy" and d["metadata"]["name"] == "audit-weknora-app")
        self.assertIn(
            {"namespaceSelector": {}, "podSelector": {"matchLabels": {"app": "ingress-nginx"}}},
            cross_ns_np["spec"]["ingress"][0]["from"],
        )

        mig_job = next(d for d in docs if d["kind"] == "Job" and d["metadata"]["name"] == "audit-weknora-migrate")
        # With bundled PostgreSQL + chart-managed Secret, fresh install uses post-install,pre-upgrade so Secret/PG exist first.
        self.assertEqual(mig_job["metadata"]["annotations"]["helm.sh/hook"], "post-install,pre-upgrade")

        # External PostgreSQL + existingSecret runs pre-install,pre-upgrade and defaults App AUTO_MIGRATE=false.
        ext_docs = self.render_docs(
            "--set", "postgresql.enabled=false",
            "--set", "secrets.existingSecret=external-db-secret",
            "--set", "migrationJob.enabled=true",
        )
        ext_mig = next(d for d in ext_docs if d["kind"] == "Job" and d["metadata"]["name"] == "audit-weknora-migrate")
        self.assertEqual(ext_mig["metadata"]["annotations"]["helm.sh/hook"], "pre-install,pre-upgrade")
        ext_app = next(d for d in ext_docs if d["kind"] == "Deployment" and d["metadata"]["name"] == "audit-weknora-app")
        ext_app_vals = {e["name"]: e.get("value") for e in ext_app["spec"]["template"]["spec"]["containers"][0]["env"] if "value" in e}
        self.assertEqual(ext_app_vals["AUTO_MIGRATE"], "false")


if __name__ == "__main__":
    unittest.main()
