#!/usr/bin/env python3
"""Real ParadeDB PostgreSQL full-migration & schema-invariant verification gate (P2).

Replays EVERY `migrations/versioned/*.up.sql` file in strict numeric order from
scratch against a disposable database on a real ParadeDB PG 17 instance (either
an existing container like `WeKnora-postgres`/`fengfan-postgres` or a direct
TCP Postgres endpoint via `--host`/`--port` for GitHub Actions CI), verifies
critical production schema invariants, tests downgrade + re-upgrade of the
latest migration, and drops the disposable database cleanly.

Usage:
  python scripts/verify-pg-migrations.py                  # auto-detect running ParadeDB container
  python scripts/verify-pg-migrations.py --container WeKnora-postgres
  python scripts/verify-pg-migrations.py --host 127.0.0.1 --port 5432 --user postgres --password postgres
"""

from __future__ import annotations

import argparse
import os
import re
import subprocess
import sys
import time
import uuid
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[1]
MIGRATIONS_DIR = REPO_ROOT / "migrations" / "versioned"
UP_RE = re.compile(r"^(\d+)_(.+)\.up\.sql$")


def detect_paradedb_container() -> str | None:
    for name in ("WeKnora-postgres", "fengfan-postgres"):
        p = subprocess.run(
            ["docker", "inspect", "-f", "{{.State.Running}}", name],
            capture_output=True,
            text=True,
            check=False,
        )
        if p.returncode == 0 and p.stdout.strip().lower() == "true":
            return name
    return None


class PSQLRunner:
    def __init__(
        self,
        container: str | None,
        host: str | None,
        port: str,
        user: str,
        password: str,
    ) -> None:
        self.container = container
        self.host = host
        self.port = port
        self.user = user
        self.password = password

    def run_sql(self, db: str, sql: str, *, extra_pgoptions: str = "") -> str:
        env = os.environ.copy()
        if self.container:
            cmd = ["docker", "exec", "-i"]
            if self.password:
                cmd.extend(["-e", f"PGPASSWORD={self.password}"])
            if extra_pgoptions:
                cmd.extend(["-e", f"PGOPTIONS={extra_pgoptions}"])
            cmd.extend(
                [
                    self.container,
                    "psql",
                    "-U",
                    self.user,
                    "-d",
                    db,
                    "-v",
                    "ON_ERROR_STOP=1",
                    "-q",
                    "-t",
                    "-A",
                ]
            )
        else:
            if self.password:
                env["PGPASSWORD"] = self.password
            if extra_pgoptions:
                env["PGOPTIONS"] = extra_pgoptions
            cmd = [
                "psql",
                "-h",
                self.host or "127.0.0.1",
                "-p",
                self.port,
                "-U",
                self.user,
                "-d",
                db,
                "-v",
                "ON_ERROR_STOP=1",
                "-q",
                "-t",
                "-A",
            ]
        proc = subprocess.run(
            cmd,
            input=sql.encode("utf-8"),
            capture_output=True,
            env=env,
            check=False,
        )
        if proc.returncode != 0:
            err = proc.stderr.decode("utf-8", errors="replace").strip()
            out = proc.stdout.decode("utf-8", errors="replace").strip()
            raise RuntimeError(f"psql failed (rc={proc.returncode}): {err or out}")
        return proc.stdout.decode("utf-8", errors="replace").strip()


def list_up_migrations() -> list[tuple[int, Path]]:
    items: list[tuple[int, Path]] = []
    for path in sorted(MIGRATIONS_DIR.glob("*.up.sql")):
        m = UP_RE.match(path.name)
        if not m:
            continue
        items.append((int(m.group(1)), path))
    items.sort(key=lambda x: x[0])
    return items


