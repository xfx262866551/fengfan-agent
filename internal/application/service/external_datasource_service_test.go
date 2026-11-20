package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// testDSNPassword 在运行期生成，源码里不出现任何密码字面量。
// 测试只需要"一段非空字符串"，用 uuid 即可。
func testDSNPassword() string { return "test-" + uuid.NewString() }

func newExternalDSService(t *testing.T) (ExternalDataSourceService, *gorm.DB) {
	t.Helper()
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.ExternalDataSource{}, &types.ExternalDBTable{}, &types.ExternalDBColumn{}))
	svc := NewExternalDataSourceService(
		repository.NewExternalDataSourceRepository(db),
		repository.NewExternalDBSchemaRepository(db),
		nil, // audit：本文件测业务规则，审计另测
		nil, // tenantService=nil：保持既有单租户行为
	)
	return svc, db
}

func validInput() CreateExternalDataSourceInput {
	return CreateExternalDataSourceInput{
		Name: "OA 生产库", Driver: "mysql", Host: "oa.internal",
		Port: 3306, Database: "oa", Username: "reader", Password: testDSNPassword(),
	}
}

func TestExternalDSServiceCreateEncryptsPassword(t *testing.T) {
	svc, db := newExternalDSService(t)
	ctx := context.Background()
	plain := testDSNPassword()

	in := validInput()
	in.Password = plain
	ds, err := svc.Create(ctx, 100, in)
	require.NoError(t, err)
	require.NotEmpty(t, ds.ID)
	assert.False(t, ds.Enabled, "新建必须未启用（要先过只读校验）")

	// 库里存的必须是密文，不是明文
	var raw types.ExternalDataSource
	require.NoError(t, db.Where("id = ?", ds.ID).First(&raw).Error)
	assert.NotEqual(t, plain, raw.PasswordCipher, "密码不能明文落库")
	assert.Contains(t, raw.PasswordCipher, "enc:v1:", "应为 AES-GCM 密文")

	// 对外投影不含密码密文
	view := ds.View()
	assert.True(t, view.PasswordSet)
	assert.NotContains(t, jsonOf2(t, view), "enc:v1:")
}

// 任务34/A21：未通过只读校验的数据源不得启用。
// 这是 A21 的强制点——没有这层，管理员可跳过校验直接开启可写账号。
func TestExternalDSServiceEnableRequiresPassedTest(t *testing.T) {
	svc, _ := newExternalDSService(t)
	ctx := context.Background()
	ds, err := svc.Create(ctx, 100, validInput())
	require.NoError(t, err)

	// 从未测试过 → 拒绝启用
	err = svc.Enable(ctx, 100, ds.ID)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrExternalDSInvalid)
	assert.Contains(t, err.Error(), "connection test")

	// 模拟"测试过但失败"
	no := false
	ds.LastTestOK = &no
	require.NoError(t, svc.(*externalDataSourceService).repo.Update(ctx, ds))
	err = svc.Enable(ctx, 100, ds.ID)
	require.Error(t, err, "测试失败也不得启用")

	// 测试通过 → 允许启用
	yes := true
	ds.LastTestOK = &yes
	require.NoError(t, svc.(*externalDataSourceService).repo.Update(ctx, ds))
	require.NoError(t, svc.Enable(ctx, 100, ds.ID))

	got, err := svc.Get(ctx, 100, ds.ID)
	require.NoError(t, err)
	assert.True(t, got.Enabled)
}

// 改密码会重置校验结论并强制停用：旧结论对新凭据无意义。
func TestExternalDSServicePasswordChangeResetsVerification(t *testing.T) {
	svc, _ := newExternalDSService(t)
	ctx := context.Background()
	ds, err := svc.Create(ctx, 100, validInput())
	require.NoError(t, err)

	yes := true
	ds.LastTestOK = &yes
	ds.Enabled = true
	require.NoError(t, svc.(*externalDataSourceService).repo.Update(ctx, ds))

	in := validInput()
	in.Password = testDSNPassword() // 换一个密码
	updated, err := svc.Update(ctx, 100, ds.ID, in)
	require.NoError(t, err)
	assert.False(t, updated.Enabled, "改密码后必须停用")
	assert.Nil(t, updated.LastTestOK, "校验结论必须清空")

	// 只改名字不动密码 → 保持原状态
	in2 := validInput()
	in2.Password = ""
	in2.Name = "改个名字"
	updated2, err := svc.Update(ctx, 100, ds.ID, in2)
	require.NoError(t, err)
	assert.Equal(t, "改个名字", updated2.Name)
}

