package utils

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务31/A21：EncryptStoredSecret 与 DecryptStoredSecret 必须往返一致，
// 且密文带 enc:v1: 前缀（否则 DecryptStoredSecret 会把它当历史明文原样返回）。
func TestEncryptStoredSecretRoundTrip(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")

	const plain = "oa-reader-p@ssw0rd!"
	cipher, err := EncryptStoredSecret(plain)
	require.NoError(t, err)
	require.NotEmpty(t, cipher)
	assert.True(t, strings.HasPrefix(cipher, EncPrefix), "必须带 enc:v1: 前缀")
	assert.NotContains(t, cipher, plain, "密文不得包含明文")

	back, err := DecryptStoredSecret(cipher)
	require.NoError(t, err)
	assert.Equal(t, plain, back)
}

// 同样的明文两次加密应得到不同密文（GCM 随机 nonce），
// 否则相同密码在库里看起来一样，泄露"两个数据源用同一密码"。
func TestEncryptStoredSecretIsNonDeterministic(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	a, err := EncryptStoredSecret("same-password")
	require.NoError(t, err)
	b, err := EncryptStoredSecret("same-password")
	require.NoError(t, err)
	assert.NotEqual(t, a, b, "两次加密不应相同")
	for _, c := range []string{a, b} {
		back, err := DecryptStoredSecret(c)
		require.NoError(t, err)
		assert.Equal(t, "same-password", back)
	}
}

// 没有密钥时必须报错，绝不能退化成存明文——那正是这个函数要防的事。
func TestEncryptStoredSecretFailsWithoutKey(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "")
	_, err := EncryptStoredSecret("secret")
	assert.ErrorIs(t, err, ErrEncryptedDataMissingKey)

	// 长度不对（不是 32 字节）同样拒绝
	t.Setenv("SYSTEM_AES_KEY", "short-key")
	_, err = EncryptStoredSecret("secret")
	assert.ErrorIs(t, err, ErrEncryptedDataMissingKey)
}

// 空输入是合法的（没有密码可保护），返回空串且不报错。
func TestEncryptStoredSecretEmpty(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	out, err := EncryptStoredSecret("")
	require.NoError(t, err)
	assert.Empty(t, out)
}

// 换密钥后解旧密文必须失败（GCM auth tag 不匹配），而不是返回垃圾。
func TestDecryptStoredSecretAfterKeyRotationFails(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	cipher, err := EncryptStoredSecret("secret")
	require.NoError(t, err)

	t.Setenv("SYSTEM_AES_KEY", "ffffffffffffffffffffffffffffffff")
	_, err = DecryptStoredSecret(cipher)
	assert.Error(t, err, "密钥轮换后旧密文应解密失败")

	plain, ok := DecryptStoredSecretLenient(cipher)
	assert.False(t, ok, "lenient 版本应报告失败")
	assert.Empty(t, plain)
}
