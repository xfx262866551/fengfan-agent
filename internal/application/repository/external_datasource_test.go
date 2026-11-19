package repository

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// jsonOf 把任意值序列化成 JSON 字符串，用于断言"密码不会出现在序列化结果里"。
func jsonOf(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}

func newExternalDSRepo(t *testing.T) *externalDataSourceRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.ExternalDataSource{}))
	return &externalDataSourceRepository{db: db}
}

func newDS(tenantID uint64, name string) *types.ExternalDataSource {
	return &types.ExternalDataSource{
		ID: uuid.NewString(), TenantID: tenantID, Name: name,
		Driver: types.ExternalDBMySQL, Host: "oa.internal", Port: 3306,
		Database: "oa", Username: "reader",
		PasswordCipher: "enc:v1:whatever",
	}
}

// 任务31/A21：CRUD 基本路径。
func TestExternalDataSourceCRUD(t *testing.T) {
	r := newExternalDSRepo(t)
	ctx := context.Background()
	ds := newDS(100, "OA 生产库")
	require.NoError(t, r.Create(ctx, ds))

	got, err := r.Get(ctx, 100, ds.ID)
	require.NoError(t, err)
	assert.Equal(t, "OA 生产库", got.Name)
	assert.Equal(t, types.ExternalDBMySQL, got.Driver)
	assert.False(t, got.Enabled, "新建数据源必须默认未启用")

	got.Name = "OA 生产库(改)"
	require.NoError(t, r.Update(ctx, got))
	again, err := r.Get(ctx, 100, ds.ID)
	require.NoError(t, err)
	assert.Equal(t, "OA 生产库(改)", again.Name)

	ok, err := r.SoftDelete(ctx, 100, ds.ID)
	require.NoError(t, err)
	assert.True(t, ok)
	_, err = r.Get(ctx, 100, ds.ID)
	assert.Error(t, err, "软删后不应再读到")
}

// 任务31/A21：跨租户绝对不可读、不可改、不可删。
func TestExternalDataSourceCrossTenantIsolation(t *testing.T) {
	r := newExternalDSRepo(t)
	ctx := context.Background()
	mine := newDS(100, "我的 OA")
	require.NoError(t, r.Create(ctx, mine))

	// 别家租户按 id 直取 → 读不到
	_, err := r.Get(ctx, 200, mine.ID)
	assert.Error(t, err)

	// 别家租户列列表 → 空
	rows, err := r.List(ctx, 200)
	require.NoError(t, err)
	assert.Empty(t, rows)

	// 别家租户改 mine（伪造 tenant_id 指向自己）→ 不得命中
	stolen := *mine
	stolen.TenantID = 200
	stolen.Name = "被改名"
	assert.Error(t, r.Update(ctx, &stolen), "跨租户更新必须失败")
	after, err := r.Get(ctx, 100, mine.ID)
	require.NoError(t, err)
	assert.Equal(t, "我的 OA", after.Name, "名字不应被跨租户改掉")

	// 别家租户删 mine → 删不到
	ok, err := r.SoftDelete(ctx, 200, mine.ID)
	require.NoError(t, err)
	assert.False(t, ok)
	_, err = r.Get(ctx, 100, mine.ID)
	assert.NoError(t, err, "本租户仍应读到")
}

// 缺少 tenant 或 id 时必须拒绝，不得退化成"查全部"。
func TestExternalDataSourceRequiresTenant(t *testing.T) {
	r := newExternalDSRepo(t)
	ctx := context.Background()
	require.Error(t, r.Create(ctx, &types.ExternalDataSource{Name: "无租户"}))
	require.Error(t, r.Create(ctx, &types.ExternalDataSource{TenantID: 1}))

	_, err := r.Get(ctx, 0, "any")
	assert.Error(t, err)
	rows, err := r.List(ctx, 0)
	require.NoError(t, err)
	assert.Empty(t, rows)
}

// 任务31/A21：对外投影永不包含密码。
func TestExternalDataSourceViewHidesPassword(t *testing.T) {
	ds := newDS(100, "x")
	view := ds.View()
	assert.True(t, view.PasswordSet, "应告知已配置密码")
	// 结构体里根本没有密码字段——这是类型层面的保证，不靠 handler 记得删。
	assert.NotContains(t, jsonOf(t, view), "enc:v1:")
	assert.NotContains(t, jsonOf(t, view), "whatever")
}

// ExternalDataSource 本身的 JSON 也不得泄露密码（json:"-"）。
func TestExternalDataSourceJSONHidesPassword(t *testing.T) {
	ds := newDS(100, "x")
	assert.NotContains(t, jsonOf(t, ds), "enc:v1:")
	assert.NotContains(t, jsonOf(t, ds), "whatever")
}

// 未设置密码时 PasswordSet=false。
func TestExternalDataSourceViewNoPassword(t *testing.T) {
	ds := &types.ExternalDataSource{ID: "x", TenantID: 1}
	assert.False(t, ds.View().PasswordSet)
	var nilDS *types.ExternalDataSource
	assert.False(t, nilDS.View().PasswordSet)
}
