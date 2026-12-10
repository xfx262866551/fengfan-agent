// zh-CN / zh-TW chunking sample texts.
// Kept in a dedicated file so each locale module stays under 220 lines.
import type { ChunkingSample } from './chunkingSamples'

// ── zh-CN (reuses the original export) ──────────────────────────────────
export { CHUNKING_SAMPLES as CHUNKING_SAMPLES_ZH_CN } from './chunkingSamples'

// ── zh-TW ───────────────────────────────────────────────────────────────
const MARKDOWN_TW = `# 知識框架概覽

知識框架是基於大型語言模型的開源企業知識平台，整合 RAG 問答、ReAct 智慧體與 Wiki 知識圖譜。本文介紹其設計動機、架構與典型用法。

## 設計動機

企業內部知識散落在 Confluence、飛書、Notion、Git 倉庫等多種系統。傳統全文檢索難以理解語義，單一 LLM 又缺乏可信賴的上下文來源。框架的目標：

- **多源接入**：把分散內容統一抽取、清洗、向量化
- **多策略檢索**：稠密、稀疏、知識圖譜多路召回 + RRF 融合
- **可解釋推理**：ReAct Agent 讓推理鏈條可追蹤、可干預
- **可觀測**：原生整合 Langfuse，每一步推理與工具呼叫都有 trace

## 核心特性

### 多模型支援

相容 20+ 主流 LLM：OpenAI、Anthropic、DeepSeek、Qwen、Gemini，以及本地 Ollama。模型層抽象 \`Provider\` 介面，新增廠商只需實作 \`Chat()\` 方法並註冊。

### 向量庫選項

透過 \`RETRIEVE_DRIVER\` 環境變數切換：

| 驅動 | 適合場景 |
|------|---------|
| pgvector | 已有 PostgreSQL，規模 < 1000 萬 chunk |
| Elasticsearch | 需要混合檢索 + 關鍵詞高亮 |
| Milvus | 大規模、低延遲 |
| Qdrant | 預設推薦，部署簡單、效能均衡 |

### 快速開始

\`\`\`bash
git clone <你的倉庫地址> && cd <專案目錄>
cp .env.example .env       # 修改模型與資料庫配置
make dev-start             # 啟動 postgres / redis / qdrant
make dev-app               # 啟動後端，熱重載
make dev-frontend          # 啟動前端，自動重新整理
\`\`\`

開啟瀏覽器訪問 http://localhost:5173 即可。`

const FAQ_TW = `# 部署與使用 FAQ

本文件彙總社群與內部使用者最常見的問題，按「安裝 / 配置 / 檢索 / 模型 / 效能」分類。

## 安裝與啟動

### Q1: Docker 映像在哪裡下載？
官方映像透過映像加速器分發。

### Q2: 啟動後訪問 5173 顯示舊介面？
瀏覽器快取了舊版前端資源。Ctrl+Shift+R 強制重新整理即可。

### Q3: 上傳文件報 column "xxx" does not exist
資料庫遷移未完成。執行 \`make migrate-up\`，確認所有遷移成功後重啟。

## 配置

### Q4: 如何切換向量庫？
修改 \`.env\` 中的 \`RETRIEVE_DRIVER\`，可選值：\`qdrant\` / \`pgvector\` / \`elasticsearch\` / \`milvus\`。切換後需重新嵌入存量資料。

### Q5: 如何啟用多模態？
在知識庫的「多模態配置」中開啟並選擇 VLM 模型（如 GPT-4o、Qwen2.5-VL）。

## 檢索與召回

### Q6: 檢索結果為空但確認文件已索引
按順序排查：1. 知識庫狀態為 \`completed\`；2. 向量庫連線；3. 重建索引；4. 嵌入維度是否匹配。

### Q7: 排序不合理
重排（rerank）模型可能未啟用。配置 BGE-Reranker 或 Cohere Rerank。`

const CHAPTER_TW = `第 1 章 引言

1.1 文件目的

本文件描述某分散式知識檢索平台的整體架構、元件劃分與部署方案，面向維運工程師、SRE 與系統架構師。

1.2 名詞約定

- 閘道層（Gateway）：負責入口流量調度與協定轉換
- 業務層（Service）：承載領域邏輯與編排
- 儲存層（Storage）：封裝持久化與快取細節
- 推理層（Inference）：與外部 LLM / 嵌入模型互動的隔離層

第 2 章 系統架構

2.1 總體設計

平台採用經典的微服務架構，但在邊界劃分上保持克制。當前共 4 個長駐服務：閘道、業務後端、文件解析、向量索引。

2.2 資料流

文件上傳後依次經過：解析 → 清洗 → 分塊 → 嵌入 → 寫庫。查詢路徑：rewrite → 多路召回 → fusion → rerank → context 拼接 → LLM 生成。`

const PLAIN_TW = `知識庫的檢索品質受多個因素影響，最直接的是切分策略與嵌入模型的匹配度。切分過粗會導致單段語義混雜、相關度被稀釋；切分過細則丟失上下文，單獨檢索某一段無法回答跨段問題。一般建議切分大小落在嵌入模型推薦視窗的 50%–80%，既保證語義完整又留出餘量。常見嵌入模型如 BGE、Cohere 的 embed-v3 推薦視窗為 512 tokens，對應字元大致在 300–800 之間。

除了切分大小，重疊（overlap）也會顯著影響召回完整性。重疊為 0 時，跨段問題往往只能召回半句話；重疊 10%–20% 通常就足夠覆蓋大多數邊界情況；重疊超過 30% 會讓相鄰分塊大量同質化，反而增加索引成本而不提升召回。

分隔符的選擇應貼合文件真實結構。純文字可保留預設雙換行作為強分隔；Markdown 文件建議保留標題層級，先按標題切，再在大標題內部按段落切。如果文件裡大量混合中英文，分隔符裡務必同時包含中文標點（。！？）和英文標點（. ! ?），否則只對一種語言生效。

嵌入模型的選擇往往被低估。開源裡 BGE-large 系列在中文 benchmark 上穩定領先；商用 OpenAI text-embedding-3-large 通用性強。最後，重排（rerank）幾乎在所有場景都能提升 5%–15% 的端到端效果。`

export const CHUNKING_SAMPLES_ZH_TW: ChunkingSample[] = [
  { id: 'markdown', labelKey: 'samples.markdown', text: MARKDOWN_TW },
  { id: 'faq', labelKey: 'samples.faq', text: FAQ_TW },
  { id: 'chapter', labelKey: 'samples.chapter', text: CHAPTER_TW },
  { id: 'plain', labelKey: 'samples.plain', text: PLAIN_TW },
]
