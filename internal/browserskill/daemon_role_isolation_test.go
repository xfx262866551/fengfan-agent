package browserskill

import (
	"context"
	"testing"

	appruntime "github.com/Tencent/WeKnora/internal/runtime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDaemonStart_BlockedOnRoleAPIByDefault(t *testing.T) {
	prev := appruntime.ActiveProcessRole()
	t.Cleanup(func() { appruntime.SetActiveProcessRole(prev) })
	t.Setenv("WEKNORA_API_ALLOW_LOCAL_SUBPROCESS", "")
	t.Setenv("WEKNORA_API_ALLOW_LOCAL_BROWSERSKILL", "")
	appruntime.SetActiveProcessRole(appruntime.RoleAPI)

	mgr := &Manager{binary: "nonexistent-bsk-binary"}
	d, err := mgr.start(context.Background())
	assert.Nil(t, d)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "disabled on api role")

	// Calling ensureDaemon repeatedly on RoleAPI must fail cleanly without deadlocking m.starting.
	for i := 0; i < 2; i++ {
		d2, err2 := mgr.ensureDaemon(context.Background())
		assert.Nil(t, d2)
		require.Error(t, err2)
		assert.Contains(t, err2.Error(), "disabled on api role")
	}
}
