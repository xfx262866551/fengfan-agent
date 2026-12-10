// en-US chunking sample texts — zero Han characters.
import type { ChunkingSample } from './chunkingSamples'

const MARKDOWN_EN = `# Knowledge Framework Overview

A Knowledge Framework is an open-source enterprise platform powered by LLMs, combining RAG-based Q&A, ReAct agents, and wiki-style knowledge graphs. This document describes its design goals, architecture, and typical usage.

## Design Goals

Enterprise knowledge is scattered across Confluence, Notion, Git repositories, and other systems. Traditional full-text search fails to understand semantics, while standalone LLMs lack reliable context sources. The framework aims to:

- **Multi-source ingestion**: unify extraction, cleaning, and vectorization of scattered content
- **Multi-strategy retrieval**: dense, sparse, and knowledge-graph recall with RRF fusion
- **Explainable reasoning**: ReAct agents make reasoning chains traceable and auditable
- **Observability**: native Langfuse integration traces every reasoning step and tool call

## Core Features

### Multi-model Support

Compatible with 20+ mainstream LLMs: OpenAI, Anthropic, DeepSeek, Qwen, Gemini, and local Ollama. The model layer abstracts a \`Provider\` interface; adding a new vendor requires only implementing \`Chat()\` and registering.

### Vector Store Options

Switch via the \`RETRIEVE_DRIVER\` environment variable:

| Driver | Best For |
|--------|----------|
| pgvector | Existing PostgreSQL, < 10M chunks |
| Elasticsearch | Hybrid search + keyword highlighting |
| Milvus | Large scale, low latency |
| Weaviate | Hybrid BM25 + GraphQL queries |
| Qdrant | Default recommendation, simple deployment |

### Data Source Connectors

- **Notion**: API-based extraction of Pages / Databases
- **Confluence**: Automatic space synchronization with incremental updates
- **GitHub**: Pull documentation trees by repository

Each connector implements a unified \`DataSource\` interface; adding a new source takes roughly 200 lines of code.

## Quick Start

### Requirements

- Docker 20.10+ and Docker Compose v2
- At least 8 GB RAM, 20 GB disk space
- For local LLM inference: NVIDIA GPU with 24 GB+ VRAM recommended

### Launch Commands

\`\`\`bash
git clone <your-repo-url> && cd <project-dir>
cp .env.example .env       # configure your model and database
make dev-start             # start postgres / redis / qdrant
make dev-app               # start backend with hot reload
make dev-frontend          # start frontend with auto refresh
\`\`\`

Open http://localhost:5173 in your browser.

## Architecture Overview

The backend uses a clean layered architecture:

\`\`\`
+----------------------------+
|   HTTP Layer (Gin)         |  Routing / Auth / Rate-limit
+----------------------------+
|   Business Layer (service) |  Core algorithms / orchestration
+----------------------------+
|   Data Layer (repository)  |  DB access / caching
+----------------------------+
|   Domain Models (types)    |  KnowledgeBase / Chunk / Agent ...
+----------------------------+
\`\`\`

### Retrieval Pipeline

Document upload -> docreader parse -> chunking (parent-child) -> embedding -> write to vector store and graph DB -> multi-path recall on query -> RRF fusion -> rerank -> return.

## Further Reading

- API docs: \`website-docs/04-api/01-api-overview.md\`
- Configuration reference: \`config/config.yaml\` and \`.env.example\``

const FAQ_EN = `# Deployment & Usage FAQ

This document collects the most frequently asked questions from the community and internal users, grouped by Install / Config / Retrieval / Models / Performance.

## Installation & Startup

### Q1: Where do I download Docker images?
Official images are distributed via your configured container registry.

### Q2: After starting, port 5173 shows an outdated UI
Your browser cached old frontend assets. Press Ctrl+Shift+R to hard-refresh; if needed, clear site storage.

### Q3: Registering a new user returns 500 Internal Server Error
Usually the backend container failed to start. Check \`make dev-logs | grep app\`; common causes are DB connection failure or unapplied migrations.

### Q4: Document upload reports "column xxx does not exist"
Database migrations are incomplete. Run \`make migrate-up\`, confirm all migrations succeed, then restart.

### Q5: Document status stuck on "processing"
Check whether the docreader container is running (\`docker compose ps\`) and review its logs for parse errors.

## Configuration

### Q6: How do I switch vector stores?
Edit \`RETRIEVE_DRIVER\` in \`.env\`. Options: \`qdrant\` (default) / \`pgvector\` / \`elasticsearch\` / \`milvus\` / \`weaviate\`. Existing data must be re-embedded after switching.

### Q7: How do I change the default chunk size?
Global default is in \`config/config.yaml\` under \`knowledge.chunking\`; individual knowledge bases can override in the UI's chunking settings. Changes only affect newly uploaded documents.

## Retrieval & Recall

### Q8: Search returns empty results but documents are indexed
Troubleshoot in this order:
1. Confirm knowledge base status is \`completed\`, not \`indexing\` or \`failed\`
2. Check vector store connection (default qdrant:6334)
3. Rebuild index and verify the embedding model works
4. Look for dimension mismatch errors in backend retriever logs

### Q9: Results match but answers are off-topic
Usually the chunk boundary cuts through key sentences. Try:
- Enable parent-child chunking (vector recall on small chunks, context from large)
- Increase chunk overlap to 15-20% of chunk size
- Switch to heading-aware or structure-aware strategy

## Models & Tokens

### Q10: How do I connect a private LLM?
Implement the \`Provider\` interface, register it in the provider factory, and add a config entry. This takes roughly 100-200 lines of code.`

