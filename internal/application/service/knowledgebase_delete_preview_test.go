package service

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func deletePreviewDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "preview.db")), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	require.NoError(t, db.AutoMigrate(&types.Knowledge{}, &types.Chunk{}, &types.WikiPage{}, &types.WikiFolder{}, &types.DataSource{}))
	// kb_shares has associations unrelated to this read path; use its actual
	// soft-delete and ownership columns without migrating those associations.
	require.NoError(t, db.Exec(`CREATE TABLE kb_shares (id TEXT PRIMARY KEY, knowledge_base_id TEXT, source_tenant_id INTEGER, deleted_at DATETIME)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE audit_logs (id TEXT PRIMARY KEY, content TEXT)`).Error)
	return db
}

func deletePreviewSnapshot(t *testing.T, db *gorm.DB) string {
	t.Helper()
	snapshot := make(map[string][]map[string]interface{})
	for _, table := range []string{"knowledges", "chunks", "wiki_pages", "wiki_folders", "data_sources", "kb_shares", "audit_logs"} {
		var rows []map[string]interface{}
		require.NoError(t, db.Table(table).Order("id").Find(&rows).Error)
		snapshot[table] = rows
	}
	data, err := json.Marshal(snapshot)
	require.NoError(t, err)
	return string(data)
}

func TestKnowledgeBaseDeletePreviewCountsAndNoWrites(t *testing.T) {
	db := deletePreviewDB(t)
	ctx := context.Background()
	kb := &types.KnowledgeBase{ID: "target", TenantID: 1, Name: "Target", Type: types.KnowledgeBaseTypeFAQ}
	deleted := gorm.DeletedAt{Time: time.Now().UTC(), Valid: true}
	rows := []*types.Knowledge{
		{ID: "doc", TenantID: 1, KnowledgeBaseID: kb.ID, Type: "file", ParseStatus: types.ParseStatusCompleted, StorageSize: 100},
		{ID: "deleting", TenantID: 1, KnowledgeBaseID: kb.ID, Type: types.KnowledgeTypeManual, ParseStatus: types.ParseStatusDeleting, StorageSize: 200},
		{ID: "faq1", TenantID: 1, KnowledgeBaseID: kb.ID, Type: types.KnowledgeTypeFAQ, StorageSize: 30},
		{ID: "faq2", TenantID: 1, KnowledgeBaseID: kb.ID, Type: types.KnowledgeTypeFAQ, StorageSize: 40},
		{ID: "deleted", TenantID: 1, KnowledgeBaseID: kb.ID, Type: "file", StorageSize: 9000, DeletedAt: deleted},
		{ID: "other-tenant", TenantID: 2, KnowledgeBaseID: kb.ID, Type: "file", StorageSize: 8000},
		{ID: "other-kb", TenantID: 1, KnowledgeBaseID: "other", Type: "file", StorageSize: 7000},
	}
	for _, row := range rows {
		require.NoError(t, db.Create(row).Error)
	}
	for i, row := range []types.Chunk{
		{ID: "c1", TenantID: 1, KnowledgeBaseID: kb.ID, KnowledgeID: "doc", ChunkType: types.ChunkTypeText},
		{ID: "c2", TenantID: 1, KnowledgeBaseID: kb.ID, KnowledgeID: "deleting", ChunkType: types.ChunkTypeParentText},
		{ID: "c3", TenantID: 1, KnowledgeBaseID: kb.ID, KnowledgeID: "faq1", ChunkType: types.ChunkTypeFAQ},
		{ID: "c4", TenantID: 1, KnowledgeBaseID: kb.ID, KnowledgeID: "faq2", ChunkType: types.ChunkTypeFAQ, IsEnabled: false},
		{ID: "c5", TenantID: 1, KnowledgeBaseID: kb.ID, KnowledgeID: "doc", ChunkType: types.ChunkTypeSummary},
		{ID: "c6", TenantID: 1, KnowledgeBaseID: kb.ID, KnowledgeID: "doc", ChunkType: types.ChunkTypeFAQ, DeletedAt: deleted},
		{ID: "c7", TenantID: 2, KnowledgeBaseID: kb.ID, KnowledgeID: "other-tenant", ChunkType: types.ChunkTypeFAQ},
		{ID: "c8", TenantID: 1, KnowledgeBaseID: "other", KnowledgeID: "other-kb", ChunkType: types.ChunkTypeText},
	} {
		row.SeqID = int64(i + 1)
		require.NoError(t, db.Create(&row).Error)
	}
	// All auxiliary resources exercise both tenant and KB boundaries and soft deletion.
	for _, model := range []interface{}{&types.WikiPage{}, &types.WikiFolder{}, &types.DataSource{}} {
		for _, row := range []map[string]interface{}{
			{"id": "live1", "tenant_id": 1, "knowledge_base_id": kb.ID},
			{"id": "live2", "tenant_id": 1, "knowledge_base_id": kb.ID},
			{"id": "deleted", "tenant_id": 1, "knowledge_base_id": kb.ID, "deleted_at": deleted.Time},
			{"id": "other-tenant", "tenant_id": 2, "knowledge_base_id": kb.ID},
			{"id": "other-kb", "tenant_id": 1, "knowledge_base_id": "other"},
		} {
			require.NoError(t, db.Model(model).Create(row).Error)
		}
	}
	require.NoError(t, db.Exec(`INSERT INTO kb_shares VALUES ('s1','target',1,NULL),('s2','target',1,NULL),('s3','other',1,NULL),('s4','target',1,CURRENT_TIMESTAMP)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO audit_logs VALUES ('existing','unchanged')`).Error)
	before := deletePreviewSnapshot(t, db)
	// SQLite enforces read-only at the connection level, not just by convention.
	require.NoError(t, db.Exec("PRAGMA query_only = ON").Error)
	svc := NewKnowledgeBaseDeletePreviewService(db)
	for i := 0; i < 2; i++ {
		preview, err := svc.PreviewKnowledgeBaseDelete(ctx, kb)
		require.NoError(t, err)
		require.Equal(t, &types.KnowledgeBaseDeletePreview{
			KnowledgeBaseID: kb.ID, Name: kb.Name, Type: kb.Type,
			KnowledgeCount: 4, DocumentCount: 2, FAQContainerCount: 2,
			ChunkCount: 5, FAQEntryCount: 2, WikiPageCount: 2, WikiFolderCount: 2,
			DataSourceCount: 2, ShareCount: 2, StorageBytes: 370,
			VectorIndexCleanup: true, Irreversible: true,
		}, preview)
		workerRows, err := repository.NewKnowledgeRepository(db).ListKnowledgeByKnowledgeBaseID(ctx, kb.TenantID, kb.ID)
		require.NoError(t, err)
		require.Len(t, workerRows, int(preview.KnowledgeCount))
		var storage int64
		for _, row := range workerRows {
			storage += row.StorageSize
		}
		require.Equal(t, storage, preview.StorageBytes)
		require.Equal(t, before, deletePreviewSnapshot(t, db))
	}
}

