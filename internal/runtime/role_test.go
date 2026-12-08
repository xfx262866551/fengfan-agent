package runtime

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseAndResolveProcessRole(t *testing.T) {
	cases := []struct {
		raw       string
		want      ProcessRole
		api       bool
		workers   bool
		scheduler bool
		im        bool
		bridges   bool
	}{
		{"", RoleAll, true, true, true, true, true},
		{"all", RoleAll, true, true, true, true, true},
		{" ALL ", RoleAll, true, true, true, true, true},
		{"api", RoleAPI, true, false, false, false, true},
		{"worker", RoleWorker, false, true, false, false, false},
		{"scheduler", RoleScheduler, false, false, true, true, false},
	}

	for _, tc := range cases {
		role, err := ParseProcessRole(tc.raw)
		require.NoError(t, err, "raw=%q", tc.raw)
		assert.Equal(t, tc.want, role)
		assert.Equal(t, tc.api, role.RunHTTPAPI())
		assert.Equal(t, tc.workers, role.RunWorkers())
		assert.Equal(t, tc.scheduler, role.RunSchedulers())
		assert.Equal(t, tc.im, role.RunIMGateway())
		assert.Equal(t, tc.bridges, role.RunAPIRealtimeBridges())
	}

	_, err := ParseProcessRole("invalid-role")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid process role")

	t.Setenv("WEKNORA_ROLE", "worker")
	role, err := ResolveProcessRole("")
	require.NoError(t, err)
	assert.Equal(t, RoleWorker, role)

	// CLI flag takes precedence over WEKNORA_ROLE env var.
	role, err = ResolveProcessRole("scheduler")
	require.NoError(t, err)
	assert.Equal(t, RoleScheduler, role)

	prev := ActiveProcessRole()
	t.Cleanup(func() { SetActiveProcessRole(prev) })
	SetActiveProcessRole(RoleAPI)
	assert.Equal(t, RoleAPI, ActiveProcessRole())
}
