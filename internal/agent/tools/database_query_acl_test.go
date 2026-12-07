package tools

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stubDocACLDeniedLister struct {
	denied []string
	err    error
}

func (s *stubDocACLDeniedLister) DeniedKnowledgeIDsForCaller(_ context.Context, _ []string) ([]string, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.denied, nil
}

func TestDatabaseQueryTool_EnforcesDocumentACL(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`
		CREATE TABLE knowledge_bases (id TEXT PRIMARY KEY, tenant_id INTEGER, name TEXT, is_temporary BOOLEAN DEFAULT 0, expiry_retrieval_policy TEXT DEFAULT 'remind_only', deleted_at DATETIME);
		CREATE TABLE knowledges (id TEXT PRIMARY KEY, tenant_id INTEGER, knowledge_base_id TEXT, title TEXT, expires_at DATETIME, deleted_at DATETIME);
		CREATE TABLE chunks (id TEXT PRIMARY KEY, tenant_id INTEGER, knowledge_base_id TEXT, knowledge_id TEXT, content TEXT, is_enabled BOOLEAN DEFAULT 1, deleted_at DATETIME);
		INSERT INTO knowledge_bases (id, tenant_id, name, is_temporary, expiry_retrieval_policy) VALUES ('kb-1', 11, '研发库', 0, 'exclude');
		INSERT INTO knowledges (id, tenant_id, knowledge_base_id, title, expires_at) VALUES
			('doc-public', 11, 'kb-1', '公开规范', NULL),
			('doc-secret', 11, 'kb-1', '高密薪酬', NULL),
			('doc-expired', 11, 'kb-1', '过期废止制度', '2020-01-01 00:00:00');
		INSERT INTO chunks (id, tenant_id, knowledge_base_id, knowledge_id, content, is_enabled) VALUES
			('c-pub', 11, 'kb-1', 'doc-public', '公开文档正文', 1),
			('c-sec', 11, 'kb-1', 'doc-secret', '绝密工资单数据', 1),
			('c-exp', 11, 'kb-1', 'doc-expired', '废止制度正文', 1);
	`).Error)

	targets := types.SearchTargets{{
		Type:            types.SearchTargetTypeKnowledgeBase,
		KnowledgeBaseID: "kb-1",
		TenantID:        11,
	}}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))

	t.Run("restricted and expired exclude-policy documents and chunks are excluded from SQL results", func(t *testing.T) {
		tool := NewDatabaseQueryTool(db, targets).WithDocumentACLLister(&stubDocACLDeniedLister{
			denied: []string{"doc-secret"},
		})
		args, _ := json.Marshal(DatabaseQueryInput{SQL: "SELECT id, content FROM chunks ORDER BY id"})
		res, execErr := tool.Execute(ctx, args)
		require.NoError(t, execErr)
		require.True(t, res.Success)
		assert.Contains(t, res.Output, "公开文档正文")
		assert.NotContains(t, res.Output, "绝密工资单数据")
		assert.NotContains(t, res.Output, "废止制度正文")

		args2, _ := json.Marshal(DatabaseQueryInput{SQL: "SELECT id, title FROM knowledges ORDER BY id"})
		res2, execErr2 := tool.Execute(ctx, args2)
		require.NoError(t, execErr2)
		require.True(t, res2.Success)
		assert.Contains(t, res2.Output, "公开规范")
		assert.NotContains(t, res2.Output, "高密薪酬")
		assert.NotContains(t, res2.Output, "过期废止制度")
	})

	t.Run("fails closed when ACL lister returns error", func(t *testing.T) {
		tool := NewDatabaseQueryTool(db, targets).WithDocumentACLLister(&stubDocACLDeniedLister{
			err: errors.New("acl db unavailable"),
		})
		args, _ := json.Marshal(DatabaseQueryInput{SQL: "SELECT id, content FROM chunks"})
		res, execErr := tool.Execute(ctx, args)
		require.Error(t, execErr)
		assert.False(t, res.Success)
	})
}