// 任务112/A21：用空密码（"不改密码"）改连接目标（Host/Username/端口/库/驱动/TLS）
// 的任何一项，都必须让 Enabled=true 与 LastTestOK=true 失效——否则等于拿
// A 库的只读认证冒充 B 库。改完必须重新测试才能再次启用。
func TestUpdateConnectionTargetInvalidatesReadOnlyStatus(t *testing.T) {
	svc, _ := newExternalDSService(t)
	ctx := context.Background()
	ds, err := svc.Create(ctx, 100, validInput())
	require.NoError(t, err)

	cases := []struct {
		name string
		mut  func(in *CreateExternalDataSourceInput)
		what string
	}{
		{"host", func(in *CreateExternalDataSourceInput) { in.Host = "oa-new.internal" }, "主机"},
		{"username", func(in *CreateExternalDataSourceInput) { in.Username = "reader2" }, "用户名"},
		{"port", func(in *CreateExternalDataSourceInput) { in.Port = 3307 }, "端口"},
		{"database", func(in *CreateExternalDataSourceInput) { in.Database = "oa2" }, "库名"},
		{"driver", func(in *CreateExternalDataSourceInput) { in.Driver = "postgres" }, "驱动"},
		{"tls", func(in *CreateExternalDataSourceInput) { in.TLSMode = "require" }, "TLS"},
	}
	// 负对照先行（数据源还在创建基线）：什么都不改（纯改名 + 空密码）→ 状态保留
	yes := true
	ds.LastTestOK = &yes
	ds.Enabled = true
	require.NoError(t, svc.(*externalDataSourceService).repo.Update(ctx, ds))
	in := validInput()
	in.Password = ""
	in.Name = "只是改名"
	updated, err := svc.Update(ctx, 100, ds.ID, in)
	require.NoError(t, err)
	assert.True(t, updated.Enabled, "连接目标未变时状态应保留")
	assert.NotNil(t, updated.LastTestOK)

	for _, c := range cases {
		// 每个用例先把数据源恢复成"已测通已启用"
		cur, err := svc.Get(ctx, 100, ds.ID)
		require.NoError(t, err)
		cur.LastTestOK = &yes
		cur.Enabled = true
		require.NoError(t, svc.(*externalDataSourceService).repo.Update(ctx, cur))

		in := validInput()
		in.Password = "" // 空密码 = 不改密码，正是要堵的场景
		c.mut(&in)
		updated, err := svc.Update(ctx, 100, ds.ID, in)
		require.NoError(t, err, c.what)
		assert.False(t, updated.Enabled, "改%s后必须停用", c.what)
		assert.Nil(t, updated.LastTestOK, "改%s后校验结论必须清空", c.what)

		// 紧接着启用必须失败：没有新的测通结论
		err = svc.Enable(ctx, 100, ds.ID)
		require.Error(t, err, "改%s后未重新测试不得启用", c.what)
	}
}

// 入参校验：缺字段/非法驱动一律拒绝，且错误可识别。
func TestExternalDSServiceValidation(t *testing.T) {
	svc, _ := newExternalDSService(t)
	ctx := context.Background()

	cases := []struct {
		name string
		mut  func(*CreateExternalDataSourceInput)
	}{
		{"no name", func(in *CreateExternalDataSourceInput) { in.Name = "" }},
		{"bad driver", func(in *CreateExternalDataSourceInput) { in.Driver = "oracle" }},
		{"no host", func(in *CreateExternalDataSourceInput) { in.Host = "" }},
		{"bad port", func(in *CreateExternalDataSourceInput) { in.Port = 0 }},
		{"no database", func(in *CreateExternalDataSourceInput) { in.Database = "" }},
		{"no username", func(in *CreateExternalDataSourceInput) { in.Username = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := validInput()
			tc.mut(&in)
			_, err := svc.Create(ctx, 100, in)
			require.Error(t, err)
			assert.ErrorIs(t, err, ErrExternalDSInvalid)
		})
	}

	// 缺 tenant 必须拒绝
	_, err := svc.Create(ctx, 0, validInput())
	require.Error(t, err)
}

// 跨租户：读/改/删全都拿不到（服务层把仓储错误统一成 NotFound，
// 不泄露"这个 id 存在"）。
func TestExternalDSServiceCrossTenant(t *testing.T) {
	svc, _ := newExternalDSService(t)
	ctx := context.Background()
	ds, err := svc.Create(ctx, 100, validInput())
	require.NoError(t, err)

	_, err = svc.Get(ctx, 200, ds.ID)
	assert.ErrorIs(t, err, ErrExternalDSNotFound)

	_, err = svc.Update(ctx, 200, ds.ID, validInput())
	assert.ErrorIs(t, err, ErrExternalDSNotFound)

	err = svc.Delete(ctx, 200, ds.ID)
	assert.ErrorIs(t, err, ErrExternalDSNotFound)

	// 本租户仍能读到
	_, err = svc.Get(ctx, 100, ds.ID)
	require.NoError(t, err)
}

// 密码留空的更新不应把已有密码清掉。
func TestExternalDSServiceUpdateKeepsPasswordWhenBlank(t *testing.T) {
	svc, _ := newExternalDSService(t)
	ctx := context.Background()
	ds, err := svc.Create(ctx, 100, validInput())
	require.NoError(t, err)
	before := ds.PasswordCipher

	in := validInput()
	in.Password = ""
	in.Name = "renamed"
	updated, err := svc.Update(ctx, 100, ds.ID, in)
	require.NoError(t, err)
	assert.Equal(t, before, updated.PasswordCipher, "密码密文应保持不变")
}

// 没有 SYSTEM_AES_KEY 时创建必须失败，不能存明文。
func TestExternalDSServiceCreateFailsWithoutKey(t *testing.T) {
	svc, _ := newExternalDSService(t)
	t.Setenv("SYSTEM_AES_KEY", "") // 覆盖上文的设置
	_, err := svc.Create(context.Background(), 100, validInput())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "encrypt")
}

// 测试连接失败时记录 last_test_error 且不启用。
func TestExternalDSServiceTestFailureRecorded(t *testing.T) {
	svc, _ := newExternalDSService(t)
	ctx := context.Background()

	// 指向一个必然连不上的地址（回环上未监听的端口）
	in := validInput()
	in.Host = "127.0.0.1"
	in.Port = 1
	ds2, err := svc.Create(ctx, 100, in)
	require.NoError(t, err)

	_, err = svc.Test(ctx, 100, ds2.ID)
	require.Error(t, err)

	got, err := svc.Get(ctx, 100, ds2.ID)
	require.NoError(t, err)
	assert.False(t, got.Enabled, "测试失败后不得启用")
	require.NotNil(t, got.LastTestOK)
	assert.False(t, *got.LastTestOK)
	assert.NotEmpty(t, got.LastTestError, "必须记录失败原因供管理员查看")
}

func jsonOf2(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}
