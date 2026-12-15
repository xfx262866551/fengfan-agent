package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAuditLogRepositoryListFiltersKnowledgeBaseScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:audit-log-scope?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&types.AuditLog{}); err != nil {
		t.Fatalf("migrate audit log: %v", err)
	}
	rows := []*types.AuditLog{
		{TenantID: 7, ActorUserID: "u-7", Action: types.AuditActionMemberAdded},
		{TenantID: 7, ActorUserID: "u-7", Action: types.AuditActionQAAnswered, ScopeType: "session", ScopeID: "s-1"},
		{TenantID: 7, ActorUserID: "u-7", Action: types.AuditActionToolInvoked, ScopeType: "tool", ScopeID: "search"},
		{TenantID: 7, ActorUserID: "u-7", Action: types.AuditActionDocExported, ScopeType: "document_workflow", ScopeID: "wf-1"},
		{TenantID: 7, ActorUserID: "mcp-ep-7", Action: types.AuditActionMCPEndpointToolInvoked, ScopeType: "mcp_endpoint", ScopeID: "ep-7"},
		{TenantID: 7, Action: types.AuditActionKBUpdated, ScopeType: "knowledge_base", ScopeID: "kb-a"},
		{TenantID: 7, Action: types.AuditActionKnowledgeCreated, ScopeType: "knowledge_base", ScopeID: "kb-b"},
		{TenantID: 8, Action: types.AuditActionKBUpdated, ScopeType: "knowledge_base", ScopeID: "kb-a"},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("insert audit log: %v", err)
		}
	}

	repo := NewAuditLogRepository(db)
	got, err := repo.List(context.Background(), 7, &interfaces.AuditLogQuery{
		ScopeType: "knowledge_base",
		ScopeID:   "kb-a",
	})
	if err != nil {
		t.Fatalf("list audit logs: %v", err)
	}
	if len(got) != 1 || got[0].TenantID != 7 || got[0].ScopeID != "kb-a" {
		t.Fatalf("scope filter returned unexpected rows: %+v", got)
	}
	unscoped, err := repo.List(context.Background(), 7, &interfaces.AuditLogQuery{UnscopedOnly: true})
	if err != nil {
		t.Fatalf("list unscoped audit logs: %v", err)
	}
	if len(unscoped) != 1 || unscoped[0].Action != types.AuditActionMemberAdded {
		t.Fatalf("unscoped filter returned unexpected rows: %+v", unscoped)
	}
	all, err := repo.List(context.Background(), 7, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 7 {
		t.Fatalf("tenant list should include every scoped and unscoped event, got %d", len(all))
	}
	for _, query := range []*interfaces.AuditLogQuery{
		{Action: types.AuditActionQAAnswered},
		{ActorUserID: "mcp-ep-7"},
		{ScopeType: "mcp_endpoint"},
	} {
		filtered, err := repo.List(context.Background(), 7, query)
		if err != nil || len(filtered) != 1 {
			t.Fatalf("query %+v returned %d rows, err=%v", query, len(filtered), err)
		}
	}
	if scoped, err := repo.List(context.Background(), 8, nil); err != nil || len(scoped) != 1 || scoped[0].TenantID != 8 {
		t.Fatalf("cross-tenant rows leaked: %+v err=%v", scoped, err)
	}
	var qa types.AuditLog
	if err := db.Where("tenant_id = ? AND action = ?", 7, types.AuditActionQAAnswered).First(&qa).Error; err != nil {
		t.Fatal(err)
	}
	start := qa.CreatedAt.Add(-time.Second)
	end := qa.CreatedAt.Add(time.Second)
	bounded, err := repo.List(context.Background(), 7, &interfaces.AuditLogQuery{Action: types.AuditActionQAAnswered, CreatedAfter: &start, CreatedBefore: &end})
	if err != nil || len(bounded) != 1 || bounded[0].Action != types.AuditActionQAAnswered {
		t.Fatalf("time/action range returned %+v err=%v", bounded, err)
	}
}
