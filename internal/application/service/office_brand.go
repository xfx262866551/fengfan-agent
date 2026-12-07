package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	// 显式注册标准库位图解码器：http.DetectContentType 只认魔数，
	// image.DecodeConfig 需要这里注册后才能识别 JPEG/PNG（WebP 由 x/image 提供）。
	_ "golang.org/x/image/webp"
	_ "image/jpeg"
	_ "image/png"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	officeLogoMaxBytes        = 2 << 20
	officeBrandSloganMaxRunes = 48
	officeBrandNameMaxRunes   = 64
)

var (
	// ErrOfficeLogoTooLarge 是 Logo 文件超过 2MiB 的稳定哨兵。
	ErrOfficeLogoTooLarge = errors.New("office logo exceeds 2MiB")
)

// OfficeBrandService 负责任公司品牌与受控 Logo 资源读写。
type OfficeBrandService struct {
	tenants  OfficeBrandTenantStore
	members  OfficeBrandMemberReader
	files    interfaces.FileService
	catalog  interfaces.ResourceCatalog
	audit    OfficeAuditSink
	notifier OfficeOrgChangeNotifier
}

// OfficeBrandTenantStore 是品牌服务需要的租户读写面。
type OfficeBrandTenantStore interface {
	GetCompanyRootTenant(ctx context.Context) (*types.Tenant, error)
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
	UpdateTenant(ctx context.Context, tenant *types.Tenant) error
}

// OfficeBrandMemberReader 是品牌服务需要的活跃成员读面。
type OfficeBrandMemberReader interface {
	GetMembership(ctx context.Context, userID string, tenantID uint64) (*types.TenantMember, error)
}

// NewOfficeBrandServiceForContainer 构造强类型品牌服务。
func NewOfficeBrandServiceForContainer(
	tenants interfaces.TenantRepository,
	members interfaces.TenantMemberService,
	files interfaces.FileService,
	catalog interfaces.ResourceCatalog,
	audit interfaces.AuditLogService,
) *OfficeBrandService {
	var sink OfficeAuditSink
	if audit != nil {
		sink = audit
	}
	return &OfficeBrandService{tenants: tenants, members: members, files: files, catalog: catalog, audit: sink}
}

// SetOrgChangeNotifier 注入组织变更广播面。
func (s *OfficeBrandService) SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier) {
	s.notifier = notifier
}

// AuthorizeBrandWrite 在解析 multipart 前完成公司管理员校验。
func (s *OfficeBrandService) AuthorizeBrandWrite(ctx context.Context, requestTenantID uint64) error {
	caller := types.CallerFromContext(ctx)
	root, err := s.companyRootForRequest(ctx, caller, requestTenantID)
	if err != nil {
		return err
	}
	return s.requireCompanyAdmin(ctx, caller, root)
}

// GetBrand 返回公司品牌白名单；Logo URL 始终按当前请求 :id 生成。
func (s *OfficeBrandService) GetBrand(
	ctx context.Context, requestTenantID uint64,
) (*types.OfficeCompanyBrand, error) {
	caller := types.CallerFromContext(ctx)
	root, err := s.companyRootForRequest(ctx, caller, requestTenantID)
	if err != nil {
		return nil, err
	}
	return officeBrandDTO(root, requestTenantID), nil
}

// UpdateBrand 更新根租户公司显示名与品牌配置。
func (s *OfficeBrandService) UpdateBrand(
	ctx context.Context, requestTenantID uint64, req types.OfficeBrandUpdate,
) (*types.OfficeCompanyBrand, error) {
	caller := types.CallerFromContext(ctx)
	root, err := s.companyRootForRequest(ctx, caller, requestTenantID)
	if err != nil {
		return nil, err
	}
	if err := s.requireCompanyAdmin(ctx, caller, root); err != nil {
		return nil, err
	}
	if req.Name == nil && req.Slogan == nil && req.AccentColor == nil && req.ThemePreset == nil {
		return nil, werrors.NewValidationError("没有需要更新的公司品牌字段")
	}

	cfg := types.TenantOfficeConfig{}
	if root.OfficeConfig != nil {
		cfg = *root.OfficeConfig
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > officeBrandNameMaxRunes {
			return nil, werrors.NewValidationError("公司显示名不能为空且最长 64 个字符")
		}
		root.Name = name
	}
	if req.Slogan != nil {
		slogan := strings.TrimSpace(*req.Slogan)
		if utf8.RuneCountInString(slogan) > officeBrandSloganMaxRunes {
			return nil, werrors.NewValidationError("公司标语最长 48 个字符")
		}
		cfg.BrandSlogan = slogan
	}
	if req.AccentColor != nil {
		color := strings.TrimSpace(*req.AccentColor)
		if !officeHexColorPattern.MatchString(color) {
			return nil, werrors.NewValidationError("企业主色必须是 #RRGGBB 格式")
		}
		cfg.AccentColor = color
	}
	if req.ThemePreset != nil {
		theme := strings.TrimSpace(*req.ThemePreset)
		switch theme {
		case "modern_blue", "warm_wood", "slate_minimal":
		default:
			return nil, werrors.NewValidationError("主题预设不在白名单内")
		}
		cfg.ThemePreset = theme
	}
	root.OfficeConfig = &cfg
	if err := s.tenants.UpdateTenant(ctx, root); err != nil {
		return nil, err
	}
	s.auditBrandUpdate(ctx, caller, root.ID, map[string]any{"logo_updated": false})
	notifyOrgChanged(s.notifier, root.ID, "office.brand_updated")
	return officeBrandDTO(root, requestTenantID), nil
}

