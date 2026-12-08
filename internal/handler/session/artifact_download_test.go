package session

import (
	"context"
	stderrors "errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// -----------------------------------------------------------------------------
// Test doubles
//
// The download handler checks session ownership, persisted artifacts and
// source sharing before resolving the owner's file storage. We embed interfaces so the
// zero-value struct compiles, then override just the methods each test
// exercises. A stray call to an un-stubbed method deliberately nil-panics
// so the failure surfaces immediately.
// -----------------------------------------------------------------------------

type stubSessionServiceForArtifacts struct {
	interfaces.SessionService
	getSession func(ctx context.Context, id string) (*types.Session, error)
}

func (s *stubSessionServiceForArtifacts) GetSession(ctx context.Context, id string) (*types.Session, error) {
	return s.getSession(ctx, id)
}

type stubMessageServiceForArtifacts struct {
	interfaces.MessageService
	getMessage         func(ctx context.Context, sessionID, id string) (*types.Message, error)
	getSessionArtifact func(ctx context.Context, sessionID string) (types.MessageArtifacts, error)
}

func (s *stubMessageServiceForArtifacts) GetMessage(ctx context.Context, sessionID, id string) (*types.Message, error) {
	return s.getMessage(ctx, sessionID, id)
}

func (s *stubMessageServiceForArtifacts) GetSessionArtifacts(ctx context.Context, sessionID string) (types.MessageArtifacts, error) {
	if s.getSessionArtifact == nil {
		return types.MessageArtifacts{}, nil
	}
	return s.getSessionArtifact(ctx, sessionID)
}

// fakeArtifactFileService serves canned bytes for a single URL.
type fakeArtifactFileService struct {
	interfaces.FileService
	url   string
	data  []byte
	calls int
}

func (f *fakeArtifactFileService) GetFile(_ context.Context, url string) (io.ReadCloser, error) {
	f.calls++
	if url != f.url {
		return nil, stderrors.New("not found")
	}
	return io.NopCloser(strings.NewReader(string(f.data))), nil
}

type artifactCatalogStub struct {
	interfaces.ResourceCatalog
	resource *types.StoredResource
}

func (s *artifactCatalogStub) ResolvePath(context.Context, string) (string, *types.StoredResource, error) {
	return s.resource.PhysicalPath, s.resource, nil
}

type artifactTenantStub struct {
	interfaces.TenantService
	t *testing.T
}

func (s *artifactTenantStub) GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error) {
	if id != 7 || types.MustTenantIDFromContext(ctx) != 7 || types.CallerFromContext(ctx).TenantID != 42 {
		s.t.Fatal("artifact storage must use its owner while preserving the caller")
	}
	return &types.Tenant{ID: id}, nil
}

type artifactStorageStub struct {
	interfaces.StorageBackendResolver
	t    *testing.T
	file interfaces.FileService
}

func (s *artifactStorageStub) ResolveFileService(
	_ context.Context,
	tenant *types.Tenant,
	backendID, provider, _ string,
) (interfaces.FileService, string, error) {
	if tenant.ID != 7 || backendID != "backend-7" || provider != "local" {
		s.t.Fatalf("unexpected storage target: tenant=%d backend=%s provider=%s", tenant.ID, backendID, provider)
	}
	return s.file, provider, nil
}

func (f *fakeArtifactFileService) SaveFile(
	_ context.Context,
	_ *multipart.FileHeader,
	_ uint64,
	_ string,
) (string, error) {
	return "", nil
}

func (f *fakeArtifactFileService) SaveBytes(_ context.Context, _ []byte, _ uint64, _ string, _ bool) (string, error) {
	return "", nil
}

func (f *fakeArtifactFileService) GetFileURL(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (f *fakeArtifactFileService) DeleteFile(_ context.Context, _ string) error {
	return nil
}

// -----------------------------------------------------------------------------
// Router builder
// -----------------------------------------------------------------------------

func newArtifactTestRouter(h *Handler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(42)))
		c.Next()
	})
	// Match the production route's wildcard names (see router.go — GET tree
	// binds :id to align with /sessions/:id) so paramSessionID resolves via
	// the same code path exercised in prod.
	r.GET("/sessions/:id/artifacts", h.ListSessionArtifacts)
	r.GET("/sessions/:id/messages/:message_id/artifacts", h.ListMessageArtifacts)
	r.GET("/sessions/:id/messages/:message_id/artifacts/:index/download", h.DownloadMessageArtifact)
	return r
}

// -----------------------------------------------------------------------------
// Tests
// -----------------------------------------------------------------------------

