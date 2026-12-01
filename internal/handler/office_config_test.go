package handler

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type officeConfigBrandStub struct {
	OfficeBrandServicePort
	authorizeErr error
	brand        *types.OfficeCompanyBrand
	upload       func(context.Context, uint64, string, []byte) (*types.OfficeCompanyBrand, error)
	open         func(context.Context, uint64, string) (io.ReadCloser, string, error)
}

func (s *officeConfigBrandStub) AuthorizeBrandWrite(context.Context, uint64) error {
	return s.authorizeErr
}

func (s *officeConfigBrandStub) GetBrand(context.Context, uint64) (*types.OfficeCompanyBrand, error) {
	return s.brand, nil
}

func (s *officeConfigBrandStub) UpdateBrand(context.Context, uint64, types.OfficeBrandUpdate) (*types.OfficeCompanyBrand, error) {
	return s.brand, nil
}

func (s *officeConfigBrandStub) UploadLogo(ctx context.Context, tenantID uint64, name string, data []byte) (*types.OfficeCompanyBrand, error) {
	return s.upload(ctx, tenantID, name, data)
}

func (s *officeConfigBrandStub) OpenLogo(ctx context.Context, tenantID uint64, fileID string) (io.ReadCloser, string, error) {
	return s.open(ctx, tenantID, fileID)
}

func officeConfigTestRouter(h *OfficeConfigHandler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(errorCapture())
	r.GET("/api/v1/tenants/:id/office/brand", h.GetBrand)
	r.PUT("/api/v1/tenants/:id/office/brand", h.UpdateBrand)
	r.POST("/api/v1/tenants/:id/office/brand/logo", h.UploadLogo)
	r.GET("/api/v1/tenants/:id/office/brand/logo/:file_id", h.GetLogo)
	return r
}

func TestOfficeConfigUploadLogoReadsMultipartAndRejectsOversize(t *testing.T) {
	var gotName string
	var gotData []byte
	stub := &officeConfigBrandStub{
		brand: &types.OfficeCompanyBrand{Name: "公司"},
		upload: func(_ context.Context, tenantID uint64, name string, data []byte) (*types.OfficeCompanyBrand, error) {
			assert.Equal(t, uint64(1), tenantID)
			gotName, gotData = name, data
			if len(data) > 2<<20 {
				return nil, service.ErrOfficeLogoTooLarge
			}
			return &types.OfficeCompanyBrand{Name: "公司", LogoURL: "/logo"}, nil
		},
	}
	r := officeConfigTestRouter(NewOfficeConfigHandler(stub, nil))

	newUpload := func(data []byte) *http.Request {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		part, err := writer.CreateFormFile("file", "logo.png")
		require.NoError(t, err)
		_, err = part.Write(data)
		require.NoError(t, err)
		require.NoError(t, writer.Close())
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tenants/1/office/brand/logo", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		return req
	}

	payload := []byte("real-image-payload")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, newUpload(payload))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "logo.png", gotName)
	assert.Equal(t, payload, gotData)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, newUpload(make([]byte, (2<<20)+1)))
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code, w.Body.String())
}

func TestOfficeConfigGetLogoUsesFixedMIMEAndPrivateNoStore(t *testing.T) {
	stub := &officeConfigBrandStub{
		open: func(_ context.Context, tenantID uint64, fileID string) (io.ReadCloser, string, error) {
			assert.Equal(t, uint64(2), tenantID)
			assert.Equal(t, "handle", fileID)
			return io.NopCloser(bytes.NewReader([]byte("png-bytes"))), "image/png", nil
		},
	}
	r := officeConfigTestRouter(NewOfficeConfigHandler(stub, nil))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/tenants/2/office/brand/logo/handle", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "image/png", w.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.True(t, bytes.HasPrefix([]byte(w.Header().Get("Content-Disposition")), []byte("inline")))
	assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	assert.Equal(t, "png-bytes", w.Body.String())
}

func TestOfficeConfigUploadAuthorizesBeforeMultipartParse(t *testing.T) {
	stub := &officeConfigBrandStub{authorizeErr: errors.New("forbidden")}
	stub.authorizeErr = apperrors.NewForbiddenError("only company admins may upload")
	r := officeConfigTestRouter(NewOfficeConfigHandler(stub, nil))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tenants/2/office/brand/logo", bytes.NewBufferString("not multipart"))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
}
