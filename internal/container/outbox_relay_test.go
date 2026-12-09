package container

import (
	"testing"

	appruntime "github.com/Tencent/WeKnora/internal/runtime"
	"github.com/stretchr/testify/assert"
)

func TestShouldRunOutboxRelay(t *testing.T) {
	cases := []struct {
		role  appruntime.ProcessRole
		redis bool
		want  bool
	}{
		{appruntime.RoleAll, true, true},
		{appruntime.RoleAll, false, true},
		{appruntime.RoleWorker, true, true},
		{appruntime.RoleScheduler, true, true},
		{appruntime.RoleAPI, true, false},
		// api without Redis runs worker handlers in-process, so it must relay too.
		{appruntime.RoleAPI, false, true},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, shouldRunOutboxRelay(tc.role, tc.redis), "role=%s redis=%v", tc.role, tc.redis)
	}
}

func TestOutboxDisabledParsing(t *testing.T) {
	for _, v := range []string{"1", "true", "YES", " on "} {
		t.Setenv("WEKNORA_OUTBOX_DISABLED", v)
		assert.True(t, outboxDisabled(), v)
	}
	for _, v := range []string{"", "0", "false", "off", "nope"} {
		t.Setenv("WEKNORA_OUTBOX_DISABLED", v)
		assert.False(t, outboxDisabled(), v)
	}
}
