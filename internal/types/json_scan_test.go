package types_test

import (
	"database/sql"
	"reflect"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openTypesSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// P0-10: TenantAPIKey.AgentIDs / KnowledgeBaseIDs / Capabilities stored in SQLite TEXT
// columns must round-trip without silently becoming empty slices (which would bypass HasAgentAccess).
func TestTenantAPIKeyStringArraySQLiteTextScanEnforcesAgentRestriction(t *testing.T) {
	db := openTypesSQLite(t)
	require.NoError(t, db.Exec(`
		CREATE TABLE tenant_api_keys (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tenant_id INTEGER,
			scope_type VARCHAR(16) NOT NULL DEFAULT 'tenant',
			name VARCHAR(128) NOT NULL,
			key_hash VARCHAR(64) NOT NULL UNIQUE,
			api_key TEXT NOT NULL DEFAULT '',
			full_access BOOLEAN NOT NULL DEFAULT 0,
			knowledge_base_ids TEXT NOT NULL DEFAULT '[]',
			agent_ids TEXT NOT NULL DEFAULT '[]',
			capabilities TEXT NOT NULL DEFAULT '[]',
			created_by VARCHAR(36) NOT NULL DEFAULT '',
			last_used_at DATETIME,
			expires_at DATETIME,
			revoked_at DATETIME,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)
	`).Error)

	// Insert using SQL TEXT literals (exact SQLite TEXT storage class).
	require.NoError(t, db.Exec(`
		INSERT INTO tenant_api_keys (
			tenant_id, scope_type, name, key_hash, full_access,
			knowledge_base_ids, agent_ids, capabilities
		)
		VALUES (10, 'tenant', 'scoped-key', 'hash-scoped-1', 0, '["kb-1"]', '["agent-allowed"]', '["chat"]')
	`).Error)

	var loaded types.TenantAPIKey
	require.NoError(t, db.Where("key_hash = ?", "hash-scoped-1").First(&loaded).Error)
	require.Equal(t, types.StringArray{"agent-allowed"}, loaded.AgentIDs)
	require.Equal(t, types.StringArray{"kb-1"}, loaded.KnowledgeBaseIDs)
	require.Equal(t, types.StringArray{"chat"}, loaded.Capabilities)

	assert.True(t, loaded.HasAgentAccess("agent-allowed"))
	assert.False(t, loaded.HasAgentAccess("agent-forbidden"),
		"scoped API key must NOT degrade to unrestricted access on SQLite TEXT columns")
}

// P0-10: Every custom JSON sql.Scanner in internal/types must decode string, []byte, "", and nil.
func TestAllCustomJSONScannersSupportStringAndBytes(t *testing.T) {
	type scanCase struct {
		name      string
		rawJSON   string
		newTarget func() sql.Scanner
	}

	cases := []scanCase{
		{"StringArray", `["a","b"]`, func() sql.Scanner { return new(types.StringArray) }},
		{"SummaryConfig", `{"max_tokens":512}`, func() sql.Scanner { return new(types.SummaryConfig) }},
		{"ContextConfig", `{"max_tokens":4096}`, func() sql.Scanner { return new(types.ContextConfig) }},
		{"SessionLastRequestState", `{"agent_id":"ag-1"}`, func() sql.Scanner { return new(types.SessionLastRequestState) }},
		{"References", `[{"id":"c1","content":"hello"}]`, func() sql.Scanner { return new(types.References) }},
		{
			"ChatHistoryConfig",
			`{"enabled":true,"knowledge_base_id":"kb-1"}`,
			func() sql.Scanner { return new(types.ChatHistoryConfig) },
		},
		{
			"IndexingStrategy",
			`{"vector_enabled":true,"wiki_enabled":true}`,
			func() sql.Scanner { return new(types.IndexingStrategy) },
		},
		{"AutoTagConfig", `{"enabled":true,"model_id":"m-1"}`, func() sql.Scanner { return new(types.AutoTagConfig) }},
		{"StorageProviderConfig", `{"provider":"minio"}`, func() sql.Scanner { return new(types.StorageProviderConfig) }},
		{"StorageConfig", `{"provider":"cos","bucket_name":"bkt"}`, func() sql.Scanner { return new(types.StorageConfig) }},
		{"ChunkingConfig", `{"chunk_size":512,"chunk_overlap":64}`, func() sql.Scanner { return new(types.ChunkingConfig) }},
		{"ImageProcessingConfig", `{"model_id":"vlm-1"}`, func() sql.Scanner { return new(types.ImageProcessingConfig) }},
		{
			"QuestionGenerationConfig",
			`{"enabled":true,"question_count":3}`,
			func() sql.Scanner { return new(types.QuestionGenerationConfig) },
		},
		{"VLMConfig", `{"enabled":true,"model_id":"vlm-1"}`, func() sql.Scanner { return new(types.VLMConfig) }},
		{"ASRConfig", `{"enabled":true,"model_id":"asr-1"}`, func() sql.Scanner { return new(types.ASRConfig) }},
		{"ExtractConfig", `{"enabled":true}`, func() sql.Scanner { return new(types.ExtractConfig) }},
		{"FAQConfig", `{"index_mode":"question_only"}`, func() sql.Scanner { return new(types.FAQConfig) }},
		{"MCPHeaders", `{"X-Test":"1"}`, func() sql.Scanner { return new(types.MCPHeaders) }},
		{"MCPAuthConfig", `{"api_key":"plain-token"}`, func() sql.Scanner { return new(types.MCPAuthConfig) }},
		{"MCPAdvancedConfig", `{"timeout":30}`, func() sql.Scanner { return new(types.MCPAdvancedConfig) }},
		{"MCPStdioConfig", `{"command":"npx"}`, func() sql.Scanner { return new(types.MCPStdioConfig) }},
		{"MCPEnvVars", `{"NODE_ENV":"production"}`, func() sql.Scanner { return new(types.MCPEnvVars) }},
		{"MCPGovernanceConfig", `{"max_rpm":60}`, func() sql.Scanner { return new(types.MCPGovernanceConfig) }},
		{
			"ModelParameters",
			`{"base_url":"https://api.example.com","provider":"openai"}`,
			func() sql.Scanner { return new(types.ModelParameters) },
		},
		{
			"RetrievalConfig",
			`{"embedding_top_k":25,"rerank_top_k":5}`,
			func() sql.Scanner { return new(types.RetrievalConfig) },
		},
		{"SearchResult", `{"id":"sr-1","content":"text"}`, func() sql.Scanner { return new(types.SearchResult) }},
		{"StorageBackendConfig", `{"bucket_name":"docs"}`, func() sql.Scanner { return new(types.StorageBackendConfig) }},
		{
			"RetrieverEngines",
			`{"engines":[{"retriever_type":"keywords","retriever_engine_type":"postgres"}]}`,
			func() sql.Scanner { return new(types.RetrieverEngines) },
		},
		{"APIPrincipalConfig", `{"mode":"trusted_headers"}`, func() sql.Scanner { return new(types.APIPrincipalConfig) }},
		{"CredentialsConfig", `{}`, func() sql.Scanner { return new(types.CredentialsConfig) }},
		{
			"ParserEngineConfig",
			`{"mineru_endpoint":"http://127.0.0.1:8000"}`,
			func() sql.Scanner { return new(types.ParserEngineConfig) },
		},
		{"StorageEngineConfig", `{"default_provider":"local"}`, func() sql.Scanner { return new(types.StorageEngineConfig) }},
		{"TenantSandboxConfig", `{"sandbox_type":"docker"}`, func() sql.Scanner { return new(types.TenantSandboxConfig) }},
		{"ConnectionConfig", `{"host":"127.0.0.1","port":6333}`, func() sql.Scanner { return new(types.ConnectionConfig) }},
		{"IndexConfig", `{"index_name":"idx_custom"}`, func() sql.Scanner { return new(types.IndexConfig) }},
		{
			"WebSearchConfig",
			`{"max_results":8,"include_date":true}`,
			func() sql.Scanner { return new(types.WebSearchConfig) },
		},
		{
			"WebSearchProviderParameters",
			`{"api_key":"plain-key"}`,
			func() sql.Scanner { return new(types.WebSearchProviderParameters) },
		},
		{"WikiConfig", `{"enabled":true,"synthesis_model_id":"m-wiki"}`, func() sql.Scanner { return new(types.WikiConfig) }},
		{"AgentConfig", `{"max_iterations":6}`, func() sql.Scanner { return new(types.AgentConfig) }},
		{"SessionAgentConfig", `{"agent_mode_enabled":true}`, func() sql.Scanner { return new(types.SessionAgentConfig) }},
		{"AssistantConfig", `{"display_name":"WeKnoraHelper"}`, func() sql.Scanner { return new(types.AssistantConfig) }},
		{
			"TokenUsage",
			`{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30}`,
			func() sql.Scanner { return new(types.TokenUsage) },
		},
		{"CustomAgentConfig", `{"model_id":"m-agent"}`, func() sql.Scanner { return new(types.CustomAgentConfig) }},
		{"DefaultSettings", `{"chat_model_id":"m-chat"}`, func() sql.Scanner { return new(types.DefaultSettings) }},
		{"MemoryConfig", `{"enabled":true}`, func() sql.Scanner { return new(types.MemoryConfig) }},
		{
			"SkillEnvVars",
			`[{"name":"API_URL","value":"https://example.com"}]`,
			func() sql.Scanner { return new(types.SkillEnvVars) },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fromBytes := tc.newTarget()
			require.NoError(t, fromBytes.Scan([]byte(tc.rawJSON)))

			fromString := tc.newTarget()
			require.NoError(t, fromString.Scan(tc.rawJSON))

			assert.Equal(t, fromBytes, fromString,
				"%s.Scan(string) must match %s.Scan([]byte)", tc.name, tc.name)
			if tc.rawJSON != `{}` {
				assert.False(t, reflect.ValueOf(fromString).Elem().IsZero(),
					"%s.Scan(string) must populate target instead of silently returning zero value", tc.name)
			}

			fromEmpty := tc.newTarget()
			require.NoError(t, fromEmpty.Scan(""), "%s.Scan(\"\") must not fail", tc.name)

			fromNil := tc.newTarget()
			require.NoError(t, fromNil.Scan(nil), "%s.Scan(nil) must not fail", tc.name)
		})
	}
}

