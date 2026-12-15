package types

// KnowledgeBaseDeletePreview describes the live SQL resources affected by a
// whole-KB deletion. Counts are not a reservation: concurrent ingestion or
// cleanup may change them before DELETE is submitted.
type KnowledgeBaseDeletePreview struct {
	KnowledgeBaseID    string `json:"knowledge_base_id"`
	Name               string `json:"name"`
	Type               string `json:"type"`
	KnowledgeCount     int64  `json:"knowledge_count"`
	DocumentCount      int64  `json:"document_count"`
	FAQContainerCount  int64  `json:"faq_container_count"`
	ChunkCount         int64  `json:"chunk_count"`
	FAQEntryCount      int64  `json:"faq_entry_count"`
	WikiPageCount      int64  `json:"wiki_page_count"`
	WikiFolderCount    int64  `json:"wiki_folder_count"`
	DataSourceCount    int64  `json:"data_source_count"`
	ShareCount         int64  `json:"share_count"`
	StorageBytes       int64  `json:"storage_bytes"`
	VectorIndexCleanup bool   `json:"vector_index_cleanup"`
	Irreversible       bool   `json:"irreversible"`
}
