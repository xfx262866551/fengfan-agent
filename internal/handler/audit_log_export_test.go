package handler

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type stubAuditLogService struct {
	entries         []*types.AuditLog
	logged          []*types.AuditLog
	purgedDays      []int
	purgedTenantIDs [][]uint64
}

func (s *stubAuditLogService) Log(_ context.Context, entry *types.AuditLog) error {
	s.logged = append(s.logged, entry)
	return nil
}

func (s *stubAuditLogService) LogDenied(context.Context, *gin.Context, uint64, string, string, types.TenantRole) error {
	return nil
}

func (s *stubAuditLogService) List(_ context.Context, tenantID uint64, q *interfaces.AuditLogQuery) ([]*types.AuditLog, error) {
	var out []*types.AuditLog
	for _, e := range s.entries {
		if e.TenantID != tenantID {
			continue
		}
		if q != nil && q.Action != "" && e.Action != q.Action {
			continue
		}
		if q != nil && q.ActorUserID != "" && e.ActorUserID != q.ActorUserID {
			continue
		}
		if q != nil && q.ScopeType != "" && e.ScopeType != q.ScopeType {
			continue
		}
		if q != nil && q.ScopeID != "" && e.ScopeID != q.ScopeID {
			continue
		}
		if q != nil && q.ExcludeScopeType != "" && e.ScopeType == q.ExcludeScopeType {
			continue
		}
		if q != nil && q.UnscopedOnly && e.ScopeType != "" {
			continue
		}
		if q != nil && q.AfterID > 0 && e.ID >= q.AfterID {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

func TestAuditTenantListAndExportsIncludeScopedMCPActivity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Now().UTC().Truncate(time.Second)
	auditSvc := &stubAuditLogService{entries: []*types.AuditLog{
		{ID: 1, TenantID: 1, ActorUserID: "u-1", Action: types.AuditActionMemberAdded, CreatedAt: now},
		{ID: 2, TenantID: 1, ActorUserID: "u-1", Action: types.AuditActionQAAnswered, ScopeType: "session", CreatedAt: now},
		{ID: 3, TenantID: 1, ActorUserID: "u-1", Action: types.AuditActionToolInvoked, ScopeType: "tool", CreatedAt: now},
		{ID: 4, TenantID: 1, ActorUserID: "u-1", Action: types.AuditActionDocExported, ScopeType: "document_workflow", CreatedAt: now},
		{ID: 5, TenantID: 1, ActorUserID: "mcp-ep-1", Action: types.AuditActionMCPEndpointToolInvoked, ScopeType: "mcp_endpoint", ScopeID: "ep-1", CreatedAt: now},
		{ID: 6, TenantID: 2, ActorUserID: "mcp-ep-2", Action: types.AuditActionMCPEndpointToolInvoked, ScopeType: "mcp_endpoint", ScopeID: "ep-2", CreatedAt: now},
	}}
	h := NewAuditLogHandler(auditSvc)
	h.SetOrgService(&stubOrgAdminGate{companyAdmins: map[string]bool{"company-admin": true}})
	r := gin.New()
	attachTestAuditAuth(r, "company-admin", &types.Tenant{ID: 1}, types.TenantRoleAdmin, false)
	r.GET("/tenants/:id/audit-log", h.ListTenantAuditLog)
	r.GET("/tenants/:id/audit-log/export", h.ExportTenantAuditLog)

	wList := httptest.NewRecorder()
	r.ServeHTTP(wList, httptest.NewRequest(http.MethodGet, "/tenants/1/audit-log", nil))
	var listed auditLogListResponse
	if wList.Code != http.StatusOK || json.Unmarshal(wList.Body.Bytes(), &listed) != nil || len(listed.Data) != 5 {
		t.Fatalf("tenant list should contain five scoped/unscoped rows: status=%d body=%s", wList.Code, wList.Body.String())
	}

	for _, format := range []string{"csv", "jsonl"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/tenants/1/audit-log/export?format="+format, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s export status=%d body=%s", format, w.Code, w.Body.String())
		}
		if format == "csv" {
			rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(w.Body.Bytes(), []byte{0xEF, 0xBB, 0xBF}))).ReadAll()
			if err != nil || len(rows) != 6 {
				t.Fatalf("CSV should contain header and five tenant rows: rows=%d err=%v", len(rows), err)
			}
			if rows[5][4] != string(types.AuditActionMCPEndpointToolInvoked) || rows[5][5] != "mcp_endpoint" {
				t.Fatalf("CSV omitted MCP endpoint activity: %v", rows[5])
			}
			continue
		}
		lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
		if len(lines) != 5 {
			t.Fatalf("JSONL should contain five tenant rows, got %d", len(lines))
		}
		var mcpRow types.AuditLog
		if err := json.Unmarshal([]byte(lines[4]), &mcpRow); err != nil || mcpRow.Action != types.AuditActionMCPEndpointToolInvoked || mcpRow.ScopeType != "mcp_endpoint" {
			t.Fatalf("JSONL omitted MCP endpoint activity: row=%+v err=%v", mcpRow, err)
		}
	}

	for _, query := range []string{"action=qa.answered", "actor=mcp-ep-1", "scope_type=mcp_endpoint&scope_id=ep-1"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/tenants/1/audit-log/export?format=jsonl&"+query, nil))
		lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
		if w.Code != http.StatusOK || len(lines) != 1 {
			t.Fatalf("filtered export %q should return one tenant row: status=%d body=%s", query, w.Code, w.Body.String())
		}
	}
}

