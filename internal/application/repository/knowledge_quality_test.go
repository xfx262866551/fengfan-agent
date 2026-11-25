package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newQualityRepo(t *testing.T) *knowledgeQualityRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.KnowledgeBase{}, &types.Knowledge{}))
	require.NoError(t, db.Exec(`
		CREATE TABLE sessions (
			id TEXT PRIMARY KEY,
			tenant_id INTEGER NOT NULL,
			deleted_at DATETIME
		);
		CREATE TABLE messages (
			id TEXT PRIMARY KEY,
			session_id TEXT NOT NULL,
			role TEXT NOT NULL,
			knowledge_references TEXT,
			created_at DATETIME NOT NULL,
			deleted_at DATETIME
		);
	`).Error)
	return &knowledgeQualityRepository{db: db}
}

// 任务156 审计 P1-1：
// 1. 排除 personal 个人私密库文档；
// 2. 排除 faq 类型知识库与 faq 类型文档行；
// 3. 250 篇中最新 200 篇均有命中而最旧 50 篇 0 命中时，limit=200 不得因先 LIMIT 后过滤而漏掉最旧 50 篇。
func TestZeroHitDocsFiltersPersonalFAQAndDoesNotDropOldZeroHit(t *testing.T) {
	r := newQualityRepo(t)
	ctx := context.Background()
	baseTime := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	kbs := []*types.KnowledgeBase{
		{ID: "kb-ent", Name: "公司制度", TenantID: 1, Type: types.KnowledgeBaseTypeDocument, Hierarchy: types.KBHierarchyEnterprise},
		{ID: "kb-personal", Name: "个人库", TenantID: 1, Type: types.KnowledgeBaseTypeDocument, Hierarchy: types.KBHierarchyPersonal},
		{ID: "kb-faq", Name: "常见问题库", TenantID: 1, Type: types.KnowledgeBaseTypeFAQ, Hierarchy: types.KBHierarchyEnterprise},
	}
	for _, kb := range kbs {
		require.NoError(t, r.db.Create(kb).Error)
	}

	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "doc-personal-zero", TenantID: 1, KnowledgeBaseID: "kb-personal",
		Type: "file", Title: "个人私密笔记", EnableStatus: "enabled", CreatedAt: baseTime.Add(500 * time.Minute),
	}).Error)
	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "doc-faq-kb-zero", TenantID: 1, KnowledgeBaseID: "kb-faq",
		Type: "file", Title: "FAQ库文档", EnableStatus: "enabled", CreatedAt: baseTime.Add(501 * time.Minute),
	}).Error)
	require.NoError(t, r.db.Create(&types.Knowledge{
		ID: "doc-faq-row-zero", TenantID: 1, KnowledgeBaseID: "kb-ent",
		Type: types.KnowledgeBaseTypeFAQ, Title: "FAQ虚拟行", EnableStatus: "enabled", CreatedAt: baseTime.Add(502 * time.Minute),
	}).Error)

	require.NoError(t, r.db.Exec(`INSERT INTO sessions (id, tenant_id) VALUES ('sess-1', 1)`).Error)

	type refItem struct {
		KnowledgeID string `json:"knowledge_id"`
	}
	var refs []refItem
	expectedOldIDs := make([]string, 0, 50)
	for i := 0; i < 250; i++ {
		id := fmt.Sprintf("doc-%03d", i)
		require.NoError(t, r.db.Create(&types.Knowledge{
			ID:              id,
			TenantID:        1,
			KnowledgeBaseID: "kb-ent",
			Type:            "file",
			Title:           fmt.Sprintf("企业文档-%03d", i),
			EnableStatus:    "enabled",
			CreatedAt:       baseTime.Add(time.Duration(i) * time.Minute),
		}).Error)
		if i < 50 {
			expectedOldIDs = append(expectedOldIDs, id)
		} else {
			refs = append(refs, refItem{KnowledgeID: id})
		}
	}

	rawRefs, err := json.Marshal(refs)
	require.NoError(t, err)
	require.NoError(t, r.db.Exec(
		`INSERT INTO messages (id, session_id, role, knowledge_references, created_at) VALUES (?, ?, ?, ?, ?)`,
		"msg-1", "sess-1", "assistant", string(rawRefs), baseTime.Add(300*time.Minute),
	).Error)

	rows, err := r.ZeroHitDocs(ctx, []uint64{1}, baseTime.Add(-24*time.Hour), 0, 200)
	require.NoError(t, err)
	require.Len(t, rows, 50, "必须返回最旧的 50 篇零命中文档，不得被最新 200 篇命中文档挤出 LIMIT 窗口")

	gotIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		gotIDs = append(gotIDs, row.KnowledgeID)
		assert.Equal(t, int64(0), row.HitCount)
		assert.NotEqual(t, "doc-personal-zero", row.KnowledgeID, "个人库文档必须被过滤")
		assert.NotEqual(t, "doc-faq-kb-zero", row.KnowledgeID, "FAQ 知识库文档必须被过滤")
		assert.NotEqual(t, "doc-faq-row-zero", row.KnowledgeID, "FAQ 类型文档行必须被过滤")
	}
	assert.ElementsMatch(t, expectedOldIDs, gotIDs)
	assert.Equal(t, "doc-049", rows[0].KnowledgeID, "同为零命中时按创建时间降序排列")
	assert.Equal(t, "doc-000", rows[49].KnowledgeID)
}
