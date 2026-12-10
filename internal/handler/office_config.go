package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/filetransport"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// OfficeBrandServicePort 是品牌 HTTP 面看到的最小服务契约。
const (
	officeLogoMaxBytes  = 2 << 20
	officeLogoBodyLimit = officeLogoMaxBytes + 1<<20
)

type OfficeBrandServicePort interface {
	AuthorizeBrandWrite(ctx context.Context, requestTenantID uint64) error
	GetBrand(ctx context.Context, requestTenantID uint64) (*types.OfficeCompanyBrand, error)
	UpdateBrand(ctx context.Context, requestTenantID uint64, req types.OfficeBrandUpdate) (*types.OfficeCompanyBrand, error)
	UploadLogo(ctx context.Context, requestTenantID uint64, filename string, data []byte) (*types.OfficeCompanyBrand, error)
	OpenLogo(ctx context.Context, requestTenantID uint64, fileID string) (io.ReadCloser, string, error)
}

// OfficeAISeatServicePort 是部门 AI 工位管理面的最小服务契约。
type OfficeAISeatServicePort interface {
	GetAISeats(ctx context.Context, pathTenantID, requestedDeptTenantID uint64) (*types.OfficeAISeatOptions, error)
	UpdateAISeats(ctx context.Context, pathTenantID, requestedDeptTenantID uint64, req types.OfficeAISeatUpdate) (*types.OfficeAISeatOptions, error)
}

// OfficeConfigHandler 暴露公司品牌与部门 AI 工位配置端点。
type OfficeConfigHandler struct {
	brand   OfficeBrandServicePort
	aiSeats OfficeAISeatServicePort
}

// NewOfficeConfigHandler 构造办公室配置处理器。
func NewOfficeConfigHandler(brand OfficeBrandServicePort, aiSeats OfficeAISeatServicePort) *OfficeConfigHandler {
	return &OfficeConfigHandler{brand: brand, aiSeats: aiSeats}
}

func (h *OfficeConfigHandler) writeError(c *gin.Context, err error) {
	ctx := c.Request.Context()
	switch {
	case errors.Is(err, service.ErrOfficeLogoTooLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": i18n.Localize(ctx, "Logo 文件不能超过 2MiB")})
	case errors.Is(err, service.ErrOfficeForbidden):
		c.Error(apperrors.NewForbiddenError(service.ErrOfficeForbidden.Error()))
	case errors.Is(err, service.ErrOfficeInvalid):
		c.Error(apperrors.NewBadRequestError(service.ErrOfficeInvalid.Error()))
	default:
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			if appErr.HTTPCode == http.StatusRequestEntityTooLarge {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": i18n.Localize(ctx, appErr.Message)})
				return
			}
			c.Error(appErr)
			return
		}
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(apperrors.NewInternalServerError("Failed to handle office configuration request"))
	}
}

// GetBrand godoc
// @Summary      读取公司品牌配置
// @Tags         OfficeConfig
// @Produce      json
// @Param        id  path  string  true  "空间 ID"
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /tenants/{id}/office/brand [get]
func (h *OfficeConfigHandler) GetBrand(c *gin.Context) {
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	brand, err := h.brand.GetBrand(c.Request.Context(), tenantID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": brand})
}

// UpdateBrand godoc
// @Summary      更新公司品牌配置
// @Tags         OfficeConfig
// @Accept       json
// @Produce      json
// @Param        id       path  string                 true  "空间 ID"
// @Param        request  body  types.OfficeBrandUpdate true  "品牌配置"
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /tenants/{id}/office/brand [put]
func (h *OfficeConfigHandler) UpdateBrand(c *gin.Context) {
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	var req types.OfficeBrandUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("invalid request body").WithDetails(err.Error()))
		return
	}
	brand, err := h.brand.UpdateBrand(c.Request.Context(), tenantID, req)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": brand})
}