func TestDownloadMessageArtifact_HappyPath(t *testing.T) {
	sessionID := "sess-1"
	messageID := "msg-1"
	url := "local://42/exports/report.pptx"
	body := []byte("PPTX-BYTES")

	h := &Handler{
		sessionService: &stubSessionServiceForArtifacts{
			getSession: func(_ context.Context, id string) (*types.Session, error) {
				if id != sessionID {
					return nil, apperrors.ErrSessionNotFound
				}
				return &types.Session{ID: id, TenantID: 42}, nil
			},
		},
		messageService: &stubMessageServiceForArtifacts{
			getMessage: func(_ context.Context, sid, mid string) (*types.Message, error) {
				if sid != sessionID || mid != messageID {
					return nil, nil
				}
				return &types.Message{
					ID: mid, SessionID: sid,
					Artifacts: types.MessageArtifacts{{
						URL:      url,
						FileName: "报告.pptx", // non-ASCII to exercise RFC 5987 encoding
						FileType: ".pptx",
						FileSize: int64(len(body)),
					}},
				}, nil
			},
		},
		fileService: &fakeArtifactFileService{url: url, data: body},
	}

	router := newArtifactTestRouter(h)
	req := httptest.NewRequest(http.MethodGet, "/sessions/sess-1/messages/msg-1/artifacts/0/download", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", w.Code, w.Body.String())
	}
	if got := w.Body.String(); got != string(body) {
		t.Fatalf("body = %q, want %q", got, string(body))
	}
	cd := w.Header().Get("Content-Disposition")
	if !strings.HasPrefix(cd, "attachment;") {
		t.Fatalf("Content-Disposition = %q, want attachment prefix", cd)
	}
	if !strings.Contains(cd, "filename*=UTF-8''") {
		t.Fatalf("Content-Disposition = %q, want RFC 5987 filename*", cd)
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

func TestDownloadMessageArtifact_SessionNotOwnedReturns404(t *testing.T) {
	h := &Handler{
		sessionService: &stubSessionServiceForArtifacts{
			getSession: func(_ context.Context, _ string) (*types.Session, error) {
				return nil, apperrors.ErrSessionNotFound
			},
		},
	}
	router := newArtifactTestRouter(h)
	req := httptest.NewRequest(http.MethodGet, "/sessions/sess-x/messages/msg-x/artifacts/0/download", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

func TestDownloadMessageArtifact_SourceStorageAndShareRevocation(t *testing.T) {
	const ref = "resource://AbCdEfGhIjKlMnOpQrStUv"
	const physical = "local://7/exports/report.pdf"
	shares := &resolveAgentShareStub{agent: &types.CustomAgent{ID: "agent", TenantID: 7}}
	ownerFiles := &fakeArtifactFileService{url: physical, data: []byte("PDF-BYTES")}
	globalFiles := &fakeArtifactFileService{}
	h := &Handler{
		sessionService: &stubSessionServiceForArtifacts{
			getSession: func(context.Context, string) (*types.Session, error) {
				return &types.Session{ID: "sess-1", TenantID: 42}, nil
			},
		},
		messageService: &stubMessageServiceForArtifacts{
			getMessage: func(context.Context, string, string) (*types.Message, error) {
				return &types.Message{
					ID: "msg-1", AgentID: "agent", AgentTenantID: 7,
					Artifacts: types.MessageArtifacts{{URL: ref, FileName: "report.pdf"}},
				}, nil
			},
		},
		agentShareService: shares,
		resourceCatalog: &artifactCatalogStub{resource: &types.StoredResource{
			TenantID: 7, PhysicalPath: physical, StorageBackendID: "backend-7",
		}},
		tenantService:   &artifactTenantStub{t: t},
		storageResolver: &artifactStorageStub{t: t, file: ownerFiles},
		fileService:     globalFiles,
	}
	router := newArtifactTestRouter(h)
	request := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(
			w,
			httptest.NewRequest(http.MethodGet, "/sessions/sess-1/messages/msg-1/artifacts/0/download", nil),
		)
		return w
	}
	w := request()
	if w.Code != http.StatusOK || w.Body.String() != "PDF-BYTES" ||
		w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("status=%d body=%q cache=%q", w.Code, w.Body.String(), w.Header().Get("Cache-Control"))
	}
	shares.agent = nil
	w = request()
	if w.Code != http.StatusNotFound || ownerFiles.calls != 1 || globalFiles.calls != 0 {
		t.Fatalf(
			"revoked artifact: status=%d owner reads=%d global reads=%d",
			w.Code,
			ownerFiles.calls,
			globalFiles.calls,
		)
	}
}

func TestDownloadMessageArtifact_IndexOutOfRange(t *testing.T) {
	sessionID := "sess-1"
	messageID := "msg-1"
	h := &Handler{
		sessionService: &stubSessionServiceForArtifacts{
			getSession: func(_ context.Context, _ string) (*types.Session, error) {
				return &types.Session{ID: sessionID, TenantID: 42}, nil
			},
		},
		messageService: &stubMessageServiceForArtifacts{
			getMessage: func(_ context.Context, _, _ string) (*types.Message, error) {
				return &types.Message{ID: messageID, SessionID: sessionID, Artifacts: types.MessageArtifacts{}}, nil
			},
		},
	}
	router := newArtifactTestRouter(h)
	req := httptest.NewRequest(http.MethodGet, "/sessions/sess-1/messages/msg-1/artifacts/7/download", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for out-of-range index", w.Code)
	}
}

func TestDownloadMessageArtifact_InvalidIndex(t *testing.T) {
	h := &Handler{
		sessionService: &stubSessionServiceForArtifacts{
			getSession: func(_ context.Context, _ string) (*types.Session, error) {
				return &types.Session{ID: "sess-1", TenantID: 42}, nil
			},
		},
	}
	router := newArtifactTestRouter(h)
	req := httptest.NewRequest(http.MethodGet, "/sessions/sess-1/messages/msg-1/artifacts/not-a-number/download", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for non-integer index", w.Code)
	}
}

func TestListSessionArtifacts_StripsURL(t *testing.T) {
	h := &Handler{
		sessionService: &stubSessionServiceForArtifacts{
			getSession: func(_ context.Context, _ string) (*types.Session, error) {
				return &types.Session{ID: "sess-1", TenantID: 42}, nil
			},
		},
		messageService: &stubMessageServiceForArtifacts{
			getSessionArtifact: func(_ context.Context, _ string) (types.MessageArtifacts, error) {
				return types.MessageArtifacts{
					{URL: "fake://internal/1", FileName: "a.txt", FileSize: 1, CreatedAt: time.Now()},
				}, nil
			},
		},
	}
	router := newArtifactTestRouter(h)
	req := httptest.NewRequest(http.MethodGet, "/sessions/sess-1/artifacts", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", w.Code, w.Body.String())
	}
	// The URL must not appear in the response body: it's an internal
	// storage path and leaking it defeats the download endpoint's
	// ownership check.
	if strings.Contains(w.Body.String(), "fake://internal/1") {
		t.Fatalf("response body leaked storage URL: %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "a.txt") {
		t.Fatalf("response body missing file name: %s", w.Body.String())
	}
}

func TestBuildAttachmentHeader_CJK(t *testing.T) {
	// The RFC 5987 filename* segment must percent-encode every non-attr-char
	// byte so downstream browsers preserve "报告.pptx" instead of mojibake.
	got := buildAttachmentHeader("报告.pptx")
	if !strings.Contains(got, "filename=") {
		t.Fatalf("missing ASCII filename fallback: %q", got)
	}
	if !strings.Contains(got, "filename*=UTF-8''") {
		t.Fatalf("missing RFC 5987 filename*: %q", got)
	}
	// Non-ASCII bytes must be percent-encoded (never appear literally).
	if strings.ContainsRune(got, '报') {
		t.Fatalf("filename* contains raw CJK: %q", got)
	}
}

func (s *artifactCatalogStub) GetMessageFileBindings(
	_ context.Context,
	_ uint64,
	_, messageID string,
) (*types.MessageFileBindings, error) {
	return &types.MessageFileBindings{MessageArtifact: messageID == "msg-1"}, nil
}

type stubDocWorkflowDownloadGate struct {
	ver *types.DocumentWorkflowVersion
	err error
}

func (s stubDocWorkflowDownloadGate) Export(_ context.Context, _ string) (*types.DocumentWorkflowVersion, error) {
	return s.ver, s.err
}

func TestDownloadMessageArtifactEnforcesDocumentWorkflowApprovalGate(t *testing.T) {
	mkHandler := func(gate DocumentWorkflowDownloadGate) *Handler {
		return &Handler{
			docWorkflowGate: gate,
			fileService:     &fakeArtifactFileService{url: "local://draft.md", data: []byte("stale draft body")},
			sessionService: &stubSessionServiceForArtifacts{
				getSession: func(_ context.Context, id string) (*types.Session, error) {
					return &types.Session{ID: id, TenantID: 42}, nil
				},
			},
			messageService: &stubMessageServiceForArtifacts{
				getMessage: func(_ context.Context, _, id string) (*types.Message, error) {
					return &types.Message{
						ID: id,
						Artifacts: types.MessageArtifacts{{
							URL:        "local://draft.md",
							FileName:   "关于年度预算的通知.md",
							FileType:   ".md",
							FileSize:   16,
							SourcePath: "tool://submit_document_workflow/wf-123.md",
						}},
					}, nil
				},
			},
		}
	}

	// 1. 未审批草稿：必须返回 409 Conflict，严禁透出原稿内容。
	routerBlocked := newArtifactTestRouter(mkHandler(stubDocWorkflowDownloadGate{err: service.ErrDocNotApproved}))
	req := httptest.NewRequest(http.MethodGet, "/sessions/sess-1/messages/msg-1/artifacts/0/download", nil)
	w := httptest.NewRecorder()
	routerBlocked.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("unapproved workflow artifact status = %d, want 409 (body=%s)", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "stale draft body") {
		t.Fatalf("unapproved draft body leaked on 409")
	}

	// 2. 审批通过：返回 200 且下发最新审批版正文（而非过时初稿快照）。
	routerApproved := newArtifactTestRouter(mkHandler(stubDocWorkflowDownloadGate{
		ver: &types.DocumentWorkflowVersion{Version: 2, Content: "# 正式审批通过版本\n\n批准下发。"},
	}))
	req2 := httptest.NewRequest(http.MethodGet, "/sessions/sess-1/messages/msg-1/artifacts/0/download", nil)
	w2 := httptest.NewRecorder()
	routerApproved.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("approved workflow artifact status = %d, want 200 (body=%s)", w2.Code, w2.Body.String())
	}
	if !strings.Contains(w2.Body.String(), "正式审批通过版本") {
		t.Fatalf("expected latest approved content, got %q", w2.Body.String())
	}

	// 3. 门禁未装配（nil）时必须 fail-closed 返回 409，严禁回落直读未审批草稿。
	routerNilGate := newArtifactTestRouter(mkHandler(nil))
	req3 := httptest.NewRequest(http.MethodGet, "/sessions/sess-1/messages/msg-1/artifacts/0/download", nil)
	w3 := httptest.NewRecorder()
	routerNilGate.ServeHTTP(w3, req3)
	if w3.Code != http.StatusConflict {
		t.Fatalf("nil workflow gate status = %d, want 409 (body=%s)", w3.Code, w3.Body.String())
	}
	if strings.Contains(w3.Body.String(), "stale draft body") {
		t.Fatalf("nil workflow gate leaked raw draft body")
	}

	// 4. 列表接口对公文工作流产物严禁暴露 resource:// 句柄，阻断经 /files 绕过。
	listHandler := mkHandler(stubDocWorkflowDownloadGate{err: service.ErrDocNotApproved})
	listHandler.messageService = &stubMessageServiceForArtifacts{
		getSessionArtifact: func(_ context.Context, _ string) (types.MessageArtifacts, error) {
			return types.MessageArtifacts{{
				URL:        "resource://legacy-docwf-handle",
				FileName:   "关于年度预算的通知.md",
				FileType:   ".md",
				FileSize:   16,
				SourcePath: "tool://submit_document_workflow/wf-123.md",
			}}, nil
		},
	}
	w4 := httptest.NewRecorder()
	newArtifactTestRouter(listHandler).ServeHTTP(w4, httptest.NewRequest(http.MethodGet, "/sessions/sess-1/artifacts", nil))
	if w4.Code != http.StatusOK {
		t.Fatalf("list artifacts status = %d", w4.Code)
	}
	if strings.Contains(w4.Body.String(), "legacy-docwf-handle") {
		t.Fatalf("document workflow artifact leaked resource handle in list response: %s", w4.Body.String())
	}
}

func TestDeleteArtifactInvalidatesImageCacheForImagesOnly(t *testing.T) {
	var invalidated []string
	msgStub := &stubMessageServiceForDelete{}
	h := &Handler{
		imageCacheInvalidator: func(sessionID string) {
			invalidated = append(invalidated, sessionID)
		},
		messageService: msgStub,
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(42)))
		c.Next()
	})
	r.DELETE("/artifacts", h.DeleteLibraryArtifact)

	// 删除图片产物：必须触发对应会话 LastImageCache 失效
	msgStub.result = &types.ArtifactDeleteResult{FileName: "poster.png", Deleted: 1}
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, httptest.NewRequest(http.MethodDelete, "/artifacts?session_id=sess-img&message_id=m1&index=0", nil))
	if w1.Code != http.StatusOK {
		t.Fatalf("delete image status = %d", w1.Code)
	}
	if len(invalidated) != 1 || invalidated[0] != "sess-img" {
		t.Fatalf("expected sess-img invalidation, got %v", invalidated)
	}

	// 删除非图片产物：不误触发
	msgStub.result = &types.ArtifactDeleteResult{FileName: "report.pdf", Deleted: 1}
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodDelete, "/artifacts?session_id=sess-doc&message_id=m2&index=1", nil))
	if w2.Code != http.StatusOK {
		t.Fatalf("delete doc status = %d", w2.Code)
	}
	if len(invalidated) != 1 {
		t.Fatalf("non-image delete must not invalidate image cache, got %v", invalidated)
	}
}
