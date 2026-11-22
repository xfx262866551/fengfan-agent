package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务147 返工 P0-3（复核者独立审计）：`POST /system/docreader/reconnect`
// 会调用 documentReader.Reconnect 改写全局 DocReader 地址。原先只要求部门
// admin，与 CheckParserEngines 的口径不一致，等于留了改解析后端的旁路。
//
// 门禁必须发生在**调用之前**：非公司管理员打进来时，Reconnect 一次都不能被调。

type spyDocumentReader struct {
	interfaces.DocumentReader
	reconnectCalls int
	lastAddr       string
}

func (s *spyDocumentReader) Reconnect(addr string) error {
	s.reconnectCalls++
	s.lastAddr = addr
	return nil
}

func newReconnectTestContext(
	tenant *types.Tenant, role types.TenantRole, body string,
) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/system/docreader/reconnect", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, tenant.ID)
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, tenant)
	ctx = context.WithValue(ctx, types.TenantRoleContextKey, role)
	c.Request = c.Request.WithContext(ctx)
	c.Set(types.TenantIDContextKey.String(), tenant.ID)
	return c, w
}

func TestReconnectDocReaderForbiddenForNonCompanyAdmin(t *testing.T) {
	departmentID := uint64(1)
	cases := []struct {
		name   string
		tenant *types.Tenant
		role   types.TenantRole
		want   int
		calls  int
	}{
		{"部门管理员", &types.Tenant{ID: 11, ParentID: &departmentID}, types.TenantRoleAdmin, http.StatusForbidden, 0},
		{"部门 owner", &types.Tenant{ID: 11, ParentID: &departmentID}, types.TenantRoleOwner, http.StatusForbidden, 0},
		{"员工 viewer", &types.Tenant{ID: 11, ParentID: &departmentID}, types.TenantRoleViewer, http.StatusForbidden, 0},
		// 正对照：公司根租户 owner 通过门禁（后续失败在本用例可接受，
		// 只要 Reconnect 真的被调用过一次即可证明门禁没误杀）。
		// 公司管理员：门禁放行。127.0.0.1 会被既有的 SSRF 校验拒绝（正确行为），
		// 因此这里只断言「没有被 403 门禁拦下」，不要求 Reconnect 被调用。
		{"公司管理员", &types.Tenant{ID: 1}, types.TenantRoleOwner, -1, -1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spy := &spyDocumentReader{}
			h := &SystemHandler{documentReader: spy}
			c, w := newReconnectTestContext(tc.tenant, tc.role,
				`{"addr":"http://127.0.0.1:50051"}`)

			h.ReconnectDocReader(c)

			if tc.want > 0 {
				assert.Equal(t, tc.want, w.Code, w.Body.String())
			} else {
				assert.NotEqual(t, http.StatusForbidden, w.Code,
					"公司管理员必须通过门禁（后续失败可来自 SSRF 校验）")
			}
			if tc.calls >= 0 {
				assert.Equal(t, tc.calls, spy.reconnectCalls,
					"门禁必须在调用 documentReader.Reconnect 之前生效")
			}
			if tc.want == http.StatusForbidden {
				var body map[string]any
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
				assert.Equal(t, float64(1), body["code"])
				assert.Contains(t, body["msg"], "公司管理员")
				assert.Empty(t, spy.lastAddr, "被拒的请求不得留下任何 Reconnect 痕迹")
			}
		})
	}
}