func (s *stubAuditLogService) Purge(_ context.Context, retentionDays int) (int64, error) {
	s.purgedDays = append(s.purgedDays, retentionDays)
	return 3, nil
}

func (s *stubAuditLogService) PurgeForTenants(_ context.Context, tenantIDs []uint64, retentionDays int) (int64, error) {
	s.purgedDays = append(s.purgedDays, retentionDays)
	s.purgedTenantIDs = append(s.purgedTenantIDs, append([]uint64(nil), tenantIDs...))
	cutoff := time.Now().UTC().Add(-time.Duration(retentionDays) * 24 * time.Hour)
	var kept []*types.AuditLog
	var deleted int64
	for _, e := range s.entries {
		inScope := false
		for _, id := range tenantIDs {
			if id > 0 && e.TenantID == id {
				inScope = true
				break
			}
		}
		if inScope && e.CreatedAt.Before(cutoff) {
			deleted++
			continue
		}
		kept = append(kept, e)
	}
	s.entries = kept
	return deleted, nil
}

func attachTestAuditAuth(r *gin.Engine, userID string, tenant *types.Tenant, role types.TenantRole, isSysAdmin bool) {
	r.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		ctx = context.WithValue(ctx, types.UserIDContextKey, userID)
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, role)
		if tenant != nil {
			ctx = context.WithValue(ctx, types.TenantInfoContextKey, tenant)
		}
		if isSysAdmin {
			ctx = context.WithValue(ctx, types.SystemAdminContextKey, true)
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		if len(c.Errors) > 0 && !c.Writer.Written() {
			err := c.Errors.Last().Err
			if appErr, ok := err.(*apperrors.AppError); ok {
				c.AbortWithStatusJSON(appErr.HTTPCode, gin.H{"error": appErr.Message})
				return
			}
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
	})
}

