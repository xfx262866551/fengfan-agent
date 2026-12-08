<div align="center">

# Fengfan Enterprise Agent Platform (风帆企业智能助手平台)

**Enterprise Multi-Agent Workspace for 3D Digital Office Collaboration, Multi-Tier RAG, Visual Workflows, and AgentOps Governance**

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white)](./go.mod)
[![Vue](https://img.shields.io/badge/Vue-3.5_%2B_TypeScript-4FC08D?style=flat-square&logo=vuedotjs&logoColor=white)](./frontend/package.json)
[![Three.js](https://img.shields.io/badge/3D_Office-Three.js_Isometric-1f2937?style=flat-square&logo=threedotjs&logoColor=white)](./frontend/src/components/office3d)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-pgvector_%2B_BM25-336791?style=flat-square&logo=postgresql&logoColor=white)](./docker-compose.yml)
[![Release](https://img.shields.io/github/v/release/xfx262866551/fengfan-agent?style=flat-square&color=1f6feb)](https://github.com/xfx262866551/fengfan-agent/releases)
[![License](https://img.shields.io/badge/License-MIT-b8863b?style=flat-square)](./LICENSE)

[简体中文](./README.md) · **English** · [Enterprise Architecture & Ops Docs](./docs/enterprise/README.md) · [Contributing](./CONTRIBUTING.md) · [Security](./SECURITY.md)

<br />

![Fengfan Isometric 3D Digital Office & AI Digital Workers](./docs/images/fengfan-3d-office.png)

</div>

---

## Overview

**Fengfan (风帆)** is a self-hosted enterprise multi-agent collaboration and AgentOps governance platform. It unifies **three-tier organizational RAG (Company / Department / Personal)**, **an isometric 3D Digital Office with AI Digital Workers**, **a 12-node visual DAG Workflow Studio**, **immutable Prompt versioning & sticky A/B experimentation**, and **Eval-as-a-Gate pre-release benchmarks + FinOps quota governance** under one strict RBAC and audit boundary.

---

## Key Capabilities

1. **Isometric 3D Digital Office & Human-AI Teaming**
   - Orthographic clay-style 3D campus (`Three.js` + `CSS2DRenderer`) featuring **8 distinct architectural department room templates**, **9 sculpted cute pet avatars**, live presence streaming, real-time weather/day-night atmosphere, interactive new-account guided onboarding, and graceful 2D/mobile fallbacks.
   - Shared department agents and scheduled automations can be seated as **AI Digital Workers** alongside human teammates.
   - Append-only supervisor directives (`sent → read → replied → completed`) and AI-seat directives gated by **in-person online sender confirmation**.

2. **Three-Tier Organization & Zero-Leakage Knowledge Governance**
   - Company-wide, Department-isolated, and Personal knowledge bases with cross-department **KB Borrow & Approval** workflows (time-bounded or permanent read grants, automatic expiry settlement, instant revocation) and one-click offboarding/transfer asset handoff.
   - Unified OAuth2/OIDC SSO and one-way directory sync for DingTalk, Feishu/Lark, and WeCom.

3. **Visual Agent Workflow Studio (12-Node DAG Engine)**
   - Drag-and-drop orchestration across Trigger, KB Retrieval, LLM, Condition, Loop, Read-Only External DB, Isolated Sandbox Code Execution, HTTP Request, Human Approval (four-eyes enforced, atomic parallel wave resume), Sub-Agent, Variable, and Output nodes.
   - Dedicated outbound workflow SSRF protection, automatic masking of sensitive HTTP headers (`******`), and compile/run-time blocking of unapproved data-exfiltration ("Lethal Trifecta") graphs.

4. **AgentOps Eval-as-a-Gate & Privacy-First Observability**
   - Built-in 4-dimensional RAG LLM-as-Judge, sandboxed NL2SQL execution benchmarks, and an authenticated `eval-ragas` microservice sidecar.
   - In `enforce` mode, Prompt activation, A/B promotion, candidate review, and Workflow publishing require `safety_pass_rate = 100%` and zero case regressions (`409` structured block + audit trail).
   - Cross-table Trace Timeline (`request_id`-scoped across agent steps, workflow nodes, model failovers, and guardrails with **zero raw user query/answer retention**), real closed-loop business outcome accounting, and blind-spot FAQ promotion.

5. **FinOps Model Pools, Read-Only Data Center & OpenAI-Compatible Gateway**
   - Unified Web UI management across all **6 model types** (Chat, Embedding, Rerank, Vision, ASR, and **ImageGen**) with priority/weighted failover pools (auto-enrolling ImageGen models into the default image pool for decoupled Skill/Canvas invocation), paired with Company / Department / User monthly token budgets (warn, auto-downgrade pool, or atomic Redis pre-deduct block).
   - Official document drafting with mandatory four-eyes review (`409` export block before approval), read-only NL2SQL Data Center (PostgreSQL / MySQL / SQL Server), `@x-agent` workspace assistant, 6-locale UI (`zh-CN`, `zh-TW`, `en-US`, `ja-JP`, `ko-KR`, `ru-RU`), and scoped `sk-` keys serving `/v1/chat/completions` with prompt-injection and PII output guardrails.

---

## Quick Start

### Docker Compose (Recommended — Prebuilt GHCR Multi-Arch Images)

Requirements: Docker Engine 24+, Docker Compose v2+.

```bash
git clone https://github.com/xfx262866551/fengfan-agent.git
cd fengfan-agent
cp .env.example .env

# Required 1 (release mode fails closed if blank or weak):
# JWT_SECRET (>=16 bytes) and SYSTEM_AES_KEY (strictly 32 ASCII bytes)
JWT=$(openssl rand -hex 32)
AES=$(openssl rand -hex 16)
sed -i.bak "s/^JWT_SECRET=.*/JWT_SECRET=${JWT}/; s/^SYSTEM_AES_KEY=.*/SYSTEM_AES_KEY=${AES}/" .env && rm -f .env.bak

# Required 2 (public self-registration is disabled by default for security):
# Bootstrap the initial superadmin account on first empty-DB startup
# (alternatively, set DISABLE_REGISTRATION=false in .env to register via UI)
cat >> .env <<'EOF'
WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL=admin@fengfan.local
WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD=ChangeMe@2026!
EOF

# Pulls ghcr.io/xfx262866551/fengfan-{ui,app,docreader}:latest automatically
docker compose up -d
```

- **Web Workspace & 3D Digital Office**: **`http://localhost`** (sign in with the bootstrap superadmin email & password above and change the password after first login; configurable via `FRONTEND_PORT`, default `80`)
- **Backend API Health Check**: **`http://localhost:8080/health`** and **`http://localhost:8080/health/ready`** (configurable via `APP_PORT`, default `8080`)

> **Local Source Build / Air-Gapped Deployments**:
> - Set `FENGFAN_IMAGE_REGISTRY=` (empty) in `.env` and run `docker compose up -d --build`. To skip the embedded Rust toolchains for faster local builds, pass `WITH_ANYDOC=0 WITH_BROWSERSKILL=0`.
> - For hardened production deployments behind a reverse proxy (Caddy / Nginx), layer the production overlay: `docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --build`.

### Local Development & Enterprise Gate Verification

```bash
# Build frontend SPA and sync to ./web
cd frontend && npm ci && npm run build && cd ..

# Start server with automatic schema migrations (serves on http://localhost:18080)
AUTO_MIGRATE=true SERVER_PORT=18080 go run -tags "sqlite_fts5" ./cmd/server

# Run all enterprise quality, security, race, i18n, and deployment contract gates
python scripts/verify-enterprise.py
```

---

## Contributing & Security

- Contributions are welcome — see [CONTRIBUTING.md](./CONTRIBUTING.md) for local setup and quality gates.
- Please report security vulnerabilities privately following [SECURITY.md](./SECURITY.md).

---

## License & Acknowledgements

Released under the [MIT License](./LICENSE). The foundational document parsing and hybrid retrieval engine derives from [Tencent/WeKnora](https://github.com/Tencent/WeKnora), significantly extended with multi-tier enterprise organization governance, the 3D Digital Office collaboration suite, visual Agent workflows, FinOps quota routing, and AgentOps release gates.
