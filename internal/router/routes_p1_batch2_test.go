package router

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type batch2PortalKBs struct {
	interfaces.KnowledgeBaseRepository
	writable map[string]bool
	checked  []string
}

func (s *batch2PortalKBs) GetKnowledgeBaseByIDs(_ context.Context, ids []string) ([]*types.KnowledgeBase, error) {
	rows := make([]*types.KnowledgeBase, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, &types.KnowledgeBase{ID: id, TenantID: 100, Hierarchy: types.KBHierarchyDepartment})
	}
	return rows, nil
}
func (s *batch2PortalKBs) CheckWritableForKB(_ context.Context, id string, tenant uint64) (bool, error) {
	s.checked = append(s.checked, id)
	return tenant == 100 && s.writable[id], nil
}
func (*batch2PortalKBs) GetKnowledgeBaseByIDForCaller(context.Context, string) (*types.KnowledgeBase, error) {
	return nil, types.ErrPortalForbidden
}

func TestP1Batch2ProductionRoutesAndPortalPermissions(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	h := newEnterpriseHarness(t)
	require.NoError(t, h.db.AutoMigrate(&types.ExternalDataSource{}, &types.ExternalDBTable{},
		&types.ExternalDBColumn{}, &types.WikiPortal{}))
	kbs := &batch2PortalKBs{writable: map[string]bool{"kb-allowed": true}}
	portals := service.NewWikiPortalServiceForContainer(repository.NewWikiPortalRepository(h.db), nil, kbs, nil, nil)
	portals.WithPortalScopeAuthorizer(kbs)
	for _, p := range []*types.WikiPortal{
		{ID: "portal-allowed", TenantID: 100, KBID: "kb-allowed", Slug: "allowed", Title: "Allowed"},
		{ID: "portal-denied", TenantID: 100, KBID: "kb-denied", Slug: "denied", Title: "Denied"},
		{ID: "portal-foreign", TenantID: 200, KBID: "kb-foreign", Slug: "foreign", Title: "Foreign"},
	} {
		require.NoError(t, h.db.Create(p).Error)
	}
	require.NoError(t, h.db.Exec(`INSERT INTO sessions (id, tenant_id, user_id, title) VALUES (?, ?, ?, ?)`,
		"export-session", 100, "admin-1", "Export").Error)
	enabled := true
	g := &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}},
		apiKeyAuthorizer: middleware.NewAPIKeyRouteAuthorizer()}
	engine := gin.New()
	engine.Use(middleware.ErrorHandler())
	api := engine.Group("/api/v1")
	RegisterEnterpriseRoutes(api, EnterpriseHandlers{
		ExternalDB: handler.NewExternalDataSourceHandler(service.NewExternalDataSourceService(
			repository.NewExternalDataSourceRepository(h.db), repository.NewExternalDBSchemaRepository(h.db), nil, nil), nil),
		SessionHistory: handler.NewSessionHistoryHandler(service.NewSessionHistoryService(h.db)),
	}, g)
	RegisterKnowledgeBaseRoutesFull(api, &handler.KnowledgeBaseHandler{}, nil, handler.NewWikiPortalHandler(portals), g)
	h.r = engine
	admin := enterpriseCtx(t, 100, "admin-1", types.TenantRoleAdmin)
	id := createExternalDS(t, h, 100, `{"name":"OA","driver":"postgres","host":"localhost",`+
		`"port":5432,"database_name":"db","username":"reader","password":"secret"}`)
	body := `{"name":"Updated","driver":"postgres","host":"localhost","port":5432,` +
		`"database_name":"db","username":"reader"}`
	cases := []struct{ method, pattern, path, body string }{
		{"GET", "/tenants/:id/external-data-sources/:ds_id/columns", "/tenants/100/external-data-sources/" + id + "/columns", ""},
		{"PUT", "/tenants/:id/external-data-sources/:ds_id", "/tenants/100/external-data-sources/" + id, body},
		{"POST", "/tenants/:id/external-data-sources/:ds_id/disable", "/tenants/100/external-data-sources/" + id + "/disable", ""},
		{"GET", "/tenants/:id/sessions/:session_id/export", "/tenants/100/sessions/export-session/export", ""},
		{"GET", "/tenants/:id/wiki-portals", "/tenants/100/wiki-portals", ""},
	}
	for _, tc := range cases {
		t.Run(tc.method+tc.pattern, func(t *testing.T) {
			registered := false
			for _, route := range engine.Routes() {
				if route.Method == tc.method && route.Path == "/api/v1"+tc.pattern {
					registered = true
				}
			}
			require.True(t, registered, "must use the production registration")
			h.do(admin, t, tc.method, tc.path, tc.body, http.StatusOK)
			foreign := enterpriseCtx(t, 200, "admin-2", types.TenantRoleAdmin)
			h.do(foreign, t, tc.method, tc.path, tc.body, http.StatusForbidden)
		})
	}
	viewer := enterpriseCtx(t, 100, "viewer", types.TenantRoleViewer)
	for _, tc := range cases[:3] {
		h.do(viewer, t, tc.method, tc.path, tc.body, http.StatusForbidden)
	}
	w := h.do(admin, t, "GET", "/tenants/100/wiki-portals", "", http.StatusOK)
	var response struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.Len(t, response.Data, 1)
	require.Equal(t, "portal-allowed", response.Data[0].ID)
	require.Contains(t, kbs.checked, "kb-denied", "real authorizePublish must check and filter denied portals")
	require.NotContains(t, w.Body.String(), "portal-denied")
	require.NotContains(t, w.Body.String(), "portal-foreign")
	kbs.writable["kb-allowed"] = false
	w = h.do(viewer, t, "GET", "/tenants/100/wiki-portals", "", http.StatusOK)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.Empty(t, response.Data)
	// No authenticated tenant context must fail closed before the handler.
	req := httptest.NewRequest("GET", "/api/v1/tenants/100/wiki-portals", nil)
	unauthenticated := httptest.NewRecorder()
	engine.ServeHTTP(unauthenticated, req)
	require.Equal(t, http.StatusUnauthorized, unauthenticated.Code)
}

