package session

import (
	"bytes"
	"context"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type titleGuardSessionService struct {
	interfaces.SessionService
	created *types.Session
	updated *types.Session
}

func (s *titleGuardSessionService) CreateSession(_ context.Context, session *types.Session) (*types.Session, error) {
	copied := *session
	if copied.ID == "" {
		copied.ID = "sess-title-test"
	}
	s.created = &copied
	return s.created, nil
}

func (s *titleGuardSessionService) UpdateSession(_ context.Context, session *types.Session) error {
	copied := *session
	s.updated = &copied
	return nil
}

func (s *titleGuardSessionService) GetSession(_ context.Context, id string) (*types.Session, error) {
	if s.updated != nil && s.updated.ID == id {
		return s.updated, nil
	}
	return &types.Session{ID: id, TenantID: 1}, nil
}

func newTitleGuardTestRouter(svc *titleGuardSessionService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := &Handler{
		sessionService: svc,
		approvedProjectDirs: func() []string {
			return nil
		},
	}
	r := gin.New()
	r.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), uint64(1))
		c.Next()
	})
	r.POST("/sessions", h.CreateSession)
	r.PUT("/sessions/:id", h.UpdateSession)
	return r
}

func TestValidateSessionTitle(t *testing.T) {
	require.NoError(t, validateSessionTitle(""))
	require.NoError(t, validateSessionTitle("OA 系统联调测试 - Hello 123"))

	invalidRaw := string([]byte{'O', 'A', ' ', 0xff, 0xfe})
	err := validateSessionTitle(invalidRaw)
	require.Error(t, err)
	var appErr *apperrors.AppError
	require.True(t, stderrors.As(err, &appErr))
	require.Equal(t, http.StatusBadRequest, appErr.HTTPCode)
	require.Equal(t, apperrors.ErrValidation, appErr.Code)

	err = validateSessionTitle("OA \ufffd\ufffd\u072c\ufffd\ufffd")
	require.Error(t, err)
	require.True(t, stderrors.As(err, &appErr))
	require.Equal(t, http.StatusBadRequest, appErr.HTTPCode)
	require.Equal(t, apperrors.ErrValidation, appErr.Code)
}

func TestCreateSessionTitleUTF8Guard(t *testing.T) {
	t.Run("valid Chinese and English UTF-8 title passes", func(t *testing.T) {
		svc := &titleGuardSessionService{}
		r := newTitleGuardTestRouter(svc)

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/sessions", bytes.NewBufferString(`{"title":"OA 联调测试 Session"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusCreated, w.Code)
		require.NotNil(t, svc.created)
		require.Equal(t, "OA 联调测试 Session", svc.created.Title)
	})

	t.Run("empty title on create passes", func(t *testing.T) {
		svc := &titleGuardSessionService{}
		r := newTitleGuardTestRouter(svc)

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/sessions", bytes.NewBufferString(`{}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusCreated, w.Code)
		require.NotNil(t, svc.created)
		require.Equal(t, "", svc.created.Title)
	})

	t.Run("raw invalid UTF-8 bytes in JSON title rejected with 400", func(t *testing.T) {
		svc := &titleGuardSessionService{}
		r := newTitleGuardTestRouter(svc)

		rawBody := append([]byte(`{"title":"OA `), 0xb2, 0xe2, 0xca, 0xd4)
		rawBody = append(rawBody, []byte(`"}`)...)

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/sessions", bytes.NewReader(rawBody))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Nil(t, svc.created)
		require.Contains(t, w.Body.String(), "UTF-8")
	})

	t.Run("unicode replacement char mojibake title rejected with 400", func(t *testing.T) {
		svc := &titleGuardSessionService{}
		r := newTitleGuardTestRouter(svc)

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/sessions", bytes.NewBufferString(`{"title":"OA \ufffd\ufffd\u072c\ufffd\ufffd"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Nil(t, svc.created)
		require.Contains(t, w.Body.String(), "UTF-8")
	})
}

func TestUpdateSessionTitleUTF8Guard(t *testing.T) {
	t.Run("valid UTF-8 title passes", func(t *testing.T) {
		svc := &titleGuardSessionService{}
		r := newTitleGuardTestRouter(svc)

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/sessions/sess-1", bytes.NewBufferString(`{"title":"新会话标题 ABC"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.NotNil(t, svc.updated)
		require.Equal(t, "新会话标题 ABC", svc.updated.Title)
	})

	t.Run("empty title on update passes", func(t *testing.T) {
		svc := &titleGuardSessionService{}
		r := newTitleGuardTestRouter(svc)

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/sessions/sess-1", bytes.NewBufferString(`{"description":"updated"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.NotNil(t, svc.updated)
	})

	t.Run("raw invalid UTF-8 bytes rejected with 400", func(t *testing.T) {
		svc := &titleGuardSessionService{}
		r := newTitleGuardTestRouter(svc)

		rawBody := append([]byte(`{"title":"OA `), 0xff, 0xfe)
		rawBody = append(rawBody, []byte(`"}`)...)

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/sessions/sess-1", bytes.NewReader(rawBody))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Nil(t, svc.updated)
		require.Contains(t, w.Body.String(), "UTF-8")
	})

	t.Run("unicode replacement char mojibake rejected with 400", func(t *testing.T) {
		svc := &titleGuardSessionService{}
		r := newTitleGuardTestRouter(svc)

		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/sessions/sess-1", bytes.NewBufferString(`{"title":"OA \ufffd\ufffd\u072c\ufffd\ufffd"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Nil(t, svc.updated)
		require.Contains(t, w.Body.String(), "UTF-8")
	})
}

func TestSessionTitleLength(t *testing.T) {
	for _, method := range []string{"POST", "PUT"} {
		for _, n := range []int{255, 256} {
			svc := &titleGuardSessionService{}
			path := "/sessions"
			status := http.StatusCreated
			if method == "PUT" {
				path += "/sess-1"
				status = http.StatusOK
			}
			title := strings.Repeat("界", n)
			w := httptest.NewRecorder()
			req := httptest.NewRequest(method, path, strings.NewReader(`{"title":"`+title+`"}`))
			req.Header.Set("Content-Type", "application/json")
			newTitleGuardTestRouter(svc).ServeHTTP(w, req)
			if n > 255 {
				require.Equal(t, 400, w.Code)
				require.Contains(t, w.Body.String(), "255")
				require.Nil(t, svc.created)
				require.Nil(t, svc.updated)
				continue
			}
			require.Equal(t, status, w.Code, w.Body.String())
			saved := svc.created
			if method == "PUT" {
				saved = svc.updated
			}
			require.NotNil(t, saved)
			require.Equal(t, title, saved.Title)
		}
	}
}