// UploadLogo 校验真实位图后复用 FileService.SaveBytes，并只持久化 resource:// 句柄。
func (s *OfficeBrandService) UploadLogo(
	ctx context.Context, requestTenantID uint64, filename string, data []byte,
) (*types.OfficeCompanyBrand, error) {
	caller := types.CallerFromContext(ctx)
	root, err := s.companyRootForRequest(ctx, caller, requestTenantID)
	if err != nil {
		return nil, err
	}
	if err := s.requireCompanyAdmin(ctx, caller, root); err != nil {
		return nil, err
	}
	mimeType, canonicalName, err := validateOfficeLogo(filename, data)
	if err != nil {
		return nil, err
	}
	if s.files == nil || s.catalog == nil {
		return nil, werrors.NewServiceUnavailableError("Logo 存储服务未配置")
	}
	ref, err := s.files.SaveBytes(ctx, data, root.ID, canonicalName, false)
	if err != nil {
		return nil, err
	}
	if _, ok := types.ParseResourcePath(ref); !ok {
		ref, err = s.catalog.Register(ctx, root.ID, ref, interfaces.ResourceRegistration{
			Kind: "image", MimeType: mimeType, OriginalName: canonicalName,
			Size: int64(len(data)), Temporary: false,
		})
		if err != nil {
			return nil, err
		}
	}
	handle, ok := types.ParseResourcePath(ref)
	if !ok {
		return nil, werrors.NewInternalServerError("Logo 存储未返回受控资源句柄")
	}
	cfg := types.TenantOfficeConfig{}
	if root.OfficeConfig != nil {
		cfg = *root.OfficeConfig
	}
	cfg.BrandLogoFile = ref
	cfg.BrandLogoURL = officeBrandLogoURL(requestTenantID, handle)
	root.OfficeConfig = &cfg
	if err := s.tenants.UpdateTenant(ctx, root); err != nil {
		return nil, err
	}
	s.auditBrandUpdate(ctx, caller, root.ID, map[string]any{"logo_updated": true})
	notifyOrgChanged(s.notifier, root.ID, "office.brand_logo_updated")
	return officeBrandDTO(root, requestTenantID), nil
}

// OpenLogo 只从根租户当前 BrandLogoFile 解析受控资源，并返回固定校验 MIME。
func (s *OfficeBrandService) OpenLogo(
	ctx context.Context, requestTenantID uint64, fileID string,
) (io.ReadCloser, string, error) {
	caller := types.CallerFromContext(ctx)
	root, err := s.companyRootForRequest(ctx, caller, requestTenantID)
	if err != nil {
		return nil, "", err
	}
	handle, ok := types.ParseResourcePath(types.ResourceScheme + strings.TrimSpace(fileID))
	if !ok || root.OfficeConfig == nil {
		return nil, "", werrors.NewNotFoundError("公司 Logo 不存在")
	}
	configuredHandle, ok := types.ParseResourcePath(root.OfficeConfig.BrandLogoFile)
	if !ok || configuredHandle != handle {
		return nil, "", werrors.NewNotFoundError("公司 Logo 不存在")
	}
	if s.catalog == nil || s.files == nil {
		return nil, "", werrors.NewServiceUnavailableError("Logo 存储服务未配置")
	}
	physicalPath, resource, err := s.catalog.ResolvePath(ctx, root.OfficeConfig.BrandLogoFile)
	if err != nil {
		return nil, "", err
	}
	if resource == nil || resource.TenantID != root.ID || resource.State != types.ResourceStateActive ||
		!isAllowedOfficeLogoMIME(resource.MimeType) || strings.TrimSpace(physicalPath) == "" {
		return nil, "", werrors.NewNotFoundError("公司 Logo 不存在或已失效")
	}
	reader, err := s.files.GetFile(ctx, physicalPath)
	if err != nil {
		return nil, "", err
	}
	return reader, resource.MimeType, nil
}

