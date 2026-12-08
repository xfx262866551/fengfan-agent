<div align="center">

# Fengfan Enterprise Agent Platform (风帆企业智能助手平台)

**Self-Hosted Enterprise Multi-Agent Workspace for 3D Digital Office Collaboration, Multi-Tier RAG, Visual Workflows, and AgentOps Governance**

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white)](./go.mod)
[![Vue](https://img.shields.io/badge/Vue-3.5_%2B_TypeScript-4FC08D?style=flat-square&logo=vuedotjs&logoColor=white)](./frontend/package.json)
[![Three.js](https://img.shields.io/badge/3D_Office-Three.js_Isometric-1f2937?style=flat-square&logo=threedotjs&logoColor=white)](./frontend/src/components/office3d)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-pgvector_%2B_BM25-336791?style=flat-square&logo=postgresql&logoColor=white)](./docker-compose.yml)
[![Release](https://img.shields.io/github/v/release/xfx262866551/fengfan-agent?style=flat-square&color=1f6feb)](https://github.com/xfx262866551/fengfan-agent/releases)
[![GHCR](https://img.shields.io/badge/GHCR-amd64_%2B_arm64-2496ED?style=flat-square&logo=docker&logoColor=white)](https://github.com/xfx262866551/fengfan-agent/pkgs/container/fengfan-app)
[![License](https://img.shields.io/badge/License-MIT-b8863b?style=flat-square)](./LICENSE)

[简体中文](./README.md) · **English** · [Enterprise Docs](./docs/enterprise/README.md) · [Contributing](./CONTRIBUTING.md) · [Security](./SECURITY.md)

[Why Fengfan](#why-fengfan) · [Screenshots](#product-showcase) · [Capabilities](#key-capabilities) · [Architecture](#architecture) · [Quick Start](#quick-start) · [First-Run Guide](#5-step-onboarding-after-first-login) · [FAQ](#faq)

<br />

![Fengfan Isometric 3D Digital Office & AI Digital Workers](./docs/images/fengfan-3d-office.png)

</div>

---

## Overview

**Fengfan (风帆)** is a self-hosted enterprise multi-agent collaboration and AgentOps governance platform designed to bridge the gap between prototype AI demos and production organizational deployment. Under a single RBAC, audit, and budget boundary, Fengfan unifies:

1. **Org-Scoped Knowledge Governance**: Company / Department / Personal three-tier isolation, cross-department KB borrow approvals with automatic expiry & instant revocation, and document-level ACLs across hybrid search and graph tools.
2. **Spatial Human-AI Collaboration**: An isometric clay-style 3D Digital Office where AI Digital Workers sit beside human teammates, complete with append-only supervisor directives and in-person online sender confirmation.
3. **Security-Hardened Workflow Studio**: A 12-node visual DAG engine enforcing independent outbound SSRF blocking, automatic sensitive header masking (`******`), four-eyes parallel human approvals, and static/runtime blocking of unapproved data-exfiltration ("Lethal Trifecta") graphs.
4. **Eval-as-a-Gate Release Controls**: Pre-release benchmarks (4-dimensional RAG LLM-as-Judge, sandboxed NL2SQL, and authenticated `eval-ragas` sidecar) guarding Prompt versions, A/B promotions, and Workflow publishing with strict `safety_pass_rate = 100%` and zero-regression `409` gates.
5. **FinOps Governance & Turnkey Self-Hosting**: Unified management of 6 model categories with multi-provider failover pools, three-tier monthly token quotas, zero-plaintext trace timelines, prebuilt `linux/amd64` + `linux/arm64` GHCR images, hardened Compose overlay, and Kubernetes Helm Chart.

---

## Why Fengfan

| Dimension | Typical Open-Source RAG | Pure Flow Builders | **Fengfan Enterprise Agent Platform** |
| :--- | :--- | :--- | :--- |
| **Org & KB Isolation** | Flat tenant / single space | No org tree or borrow workflows | **Company / Department / Personal 3-tier isolation**, timed cross-dept borrow approvals, instant offboarding handoff |
| **Human-AI Workspace** | Chat list only | Canvas & forms only | **Isometric 3D Digital Office** (8 room styles + 8 sculpted pet avatars), seated AI workers, append-only directives |
| **Workflow Security** | None or linear chains | Open HTTP risks SSRF/exfil | **12-node DAG** + SSRF blocker + header masking + **Lethal Trifecta guard** + four-eyes parallel approval |
| **Pre-Release Quality** | Live edits without regression checks | No automated release gates | **Eval-as-a-Gate** (RAG Judge / NL2SQL / RAGAS), `409` hard block on `<100%` safety or case regressions |
| **FinOps & Failover** | Single API key, unbounded spend | Manual model switching | **6 unified model types** + priority/weighted failover pools + **Company/Dept/User budgets** (warn / downgrade / atomic block) |
| **Enterprise Integrations** | Basic document Q&A | Requires custom glue | **16 built-in office skills**, four-eyes doc review, **read-only NL2SQL Data Center**, DingTalk/Feishu/WeCom SSO & approval cards |
| **Production Readiness** | Demo-oriented single node | Fragmented deployment | **Multi-arch GHCR images**, hardened `prod` Compose overlay, Helm with `pg_advisory_lock` + PDB + NetworkPolicy |

---

## Product Showcase

### 1. Isometric 3D Digital Office & Human-AI Teaming
Orthographic clay-style 3D campus featuring 1F/2F floor switching, live presence streaming, weather/day-night atmosphere, AI Digital Worker desks, and graceful 2D floorplan / mobile list fallbacks.

![Fengfan Isometric 3D Digital Office](./docs/images/fengfan-3d-office.png)

### 2. Visual Agent Workflow Studio (12-Node DAG Engine)
Drag-and-drop orchestration across LLMs, Sub-Agents, KB Retrieval, Read-Only External DBs, Sandboxed Code, HTTP Requests, Conditions, Loops, and Human Approval gates.

![Fengfan Visual Workflow Studio](./docs/images/fengfan-workflow-studio.png)

### 3. AgentOps & FinOps Governance Dashboard
Real-time visibility into token consumption, prompt cache hits, estimated spend, automatic failover events, latency, and per-employee usage profiles—paired with zero-plaintext `request_id` trace timelines and blind-spot FAQ promotion.

![Fengfan AgentOps & FinOps Dashboard](./docs/images/fengfan-agentops.png)

---

## Key Capabilities

### 1. Isometric 3D Digital Office & Spatial Collaboration
- **8 Architectural Room Templates**: `executive_oak` (Executive Tea Lounge), `tech_lab` (Dual-Desk Engineering Pod), `creative_terrazzo` (Skylight Art Atelier), `media_studio` (Softbox Media Studio), `finance_vault` (Banker-Lamp Finance & Legal Suite), `ops_command` (Curved-Screen Ops Center), `product_atelier` (Tiered Pitch & Co-Creation Room), and `hr_bookcafe` (Timber Book-Café Culture Room), plus **8 sculpted clay pet avatars** (`red-panda`, `lop-rabbit`, `panda`, `shiba-inu`, `orange-cat`, `corgi`, `husky`, `raccoon`).
- **AI Digital Workers & Guided Onboarding**: Seat shared department agents and scheduled automations directly at desks with scrubbed live status cards; first-time users get an interactive guided walkthrough.
- **Tamper-Proof Directives & Sender Confirmation**: Append-only supervisor directives (`sent → read → replied → completed`) with no edit/delete backdoors; tasks dispatched to AI desks require **in-person online sender confirmation**.

### 2. Three-Tier Organization, KB Isolation & Enterprise IM SSO
- **Three-Tier Boundaries**: Company-wide KBs (read by all), Department KBs (physically isolated; outsiders see only metadata and can submit timed 1–365 day or permanent borrow requests), and Personal KBs (private with optional time-bounded sharing).
- **Lifecycle Governance**: One-click token revocation and KB/Agent ownership transfer during offboarding or department transfers.
- **Enterprise IM Native Integration**: Unified OAuth2/OIDC SSO, secure deep links, one-way directory sync, and interactive approval cards for **DingTalk**, **Feishu/Lark**, and **WeCom** (credentials encrypted at rest via AES-256-GCM).

### 3. Multimodal Document Parsing & Hybrid Retrieval
- **Rich Format Parsing**: Dedicated gRPC `docreader` microservice supporting PDF, DOCX/DOC, PPTX/PPT, XLSX/XLS, Markdown, HTML, EPUB, CSV, TXT, OCR, and web pages, plus optional in-process Rust `anydoc` parsing.
- **Hybrid Retrieval + ACLs**: Combines **BM25 (ParadeDB) + pgvector dense retrieval + Knowledge Graph + Rerank** with optional Qdrant, Milvus, Elasticsearch, OpenSearch, and Weaviate backends, automatic expired-document exclusion (`expiry_retrieval_policy=exclude`), and document-level ACL enforcement across every search and SQL tool.

### 4. Visual Agent Workflow Studio (12 Node Types & 5 Triggers)
- **5 Triggers**: `manual`, `scheduled` (Cron), `webhook`, `event`, and `agent_tool`.
- **12 Nodes**: `trigger`, `kb_retrieval`, `llm`, `condition`, `loop`, `external_db` (read-only PG/MySQL/SQL Server), `code` (isolated Python/Bash/Node.js sandbox), `http_request` (SSRF-hardened + `******` header masking), `human_approval` (four-eyes enforced + atomic parallel wave resume), `sub_agent` (unattended recursive-bounded agent execution), `variable`, and `output`.
- **Lethal Trifecta Protection**: Automatically blocks workflows that combine private data access and external outbound HTTP without a mandatory human approval gate.

### 5. AgentOps Eval-as-a-Gate & Privacy-First Observability
- **Pre-Release Hard Gates**: Built-in RAG 4-dimensional LLM-as-Judge, sandboxed NL2SQL benchmarks, and authenticated `eval-ragas` sidecar enforce `safety_pass_rate = 100%` and zero regressions (`409` structured block + audit log) across Prompt activation, sticky A/B test promotion (`split <= 0.5`), candidate prompt review, and Workflow publishing.
- **Privacy-First Telemetry**: Cross-table `request_id` Trace Timelines span agent steps, workflow nodes, model failovers, and guardrail events with **zero raw user prompt/answer persistence**; closed-loop business outcome accounting tracks 5 real task completion categories alongside automated zero-hit blind-spot FAQ promotion.

### 6. FinOps Model Governance, 16 Built-in Skills & OpenAI Gateway
- **6 Unified Model Types & Failover Pools**: Manage **Chat, Embedding, Rerank, VLM, ASR, and ImageGen** models from the Web UI (OpenAI, DeepSeek, Qwen, Volcengine, SiliconFlow, Zhipu, OpenRouter, LiteLLM, Ollama) with priority/weighted failover pools and Company / Department / User monthly token quotas (warn, downgrade pool, or Redis atomic pre-deduct block).
- **16 Ready-to-Use Enterprise Skills**: Official document drafting (`office-gongwen` with four-eyes approval), reports, weekly summaries, meeting minutes, business emails, PPT outlines, ERP analysis (Kingdee/Yonyou), business anomaly briefings, 5-Why postmortems, red/yellow/green contract review, policy/contract diffing, expense compliance pre-checks, HR policy advisor, multi-channel marketing copy, brand-grounded image generation, and sandboxed browser automation (`agent-browser`).
- **Open Ecosystem**: OpenAI-compatible `/v1/chat/completions` & `/v1/models` with scoped `sk-` keys and input/output safety guardrails, `@x-agent` workspace assistant, **MCP Server**, **CLI**, **Go SDK**, and **6-locale UI** (`zh-CN`, `zh-TW`, `en-US`, `ja-JP`, `ko-KR`, `ru-RU`).

---

## Architecture

```mermaid
flowchart TB
    subgraph Access["Multi-Channel Access & Integration"]
        Web["Vue 3 Workspace + Three.js Isometric 3D Office (6 Locales)"]
        IM["DingTalk / Feishu / WeCom SSO, Directory Sync & Approval Cards"]
        OAI["OpenAI-Compatible Gateway (/v1/chat/completions, /v1/models, sk- Keys)"]
        CLI["MCP Server · CLI · Go Client SDK"]
    end

    subgraph App["Enterprise Collaboration & Business Loops"]
        Org["3-Tier Org Tree · Timed KB Borrow & Revoke · Offboarding Handoff"]
        Directive["Append-Only Directives · Sender-Confirmed AI Worker Tasks"]
        DocWF["Four-Eyes Official Docs · 16 Built-in Skills · Cron Automations"]
        Assistant["@x-agent Workspace Assistant (Catalog Projection + Confirmation)"]
    end

    subgraph Engine["Agent, Retrieval & Orchestration Engine"]
        RAG["Hybrid RAG (BM25 + pgvector + Knowledge Graph + Rerank + Doc ACLs)"]
        ReAct["ReAct Reasoning · Isolated Code/Browser Sandbox · Canvas Artifacts"]
        DAG["Workflow Studio (12 Nodes · 5 Triggers · SSRF & Lethal Trifecta Guard)"]
        NL2SQL["Read-Only External Data Center (PG / MySQL / SQL Server)"]
    end

    subgraph Gov["AgentOps · FinOps · Security Governance"]
        Gate["Eval-as-a-Gate (RAG Judge / NL2SQL / RAGAS · safety=100%)"]
        PromptAB["Immutable Prompt Versions · Sticky A/B Experiments (split <= 0.5)"]
        Ops["Zero-Plaintext Trace Timeline · 5-Category Outcomes · Blind-Spot FAQs"]
        FinOps["6-Type Model Pools · Failover Routing · 3-Tier Budgets · Guardrails"]
    end

    Access --> App
    App --> Engine
    Engine <--> Gov
```

---

## Quick Start

### Deployment Options at a Glance

| Mode | Best For | Setup Time | Highlights |
| :--- | :--- | :---: | :--- |
| **Docker Compose (GHCR Prebuilt)** | Instant trial / team self-hosting | **~1 min** | Anonymous pull of multi-arch `linux/amd64` + `linux/arm64` images |
| **Docker Compose Production Overlay** | Public / private production | ~5–15 min | `docker-compose.prod.yml` loopback binds, resource limits, log rotation, HTTPS proxy |
| **Kubernetes Helm Chart** | Multi-replica HA clusters | ~10 min | `pg_advisory_lock` migrations, external migration Job, `NetworkPolicy`, `PDB` |
| **Local Source Development** | Contributors & custom builds | ~5 min | Go 1.26 (CGO) + Node 20 + `scripts/verify-enterprise.py` |

### Option 1: Docker Compose (Recommended — Prebuilt GHCR Multi-Arch Images)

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

> **Local Source Build / Air-Gapped / Production Overlay**:
> - To build images locally from source, set `FENGFAN_IMAGE_REGISTRY=` (empty) in `.env` and run `docker compose up -d --build`. To skip embedded Rust toolchains for faster local builds, pass `WITH_ANYDOC=0 WITH_BROWSERSKILL=0`.
> - For hardened production behind Caddy/Nginx ([deploy/Caddyfile.example](./deploy/Caddyfile.example), [deploy/nginx-ssl.conf.example](./deploy/nginx-ssl.conf.example)), append a >=16-byte `GRPC_AUTH_TOKEN=$(openssl rand -hex 16)` to `.env` (enforced by default in the production overlay) and run `docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --build`.

### Option 2: Kubernetes Helm Chart

```bash
helm upgrade --install fengfan ./helm --namespace fengfan --create-namespace -f ./helm/values.yaml
```

### Option 3: Local Source Development & Enterprise Gate Verification

```bash
# 1. Start PostgreSQL (ParadeDB) & Redis
docker compose up -d postgres redis

# 2. Build frontend SPA and sync to ./web
cd frontend && npm ci && npm run build && cd ..

# 3. Start server with automatic schema migrations (serves on http://localhost:18080)
AUTO_MIGRATE=true SERVER_PORT=18080 go run -tags "sqlite_fts5" ./cmd/server

# 4. Run all enterprise quality, security, race, i18n, and deployment contract gates
python scripts/verify-enterprise.py
```

---

## 5-Step Onboarding After First Login

1. **Rotate the Bootstrap Password**: Sign in at `http://localhost` and change the initial superadmin password under Profile Settings.
2. **Configure Models & Failover Pools**: Go to **Settings → Model Management** to add at least one **Chat** and one **Embedding** model (OpenAI, DeepSeek, Qwen, Volcengine, OpenRouter, LiteLLM, or local Ollama), plus optional Rerank, VLM, ASR, and ImageGen models.
3. **Create Departments & 3D Rooms**: Create departments in the 3D Office or Organization page, assign each one of the 8 architectural room styles, and invite teammates.
4. **Build Knowledge Bases & Seat AI Workers**: Upload PDF/DOCX/PPTX/XLSX docs into Company or Department KBs, attach them (plus any of the 16 built-in skills) to agents, and seat shared agents in the 3D Office.
5. **Enable Workflows, Eval Gates & Integrations**: Build approval/analytics pipelines in **Workflow Studio**, configure quotas & Eval-as-a-Gate in **Operations**, and optionally connect DingTalk/Feishu/WeCom SSO or issue scoped `sk-` API keys.

---

## FAQ

<details>
<summary><b>Port 80 or 8080 is already in use on my host</b></summary>

Update `FRONTEND_PORT` (e.g. `18081`) and `APP_PORT` (e.g. `18080`) in `.env`, then re-run `docker compose up -d` and open `http://localhost:18081`.

</details>

<details>
<summary><b>The app container exits immediately complaining about <code>JWT_SECRET</code> or <code>SYSTEM_AES_KEY</code></b></summary>

Release mode fails closed on empty/weak secrets by design. Generate `JWT_SECRET` (`openssl rand -hex 32`) and a strictly 32-byte ASCII `SYSTEM_AES_KEY` (`openssl rand -hex 16`) in `.env` and restart.

</details>

<details>
<summary><b>How do I allow users to self-register on the login screen?</b></summary>

Set `DISABLE_REGISTRATION=false` in `.env` and restart `app`, or toggle the registration policy live inside **Settings → Registration & Workspace Access** as a SystemAdmin.

</details>

<details>
<summary><b>Can I use local Ollama or custom OpenAI-compatible providers?</b></summary>

Yes. All 6 model categories support custom OpenAI-compatible Base URLs and local Ollama directly inside **Settings → Model Management**, complete with connectivity testing and multi-provider failover pools.

</details>

---

## Contributing, Security & License

- **Contributing**: See [CONTRIBUTING.md](./CONTRIBUTING.md) for local setup, migration rules, and quality gates.
- **Security**: Please report vulnerabilities privately per [SECURITY.md](./SECURITY.md).
- **Documentation & Releases**: Browse [docs/enterprise/README.md](./docs/enterprise/README.md), [CHANGELOG.md](./CHANGELOG.md), and [GitHub Releases](https://github.com/xfx262866551/fengfan-agent/releases).
- **License**: Released under the [MIT License](./LICENSE) (third-party notices in [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)). The foundational document parsing and hybrid retrieval engine derives from [Tencent/WeKnora](https://github.com/Tencent/WeKnora), significantly extended with multi-tier enterprise organization governance, the 3D Digital Office collaboration suite, visual Agent workflows, FinOps quota routing, and AgentOps release gates.
