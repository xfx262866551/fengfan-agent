package im

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"gorm.io/gorm"
)

type encryptedCredentialsEnvelope struct {
	EncV1 string `json:"__enc_v1"`
}

// EncryptChannelCredentials encrypts a JSON credentials payload into a valid JSONB-safe
// AES-256-GCM envelope (`{"__enc_v1":"enc:v1:..."}`) when SYSTEM_AES_KEY is configured (PROD-P2-02).
// If SYSTEM_AES_KEY is unset (dev/unit tests) or payload is empty/`{}`, returns raw unchanged.
func EncryptChannelCredentials(raw types.JSON) (types.JSON, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) || bytes.Equal(trimmed, []byte("null")) {
		return raw, nil
	}
	var env encryptedCredentialsEnvelope
	if err := json.Unmarshal(trimmed, &env); err == nil && strings.HasPrefix(env.EncV1, secutils.EncPrefix) {
		return raw, nil
	}
	key := secutils.GetAESKey()
	if key == nil {
		return raw, nil
	}
	cipherText, err := secutils.EncryptAESGCM(string(trimmed), key)
	if err != nil {
		return nil, fmt.Errorf("encrypt im_channels.credentials: %w", err)
	}
	wrapped, err := json.Marshal(encryptedCredentialsEnvelope{EncV1: cipherText})
	if err != nil {
		return nil, err
	}
	return types.JSON(wrapped), nil
}

// DecryptChannelCredentials transparently decrypts `{"__enc_v1":"enc:v1:..."}` envelopes
// back into their original JSON object while accepting legacy plaintext JSONB rows seamlessly.
func DecryptChannelCredentials(raw types.JSON) (types.JSON, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) || bytes.Equal(trimmed, []byte("null")) {
		return raw, nil
	}
	var env encryptedCredentialsEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil || !strings.HasPrefix(env.EncV1, secutils.EncPrefix) {
		return raw, nil
	}
	plain, err := secutils.DecryptStoredSecret(env.EncV1)
	if err != nil {
		return nil, fmt.Errorf("decrypt im_channels.credentials: %w", err)
	}
	return types.JSON(plain), nil
}

// AfterSave restores decrypted credentials on the in-memory struct after persistence so callers
// can immediately instantiate adapters or inspect non-sensitive metadata without re-querying.
func (ch *IMChannel) AfterSave(_ *gorm.DB) error {
	return ch.AfterFind(nil)
}

// AfterFind transparently decrypts encrypted credentials on load, maintaining backward compatibility
// with legacy plaintext rows.
func (ch *IMChannel) AfterFind(_ *gorm.DB) error {
	if ch == nil || len(ch.Credentials) == 0 {
		return nil
	}
	plain, err := DecryptChannelCredentials(ch.Credentials)
	if err != nil {
		return err
	}
	ch.Credentials = plain
	return nil
}
