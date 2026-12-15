package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type archiveHTTPStub struct {
	interfaces.SessionService
	at    *time.Time
	err   error
	query *types.SessionListQuery
}

func (s *archiveHTTPStub) GetOwnedSession(_ context.Context, id string) (*types.Session, error) {
	return &types.Session{ID: id, ArchivedAt: s.at}, s.err
}
func (s *archiveHTTPStub) SetSessionArchived(_ context.Context, id string, archived bool) (*types.Session, error) {
	if s.err != nil {
		return nil, s.err
	}
	if archived && s.at == nil {
		now := time.Now().UTC()
		s.at = &now
	}
	if !archived {
		s.at = nil
	}
	return &types.Session{ID: id, ArchivedAt: s.at}, nil
}
func (s *archiveHTTPStub) ListSessions(_ context.Context, q *types.SessionListQuery) (*types.PageResult, error) {
	s.query = q
	if s.err != nil {
		return nil, s.err
	}
	return types.NewPageResult(0, &types.Pagination{Page: 1, PageSize: 20}, []*types.SessionListItem{}), nil
}

func TestSessionArchiveHTTPContracts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &archiveHTTPStub{}
	h := &Handler{sessionService: stub}
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.POST("/sessions/:session_id/archive", h.ArchiveSession)
	r.POST("/sessions/:session_id/unarchive", h.UnarchiveSession)
	r.GET("/sessions", h.GetSessionsByTenant)
	request := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}
	w := request("POST", "/sessions/s/archive")
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), `"id":"s"`)
	first := w.Body.String()
	w = request("POST", "/sessions/s/archive")
	require.Equal(t, first, w.Body.String())
	for i := 0; i < 2; i++ {
		w = request("POST", "/sessions/s/unarchive")
		require.Equal(t, 200, w.Code)
		require.Contains(t, w.Body.String(), `"archived_at":null`)
	}
	for _, filter := range []string{"false", "true", "all"} {
		w = request("GET", "/sessions?archived="+filter)
		require.Equal(t, 200, w.Code)
		require.Equal(t, filter, stub.query.Archived)
	}
	w = request("GET", "/sessions")
	require.Equal(t, 200, w.Code)
	require.Equal(t, "false", stub.query.Archived)
	for _, filter := range []string{"", "TRUE", "1", "invalid"} {
		w = request("GET", "/sessions?archived="+filter)
		require.Equal(t, 400, w.Code)
	}
	for _, tc := range []struct {
		err  error
		code int
	}{{apperrors.ErrSessionNotFound, 404}, {apperrors.ErrSessionArchiveBusy, 409}} {
		stub.err = tc.err
		w = request("POST", "/sessions/s/archive")
		require.Equal(t, tc.code, w.Code)
	}
	for _, tc := range []struct {
		err  error
		code int
	}{{apperrors.NewBadRequestError("bad"), 400}, {apperrors.NewForbiddenError("forbidden"), 403}} {
		stub.err = tc.err
		w = request("GET", "/sessions")
		require.Equal(t, tc.code, w.Code)
	}
}

func TestSessionArchiveBlocksMessageHTTPBeforeSSE(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Now()
	h := &Handler{sessionService: &archiveHTTPStub{at: &now}}
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.POST("/knowledge-chat/:session_id", h.KnowledgeQA)
	r.POST("/agent-chat/:session_id", h.AgentQA)
	r.POST("/sessions/:session_id/steer", h.SteerMessage)
	r.POST("/sessions/:session_id/steer/:steer_id/inject", h.PromoteSteerMessage)
	for _, path := range []string{"/knowledge-chat/s", "/agent-chat/s", "/sessions/s/steer", "/sessions/s/steer/queued/inject"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"query":"hello"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		require.Equal(t, 409, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "SESSION_ARCHIVED")
		require.NotContains(t, w.Header().Get("Content-Type"), "event-stream")
	}
}
