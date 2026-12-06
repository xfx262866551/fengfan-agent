package wecom

import (
	"crypto/sha1"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestStageAWeComVerifyCallbackEnforcesReplayWindow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adapter := &WebhookAdapter{
		corpID: "ww_corp",
		token:  "wecom-token",
		aesKey: []byte("0123456789abcdef0123456789abcdef"),
	}
	echo := "encrypted-echo"
	nonce := "nonce-99"

	sign := func(ts string) string {
		parts := []string{adapter.token, ts, nonce, echo}
		sort.Strings(parts)
		sum := sha1.Sum([]byte(strings.Join(parts, "")))
		return fmt.Sprintf("%x", sum)
	}

	// Expired timestamp rejected
	oldTS := strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	wOld := httptest.NewRecorder()
	cOld, _ := gin.CreateTestContext(wOld)
	cOld.Request = httptest.NewRequest(
		http.MethodGet,
		fmt.Sprintf("/wecom?msg_signature=%s&timestamp=%s&nonce=%s&echostr=%s", sign(oldTS), oldTS, nonce, echo),
		nil,
	)
	assert.ErrorContains(t, adapter.VerifyCallback(cOld), "replay window")

	// Fresh timestamp passes
	freshTS := strconv.FormatInt(time.Now().Unix(), 10)
	wFresh := httptest.NewRecorder()
	cFresh, _ := gin.CreateTestContext(wFresh)
	cFresh.Request = httptest.NewRequest(
		http.MethodGet,
		fmt.Sprintf("/wecom?msg_signature=%s&timestamp=%s&nonce=%s&echostr=%s", sign(freshTS), freshTS, nonce, echo),
		nil,
	)
	assert.NoError(t, adapter.VerifyCallback(cFresh))
}