// P2-07: GORM enterprise models must persist explicit Enabled=false on Create,
// auto-generate UUIDs via BeforeCreate on CloudKnowledgeConnector & KBDocumentACLRule,
// and align AgentPromptVersion varchar(64) tags with migration 000188.
func TestEnterpriseModelsRespectExplicitEnabledFalseAndHooks(t *testing.T) {
	db := openTypesSQLite(t)
	require.NoError(t, db.AutoMigrate(
		&types.BudgetQuota{},
		&types.CloudKnowledgeConnector{},
		&types.KBDocumentACLRule{},
		&types.ModelPool{},
		&types.ModelPoolMember{},
		&types.PersonalSkill{},
	))

	bq := &types.BudgetQuota{
		RootTenantID: 1,
		ScopeType:    string(types.BudgetScopeCompany),
		ScopeID:      "1",
		Enabled:      false,
	}
	require.NoError(t, db.Create(bq).Error)
	var gotBQ types.BudgetQuota
	require.NoError(t, db.First(&gotBQ, "id = ?", bq.ID).Error)
	assert.False(t, gotBQ.Enabled, "BudgetQuota explicit Enabled=false must persist as false")

	conn := &types.CloudKnowledgeConnector{
		TenantID:        1,
		KnowledgeBaseID: "kb-1",
		Provider:        types.CloudProviderFeishuDocs,
		Name:            "disabled-conn",
		Enabled:         false,
	}
	require.NoError(t, db.Create(conn).Error)
	require.NotEmpty(t, conn.ID, "CloudKnowledgeConnector.BeforeCreate must populate UUID when empty")
	var gotConn types.CloudKnowledgeConnector
	require.NoError(t, db.First(&gotConn, "id = ?", conn.ID).Error)
	assert.False(t, gotConn.Enabled, "CloudKnowledgeConnector explicit Enabled=false must persist as false")

	acl := &types.KBDocumentACLRule{
		TenantID:        1,
		KnowledgeBaseID: "kb-1",
		KnowledgeID:     "doc-1",
		ACLMode:         types.DocumentACLModeRestricted,
	}
	require.NoError(t, db.Create(acl).Error)
	require.NotEmpty(t, acl.ID, "KBDocumentACLRule.BeforeCreate must populate UUID when empty")

	mp := &types.ModelPool{
		ID:        "pool-disabled",
		TenantID:  1,
		Name:      "disabled-pool",
		ModelType: types.ModelTypeKnowledgeQA,
		Enabled:   false,
	}
	require.NoError(t, db.Create(mp).Error)
	var gotMP types.ModelPool
	require.NoError(t, db.First(&gotMP, "id = ?", mp.ID).Error)
	assert.False(t, gotMP.Enabled, "ModelPool explicit Enabled=false must persist as false")

	mem := &types.ModelPoolMember{
		ID:      "mem-disabled",
		PoolID:  mp.ID,
		ModelID: "model-1",
		Enabled: false,
	}
	require.NoError(t, db.Create(mem).Error)
	var gotMem types.ModelPoolMember
	require.NoError(t, db.First(&gotMem, "id = ?", mem.ID).Error)
	assert.False(t, gotMem.Enabled, "ModelPoolMember explicit Enabled=false must persist as false")

	ps := &types.PersonalSkill{
		ID:           "ps-disabled",
		TenantID:     1,
		UserID:       "u-1",
		Name:         "disabled-skill",
		Instructions: "body",
		Enabled:      false,
	}
	require.NoError(t, db.Create(ps).Error)
	var gotPS types.PersonalSkill
	require.NoError(t, db.First(&gotPS, "id = ?", ps.ID).Error)
	assert.False(t, gotPS.Enabled, "PersonalSkill explicit Enabled=false must persist as false")

	rt := reflect.TypeOf(types.AgentPromptVersion{})
	agentField, ok := rt.FieldByName("AgentID")
	require.True(t, ok)
	assert.Contains(t, agentField.Tag.Get("gorm"), "varchar(64)",
		"AgentPromptVersion.AgentID must align with 000188 VARCHAR(64)")

	createdByField, ok := rt.FieldByName("CreatedBy")
	require.True(t, ok)
	assert.Contains(t, createdByField.Tag.Get("gorm"), "varchar(64)",
		"AgentPromptVersion.CreatedBy must align with 000188 VARCHAR(64)")
}