const CHAPTER_EN = `Chapter 1 Introduction

1.1 Document Purpose

This document describes the overall architecture, component breakdown, and deployment plan for a distributed knowledge retrieval platform, targeting SREs, operations engineers, and system architects. Readers should be familiar with Docker, Kubernetes, and PostgreSQL.

1.2 Terminology

- Gateway Layer: handles ingress traffic routing and protocol translation
- Business Layer (Service): domain logic and orchestration
- Storage Layer: encapsulates persistence and caching details
- Inference Layer: isolation boundary for external LLM / embedding model calls

1.3 Document Version

This is version v1.4, corresponding to platform code v0.5.x. The document is updated alongside the codebase; major changes are listed in Appendix A.

Chapter 2 System Architecture

2.1 Overall Design

The platform follows a classic microservice architecture but exercises restraint in boundary placement \u2014 services are split only where independent scaling is genuinely needed. Currently there are 4 long-running services: gateway, business backend, document parser, and vector indexer.

2.2 Module Breakdown

2.2.1 Users & Permissions

Users, organizations, shared spaces, roles, and permission rule-sets are managed in user-service. The RBAC model supports inheritance and overrides; external OIDC integration goes through an adapter layer.

2.2.2 Content & Indexing

The content side manages the document lifecycle: upload, parse, chunk, embed, store, retrieve, and citation tracking. A Chunk is the finest-grained retrieval unit; each chunk carries source document metadata and position info.

2.2.3 Reasoning & Orchestration

The agent orchestrator runs the ReAct loop, dispatching tool calls via MCP protocol or the built-in registry. All LLM calls go through a unified model proxy layer for switching, rate-limiting, and billing.

2.3 Data Flow

After upload: parse -> clean -> chunk -> embed -> write. Query path: rewrite -> multi-path recall -> fusion -> rerank -> context assembly -> LLM generation.

Chapter 3 Deployment Guide

3.1 Resource Requirements

Hardware: 8 vCPU / 16 GB RAM / 100 GB SSD minimum; production recommends 16 vCPU / 32 GB / 500 GB. GPU only needed for local inference.

3.2 Container Orchestration

3.2.1 Single-host Docker Compose

Suitable for PoC and small teams (< 100 people, < 1M chunks). One command brings up all services:

docker compose up -d

3.2.2 Kubernetes Helm

For scaled deployments. The Helm chart is in helm/, including StatefulSet, config Secrets, and Ingress templates.`

const PLAIN_EN = `Retrieval quality in a knowledge base is influenced by several factors, the most direct being the match between chunking strategy and embedding model. Chunks that are too large mix multiple topics and dilute relevance; chunks that are too small lose context and cannot answer cross-paragraph questions. A good rule of thumb is to set chunk size to 50-80% of the embedding model's recommended window, balancing semantic completeness with headroom. Common embedding models such as BGE and Cohere embed-v3 recommend a 512-token window, corresponding roughly to 300-800 characters depending on language.

Beyond chunk size, overlap significantly affects recall completeness. With zero overlap, cross-boundary questions often retrieve only half a sentence; 10-20% overlap usually covers most edge cases; overlap above 30% makes adjacent chunks largely redundant, increasing index cost without improving recall. A simple heuristic: start overlap at one-third of your average answer length, then fine-tune with A/B testing.

Separator choice should reflect the actual document structure. For plain text, the default double-newline works as a strong separator; for Markdown, preserve heading hierarchy by splitting on headings first, then paragraphs within sections; for mixed code and tables, consider Tree-sitter extraction or pre-separation scripts. If documents heavily mix languages, include both CJK and Western punctuation in separators, otherwise only one language benefits.

Embedding model selection is often underestimated. Among open-source options, the BGE-large family leads Chinese benchmarks, while BGE-M3 supports dense, sparse, and ColBERT multi-vector simultaneously. For commercial use, OpenAI text-embedding-3-large offers strong general performance. Finally, reranking almost always improves end-to-end results by 5-15%, at a cost of 100-300ms per query. Common rerankers include BGE-Reranker (open-source) and Cohere Rerank (paid, slightly better).`

export const CHUNKING_SAMPLES_EN_US: ChunkingSample[] = [
  { id: 'markdown', labelKey: 'samples.markdown', text: MARKDOWN_EN },
  { id: 'faq', labelKey: 'samples.faq', text: FAQ_EN },
  { id: 'chapter', labelKey: 'samples.chapter', text: CHAPTER_EN },
  { id: 'plain', labelKey: 'samples.plain', text: PLAIN_EN },
]
