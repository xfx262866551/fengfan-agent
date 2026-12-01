package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestOfficeAISeatReaderFiltersPrivateBuiltinAndOtherTenant(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.CustomAgent{}, &types.Automation{}, &types.AutomationRun{}, &types.AgentTrajectory{}))

	agents := []*types.CustomAgent{
		{ID: "shared", TenantID: 11, Name: "部门共享助手", Visibility: "department", OfficeSeatEnabled: true},
		{ID: "private", TenantID: 11, Name: "个人助手", Visibility: "private", OfficeSeatEnabled: true},
		{ID: "builtin", TenantID: 11, Name: "内置助手", Visibility: "department", OfficeSeatEnabled: true, IsBuiltin: true},
		{ID: "other", TenantID: 12, Name: "他部门助手", Visibility: "department", OfficeSeatEnabled: true},
	}
	for _, agent := range agents {
		require.NoError(t, db.Create(agent).Error)
	}
	automation := &types.Automation{ID: "auto-1", TenantID: 11, Name: "部门日报", Enabled: true, OfficeSeatEnabled: true}
	require.NoError(t, db.Create(automation).Error)
	require.NoError(t, db.Create(&types.AutomationRun{ID: "run-1", AutomationID: automation.ID, TenantID: 11, Status: types.AutomationRunRunning}).Error)

	reader := NewOfficeAISeatReaderForContainer(db)
	seats, err := reader.ListOfficeAISeats(context.Background(), []uint64{11})
	require.NoError(t, err)
	require.Len(t, seats, 2)
	byID := make(map[string]*OfficeAISeatProjection)
	for _, seat := range seats {
		byID[seat.EntityID] = seat
	}
	assert.Contains(t, byID, "shared")
	assert.Contains(t, byID, "auto-1")
	assert.NotContains(t, byID, "private")
	assert.NotContains(t, byID, "builtin")
	assert.NotContains(t, byID, "other")
	assert.Equal(t, types.OfficeStatusDrafting, byID["auto-1"].Status)

	payload, err := json.Marshal(seats)
	require.NoError(t, err)
	assert.NotContains(t, string(payload), "system_prompt")
	assert.NotContains(t, string(payload), "instruction")
}