func TestKnowledgeBaseDeletePreviewEmptyFAQDoesNotCreateContainer(t *testing.T) {
	db := deletePreviewDB(t)
	before := deletePreviewSnapshot(t, db)
	require.NoError(t, db.Exec("PRAGMA query_only = ON").Error)
	preview, err := NewKnowledgeBaseDeletePreviewService(db).PreviewKnowledgeBaseDelete(context.Background(), &types.KnowledgeBase{ID: "empty", TenantID: 1, Type: types.KnowledgeBaseTypeFAQ})
	require.NoError(t, err)
	require.Equal(t, &types.KnowledgeBaseDeletePreview{KnowledgeBaseID: "empty", Type: types.KnowledgeBaseTypeFAQ, VectorIndexCleanup: true, Irreversible: true}, preview)
	require.Equal(t, before, deletePreviewSnapshot(t, db))
}

func TestKnowledgeBaseDeletePreviewErrors(t *testing.T) {
	db := deletePreviewDB(t)
	svc := NewKnowledgeBaseDeletePreviewService(db)
	_, err := svc.PreviewKnowledgeBaseDelete(context.Background(), nil)
	require.Error(t, err)
	_, err = NewKnowledgeBaseDeletePreviewService(nil).PreviewKnowledgeBaseDelete(context.Background(), &types.KnowledgeBase{ID: "x", TenantID: 1})
	require.Error(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	preview, err := svc.PreviewKnowledgeBaseDelete(ctx, &types.KnowledgeBase{ID: "x", TenantID: 1})
	require.Error(t, err)
	require.Nil(t, preview)
	require.NoError(t, db.Exec("DROP TABLE wiki_pages").Error)
	preview, err = svc.PreviewKnowledgeBaseDelete(context.Background(), &types.KnowledgeBase{ID: "x", TenantID: 1})
	require.Error(t, err)
	require.Nil(t, preview)
}
