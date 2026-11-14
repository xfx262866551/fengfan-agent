package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// 任务33/A21：MySQL GRANTS 解析的核心判定。
// 这些是安全判定，写错方向就是把可写账号放进来。
func TestOnlyTemporaryCreate(t *testing.T) {
	cases := []struct {
		grants string
		want   bool
	}{
		// 只有临时表创建权限 → 视为只读可接受
		{"GRANT SELECT, CREATE TEMPORARY TABLES ON db.* TO u@h", true},
		{"GRANT SELECT ON db.* TO u@h; GRANT CREATE TEMPORARY TABLES ON db.* TO u@h", true},
		// 只要还有独立的 CREATE（非临时表）就不能算只读
		{"GRANT SELECT, CREATE ON db.* TO u@h", false},
		{"GRANT SELECT, CREATE TEMPORARY TABLES, CREATE ON db.* TO u@h", false},
		// 完全没有 CREATE 也算"不只是临时表"——调用方据此跳过该项
		{"GRANT SELECT ON db.* TO u@h", false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, onlyTemporaryCreate(tc.grants), "grants=%q", tc.grants)
	}
}

// checkMySQLGrants / checkPostgresPrivileges 的判定依赖真实数据库，
// 在真实 PG 上已现场验证（见提交说明）：
//   oa_reader（SELECT only）→ read_only=true，证据 50 张表无写权限
//   postgres（超级用户）    → read_only=false，理由 _typmod_cache INSERT
//
// 这里只锁住"空连接必须报错"与"结果结构默认安全"两条不依赖 DB 的语义。
func TestReadOnlyVerifierNilConnection(t *testing.T) {
	_, err := NewExternalDBReadOnlyVerifier().Verify(nil, nil, nil)
	assert.Error(t, err)
}

func TestReadOnlyCheckResultDefaultsToSafe(t *testing.T) {
	// 零值 ReadOnly=false 是安全默认：忘记赋值时不会误判为"只读"。
	var res ReadOnlyCheckResult
	assert.False(t, res.ReadOnly)
}