func TestAuditLogExportCSVSanitizationJSONLPurgeAndRBAC(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Now().UTC()
	auditSvc := &stubAuditLogService{
		entries: []*types.AuditLog{
			{
				ID:            10,
				TenantID:      1,
				ActorUserID:   "=CMD('calc')",
				ActorRole:     "+admin",
				Action:        types.AuditAction("-2+3"),
				ScopeType:     "",
				ScopeID:       "\t=evil",
				TargetType:    "\r=evil",
				TargetID:      "   =leading_space",
				TargetUserID:  "@SUM(A1:A2)",
				RequestPath:   "/api/v1/test",
				RequestMethod: "POST",
				Outcome:       types.AuditOutcomeSuccess,
				Details:       types.JSON(`{"note":"=HYPERLINK(\"http://bad\")"}`),
				CreatedAt:     now.Add(-400 * 24 * time.Hour),
			},
			{
				ID:          11,
				TenantID:    0, // system-scope row must survive tenant purge
				ActorUserID: "sys-1",
				Action:      types.AuditActionSystemSettingChanged,
				CreatedAt:   now.Add(-400 * 24 * time.Hour),
			},
			{
				ID:          12,
				TenantID:    99, // foreign tenant row must survive tenant 1 purge
				ActorUserID: "other-1",
				Action:      types.AuditActionMemberAdded,
				CreatedAt:   now.Add(-400 * 24 * time.Hour),
			},
		},
	}
	orgSvc := &stubOrgAdminGate{companyAdmins: map[string]bool{"company-admin": true}}
	h := NewAuditLogHandler(auditSvc)
	h.SetOrgService(orgSvc)

	parentID := uint64(1)
	deptTenant := &types.Tenant{ID: 11, ParentID: &parentID}
	rootTenant := &types.Tenant{ID: 1, ParentID: nil}

	// 1. Non-company-admin (department admin and employee) rejected with 403
	for _, tc := range []struct {
		uid  string
		role types.TenantRole
	}{
		{"dept-mgr", types.TenantRoleAdmin},
		{"emp-1", types.TenantRoleContributor},
	} {
		r := gin.New()
		attachTestAuditAuth(r, tc.uid, deptTenant, tc.role, false)
		r.GET("/tenants/:id/audit-log/export", h.ExportTenantAuditLog)
		r.POST("/tenants/:id/audit-log/purge", h.PurgeTenantAuditLog)

		wExp := httptest.NewRecorder()
		r.ServeHTTP(wExp, httptest.NewRequest(http.MethodGet, "/tenants/11/audit-log/export?format=csv", nil))
		if wExp.Code != http.StatusForbidden {
			t.Fatalf("%s export expected 403, got %d", tc.uid, wExp.Code)
		}
		wPurge := httptest.NewRecorder()
		r.ServeHTTP(wPurge, httptest.NewRequest(http.MethodPost, "/tenants/11/audit-log/purge", bytes.NewBufferString(`{"retention_days":30}`)))
		if wPurge.Code != http.StatusForbidden {
			t.Fatalf("%s purge expected 403, got %d", tc.uid, wPurge.Code)
		}
	}

	// 2. Company admin exports CSV -> all dangerous prefixes neutralized with '
	rAdm := gin.New()
	attachTestAuditAuth(rAdm, "company-admin", rootTenant, types.TenantRoleAdmin, false)
	rAdm.GET("/tenants/:id/audit-log/export", h.ExportTenantAuditLog)
	rAdm.POST("/tenants/:id/audit-log/purge", h.PurgeTenantAuditLog)

	wCSV := httptest.NewRecorder()
	rAdm.ServeHTTP(wCSV, httptest.NewRequest(http.MethodGet, "/tenants/1/audit-log/export?format=csv", nil))
	if wCSV.Code != http.StatusOK {
		t.Fatalf("CSV export status=%d body=%s", wCSV.Code, wCSV.Body.String())
	}
	csvBytes := wCSV.Body.Bytes()
	if !bytes.HasPrefix(csvBytes, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("CSV export must start with UTF-8 BOM")
	}
	records, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(csvBytes, []byte{0xEF, 0xBB, 0xBF}))).ReadAll()
	if err != nil || len(records) != 2 {
		t.Fatalf("csv parse err=%v records=%d", err, len(records))
	}
	row := records[1]
	// columns: 2=actor_user_id, 3=actor_role, 4=action, 6=scope_id, 7=target_type, 8=target_id, 9=target_user_id
	for _, idx := range []int{2, 3, 4, 6, 7, 8, 9} {
		if !strings.HasPrefix(row[idx], "'") {
			t.Fatalf("col %d = %q was NOT neutralized with leading single quote", idx, row[idx])
		}
	}

	// 3. Company admin exports JSONL -> strictly parseable JSON per line
	wJSONL := httptest.NewRecorder()
	rAdm.ServeHTTP(wJSONL, httptest.NewRequest(http.MethodGet, "/tenants/1/audit-log/export?format=jsonl", nil))
	if wJSONL.Code != http.StatusOK {
		t.Fatalf("JSONL export status=%d", wJSONL.Code)
	}
	lines := strings.Split(strings.TrimSpace(wJSONL.Body.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 JSONL line, got %d", len(lines))
	}
	var parsed types.AuditLog
	if err := json.Unmarshal([]byte(lines[0]), &parsed); err != nil {
		t.Fatalf("invalid JSONL line: %v", err)
	}
	if parsed.ActorUserID != "=CMD('calc')" {
		t.Fatalf("JSONL should preserve raw ActorUserID without CSV quoting, got %q", parsed.ActorUserID)
	}

	// 4. Invalid retention_days (negative & zero) and trailing garbage must reject with 400
	for _, body := range []string{`{"retention_days":-5}`, `{"retention_days":0}`, `{"retention_days":4000}`, `{"retention_days":90} trailing`} {
		wBad := httptest.NewRecorder()
		reqBad := httptest.NewRequest(http.MethodPost, "/tenants/1/audit-log/purge", bytes.NewBufferString(body))
		reqBad.Header.Set("Content-Type", "application/json")
		rAdm.ServeHTTP(wBad, reqBad)
		if wBad.Code != http.StatusBadRequest {
			t.Fatalf("purge body %s expected 400, got %d (%s)", body, wBad.Code, wBad.Body.String())
		}
	}

	// 5. Retention purge with chunked request (ContentLength = -1) succeeds and isolates to tenant 1 only
	wPurge := httptest.NewRecorder()
	reqPurge := httptest.NewRequest(http.MethodPost, "/tenants/1/audit-log/purge", io.NopCloser(strings.NewReader(`{"retention_days":90}`)))
	reqPurge.ContentLength = -1
	reqPurge.Header.Set("Content-Type", "application/json")
	rAdm.ServeHTTP(wPurge, reqPurge)
	if wPurge.Code != http.StatusOK {
		t.Fatalf("purge expected 200, got %d (%s)", wPurge.Code, wPurge.Body.String())
	}
	if len(auditSvc.purgedDays) != 1 || auditSvc.purgedDays[0] != 90 {
		t.Fatalf("expected purge called with 90 days, got %v", auditSvc.purgedDays)
	}
	if len(auditSvc.purgedTenantIDs) != 1 || len(auditSvc.purgedTenantIDs[0]) != 1 || auditSvc.purgedTenantIDs[0][0] != 1 {
		t.Fatalf("expected tenant-scoped purge for [1], got %v", auditSvc.purgedTenantIDs)
	}
	if len(auditSvc.entries) != 2 || auditSvc.entries[0].TenantID != 0 || auditSvc.entries[1].TenantID != 99 {
		t.Fatalf("tenant purge must preserve tenant_id=0 and tenant_id=99 rows, remaining=%+v", auditSvc.entries)
	}
	for _, lg := range auditSvc.logged {
		if lg.ScopeType != "" {
			t.Fatalf("exported/purged audit event %s must have empty ScopeType for tenant visibility, got %q", lg.Action, lg.ScopeType)
		}
	}
}