func TestP1Batch2SwaggerAnnotationsMatchProduction(t *testing.T) {
	engine := gin.New()
	g := &rbacGuards{apiKeyAuthorizer: middleware.NewAPIKeyRouteAuthorizer()}
	api := engine.Group("/api/v1")
	RegisterEnterpriseRoutes(api, EnterpriseHandlers{ExternalDB: &handler.ExternalDataSourceHandler{},
		SessionHistory: &handler.SessionHistoryHandler{}}, g)
	RegisterKnowledgeBaseRoutesFull(api, &handler.KnowledgeBaseHandler{}, nil, &handler.WikiPortalHandler{}, g)
	paths := map[string]bool{}
	for _, route := range engine.Routes() {
		paths[route.Method+" "+route.Path] = true
	}
	routerPattern := regexp.MustCompile(`@Router[[:space:]]+(\S+)[[:space:]]+\[([[:alnum:]]+)\]`)
	paramPattern := regexp.MustCompile(`\{([^}]+)\}`)
	counts := map[string]int{}
	for _, name := range []string{"external_datasource.go", "session_history.go", "wiki_portal.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), "../handler/"+name, nil, parser.ParseComments)
		require.NoError(t, err)
		for _, declaration := range f.Decls {
			fn, ok := declaration.(*ast.FuncDecl)
			if !ok || fn.Doc == nil || (name == "wiki_portal.go" && fn.Name.Name != "ListPortals") {
				continue
			}
			doc := fn.Doc.Text()
			match := routerPattern.FindStringSubmatch(doc)
			if match == nil {
				continue
			}
			counts[name]++
			path := match[1]
			require.True(t, strings.HasPrefix(path, "/tenants/{id}/"), doc)
			for _, parameter := range paramPattern.FindAllStringSubmatch(path, -1) {
				annotation := regexp.MustCompile(`@Param\s+` + regexp.QuoteMeta(parameter[1]) +
					`[[:space:]]+path[[:space:]]+\S+[[:space:]]+true\b`)
				require.Regexp(t, annotation, doc, "every path parameter must be documented")
				path = strings.ReplaceAll(path, parameter[0], ":"+parameter[1])
			}
			require.True(t, paths[strings.ToUpper(match[2])+" /api/v1"+path], doc)
		}
	}
	require.Equal(t, 13, counts["external_datasource.go"], "include adjacent datasource annotations")
	require.Equal(t, 1, counts["session_history.go"])
	require.Equal(t, 1, counts["wiki_portal.go"])
	contract, err := os.ReadFile("../../docs/enterprise/api-contract.md")
	require.NoError(t, err)
	for _, path := range []string{
		"/tenants/{id}/external-data-sources/{ds_id}/columns",
		"/tenants/{id}/external-data-sources/{ds_id}",
		"/tenants/{id}/external-data-sources/{ds_id}/disable",
		"/tenants/{id}/sessions/{session_id}/export", "/tenants/{id}/wiki-portals",
	} {
		require.Contains(t, string(contract), path)
	}
}

func TestP1Batch2GeneratedSwaggerTenantRoutes(t *testing.T) {
	raw, err := os.ReadFile("../../docs/swagger.json")
	require.NoError(t, err)
	var document struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name, In string
				Required bool
			}
		}
	}
	require.NoError(t, json.Unmarshal(raw, &document))
	yaml, err := os.ReadFile("../../docs/swagger.yaml")
	require.NoError(t, err)
	for _, tc := range []struct {
		method, path string
		params       []string
	}{
		{"get", "/tenants/{id}/external-data-sources/{ds_id}/columns", []string{"id", "ds_id"}},
		{"put", "/tenants/{id}/external-data-sources/{ds_id}", []string{"id", "ds_id"}},
		{"post", "/tenants/{id}/external-data-sources/{ds_id}/disable", []string{"id", "ds_id"}},
		{"get", "/tenants/{id}/sessions/{session_id}/export", []string{"id", "session_id"}},
		{"get", "/tenants/{id}/wiki-portals", []string{"id"}},
	} {
		operation, ok := document.Paths[tc.path][tc.method]
		require.True(t, ok, tc.method+" "+tc.path)
		params := map[string]bool{}
		for _, p := range operation.Parameters {
			if p.In == "path" && p.Required {
				params[p.Name] = true
			}
		}
		for _, name := range tc.params {
			require.True(t, params[name], tc.path+" parameter "+name)
		}
		require.Len(t, params, len(tc.params), "no stale resource parameter names")
		require.Contains(t, string(yaml), "  "+tc.path+":")
	}
	for _, stale := range []string{"/external-data-sources", "/external-data-sources/{ds_id}/columns",
		"/external-data-sources/{id}", "/external-data-sources/{id}/disable", "/sessions/{id}/export"} {
		require.NotContains(t, document.Paths, stale)
	}
}
