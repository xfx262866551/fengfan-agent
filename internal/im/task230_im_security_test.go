package im

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestTask230_IMChannelCredentialsEncryptedAtRestAndBackwardCompatible(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`
		CREATE TABLE im_channels (
			id TEXT PRIMARY KEY,
			tenant_id INTEGER NOT NULL,
			agent_id TEXT NOT NULL,
			platform TEXT NOT NULL,
			name TEXT NOT NULL DEFAULT '',
			enabled BOOLEAN NOT NULL DEFAULT 1,
			mode TEXT NOT NULL DEFAULT 'websocket',
			output_mode TEXT NOT NULL DEFAULT 'stream',
			locale TEXT NOT NULL DEFAULT '',
			knowledge_base_id TEXT DEFAULT '',
			bot_identity TEXT NOT NULL DEFAULT '',
			session_mode TEXT NOT NULL DEFAULT 'user',
			credentials TEXT NOT NULL DEFAULT '{}',
			created_at DATETIME,
			updated_at DATETIME,
			deleted_at DATETIME
		);
	`).Error)

	ch := &IMChannel{
		ID:          "ch-enc-1",
		TenantID:    11,
		AgentID:     "ag-1",
		Platform:    "feishu",
		Name:        "飞书加密通道",
		Enabled:     true,
		Credentials: types.JSON(`{"app_id":"cli_123","app_secret":"top-secret-value-xyz"}`),
	}
	require.NoError(t, db.Create(ch).Error)

	// In-memory struct after Create still exposes usable decrypted credentials.
	assert.Contains(t, string(ch.Credentials), "top-secret-value-xyz")

	// Raw DB column MUST NOT store plaintext secret!
	var rawStored string
	require.NoError(t, db.Raw("SELECT credentials FROM im_channels WHERE id = ?", ch.ID).Scan(&rawStored).Error)
	assert.Contains(t, rawStored, `"__enc_v1":"enc:v1:`)
	assert.NotContains(t, rawStored, "top-secret-value-xyz")

	// Loading via GORM transparently decrypts.
	var loaded IMChannel
	require.NoError(t, db.First(&loaded, "id = ?", ch.ID).Error)
	assert.Contains(t, string(loaded.Credentials), "top-secret-value-xyz")
	assert.True(t, SummarizeIMChannel(loaded).CredentialsConfigured)

	// Legacy plaintext JSON row still loads seamlessly without breaking upgrades.
	require.NoError(t, db.Exec(`
		INSERT INTO im_channels (id, tenant_id, agent_id, platform, name, credentials)
		VALUES ('ch-legacy', 11, 'ag-1', 'dingtalk', '旧明文通道', '{"client_id":"legacy","client_secret":"plain-secret"}')
	`).Error)
	var legacy IMChannel
	require.NoError(t, db.First(&legacy, "id = ?", "ch-legacy").Error)
	assert.Contains(t, string(legacy.Credentials), "plain-secret")
}
