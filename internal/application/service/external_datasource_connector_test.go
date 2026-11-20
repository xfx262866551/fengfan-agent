package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务32/A22：目标校验必须挡住明显非法的输入，避免把垃圾拼进 DSN。
func TestValidateExternalDBTarget(t *testing.T) {
	base := func() *types.ExternalDataSource {
		return &types.ExternalDataSource{
			Driver: types.ExternalDBMySQL, Host: "oa.internal", Port: 3306,
			Database: "oa", Username: "reader",
		}
	}

	cases := []struct {
		name    string
		mutate  func(*types.ExternalDataSource)
		wantErr bool
	}{
		{"valid", func(*types.ExternalDataSource) {}, false},
		{"empty host", func(d *types.ExternalDataSource) { d.Host = "" }, true},
		{"blank host", func(d *types.ExternalDataSource) { d.Host = "   " }, true},
		{"port zero", func(d *types.ExternalDataSource) { d.Port = 0 }, true},
		{"port negative", func(d *types.ExternalDataSource) { d.Port = -1 }, true},
		{"port too large", func(d *types.ExternalDataSource) { d.Port = 70000 }, true},
		// 这些字符会把 host 拼成有歧义的 DSN（例如 host="x/y?z="）
		{"slash in host", func(d *types.ExternalDataSource) { d.Host = "evil/x" }, true},
		{"space in host", func(d *types.ExternalDataSource) { d.Host = "evil host" }, true},
		{"query in host", func(d *types.ExternalDataSource) { d.Host = "evil?x=1" }, true},
		{"at in host", func(d *types.ExternalDataSource) { d.Host = "u@evil" }, true},
		{"hash in host", func(d *types.ExternalDataSource) { d.Host = "evil#frag" }, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ds := base()
			tc.mutate(ds)
			err := validateExternalDBTarget(ds)
			if tc.wantErr {
				assert.ErrorIs(t, err, ErrExternalDBConnect)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// 不支持的驱动必须明确拒绝，而不是走到 sql.Open 才报 unknown driver。
func TestConnectorRejectsUnknownDriver(t *testing.T) {
	ds := &types.ExternalDataSource{
		Driver: "oracle", Host: "h", Port: 1521, Database: "d", Username: "u",
	}
	_, err := NewExternalDBConnector().Open(context.Background(), ds, "pw")
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrExternalDBConnect)
	assert.Contains(t, err.Error(), "unsupported driver")
}

// SQL Server 驱动未引入时给可操作的错误，而不是 panic 或空指针。
func TestConnectorSQLServerNotEnabled(t *testing.T) {
	ds := &types.ExternalDataSource{
		Driver: types.ExternalDBSQLServer, Host: "h", Port: 1433, Database: "d", Username: "u",
	}
	_, err := NewExternalDBConnector().Open(context.Background(), ds, "pw")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not enabled in this build")
}

// 任务32/A22：内网地址必须被 SSRF 拨号器拦下（不是连接超时，而是明确拒绝）。
// 169.254.169.254 是云元数据服务，最典型的 SSRF 目标。
func TestConnectorBlocksLinkLocalMetadataAddress(t *testing.T) {
	ds := &types.ExternalDataSource{
		Driver: types.ExternalDBMySQL, Host: "169.254.169.254", Port: 3306,
		Database: "d", Username: "u",
	}
	_, err := NewExternalDBConnector().Open(context.Background(), ds, "pw")
	require.Error(t, err, "元数据地址必须连接失败")
	// 断言是"被拦"而不是"超时"：错误里应出现 blocked/refus 一类词，
	// 或至少不是 context deadline。
	lower := strings.ToLower(err.Error())
	assert.NotContains(t, lower, "deadline exceeded",
		"应被主动拦截，而不是坐等超时")
}

// 任务111/A22：PostgreSQL 建连此前走 lib/pq 默认 net.Dial，完全绕过 SSRF
// 检查——修后必须与 MySQL 同口径：云元数据地址被主动拦截（非超时）。
func TestConnectorBlocksLinkLocalMetadataAddressForPostgres(t *testing.T) {
	ds := &types.ExternalDataSource{
		Driver: types.ExternalDBPostgres, Host: "169.254.169.254", Port: 5432,
		Database: "d", Username: "u",
	}
	_, err := NewExternalDBConnector().Open(context.Background(), ds, "pw")
	require.Error(t, err, "PG 元数据地址必须连接失败")
	lower := strings.ToLower(err.Error())
	assert.NotContains(t, lower, "deadline exceeded",
		"应被主动拦截，而不是坐等超时")
}

// 连接错误绝不能把密码带出来（lib/pq 与会话错误可能回显 DSN）。
func TestSanitizeConnErrRemovesPassword(t *testing.T) {
	const pw = "sup3r-s3cret!"
	err := sanitizeConnErr(
		assert.AnError, pw)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), pw)

	// 构造一个真的含密码的错误
	leaky := &leakyErr{msg: `pq: password authentication failed for user "u" (dsn=host=h password=` + pw + `)`}
	got := sanitizeConnErr(leaky, pw)
	assert.NotContains(t, got.Error(), pw, "密码必须被抹掉")
	assert.Contains(t, got.Error(), "***", "应替换为占位符")
}

type leakyErr struct{ msg string }

func (e *leakyErr) Error() string { return e.msg }

// 空密码时 sanitize 不得 panic 或改动原文。
func TestSanitizeConnErrEmptyPassword(t *testing.T) {
	err := sanitizeConnErr(&leakyErr{msg: "boom"}, "")
	require.Error(t, err)
	assert.Equal(t, "boom", err.Error())
	assert.NoError(t, sanitizeConnErr(nil, "x"))
}