def main() -> int:
    ap = argparse.ArgumentParser(description="Verify all PostgreSQL migrations against real ParadeDB.")
    ap.add_argument("--container", default="", help="Running ParadeDB Docker container name")
    ap.add_argument("--host", default="", help="Direct TCP PostgreSQL host (used when --container is omitted and no container detected)")
    ap.add_argument("--port", default="5432", help="PostgreSQL port")
    ap.add_argument("--user", default="postgres", help="PostgreSQL superuser")
    ap.add_argument("--password", default=os.environ.get("PGPASSWORD", ""), help="PostgreSQL password")
    args = ap.parse_args()

    container = args.container or (None if args.host else detect_paradedb_container())
    if not container and not args.host:
        print("[FAIL] No running ParadeDB container found and --host not specified", file=sys.stderr)
        return 1

    runner = PSQLRunner(
        container=container,
        host=args.host or None,
        port=args.port,
        user=args.user,
        password=args.password,
    )

    migrations = list_up_migrations()
    if not migrations:
        print(f"[FAIL] No migrations found in {MIGRATIONS_DIR}", file=sys.stderr)
        return 1

    temp_db = f"weknora_pg_mig_{uuid.uuid4().hex[:10]}"
    # Roles are cluster-global: keep the RLS probe role unique per run.
    probe_role = f"weknora_rls_probe_{temp_db.rsplit('_', 1)[-1]}"
    t0 = time.perf_counter()
    print(
        f"=== ParadeDB PG Migration Gate: replaying {len(migrations)} migrations "
        f"(000000..{migrations[-1][0]:06d}) on {container or args.host} / {temp_db} ===",
        flush=True,
    )

    try:
        runner.run_sql("postgres", f"DROP DATABASE IF EXISTS {temp_db};")
        runner.run_sql("postgres", f"CREATE DATABASE {temp_db};")

        pgopts = "-c app.skip_embedding=false"
        for version, up_path in migrations:
            sql = up_path.read_text(encoding="utf-8")
            try:
                runner.run_sql(temp_db, sql, extra_pgoptions=pgopts)
            except Exception as exc:
                print(f"[FAIL] Migration {up_path.name} failed: {exc}", file=sys.stderr)
                return 1

        # Verify critical production schema invariants
        emb_id_type = runner.run_sql(
            temp_db,
            "SELECT data_type FROM information_schema.columns "
            "WHERE table_schema='public' AND table_name='embeddings' AND column_name='id';",
        )
        if emb_id_type != "bigint":
            raise AssertionError(f"embeddings.id expected bigint, got {emb_id_type!r}")

        legacy_join_idx = runner.run_sql(
            temp_db,
            "SELECT count(*) FROM pg_indexes WHERE indexname='idx_org_join_requests_org_user_pending';",
        )
        if legacy_join_idx != "0":
            raise AssertionError("legacy idx_org_join_requests_org_user_pending still present")

        eval_idx_def = runner.run_sql(
            temp_db,
            "SELECT indexdef FROM pg_indexes WHERE indexname='uq_eval_runs_tenant_running';",
        )
        if "deleted_at IS NULL" not in eval_idx_def:
            raise AssertionError(f"uq_eval_runs_tenant_running missing deleted_at IS NULL: {eval_idx_def!r}")

        brin_count = int(
            runner.run_sql(
                temp_db,
                "SELECT count(*) FROM pg_indexes WHERE indexname IN ("
                "'idx_audit_logs_created_at_brin',"
                "'idx_llm_usage_created_at_brin',"
                "'idx_api_key_usage_created_at_brin',"
                "'idx_no_answer_records_created_at_brin',"
                "'idx_sync_logs_created_at_brin');",
            )
        )
        if brin_count != 5:
            raise AssertionError(f"expected 5 P2 BRIN indexes, found {brin_count}")

        # Verify P2-05 (000195) monthly log partitioning policies & timezone-invariant PL/pgSQL helpers
        pol_count = int(
            runner.run_sql(
                temp_db,
                "SELECT count(*) FROM public.log_partition_policies;",
            )
        )
        if pol_count != 5:
            raise AssertionError(f"expected 5 log_partition_policies rows, found {pol_count}")

        for tz_name, target_date, exp_suffix, exp_start, exp_end in (
            ("Asia/Shanghai", "2026-10-15", "y2026m10", "2026-10-01 00:00:00+00", "2026-11-01 00:00:00+00"),
            ("America/New_York", "2026-11-15", "y2026m11", "2026-11-01 00:00:00+00", "2026-12-01 00:00:00+00"),
            ("UTC", "2026-12-15", "y2026m12", "2026-12-01 00:00:00+00", "2027-01-01 00:00:00+00"),
        ):
            expected_part = f"audit_logs_monthly_archive_{exp_suffix}"
            part_name = runner.run_sql(
                temp_db,
                f"SET TIME ZONE '{tz_name}'; "
                f"SELECT public.ensure_log_monthly_partition('audit_logs_monthly_archive', DATE '{target_date}');",
            )
            if part_name != expected_part:
                raise AssertionError(f"unexpected monthly partition name under TZ={tz_name}: {part_name!r}")

            part_bound = runner.run_sql(
                temp_db,
                "SET TIME ZONE 'UTC'; "
                "SELECT pg_get_expr(c.relpartbound, c.oid) FROM pg_inherits i "
                "JOIN pg_class p ON p.oid = i.inhparent "
                "JOIN pg_class c ON c.oid = i.inhrelid "
                "WHERE p.relname = 'audit_logs_monthly_archive' "
                f"AND c.relname = '{expected_part}';",
            )
            if exp_start not in part_bound or exp_end not in part_bound:
                raise AssertionError(f"monthly partition {expected_part} bounds drifted under TZ={tz_name}: {part_bound!r}")

        # Verify expired monthly partition O(1) drop helper
        runner.run_sql(
            temp_db,
            "SELECT public.ensure_log_monthly_partition('audit_logs_monthly_archive', DATE '2020-01-01');",
        )
        dropped_cnt = int(
            runner.run_sql(
                temp_db,
                "SELECT public.drop_expired_log_monthly_partitions('audit_logs_monthly_archive', 24);",
            )
        )
        if dropped_cnt < 1:
            raise AssertionError(f"expected expired 2020-01 partition to be dropped, got {dropped_cnt}")

        # Verify BM25 index works on BIGINT embeddings.id
        runner.run_sql(
            temp_db,
            "INSERT INTO embeddings (source_id, source_type, chunk_id, knowledge_id, knowledge_base_id, content, dimension, is_enabled) "
            "VALUES ('src-pg-gate', 0, 'chk-1', 'k-1', 'kb-1', '风帆企业知识库生产迁移验证', 1024, true);",
        )
        hit = runner.run_sql(
            temp_db,
            "SELECT count(*) FROM embeddings WHERE embeddings @@@ 'content:风帆';",
        )
        if int(hit) < 1:
            raise AssertionError(f"ParadeDB BM25 query failed on BIGINT embeddings.id (hits={hit})")

        # Verify P3-03 (000196) transactional outbox: poll index, CHECK constraint,
        # JSONB payload and the relay's compare-and-set claim semantics.
        poll_idx = runner.run_sql(
            temp_db,
            "SELECT count(*) FROM pg_indexes WHERE tablename='outbox_events' AND indexname='idx_outbox_events_poll';",
        )
        if int(poll_idx) != 1:
            raise AssertionError("idx_outbox_events_poll missing on outbox_events")
        runner.run_sql(
            temp_db,
            "INSERT INTO public.outbox_events (id, tenant_id, event_type, payload, next_retry_at) "
            "VALUES ('evt-pg-gate', 7, 'kb_borrow.approved', '{\"request_id\":\"r1\"}'::jsonb, now() - interval '1 second');",
        )
        claim_sql = (
            "WITH c AS (UPDATE public.outbox_events SET status='processing', locked_by='{owner}', "
            "locked_until=now() + interval '2 minutes', attempts=attempts+1 "
            "WHERE id='evt-pg-gate' AND ((status='pending' AND next_retry_at <= now()) "
            "OR (status='processing' AND locked_until < now())) RETURNING 1) SELECT count(*) FROM c;"
        )
        first_claim = int(runner.run_sql(temp_db, claim_sql.format(owner="relay-a")))
        second_claim = int(runner.run_sql(temp_db, claim_sql.format(owner="relay-b")))
        if first_claim != 1 or second_claim != 0:
            raise AssertionError(f"outbox CAS claim broken: first={first_claim} second={second_claim}")
        payload_req = runner.run_sql(
            temp_db, "SELECT payload->>'request_id' FROM public.outbox_events WHERE id='evt-pg-gate';"
        )
        if payload_req != "r1":
            raise AssertionError(f"outbox JSONB payload round-trip failed: {payload_req!r}")
        try:
            runner.run_sql(
                temp_db,
                "INSERT INTO public.outbox_events (id, event_type, status) VALUES ('evt-bad', 'x', 'bogus');",
            )
        except Exception:
            pass
        else:
            raise AssertionError("chk_outbox_events_status accepted an invalid status")

        # Verify P3-04 (000197) tenant RLS with a real NOBYPASSRLS, non-superuser
        # role (superusers ignore policies even with FORCE ROW LEVEL SECURITY).
        rls_tables = int(
            runner.run_sql(
                temp_db,
                "SELECT count(*) FROM public.rls_policy_registry r JOIN pg_class c "
                "ON c.relname = r.table_name AND c.relnamespace = 'public'::regnamespace "
                "WHERE c.relrowsecurity AND c.relforcerowsecurity;",
            )
        )
        rls_registry = int(runner.run_sql(temp_db, "SELECT count(*) FROM public.rls_policy_registry;"))
        if rls_tables != rls_registry or rls_registry < 10:
            raise AssertionError(f"RLS enabled+forced on {rls_tables} tables, registry has {rls_registry}")
        runner.run_sql(
            temp_db,
            f"CREATE ROLE {probe_role} NOLOGIN NOSUPERUSER NOBYPASSRLS; "
            f"GRANT USAGE ON SCHEMA public TO {probe_role}; "
            f"GRANT SELECT, INSERT, UPDATE ON public.audit_logs, public.budget_quotas TO {probe_role}; "
            f"GRANT USAGE ON ALL SEQUENCES IN SCHEMA public TO {probe_role}; "
            "INSERT INTO public.audit_logs (tenant_id, action) VALUES (100, 'rls.probe'), (200, 'rls.probe'); "
            "INSERT INTO public.budget_quotas (id, root_tenant_id, scope_type, scope_id, monthly_token_limit, over_limit_action, enabled, created_by_user_id) "
            "VALUES ('rls-bq-100', 100, 'company', '100', 1000, 'block', true, 'probe'), "
            "('rls-bq-200', 200, 'company', '200', 1000, 'block', true, 'probe');",
        )

        def probe(settings: str, stmt: str) -> str:
            return runner.run_sql(
                temp_db,
                f"BEGIN; SET LOCAL ROLE {probe_role}; {settings} {stmt} COMMIT;",
            )

        count_sql = "SELECT count(*) FROM public.audit_logs WHERE action = 'rls.probe';"
        bq_count_sql = "SELECT count(*) FROM public.budget_quotas WHERE id LIKE 'rls-bq-%';"
        enforce_100 = "SET LOCAL app.rls_enforced = 'on'; SET LOCAL app.current_tenant_id = '100';"
        not_enforced = probe("", count_sql)
        tenant_100 = probe(enforce_100, count_sql)
        bq_tenant_100 = probe(enforce_100, bq_count_sql)
        no_tenant = probe("SET LOCAL app.rls_enforced = 'on';", count_sql)
        bypass = probe("SET LOCAL app.rls_enforced = 'on'; SET LOCAL app.bypass_rls = 'on';", count_sql)
        if (not_enforced, tenant_100, bq_tenant_100, no_tenant, bypass) != ("2", "1", "1", "0", "2"):
            raise AssertionError(
                f"RLS visibility wrong: off={not_enforced} tenant100={tenant_100} bq100={bq_tenant_100} "
                f"no_tenant={no_tenant} bypass={bypass} (want 2/1/1/0/2)"
            )
        try:
            probe(enforce_100, "INSERT INTO public.audit_logs (tenant_id, action) VALUES (200, 'rls.probe');")
        except RuntimeError as exc:
            if "row-level security" not in str(exc):
                raise
        else:
            raise AssertionError("RLS allowed tenant 100 to insert a tenant 200 row")
        probe(enforce_100, "UPDATE public.audit_logs SET action = 'rls.hijacked' WHERE tenant_id = 200;")
        hijacked = runner.run_sql(temp_db, "SELECT count(*) FROM public.audit_logs WHERE action = 'rls.hijacked';")
        if hijacked != "0":
            raise AssertionError("RLS allowed tenant 100 to update a tenant 200 row")
        runner.run_sql(
            temp_db,
            "DELETE FROM public.audit_logs WHERE action LIKE 'rls.%'; "
            "DELETE FROM public.budget_quotas WHERE id LIKE 'rls-bq-%';",
        )

        # Verify latest migration down + idempotent re-up
        latest_ver, latest_up = migrations[-1]
        latest_down = latest_up.with_name(latest_up.name.replace(".up.sql", ".down.sql"))
        if latest_down.is_file():
            runner.run_sql(temp_db, latest_down.read_text(encoding="utf-8"), extra_pgoptions=pgopts)
            runner.run_sql(temp_db, latest_up.read_text(encoding="utf-8"), extra_pgoptions=pgopts)
            brin_after = int(
                runner.run_sql(
                    temp_db,
                    "SELECT count(*) FROM pg_indexes WHERE indexname LIKE 'idx_%_created_at_brin';",
                )
            )
            if brin_after < 5:
                raise AssertionError(f"re-applying {latest_up.name} left only {brin_after} BRIN indexes")
            pol_after = int(
                runner.run_sql(
                    temp_db,
                    "SELECT count(*) FROM public.log_partition_policies;",
                )
            )
            if pol_after != 5:
                raise AssertionError(f"re-applying {latest_up.name} left {pol_after} log_partition_policies")
            fn_after = runner.run_sql(
                temp_db,
                "SELECT public.ensure_log_monthly_partition('audit_logs_monthly_archive', DATE '2026-12-01');",
            )
            if fn_after != "audit_logs_monthly_archive_y2026m12":
                raise AssertionError(f"re-applying {latest_up.name} broke ensure_log_monthly_partition: {fn_after!r}")
            outbox_after = runner.run_sql(
                temp_db, "SELECT to_regclass('public.outbox_events') IS NOT NULL;"
            )
            if outbox_after != "t":
                raise AssertionError(f"re-applying {latest_up.name} left outbox_events missing")
            rls_after = int(
                runner.run_sql(
                    temp_db,
                    "SELECT count(*) FROM pg_policies WHERE schemaname = 'public' "
                    "AND policyname = 'tenant_isolation_rls_policy';",
                )
            )
            if rls_after != rls_registry:
                raise AssertionError(f"re-applying {latest_up.name} left {rls_after} RLS policies (want {rls_registry})")

        elapsed = time.perf_counter() - t0
        print(
            f"[PASS] Replayed {len(migrations)} PostgreSQL migrations (000000..{latest_ver:06d}), "
            f"verified BIGINT embeddings + BM25 + 000193/000194 invariants + down/re-up in {elapsed:.2f}s"
        )
        return 0
    finally:
        try:
            runner.run_sql("postgres", f"DROP DATABASE IF EXISTS {temp_db} WITH (FORCE);")
        except Exception:
            try:
                runner.run_sql("postgres", f"DROP DATABASE IF EXISTS {temp_db};")
            except Exception:
                pass
        try:
            runner.run_sql("postgres", f"DROP ROLE IF EXISTS {probe_role};")
        except Exception as exc:
            print(f"[WARN] could not drop probe role {probe_role}: {exc}")


if __name__ == "__main__":
    sys.exit(main())
