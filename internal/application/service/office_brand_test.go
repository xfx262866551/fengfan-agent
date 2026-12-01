package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type officeBrandFileStub struct {
	interfaces.FileService
	data  map[string][]byte
	saved []string
}

func (s *officeBrandFileStub) SaveBytes(_ context.Context, data []byte, _ uint64, name string, _ bool) (string, error) {
	ref := types.ResourceScheme + strings.Repeat("a", types.ResourceHandleLength)
	s.data[ref] = append([]byte(nil), data...)
	s.saved = append(s.saved, name)
	return ref, nil
}

func (s *officeBrandFileStub) GetFile(_ context.Context, path string) (io.ReadCloser, error) {
	data, ok := s.data[path]
	if !ok {
		return nil, io.EOF
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

type officeBrandCatalogStub struct {
	interfaces.ResourceCatalog
	resources map[string]*types.StoredResource
	physical  map[string]string
}

func (s *officeBrandCatalogStub) ResolvePath(_ context.Context, ref string) (string, *types.StoredResource, error) {
	resource, ok := s.resources[ref]
	if !ok {
		return "", nil, nil
	}
	return s.physical[ref], resource, nil
}

func newOfficeBrandHarness(t *testing.T) (*OfficeBrandService, *gorm.DB, *officeBrandFileStub, *officeBrandCatalogStub, *stubAuditService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.TenantMember{}))
	rootID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "风帆公司"}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 2, Name: "研发部", ParentID: &rootID}).Error)
	for _, member := range []*types.TenantMember{
		{UserID: "root-admin", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
		{UserID: "dept-admin", TenantID: 2, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
		{UserID: "employee", TenantID: 2, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	audit := &stubAuditService{}
	members := NewTenantMemberService(repository.NewTenantMemberRepository(db), audit, nil, nil)
	files := &officeBrandFileStub{data: map[string][]byte{}}
	catalog := &officeBrandCatalogStub{resources: map[string]*types.StoredResource{}, physical: map[string]string{}}
	svc := NewOfficeBrandServiceForContainer(repository.NewTenantRepository(db), members, files, catalog, audit)
	return svc, db, files, catalog, audit
}

func officeBrandContext(tenantID uint64, userID string, role types.TenantRole) context.Context {
	return types.WithCaller(context.Background(), types.Caller{TenantID: tenantID, UserID: userID, Role: role})
}

func officeBrandTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func officeBrandTestJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	return buf.Bytes()
}

func officeBrandTestWebP(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
	require.NoError(t, err)
	_, _, err = image.DecodeConfig(bytes.NewReader(data))
	require.NoError(t, err)
	return data
}

func TestOfficeBrandRBACAndRequestScopedLogoURL(t *testing.T) {
	svc, _, files, catalog, audit := newOfficeBrandHarness(t)
	notifier := &orgOfficeNotifierStub{}
	svc.SetOrgChangeNotifier(notifier)

	adminCtx := officeBrandContext(1, "root-admin", types.TenantRoleOwner)
	name, slogan, accent, theme := "风帆企业", "让知识流动起来", "#12AbEf", "warm_wood"
	brand, err := svc.UpdateBrand(adminCtx, 1, types.OfficeBrandUpdate{
		Name: &name, Slogan: &slogan, AccentColor: &accent, ThemePreset: &theme,
	})
	require.NoError(t, err)
	assert.Equal(t, name, brand.Name)
	assert.Equal(t, slogan, brand.Slogan)
	assert.Equal(t, accent, brand.AccentColor)
	assert.Equal(t, theme, brand.ThemePreset)
	require.NotEmpty(t, audit.entries)
	assert.Equal(t, types.AuditActionOfficeBrandUpdated, audit.entries[len(audit.entries)-1].Action)
	assert.Equal(t, []string{"office.brand_updated"}, notifier.calls)

	_, err = svc.UploadLogo(adminCtx, 1, "logo.png", officeBrandTestPNG(t))
	require.NoError(t, err)
	ref := types.ResourceScheme + strings.Repeat("a", types.ResourceHandleLength)
	catalog.resources[ref] = &types.StoredResource{TenantID: 1, State: types.ResourceStateActive, MimeType: "image/png"}
	catalog.physical[ref] = ref

	employeeCtx := officeBrandContext(2, "employee", types.TenantRoleContributor)
	brand, err = svc.GetBrand(employeeCtx, 2)
	require.NoError(t, err)
	assert.Equal(t, "/api/v1/tenants/2/office/brand/logo/"+strings.Repeat("a", types.ResourceHandleLength), brand.LogoURL)
	assert.Equal(t, []string{"company-logo.png"}, files.saved)

	_, err = svc.UpdateBrand(officeBrandContext(2, "dept-admin", types.TenantRoleAdmin), 2, types.OfficeBrandUpdate{Slogan: &slogan})
	requireForbidden(t, err)
	_, err = svc.UploadLogo(employeeCtx, 2, "logo.png", officeBrandTestPNG(t))
	requireForbidden(t, err)
}

func TestOfficeBrandValidation(t *testing.T) {
	svc, _, _, _, _ := newOfficeBrandHarness(t)
	ctx := officeBrandContext(1, "root-admin", types.TenantRoleOwner)
	longSlogan := strings.Repeat("字", 49)
	badColor := "red"
	badTheme := "neon"
	emptyName := " "
	for _, req := range []types.OfficeBrandUpdate{
		{Slogan: &longSlogan},
		{AccentColor: &badColor},
		{ThemePreset: &badTheme},
		{Name: &emptyName},
	} {
		_, err := svc.UpdateBrand(ctx, 1, req)
		require.Error(t, err)
		var appErr *apperrors.AppError
		require.ErrorAs(t, err, &appErr)
		assert.Equal(t, 400, appErr.HTTPCode)
	}
}

func TestOfficeBrandUploadAcceptsOnlyRealPNGJPEGWebP(t *testing.T) {
	for _, tc := range []struct {
		name, filename, canonical string
		data                      []byte
	}{
		{name: "png", filename: "logo.png", canonical: "company-logo.png", data: officeBrandTestPNG(t)},
		{name: "jpeg", filename: "logo.jpg", canonical: "company-logo.jpg", data: officeBrandTestJPEG(t)},
		{name: "webp", filename: "logo.webp", canonical: "company-logo.webp", data: officeBrandTestWebP(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, files, _, _ := newOfficeBrandHarness(t)
			ctx := officeBrandContext(1, "root-admin", types.TenantRoleOwner)
			_, err := svc.UploadLogo(ctx, 1, tc.filename, tc.data)
			require.NoError(t, err)
			assert.Equal(t, []string{tc.canonical}, files.saved)
		})
	}
}

func TestOfficeBrandUploadRejectsSVGHTMLScriptsSpoofAndOversize(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	html := []byte(`<!doctype html><html><script>alert(1)</script></html>`)
	script := []byte(`#!/bin/sh\nrm -rf /`)
	for _, tc := range []struct {
		name, filename string
		data           []byte
		tooLarge       bool
	}{
		{name: "svg", filename: "logo.svg", data: svg},
		{name: "html", filename: "logo.png", data: html},
		{name: "script", filename: "logo.png", data: script},
		{name: "spoof_extension", filename: "logo.svg", data: officeBrandTestPNG(t)},
		{name: "spoof_mismatch", filename: "logo.jpg", data: officeBrandTestPNG(t)},
		{name: "oversize", filename: "logo.png", data: make([]byte, officeLogoMaxBytes+1), tooLarge: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, files, _, _ := newOfficeBrandHarness(t)
			ctx := officeBrandContext(1, "root-admin", types.TenantRoleOwner)
			_, err := svc.UploadLogo(ctx, 1, tc.filename, tc.data)
			require.Error(t, err)
			if tc.tooLarge {
				assert.ErrorIs(t, err, ErrOfficeLogoTooLarge)
			}
			assert.Empty(t, files.saved)
		})
	}
}

func TestOfficeBrandLogoReadRejectsCrossTenantInactiveAndWrongMIME(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*types.StoredResource)
	}{
		{name: "cross_tenant", mutate: func(r *types.StoredResource) { r.TenantID = 2 }},
		{name: "inactive", mutate: func(r *types.StoredResource) { r.State = types.ResourceStateDeleted }},
		{name: "wrong_mime", mutate: func(r *types.StoredResource) { r.MimeType = "text/html" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _, catalog, _ := newOfficeBrandHarness(t)
			ctx := officeBrandContext(1, "root-admin", types.TenantRoleOwner)
			_, err := svc.UploadLogo(ctx, 1, "logo.png", officeBrandTestPNG(t))
			require.NoError(t, err)
			ref := types.ResourceScheme + strings.Repeat("a", types.ResourceHandleLength)
			resource := &types.StoredResource{TenantID: 1, State: types.ResourceStateActive, MimeType: "image/png"}
			tc.mutate(resource)
			catalog.resources[ref] = resource
			catalog.physical[ref] = ref
			_, _, err = svc.OpenLogo(ctx, 1, strings.Repeat("a", types.ResourceHandleLength))
			require.Error(t, err)
			var appErr *apperrors.AppError
			require.ErrorAs(t, err, &appErr)
			assert.Equal(t, 404, appErr.HTTPCode)
		})
	}
}

func TestDepartmentOfficeUpdateClearsBrandLogoFile(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	cfg := &types.TenantOfficeConfig{
		ZoneColor: "#112233", FloorNo: 1, BrandLogoFile: types.ResourceScheme + strings.Repeat("a", types.ResourceHandleLength),
	}
	_, err := svc.UpdateDepartment(context.Background(), orgAdminCaller(), 2, types.DepartmentOfficeUpdate{OfficeConfig: cfg})
	require.NoError(t, err)
	var persisted types.Tenant
	require.NoError(t, db.First(&persisted, 2).Error)
	require.NotNil(t, persisted.OfficeConfig)
	assert.Empty(t, persisted.OfficeConfig.BrandLogoFile)
}
