package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func checkImageGenAgainst(t *testing.T, handler http.HandlerFunc) (bool, string) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	utils.SetSSRFWhitelistFromRaw("127.0.0.1")
	t.Cleanup(func() { utils.SetSSRFWhitelistFromRaw("") })

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	reqBody, _ := json.Marshal(map[string]string{
		"modelName": "gpt-image-1",
		"baseUrl":   srv.URL + "/v1",
		"apiKey":    "sk-test",
		"provider":  "openai",
	})
	c.Request = httptest.NewRequest(http.MethodPost, "/initialization/imagegen/check", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	(&InitializationHandler{}).CheckImageGenModel(c)

	require.Empty(t, c.Errors)
	var resp struct {
		Data struct {
			Available bool   `json:"available"`
			Message   string `json:"message"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp.Data.Available, resp.Data.Message
}

func TestCheckImageGenModelSucceedsOnModelsEndpoint(t *testing.T) {
	available, msg := checkImageGenAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/v1/models", r.URL.Path)
		require.Equal(t, "Bearer sk-test", r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-image-1"}]}`))
	})
	require.True(t, available)
	require.Contains(t, msg, "连接成功")
}

func TestCheckImageGenModelFallsBackToImagesGenerations(t *testing.T) {
	var paths []string
	available, msg := checkImageGenAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Path == "/v1/images/generations" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"prompt is required"}}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	})
	require.True(t, available)
	require.Contains(t, msg, "/images/generations")
	require.Equal(t, []string{"GET /v1/models", "POST /v1/images/generations"}, paths)
}

func TestCheckImageGenModelRejectsUnauthorized(t *testing.T) {
	available, msg := checkImageGenAgainst(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	require.False(t, available)
	require.Contains(t, msg, "认证失败")
}

func TestCheckImageGenModelRejectsForbidden(t *testing.T) {
	available, msg := checkImageGenAgainst(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	})
	require.False(t, available)
	require.Contains(t, msg, "访问被拒绝")
}

func TestCheckImageGenModelBlocksSSRF(t *testing.T) {
	utils.SetSSRFWhitelistFromRaw("")
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	reqBody, _ := json.Marshal(map[string]string{
		"modelName": "gpt-image-1",
		"baseUrl":   "http://169.254.169.254/latest/meta-data",
		"provider":  "generic",
	})
	c.Request = httptest.NewRequest(http.MethodPost, "/initialization/imagegen/check", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	(&InitializationHandler{}).CheckImageGenModel(c)
	require.NotEmpty(t, c.Errors)
}