// UploadLogo godoc
// @Summary      上传公司位图 Logo
// @Tags         OfficeConfig
// @Accept       multipart/form-data
// @Produce      json
// @Param        id    path  string  true  "空间 ID"
// @Param        file  formData  file  true  "PNG/JPEG/WebP，最大 2MiB"
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /tenants/{id}/office/brand/logo [post]
func (h *OfficeConfigHandler) UploadLogo(c *gin.Context) {
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	// RBAC 在读取请求体前完成，未授权请求不会触发 multipart 解析。
	if err := h.brand.AuthorizeBrandWrite(c.Request.Context(), tenantID); err != nil {
		h.writeError(c, err)
		return
	}
	if c.Request.ContentLength > int64(officeLogoBodyLimit) {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": i18n.Localize(c.Request.Context(), "Logo 文件不能超过 2MiB")})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, int64(officeLogoBodyLimit))
	reader, err := c.Request.MultipartReader()
	if err != nil {
		c.Error(apperrors.NewValidationError("invalid multipart payload"))
		return
	}
	var data []byte
	var filename string
	for {
		part, partErr := reader.NextPart()
		if errors.Is(partErr, io.EOF) {
			break
		}
		if partErr != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(partErr, &tooLarge) {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": i18n.Localize(c.Request.Context(), "Logo 文件不能超过 2MiB")})
				return
			}
			c.Error(apperrors.NewValidationError("invalid multipart payload"))
			return
		}
		if part.FormName() != "file" && part.FormName() != "logo" {
			continue
		}
		if filename != "" {
			c.Error(apperrors.NewValidationError("only one Logo file is allowed"))
			return
		}
		filename = part.FileName()
		data, err = io.ReadAll(io.LimitReader(part, int64(officeLogoMaxBytes)+1))
		if err != nil {
			c.Error(apperrors.NewValidationError("failed to read Logo upload"))
			return
		}
	}
	if filename == "" {
		c.Error(apperrors.NewValidationError("Logo file is required"))
		return
	}
	brand, err := h.brand.UploadLogo(c.Request.Context(), tenantID, filename, data)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": brand})
}

// GetLogo godoc
// @Summary      读取受控公司 Logo 位图
// @Tags         OfficeConfig
// @Produce      image/png
// @Produce      image/jpeg
// @Produce      image/webp
// @Param        id       path  string  true  "空间 ID"
// @Param        file_id  path  string  true  "Logo 资源句柄"
// @Success      200  {file}  file
// @Security     Bearer
// @Router       /tenants/{id}/office/brand/logo/{file_id} [get]
func (h *OfficeConfigHandler) GetLogo(c *gin.Context) {
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	reader, mimeType, err := h.brand.OpenLogo(c.Request.Context(), tenantID, c.Param("file_id"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	ext := ".png"
	switch mimeType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/webp":
		ext = ".webp"
	}
	if err := filetransport.Serve(c.Writer, c.Request, reader, filetransport.Options{
		Filename: "company-logo" + ext, ContentType: mimeType,
		Disposition: "inline", CacheControl: "private, no-store",
	}); err != nil {
		logger.Warnf(c.Request.Context(), "serve office logo failed: %v", err)
	}
}

func officeRequestedDeptTenantID(c *gin.Context) (uint64, bool) {
	raw := c.Query("dept_tenant_id")
	if raw == "" {
		return 0, true
	}
	parsed, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || parsed == 0 {
		return 0, false
	}
	return parsed, true
}

// GetAISeats godoc
// @Summary      读取部门 AI 工位候选与启用状态
// @Tags         OfficeConfig
// @Produce      json
// @Param        id              path  string  true   "空间 ID"
// @Param        dept_tenant_id  query  string  false  "公司管理员指定的部门租户"
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /tenants/{id}/office/ai-seats [get]
func (h *OfficeConfigHandler) GetAISeats(c *gin.Context) {
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	deptTenantID, ok := officeRequestedDeptTenantID(c)
	if !ok {
		c.Error(apperrors.NewValidationError("invalid dept_tenant_id"))
		return
	}
	options, err := h.aiSeats.GetAISeats(c.Request.Context(), tenantID, deptTenantID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": options})
}

// UpdateAISeats godoc
// @Summary      更新部门 AI 工位勾选
// @Tags         OfficeConfig
// @Accept       json
// @Produce      json
// @Param        id              path  string                 true  "空间 ID"
// @Param        dept_tenant_id  query  string                 false  "公司管理员指定的部门租户"
// @Param        request         body  types.OfficeAISeatUpdate true  "AI 工位勾选"
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /tenants/{id}/office/ai-seats [put]
func (h *OfficeConfigHandler) UpdateAISeats(c *gin.Context) {
	tenantID, ok := officePathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	deptTenantID, ok := officeRequestedDeptTenantID(c)
	if !ok {
		c.Error(apperrors.NewValidationError("invalid dept_tenant_id"))
		return
	}
	var req types.OfficeAISeatUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("invalid request body").WithDetails(err.Error()))
		return
	}
	options, err := h.aiSeats.UpdateAISeats(c.Request.Context(), tenantID, deptTenantID, req)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": options})
}
