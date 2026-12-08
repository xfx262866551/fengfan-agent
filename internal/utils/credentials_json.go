package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

type encryptedJSONCredentialsEnvelope struct {
	EncV1 string `json:"__enc_v1"`
}

// EncryptJSONCredentialsEnvelope encrypts a JSON credentials payload into a valid JSONB-safe
// AES-256-GCM envelope (`{"__enc_v1":"enc:v1:..."}`) when SYSTEM_AES_KEY is configured (PROD-P2-02).
// If SYSTEM_AES_KEY is unset (dev/unit tests) or payload is empty/`{}`, returns raw unchanged.
func EncryptJSONCredentialsEnvelope(raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) || bytes.Equal(trimmed, []byte("null")) {
		return raw, nil
	}
	var env encryptedJSONCredentialsEnvelope
	if err := json.Unmarshal(trimmed, &env); err == nil && strings.HasPrefix(env.EncV1, EncPrefix) {
		return raw, nil
	}
	key := GetAESKey()
	if key == nil {
		return raw, nil
	}
	cipherText, err := EncryptAESGCM(string(trimmed), key)
	if err != nil {
		return nil, fmt.Errorf("encrypt json credentials: %w", err)
	}
	wrapped, err := json.Marshal(encryptedJSONCredentialsEnvelope{EncV1: cipherText})
	if err != nil {
		return nil, err
	}
	return wrapped, nil
}

// DecryptJSONCredentialsEnvelope transparently decrypts `{"__enc_v1":"enc:v1:..."}` envelopes
// back into their original JSON object while accepting legacy plaintext JSONB rows seamlessly.
func DecryptJSONCredentialsEnvelope(raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) || bytes.Equal(trimmed, []byte("null")) {
		return raw, nil
	}
	var env encryptedJSONCredentialsEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil || !strings.HasPrefix(env.EncV1, EncPrefix) {
		return raw, nil
	}
	plain, err := DecryptStoredSecret(env.EncV1)
	if err != nil {
		return nil, fmt.Errorf("decrypt json credentials: %w", err)
	}
	return []byte(plain), nil
}
