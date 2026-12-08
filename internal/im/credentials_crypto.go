package im

import (
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"gorm.io/gorm"
)

// EncryptChannelCredentials encrypts a JSON credentials payload into a valid JSONB-safe
// AES-256-GCM envelope (`{"__enc_v1":"enc:v1:..."}`) when SYSTEM_AES_KEY is configured (PROD-P2-02).
func EncryptChannelCredentials(raw types.JSON) (types.JSON, error) {
	enc, err := secutils.EncryptJSONCredentialsEnvelope(raw)
	if err != nil {
		return nil, err
	}
	return types.JSON(enc), nil
}

// DecryptChannelCredentials transparently decrypts `{"__enc_v1":"enc:v1:..."}` envelopes
// back into their original JSON object while accepting legacy plaintext JSONB rows seamlessly.
func DecryptChannelCredentials(raw types.JSON) (types.JSON, error) {
	plain, err := secutils.DecryptJSONCredentialsEnvelope(raw)
	if err != nil {
		return nil, err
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
