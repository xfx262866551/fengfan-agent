# ADR-0001: Unified Document Parser Tiers, Cross-Language Security Contracts, and Supply-Chain Verification

- **Status**: Accepted
- **Date**: 2026-12-09
- **Audit Reference**: Architecture Bottleneck #2 (`P3-02`)

## Context

The Fengfan / WeKnora platform spans a four-stack runtime surface:

1. **Go backend** (`cmd/server`, `internal/`) — HTTP/SSE API, Asynq workers, schedulers, and pure-Go light document parsers.
2. **Rust FFI** (`third_party/anydoc-go`, `internal/infrastructure/docparser/anydoc`) — in-process Office document converter linked via cgo when built with `-tags anydoc`.
3. **Python microservices** (`docreader/`, `mcp-server/`) — gRPC DocReader (Playwright/MarkItDown/PDF OCR & layout) and standalone MCP bridge.
4. **TypeScript/Vite frontend** (`frontend/`) — SPA compiled in Docker and served via Nginx.

Two recurring operational risks emerged from this polyglot architecture:

- **Parser & Process-Boundary Ambiguity**: Multiple engines (pure-Go `simple`, Rust cgo `anydoc`, Python `docreader`, and external HTTP/cloud parsers) evolved independently, making it hard to guarantee that stateless `RoleAPI` pods never run heavy native FFI parsers while `RoleWorker` / `RoleAll` pods preserve full throughput.
- **Cross-Language Security Drift & Supply-Chain Drift**: SSRF validation exists in both Go (`internal/utils/security.go`) and Python (`docreader/utils/ssrf.py`), while MCP path-segment sanitization lives in Python (`mcp-server/weknora_mcp_server.py`). Without a shared canonical test vector suite and deterministic lockfile/Dockerfile integrity manifest, a security fix on one side can silently drift from the other, and unpinned base images or lockfile edits can slip into releases unnoticed.

## Decision

### 1. Three-Tier Document Parser Routing Contract

All document parsing workloads are explicitly classified into three tiers in [`internal/infrastructure/docparser/routing_contract.go`](../../internal/infrastructure/docparser/routing_contract.go):

| Tier | Engine(s) | Execution Location | Role Policy |
| :--- | :--- | :--- | :--- |
| `light_go` | `simple` (md, txt, csv, json, image/audio metadata) | In-process Go | Allowed on all roles (`all`, `api`, `worker`, `scheduler`) |
| `medium_ffi` | `anydoc` (docx/doc/pptx/xlsx/rtf/epub/odt/…) | In-process Rust cgo FFI | Allowed on `worker`/`all`; **isolated off `api`** by default (delegated to remote `builtin` DocReader unless `WEKNORA_API_ALLOW_INPROC_ANYDOC=true`) |
| `heavy_remote` | `builtin` (DocReader gRPC), `markitdown`, URLs, PDFs, `mineru`, `mineru_cloud`, `paddleocr_vl`, `paddleocr_vl_cloud`, `weknoracloud` | Out-of-process DocReader or external HTTP/cloud API | Allowed on all roles without spawning local native parsers |

`preferAnydocWhenAvailable` delegates directly to `ClassifyParserTier`. `ResolveCanonicalParserRoute` is a declarative model of the production path (`preferAnydocWhenAvailable` + `engine_registry.NewReader` + `AnydocReader`); it is not itself on the request path. `TestResolveCanonicalParserRoute_ParityWithProductionHooks` drives the real production hooks over the same role × engine × file-type matrix so the model cannot silently drift. Engine names are case-sensitive, matching `lookupEngine`. The model covers routing only: credential or configuration failures of direct external engines (for example `weknoracloud` without tenant credentials) still happen inside each engine's `NewReader` and are not modelled. In builds without the `anydoc` tag, the parity test checks only the unlinked half of the matrix.

### 2. Cross-Language JSON Security Contract Vectors

