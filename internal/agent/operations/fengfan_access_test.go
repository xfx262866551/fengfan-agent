package operations

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestFengfanModelAccess(t *testing.T) {
	c := Builtin()
	for _, id := range []string{"model.list", "model.get"} {
		op, ok := c.Get(id)
		if !ok {
			t.Fatal(id)
		}
		for _, role := range []types.TenantRole{types.TenantRoleViewer, types.TenantRoleContributor, types.TenantRoleAdmin, types.TenantRoleOwner} {
			a := Access{Role: role, Level: types.AssistantAccessReadOnly}
			_, blocked := c.Withheld(a, op)
			_, visible := c.For(a).Get(id)
			if visible == blocked || visible != (role == types.TenantRoleAdmin || role == types.TenantRoleOwner) {
				t.Errorf("%s %s visible=%v blocked=%v", id, role, visible, blocked)
			}
		}
	}
}
