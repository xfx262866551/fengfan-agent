package service

import (
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// 查询型自动化的保存校验：数据源必须存在且已启用，阈值只能配在查询型上，
// 推送目标只能是三家官方 webhook 域名。这些是 A21/A27 的准入面。
func TestCreateDatasourceAutomationValidation(t *testing.T) {
	f := newAutomationFixture(t)
	require.NoError(t, f.db.AutoMigrate(&types.ExternalDataSource{}))
	ds := &types.ExternalDataSource{
		ID: "ds-enabled", TenantID: automationTenant, Name: "OA",
		Driver: types.ExternalDBPostgres, Host: "127.0.0.1", Port: 5432,
		Database: "oa", Username: "reader", PasswordCipher: "x", Enabled: true,
	}
	require.NoError(t, f.db.Create(ds).Error)
	disabled := &types.ExternalDataSource{
		ID: "ds-disabled", TenantID: automationTenant, Name: "OA2",
		Driver: types.ExternalDBPostgres, Host: "127.0.0.1", Port: 5432,
		Database: "oa", Username: "reader", PasswordCipher: "x", Enabled: false,
	}
	require.NoError(t, f.db.Create(disabled).Error)
	// 另一个租户的数据源：即使是管理员也不能绑过来（跨租户隔离）。
	foreign := &types.ExternalDataSource{
		ID: "ds-foreign", TenantID: automationTenant + 1, Name: "Other",
		Driver: types.ExternalDBPostgres, Host: "127.0.0.1", Port: 5432,
		Database: "oa", Username: "reader", PasswordCipher: "x", Enabled: true,
	}
	require.NoError(t, f.db.Create(foreign).Error)

	t.Run("full query automation persists", func(t *testing.T) {
		a := f.create(t, types.AutomationPatch{
			DatasourceID:  ptr("ds-enabled"),
			Threshold:     &types.AutomationThreshold{Column: "cnt", Operator: "gte", Value: 1},
			NotifyChannel: ptr("dingtalk"),
			NotifyTarget:  ptr("https://oapi.dingtalk.com/robot/send?access_token=t"),
		})
		var reloaded types.Automation
		require.NoError(t, f.db.First(&reloaded, "id = ?", a.ID).Error)
		require.Equal(t, "ds-enabled", reloaded.DatasourceID)
		require.NotNil(t, reloaded.Threshold)
		require.Equal(t, "cnt", reloaded.Threshold.Column)
		require.Equal(t, "dingtalk", reloaded.NotifyChannel)
		require.Equal(t, "https://oapi.dingtalk.com/robot/send?access_token=t", reloaded.NotifyTarget)
	})

	reject := func(t *testing.T, p types.AutomationPatch, want string) {
		t.Helper()
		// 先补齐必填项，否则会先在 name/instruction 上失败，测不到目标规则。
		if p.Name == nil {
			p.Name = ptr("daily")
		}
		if p.Instruction == nil {
			p.Instruction = ptr("count pending approvals")
		}
		if p.Trigger == nil {
			p.Trigger = &types.AutomationTrigger{Type: types.AutomationTriggerCron, Expr: "0 9 * * *"}
		}
		_, err := f.svc.Create(f.ctx, &p)
		require.Error(t, err)
		require.Contains(t, err.Error(), want)
	}

	t.Run("disabled datasource rejected", func(t *testing.T) {
		reject(t, types.AutomationPatch{DatasourceID: ptr("ds-disabled")}, "not enabled")
	})
	t.Run("missing datasource rejected", func(t *testing.T) {
		reject(t, types.AutomationPatch{DatasourceID: ptr("nope")}, "does not exist")
	})
	t.Run("cross-tenant datasource rejected", func(t *testing.T) {
		reject(t, types.AutomationPatch{DatasourceID: ptr("ds-foreign")}, "does not exist")
	})
	t.Run("threshold without datasource rejected", func(t *testing.T) {
		reject(t, types.AutomationPatch{
			Threshold: &types.AutomationThreshold{Operator: "gt", Value: 1},
		}, "only supported when datasource_id is set")
	})
	t.Run("bad channel rejected", func(t *testing.T) {
		reject(t, types.AutomationPatch{NotifyChannel: ptr("email")}, "notify_channel")
	})
	t.Run("channel without target rejected", func(t *testing.T) {
		reject(t, types.AutomationPatch{NotifyChannel: ptr("wecom")}, "notify_target is required")
	})
	t.Run("foreign webhook host rejected", func(t *testing.T) {
		reject(t, types.AutomationPatch{
			NotifyChannel: ptr("wecom"),
			NotifyTarget:  ptr("https://evil.example.com/hook"),
		}, "not an official")
	})
	t.Run("wrong channel host rejected", func(t *testing.T) {
		reject(t, types.AutomationPatch{
			NotifyChannel: ptr("wecom"),
			NotifyTarget:  ptr("https://oapi.dingtalk.com/robot/send?x=1"),
		}, "not an official")
	})
	t.Run("bad operator rejected", func(t *testing.T) {
		reject(t, types.AutomationPatch{
			DatasourceID: ptr("ds-enabled"),
			Threshold:    &types.AutomationThreshold{Operator: "between", Value: 1},
		}, "threshold.operator")
	})
}

// 取消数据源时必须同时清阈值，否则会留下一个"配了阈值但永不执行"的死配置。
func TestUpdateClearingDatasourceClearsThreshold(t *testing.T) {
	f := newAutomationFixture(t)
	require.NoError(t, f.db.AutoMigrate(&types.ExternalDataSource{}))
	require.NoError(t, f.db.Create(&types.ExternalDataSource{
		ID: "ds-enabled", TenantID: automationTenant, Name: "OA",
		Driver: types.ExternalDBPostgres, Host: "127.0.0.1", Port: 5432,
		Database: "oa", Username: "reader", PasswordCipher: "x", Enabled: true,
	}).Error)
	a := f.create(t, types.AutomationPatch{
		DatasourceID: ptr("ds-enabled"),
		Threshold:    &types.AutomationThreshold{Operator: "gt", Value: 1},
	})
	// 单独清除阈值（保留数据源）：JSON null 无法与"未提供"区分，
	// 前端用 clear_threshold=true 表达。
	cleared, err := f.svc.Update(f.ctx, a.ID, &types.AutomationPatch{ClearThreshold: ptr(true)})
	require.NoError(t, err)
	require.Equal(t, "ds-enabled", cleared.DatasourceID)
	require.Nil(t, cleared.Threshold)
	// 重新配上，再验证"取消数据源 → 同时清阈值"。
	again, err := f.svc.Update(f.ctx, a.ID, &types.AutomationPatch{
		Threshold: &types.AutomationThreshold{Operator: "gt", Value: 1},
	})
	require.NoError(t, err)
	require.NotNil(t, again.Threshold)
	updated, err := f.svc.Update(f.ctx, a.ID, &types.AutomationPatch{DatasourceID: ptr("")})
	require.NoError(t, err)
	require.Empty(t, updated.DatasourceID)
	require.Nil(t, updated.Threshold)

	var reloaded types.Automation
	require.NoError(t, f.db.First(&reloaded, "id = ?", a.ID).Error)
	require.Empty(t, reloaded.DatasourceID)
	require.Nil(t, reloaded.Threshold)
}

// 空渠道时目标必须被清空：避免留下一个仍有 token、却永不生效的字段。
func TestUpdateEmptyChannelClearsTarget(t *testing.T) {
	f := newAutomationFixture(t)
	a := f.create(t, types.AutomationPatch{
		NotifyChannel: ptr("feishu"),
		NotifyTarget:  ptr("https://open.feishu.cn/open-apis/bot/v2/hook/t"),
	})
	updated, err := f.svc.Update(f.ctx, a.ID, &types.AutomationPatch{NotifyChannel: ptr("")})
	require.NoError(t, err)
	require.Empty(t, updated.NotifyChannel)
	require.Empty(t, updated.NotifyTarget)
	if strings.Contains(updated.NotifyTarget, "hook") {
		t.Fatalf("target not cleared: %q", updated.NotifyTarget)
	}
}