- Canonical source of truth: [`testdata/contracts/security_contract_vectors.json`](../../testdata/contracts/security_contract_vectors.json) (with a byte-identical mirror at [`docreader/tests/testdata/security_contract_vectors.json`](../../docreader/tests/testdata/security_contract_vectors.json) for standalone container test execution).
- Covers both SSRF edge cases (trailing FQDN dots, IPv4/IPv6 loopback, RFC1918/CGNAT, cloud IMDS, non-HTTP schemes, allowlist vs restricted ports, wildcard allowlist vs metadata ban) and MCP path-segment traversal/encoding/NFKC/control-character vectors.
- Enforced continuously in three runtimes:
  - Go: `internal/utils/security_contract_vectors_test.go` (also asserts SHA-256 mirror identity)
  - Python DocReader: `docreader/tests/test_security_contract_vectors.py`
  - Python MCP Server: `mcp-server/tests/test_security_contract_vectors.py` (the `mcp_path_segments` vectors have a Python consumer only; there is no Go MCP path encoder)
- Note: IP-literal negative vectors (loopback, RFC1918, CGNAT, IMDS) are currently rejected on both sides by the blanket "no direct IP access" rule; they assert the end-to-end outcome, not range classification, which remains covered by the per-language `ipclass` / `ssrf` unit tests.

### 3. Deterministic Supply-Chain Integrity Manifest & CI Gate

- [`scripts/supply-chain-manifest.py`](../../scripts/supply-chain-manifest.py) generates (`--generate`) and verifies (`--verify`) [`supply-chain-checksums.json`](../../supply-chain-checksums.json) using LF-normalized SHA-256 digests so verification is identical on Windows and Linux runners.
- Tracked artifacts: Go (`go.mod`, `go.sum`, `third_party/anydoc-go/go.mod`), Frontend (`frontend/package-lock.json`), Python (`docreader/pyproject.toml`, `docreader/uv.lock`, `mcp-server/pyproject.toml`, `mcp-server/uv.lock`), Dockerfiles (`docker/Dockerfile.app`, `docker/Dockerfile.docreader`, `frontend/Dockerfile`), BrowserSkill release pin (`scripts/browserskill-release.json`), the verifier script (`scripts/supply-chain-manifest.py`), and both copies of `security_contract_vectors.json`.
- Policy checks enforced by `--verify`:
  - No floating `:latest` base image tags in Dockerfiles.
  - Digest pinning (`@sha256:`) preserved for Node and Nginx base images.
  - `GOSUMDB_ARG` never defaults to `off` in `docker/Dockerfile.app`.
  - Locked installs enforced (`uv sync --locked` in `Dockerfile.docreader`, `npm ci` in `frontend/Dockerfile`, 40-hex commit pins in `scripts/browserskill-release.json`).
- [`.github/workflows/supply-chain-verify.yml`](../../.github/workflows/supply-chain-verify.yml) runs manifest verification, Go/Python cross-language security contract tests, repository-source CycloneDX SBOM generation (`anchore/sbom-action`), and keyless Cosign signing/attestation (`sigstore/cosign-installer`) of the images published by every successful `Build and Publish GHCR Images` run (semver tags, or `sha-<7>` tags for manual builds) or of an explicitly requested tag via `workflow_dispatch`.

## Consequences

- **Maintenance workflow**: Whenever any tracked lockfile, Dockerfile, BrowserSkill pin, or security contract vector is intentionally updated, developers must run `python scripts/supply-chain-manifest.py --generate` and commit the updated `supply-chain-checksums.json`. If `testdata/contracts/security_contract_vectors.json` changes, copy it to `docreader/tests/testdata/security_contract_vectors.json` before regenerating the manifest.
- **Security posture**: Cross-language SSRF/path-traversal regressions and unintended lockfile or Dockerfile supply-chain drift fail this workflow on pull requests and `main`, and a failing run blocks Cosign signing of published images. The image build workflow does not currently depend on this gate, so it is a review/signing control, not a hard build gate.
- **Scope of the manifest**: `supply-chain-checksums.json` makes drift explicit and reviewable (every change to a tracked artifact must be accompanied by a regenerated manifest in the same diff); it is not tamper-proof integrity protection on its own, since the manifest can be regenerated in the same change. Base-image digest pinning for `docker/Dockerfile.docreader` (`PYTHON_IMAGE`) and `GOLANG_IMAGE`/`DEBIAN_IMAGE` in `docker/Dockerfile.app` is not yet enforced and remains a follow-up.
- **SBOM granularity**: the attested CycloneDX document is a repository-source SBOM shared by all three images; per-image SBOMs (syft against each digest) are a follow-up.
