package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type stubWatermarkSettings struct {
	interfaces.SystemSettingService
	enabled bool
}

func (s *stubWatermarkSettings) GetBool(_ context.Context, _ string, _ string, def bool) bool {
	if s == nil {
		return def
	}
	return s.enabled
}

func (s *stubWatermarkSettings) Update(_ context.Context, key string, rawValue any) (*types.SystemSetting, error) {
	if b, ok := rawValue.(bool); ok {
		s.enabled = b
	}
	return &types.SystemSetting{Key: key}, nil
}

type stubOrgAdminGate struct {
	interfaces.OrgStructureService
	companyAdmins map[string]bool
}

func (s *stubOrgAdminGate) IsCompanyAdmin(_ context.Context, userID string) (bool, error) {
	return s.companyAdmins[userID], nil
}

func ginWithCaller(userID string, tenant *types.Tenant, role types.TenantRole, isSysAdmin bool, next gin.HandlerFunc) (*gin.Engine, *gin.Context) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		ctx = context.WithValue(ctx, types.UserContextKey, &types.User{ID: userID, Username: "张三", Email: "zhangsan@fengfan.local"})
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
			last := c.Errors.Last().Err
			if appErr, ok := last.(interface{ GetHTTPCode() int }); ok {
				c.AbortWithStatusJSON(appErr.GetHTTPCode(), gin.H{"error": last.Error()})
				return
			}
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": last.Error()})
		}
	})
	_ = next
	return r, nil
}

func TestSecurityWatermarkRBACAndToggle(t *testing.T) {
	settings := &stubWatermarkSettings{}
	orgSvc := &stubOrgAdminGate{companyAdmins: map[string]bool{"company-admin": true}}
	h := NewSecurityWatermarkHandler(settings, orgSvc, nil)

	parentID := uint64(1)
	deptTenant := &types.Tenant{ID: 11, ParentID: &parentID}
	rootTenant := &types.Tenant{ID: 1, ParentID: nil}

	// Non-company-admin (department admin & regular employee) -> 403 on PUT
	for _, tc := range []struct {
		name   string
		userID string
		tenant *types.Tenant
		role   types.TenantRole
	}{
		{"dept_admin", "dept-mgr", deptTenant, types.TenantRoleAdmin},
		{"employee", "emp-1", deptTenant, types.TenantRoleContributor},
	} {
		t.Run(tc.name+"_forbidden", func(t *testing.T) {
			r, _ := ginWithCaller(tc.userID, tc.tenant, tc.role, false, nil)
			r.PUT("/api/v1/security/watermark", h.UpdateWatermarkSetting)
			req := httptest.NewRequest(http.MethodPut, "/api/v1/security/watermark", bytes.NewBufferString(`{"enabled":true}`))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("%s expected 403, got %d (%s)", tc.name, w.Code, w.Body.String())
			}
		})
	}

	// Company admin enables watermark -> 200 and GET reflects enabled + user info
	rAdm, _ := ginWithCaller("company-admin", rootTenant, types.TenantRoleAdmin, false, nil)
	rAdm.PUT("/api/v1/security/watermark", h.UpdateWatermarkSetting)
	rAdm.GET("/api/v1/security/watermark", h.GetWatermarkSetting)

	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/security/watermark", bytes.NewBufferString(`{"enabled":true}`))
	reqPut.Header.Set("Content-Type", "application/json")
	wPut := httptest.NewRecorder()
	rAdm.ServeHTTP(wPut, reqPut)
	if wPut.Code != http.StatusOK {
		t.Fatalf("PUT expected 200, got %d (%s)", wPut.Code, wPut.Body.String())
	}

	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/security/watermark", nil)
	wGet := httptest.NewRecorder()
	rAdm.ServeHTTP(wGet, reqGet)
	if wGet.Code != http.StatusOK {
		t.Fatalf("GET expected 200, got %d", wGet.Code)
	}
	var body struct {
		Success bool `json:"success"`
		Data    struct {
			Enabled     bool   `json:"enabled"`
			DisplayName string `json:"display_name"`
			Email       string `json:"email"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wGet.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal GET: %v", err)
	}
	if !body.Data.Enabled || body.Data.DisplayName != "张三" {
		t.Fatalf("unexpected watermark GET response: %+v", body)
	}
}
