//go:build ignore

// 本地演练探针：构造一次合法的钉钉通讯录事件回调并 POST 到本机实例，
// 验证「验签 → 解密 → 触发对账」整条链路。
//
// 用法:
//
//	go run scripts/dingtalk_callback_probe.go http://127.0.0.1:18080 <token> <aesKey43> <corpId>
//
// 说明: 只用于演练。SHA-1 是钉钉开放平台协议规定的签名算法，
// 本项目无法替换（换成 SHA-256 会让所有真实回调验签失败）。
package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 5 {
		fmt.Fprintln(os.Stderr, "usage: probe <baseURL> <token> <aesKey43> <corpId>")
		os.Exit(2)
	}
	base, token, aesKey, corpID := os.Args[1], os.Args[2], os.Args[3], os.Args[4]

	event := fmt.Sprintf(
		`{"EventType":"user_add_org","EventId":"probe-1","CorpId":%q,"UserId":["probe-user"]}`, corpID)
	enc, err := encrypt(aesKey, event, corpID)
	if err != nil {
		fail("encrypt: %v", err)
	}
	ts, nonce := "1700000000", "probe-nonce"
	parts := []string{token, ts, nonce, enc}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	body, err := json.Marshal(map[string]string{
		"encrypt":       enc,
		"msg_signature": fmt.Sprintf("%x", sum),
		"timeStamp":     ts,
		"nonce":         nonce,
	})
	if err != nil {
		fail("marshal: %v", err)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(base+"/api/v1/dingtalk/directory/callback",
		"application/json", bytes.NewReader(body))
	if err != nil {
		fail("post: %v", err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	fmt.Printf("HTTP %d\n%s\n", resp.StatusCode, out)
	if resp.StatusCode != http.StatusOK {
		os.Exit(1)
	}
}

func encrypt(aesKey43, message, corpID string) (string, error) {
	key, err := base64.StdEncoding.DecodeString(aesKey43 + "=")
	if err != nil {
		return "", err
	}
	if len(key) != 32 {
		return "", fmt.Errorf("aes key must be 32 bytes, got %d", len(key))
	}
	msg := []byte(message)
	plain := make([]byte, 0, 20+len(msg)+len(corpID)+aes.BlockSize)
	randBytes := make([]byte, 16)
	if _, err := rand.Read(randBytes); err != nil {
		return "", err
	}
	plain = append(plain, randBytes...)
	lenBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBuf, uint32(len(msg)))
	plain = append(plain, lenBuf...)
	plain = append(plain, msg...)
	plain = append(plain, []byte(corpID)...)

	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, key[:aes.BlockSize]).CryptBlocks(out, plain)
	return base64.StdEncoding.EncodeToString(out), nil
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
