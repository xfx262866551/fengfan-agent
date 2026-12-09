#!/usr/bin/env python3
"""Deterministic supply-chain integrity manifest generator & verifier (P3-02 / ADR-0001).

Usage:
  python scripts/supply-chain-manifest.py --generate
  python scripts/supply-chain-manifest.py --verify
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[1]
MANIFEST_PATH = REPO_ROOT / "supply-chain-checksums.json"

TRACKED_FILES: tuple[str, ...] = (
    "go.mod",
    "go.sum",
    "third_party/anydoc-go/go.mod",
    "frontend/package-lock.json",
    "docreader/pyproject.toml",
    "docreader/uv.lock",
    "mcp-server/pyproject.toml",
    "mcp-server/uv.lock",
    "docker/Dockerfile.app",
    "docker/Dockerfile.docreader",
    "frontend/Dockerfile",
    "scripts/browserskill-release.json",
    "scripts/supply-chain-manifest.py",
    "testdata/contracts/security_contract_vectors.json",
    "docreader/tests/testdata/security_contract_vectors.json",
)

CANONICAL_VECTORS = "testdata/contracts/security_contract_vectors.json"
MIRROR_VECTORS = "docreader/tests/testdata/security_contract_vectors.json"

HEX40_RE = re.compile(r"^[0-9a-f]{40}$")
FLOATING_LATEST_RE = re.compile(
    r"^\s*(?:FROM\s+(?:--platform=\S+\s+)?|ARG\s+[A-Z0-9_]*IMAGE=)[\"']?\S*:latest[\"']?(?:\s|$)",
    re.IGNORECASE,
)


def lf_normalized_bytes(path: Path) -> bytes:
    return path.read_bytes().replace(b"\r\n", b"\n")


def lf_normalized_sha256(path: Path) -> str:
    return hashlib.sha256(lf_normalized_bytes(path)).hexdigest()


def build_manifest(repo_root: Path) -> dict:
    files: dict[str, dict[str, object]] = {}
    for rel in TRACKED_FILES:
        abs_path = repo_root / rel
        if not abs_path.is_file():
            raise FileNotFoundError(f"tracked supply-chain file missing: {rel}")
        normalized = abs_path.read_bytes().replace(b"\r\n", b"\n")
        files[rel] = {
            "sha256": hashlib.sha256(normalized).hexdigest(),
            "lf_bytes": len(normalized),
        }
    return {
        "schema_version": 1,
        "hash_mode": "sha256-lf-normalized",
        "description": "Deterministic SHA-256 supply-chain & security-contract manifest (P3-02 / ADR-0001). Regenerate via: python scripts/supply-chain-manifest.py --generate",
        "files": files,
    }


def check_supply_chain_policies(repo_root: Path) -> list[str]:
    errors: list[str] = []

    # 1. Cross-language security vector mirror must stay identical (both raw & LF-normalized).
    canon_path = repo_root / CANONICAL_VECTORS
    mirror_path = repo_root / MIRROR_VECTORS
    if canon_path.is_file() and mirror_path.is_file():
        if canon_path.read_bytes() != mirror_path.read_bytes():
            errors.append(
                f"security contract vector mirror mismatch: {CANONICAL_VECTORS} != {MIRROR_VECTORS}"
            )
    else:
        errors.append("missing canonical or mirror security_contract_vectors.json")

    # 2. Dockerfile base-image pinning and lockfile hygiene.
    dockerfile_rules = {
        "docker/Dockerfile.app": {
            "require_patterns": [
                (r"ARG\s+NODE_IMAGE=\S+@sha256:[0-9a-f]{64}", "NODE_IMAGE must be pinned by @sha256 digest"),
                (r"ARG\s+GOSUMDB_ARG=sum\.golang\.org", "GOSUMDB_ARG must default to sum.golang.org (never off)"),
            ],
        },
        "docker/Dockerfile.docreader": {
            "require_patterns": [
                (r"uv\s+sync\s+--locked", "Dockerfile.docreader must run 'uv sync --locked'"),
            ],
        },
        "frontend/Dockerfile": {
            "require_patterns": [
                (r"ARG\s+NODE_BUILDER_IMAGE=\S+@sha256:[0-9a-f]{64}", "NODE_BUILDER_IMAGE must be pinned by @sha256 digest"),
                (r"ARG\s+NGINX_RUNTIME_IMAGE=\S+@sha256:[0-9a-f]{64}", "NGINX_RUNTIME_IMAGE must be pinned by @sha256 digest"),
                (r"\bnpm\s+ci\b", "frontend/Dockerfile must use 'npm ci'"),
            ],
        },
    }

    for rel, rules in dockerfile_rules.items():
        path = repo_root / rel
        if not path.is_file():
            errors.append(f"missing Dockerfile: {rel}")
            continue
        raw_text = path.read_text(encoding="utf-8")
        # Ignore comment lines so "# uv sync --locked" cannot satisfy a policy.
        text = "\n".join(
            line for line in raw_text.splitlines() if not line.lstrip().startswith("#")
        )
        for lineno, line in enumerate(raw_text.splitlines(), start=1):
            if line.lstrip().startswith("#"):
                continue
            if FLOATING_LATEST_RE.match(line):
                errors.append(f"{rel}:{lineno}: floating :latest base image is forbidden ({line.strip()})")
        for pattern, msg in rules["require_patterns"]:
            if not re.search(pattern, text):
                errors.append(f"{rel}: {msg}")

    # 3. BrowserSkill release pin must lock full 40-hex commits and cargo --locked.
    bsk_path = repo_root / "scripts/browserskill-release.json"
    if not bsk_path.is_file():
        errors.append("missing scripts/browserskill-release.json")
    else:
        try:
            bsk = json.loads(bsk_path.read_text(encoding="utf-8"))
        except Exception as exc:  # pragma: no cover - defensive parse guard
            errors.append(f"scripts/browserskill-release.json invalid JSON: {exc}")
        else:
            for section in ("extension", "daemon"):
                commit = str((bsk.get(section) or {}).get("source_commit", "")).strip()
                if not HEX40_RE.match(commit):
                    errors.append(
                        f"scripts/browserskill-release.json: {section}.source_commit must be a 40-hex commit SHA (got {commit!r})"
                    )
            build_cmd = str((bsk.get("daemon") or {}).get("build", ""))
            if "--locked" not in build_cmd:
                errors.append("scripts/browserskill-release.json: daemon.build must pass --locked")

    return errors


def verify_manifest(repo_root: Path, manifest_path: Path) -> list[str]:
    errors: list[str] = []
    if not manifest_path.is_file():
        return [f"manifest not found: {manifest_path} (run --generate)"]

    try:
        recorded = json.loads(manifest_path.read_text(encoding="utf-8"))
    except Exception as exc:
        return [f"invalid manifest JSON: {exc}"]

    if recorded.get("schema_version") != 1 or recorded.get("hash_mode") != "sha256-lf-normalized":
        errors.append("manifest schema_version/hash_mode mismatch")

    recorded_files = recorded.get("files")
    if not isinstance(recorded_files, dict):
        errors.append("manifest missing 'files' object")
        return errors

    expected_set = set(TRACKED_FILES)
    recorded_set = set(recorded_files.keys())
    for missing in sorted(expected_set - recorded_set):
        errors.append(f"manifest missing tracked entry: {missing}")
    for extra in sorted(recorded_set - expected_set):
        errors.append(f"manifest has untracked entry: {extra}")

    for rel in TRACKED_FILES:
        abs_path = repo_root / rel
        if not abs_path.is_file():
            errors.append(f"tracked file missing on disk: {rel}")
            continue
        entry = recorded_files.get(rel)
        if not isinstance(entry, dict):
            errors.append(f"manifest entry for {rel} must be a JSON object (got {type(entry).__name__})")
            continue
        normalized = lf_normalized_bytes(abs_path)
        actual_hash = hashlib.sha256(normalized).hexdigest()
        expected_hash = entry.get("sha256")
        if not isinstance(expected_hash, str) or actual_hash != expected_hash:
            errors.append(
                f"checksum drift for {rel}: expected {expected_hash!r}, got {actual_hash!r} "
                f"(regenerate via: python scripts/supply-chain-manifest.py --generate)"
            )
        expected_bytes = entry.get("lf_bytes")
        actual_bytes = len(normalized)
        if not isinstance(expected_bytes, int) or isinstance(expected_bytes, bool) or actual_bytes != expected_bytes:
            errors.append(
                f"lf_bytes mismatch for {rel}: expected {expected_bytes!r}, got {actual_bytes}"
            )

    errors.extend(check_supply_chain_policies(repo_root))
    return errors


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Generate or verify Fengfan supply-chain integrity manifest.")
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--generate", action="store_true", help="Generate/update supply-chain-checksums.json")
    mode.add_argument("--verify", action="store_true", help="Verify checksums and supply-chain policies")
    parser.add_argument("--repo-root", type=Path, default=REPO_ROOT, help="Repository root path")
    parser.add_argument("--manifest", type=Path, default=None, help="Override manifest output/input path")
    args = parser.parse_args(argv)

    repo_root = args.repo_root.resolve()
    manifest_path = (args.manifest or (repo_root / "supply-chain-checksums.json")).resolve()

    if args.generate:
        manifest = build_manifest(repo_root)
        policy_errors = check_supply_chain_policies(repo_root)
        if policy_errors:
            for err in policy_errors:
                print(f"[POLICY FAIL] {err}", file=sys.stderr)
            return 1
        manifest_path.write_text(json.dumps(manifest, indent=2, sort_keys=False) + "\n", encoding="utf-8", newline="\n")
        print(f"Generated {manifest_path} with {len(manifest['files'])} tracked files.")
        return 0

    errors = verify_manifest(repo_root, manifest_path)
    if errors:
        for err in errors:
            print(f"[VERIFY FAIL] {err}", file=sys.stderr)
        return 1

    print(f"Supply-chain manifest and policy checks PASSED ({len(TRACKED_FILES)} tracked files).")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
