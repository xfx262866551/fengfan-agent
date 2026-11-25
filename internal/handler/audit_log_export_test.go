package handler

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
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
	entries    []*types.AuditLog
	logged     []*types.AuditLog
	purgedDays []int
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
		if q != nil && q.AfterID > 0 && e.ID >= q.AfterID {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *stubAuditLogService) Purge(_ context.Context, retentionDays int) (int64, error) {
	s.purgedDays = append(s.purgedDays, retentionDays)
	return 3, nil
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
				ScopeType:     "@SUM(A1:A2)",
				ScopeID:       "\t=evil",
				TargetType:    "\r=evil",
				TargetID:      "   =leading_space",
				RequestPath:   "/api/v1/test",
				RequestMethod: "POST",
				Outcome:       types.AuditOutcomeSuccess,
				Details:       types.JSON(`{"note":"=HYPERLINK(\"http://bad\")"}`),
				CreatedAt:     now,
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
	records, err := csv.NewReader(bytes.NewReader(wCSV.Body.Bytes())).ReadAll()
	if err != nil || len(records) != 2 {
		t.Fatalf("csv parse err=%v records=%d", err, len(records))
	}
	row := records[1]
	// columns: 2=actor_user_id, 3=actor_role, 4=action, 5=scope_type, 6=scope_id, 7=target_type, 8=target_id
	for _, idx := range []int{2, 3, 4, 5, 6, 7, 8} {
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

	// 4. Retention purge succeeds and forwards retention_days
	wPurge := httptest.NewRecorder()
	reqPurge := httptest.NewRequest(http.MethodPost, "/tenants/1/audit-log/purge", bytes.NewBufferString(`{"retention_days":90}`))
	reqPurge.Header.Set("Content-Type", "application/json")
	rAdm.ServeHTTP(wPurge, reqPurge)
	if wPurge.Code != http.StatusOK {
		t.Fatalf("purge expected 200, got %d (%s)", wPurge.Code, wPurge.Body.String())
	}
	if len(auditSvc.purgedDays) != 1 || auditSvc.purgedDays[0] != 90 {
		t.Fatalf("expected purge called with 90 days, got %v", auditSvc.purgedDays)
	}
}