func (s *OfficeBrandService) companyRootForRequest(
	ctx context.Context, caller types.Caller, requestTenantID uint64,
) (*types.Tenant, error) {
	if caller.UserID == "" || caller.TenantID == 0 || requestTenantID == 0 {
		return nil, werrors.NewUnauthorizedError("missing caller identity")
	}
	if s.tenants == nil || s.members == nil {
		return nil, werrors.NewServiceUnavailableError("office brand service is not configured")
	}
	root, err := s.tenants.GetCompanyRootTenant(ctx)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, werrors.NewNotFoundError("company root not found")
	}
	requestTenant, err := s.tenants.GetTenantByID(ctx, requestTenantID)
	if err != nil {
		return nil, err
	}
	if requestTenant == nil || !isOfficeTenantActive(requestTenant.Status) {
		return nil, werrors.NewNotFoundError("workspace not found or inactive")
	}
	if requestTenant.ID != root.ID && (requestTenant.ParentID == nil || *requestTenant.ParentID != root.ID) {
		return nil, werrors.NewForbiddenError("workspace does not belong to the company")
	}
	if !types.IsSystemAdminFromContext(ctx) {
		membership, err := s.members.GetMembership(ctx, caller.UserID, requestTenantID)
		if err != nil {
			return nil, err
		}
		if membership == nil || membership.Status != types.TenantMemberStatusActive {
			rootMembership, rErr := s.members.GetMembership(ctx, caller.UserID, root.ID)
			if rErr != nil {
				return nil, rErr
			}
			if rootMembership == nil || rootMembership.Status != types.TenantMemberStatusActive ||
				!isOfficeAdmin(rootMembership.Role) {
				return nil, werrors.NewForbiddenError("active company membership required")
			}
		}
	}
	return root, nil
}

func (s *OfficeBrandService) requireCompanyAdmin(
	ctx context.Context, caller types.Caller, root *types.Tenant,
) error {
	if types.IsSystemAdminFromContext(ctx) {
		return nil
	}
	membership, err := s.members.GetMembership(ctx, caller.UserID, root.ID)
	if err != nil {
		return err
	}
	if membership == nil || membership.Status != types.TenantMemberStatusActive || !isOfficeAdmin(membership.Role) {
		return werrors.NewForbiddenError("only company admins may update company brand")
	}
	return nil
}

func (s *OfficeBrandService) auditBrandUpdate(
	ctx context.Context, caller types.Caller, rootID uint64, details map[string]any,
) {
	if s.audit == nil {
		return
	}
	payload, _ := json.Marshal(details)
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID: rootID, ActorUserID: caller.UserID, ActorRole: string(caller.Role),
		Action: types.AuditActionOfficeBrandUpdated, TargetType: "office_brand",
		TargetID: fmt.Sprintf("%d", rootID), Outcome: types.AuditOutcomeSuccess,
		Details: types.JSON(payload),
	}); err != nil {
		logger.Warnf(ctx, "office brand audit failed: root=%d err=%v", rootID, err)
	}
}

func officeBrandDTO(root *types.Tenant, requestTenantID uint64) *types.OfficeCompanyBrand {
	brand := &types.OfficeCompanyBrand{Name: root.Name, ThemePreset: "modern_blue"}
	if root.OfficeConfig == nil {
		return brand
	}
	cfg := root.OfficeConfig
	if handle, ok := types.ParseResourcePath(cfg.BrandLogoFile); ok {
		brand.LogoURL = officeBrandLogoURL(requestTenantID, handle)
	} else {
		brand.LogoURL = cfg.BrandLogoURL
	}
	brand.Slogan = cfg.BrandSlogan
	brand.AccentColor = cfg.AccentColor
	if cfg.ThemePreset != "" {
		brand.ThemePreset = cfg.ThemePreset
	}
	return brand
}

func officeBrandLogoURL(requestTenantID uint64, handle string) string {
	return fmt.Sprintf("/api/v1/tenants/%d/office/brand/logo/%s", requestTenantID, handle)
}

func validateOfficeLogo(filename string, data []byte) (mimeType, canonicalName string, err error) {
	if len(data) == 0 {
		return "", "", werrors.NewValidationError("Logo 文件不能为空")
	}
	if len(data) > officeLogoMaxBytes {
		return "", "", ErrOfficeLogoTooLarge
	}
	detected := http.DetectContentType(data)
	mimeType = strings.TrimSpace(strings.Split(detected, ";")[0])
	if !isAllowedOfficeLogoMIME(mimeType) {
		return "", "", werrors.NewValidationError("Logo 仅允许真实 PNG/JPEG/WebP 位图，拒绝 SVG/HTML/脚本")
	}
	if _, _, decodeErr := image.DecodeConfig(bytes.NewReader(data)); decodeErr != nil {
		return "", "", werrors.NewValidationError("Logo 图片内容无法解码")
	}
	ext := strings.ToLower(filepath.Ext(filename))
	expectedExt := ""
	switch mimeType {
	case "image/png":
		expectedExt = ".png"
	case "image/jpeg":
		expectedExt = ".jpg"
	case "image/webp":
		expectedExt = ".webp"
	}
	if ext != expectedExt && !(mimeType == "image/jpeg" && ext == ".jpeg") {
		return "", "", werrors.NewValidationError("Logo 文件扩展名与真实图片类型不匹配")
	}
	canonicalName = "company-logo" + expectedExt
	return mimeType, canonicalName, nil
}

func isAllowedOfficeLogoMIME(mimeType string) bool {
	switch mimeType {
	case "image/png", "image/jpeg", "image/webp":
		return true
	default:
		return false
	}
}
