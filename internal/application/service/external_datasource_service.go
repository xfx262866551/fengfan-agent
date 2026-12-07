package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
)

// 外部数据源服务（阶段3 任务34/35/A21）。
//
// 职责边界：密码只在 Create/Update/Test 三个入口以明文入参出现，
// 立刻加密存储；其它任何路径都拿不到明文。对外只返回 View（无密码字段）。

// ErrExternalDSNotFound 数据源不存在（或不属于本租户）。
var ErrExternalDSNotFound = errors.New("external datasource: not found")

// ErrExternalDSInvalid 入参不合法。
var ErrExternalDSInvalid = errors.New("external datasource: invalid input")

// ErrExternalDSNotReadOnly 只读校验未通过，拒绝启用。
var ErrExternalDSNotReadOnly = errors.New("external datasource: credential is not read-only")

// CreateExternalDataSourceInput 创建入参。Password 是明文，仅在此处出现。
type CreateExternalDataSourceInput struct {
	Name     string
	Driver   string
	Host     string
	Port     int
	Database string
	Username string
	Password string
	TLSMode  string
}

// ExternalDataSourceService 管理外部数据源的生命周期。
type ExternalDataSourceService interface {
	Create(ctx context.Context, tenantID uint64, in CreateExternalDataSourceInput) (*types.ExternalDataSource, error)
	Get(ctx context.Context, tenantID uint64, id string) (*types.ExternalDataSource, error)
	List(ctx context.Context, tenantID uint64) ([]*types.ExternalDataSource, error)
	Update(ctx context.Context, tenantID uint64, id string, in CreateExternalDataSourceInput) (*types.ExternalDataSource, error)
	Delete(ctx context.Context, tenantID uint64, id string) error
	// Test 连接 + 只读校验；通过则记录 last_test_ok 且允许启用。
	Test(ctx context.Context, tenantID uint64, id string) (*ReadOnlyCheckResult, error)
	// Enable/Disable 开关。Enable 要求此前测试通过。
	Enable(ctx context.Context, tenantID uint64, id string) error
	Disable(ctx context.Context, tenantID uint64, id string) error
	// ScanSchema 探测并落库（保留已有白名单配置）。
	ScanSchema(ctx context.Context, tenantID uint64, id string) (*types.ExternalDBSchema, error)
	// ListTables/ListColumns 供白名单管理页展示（含未启用的项）。
	ListTables(ctx context.Context, tenantID uint64, id string) ([]*types.ExternalDBTable, error)
	ListColumns(ctx context.Context, tenantID uint64, id string) ([]*types.ExternalDBColumn, error)
	// SetTableEnabled 勾选/取消一张表的可问状态。
	SetTableEnabled(ctx context.Context, tenantID uint64, id, tableName string, enabled bool) error
	// UpdateColumnMeta 设置列的业务名与敏感标记。
	UpdateColumnMeta(
		ctx context.Context, tenantID uint64, id, tableName, columnName string,
		businessName string, sensitive bool,
	) error
	// SeedDemoOADataCenter 一键装载风帆数据中台演练库（任务124）：幂等创建
	// 数据源（迁移 000160/000161 供给 oa_center 角色与表）→ 只读认证 →
	// 启用 → Schema 扫描 → 语义层白名单。仅公司根租户可调。
	SeedDemoOADataCenter(ctx context.Context, tenantID uint64) (*types.ExternalDataSource, error)
}

// NewExternalDataSourceService constructs the service.
// tenantService 用于把数据源收归公司根租户名下（任务114/A25）：nil 时回退
// 调用者租户（单租户/旧部署与既有单测的兼容行为）。
func NewExternalDataSourceService(
	repo repository.ExternalDataSourceRepository,
	schemaRepo repository.ExternalDBSchemaRepository,
	audit interfaces.AuditLogService,
	tenantService interfaces.TenantService,
) ExternalDataSourceService {
	return &externalDataSourceService{
		repo: repo, schemaRepo: schemaRepo, audit: audit,
		tenantService: tenantService,
		connector:     NewExternalDBConnector(),
		verifier:      NewExternalDBReadOnlyVerifier(),
		scanner:       NewExternalDBSchemaScanner(),
	}
}

type externalDataSourceService struct {
	repo          repository.ExternalDataSourceRepository
	schemaRepo    repository.ExternalDBSchemaRepository
	audit         interfaces.AuditLogService
	tenantService interfaces.TenantService
	members       CompanyRootMemberLookup
	connector     ExternalDBConnector
	verifier      ExternalDBReadOnlyVerifier
	scanner       ExternalDBSchemaScanner
}

// WithExternalDataSourceMemberLookup attaches an explicit root-membership
// lookup (used by unit tests without full OrgStructureService assembly).
func WithExternalDataSourceMemberLookup(svc ExternalDataSourceService, members CompanyRootMemberLookup) {
	if impl, ok := svc.(*externalDataSourceService); ok && impl != nil {
		impl.members = members
	}
}

func (s *externalDataSourceService) resolveMemberLookup() CompanyRootMemberLookup {
	if s.members != nil {
		return s.members
	}
	return LookupCompanyRootMemberReader(s.tenantService)
}

// companyScopeTenantID 返回数据源的归属租户（任务114/A25）：外部数据源是
// 公司级资产，统一挂在公司根租户名下。无根租户（单租户/旧部署）回退
// current——与 modelService.modelScopeTenantID 完全同构。
func (s *externalDataSourceService) companyScopeTenantID(
	ctx context.Context, tenantID uint64,
) uint64 {
	if s.tenantService != nil {
		if root, err := s.tenantService.GetCompanyRootTenant(ctx); err == nil && root != nil {
			return root.ID
		}
	}
	return tenantID
}

// requireCompanyWrite 保证外部数据源的写与管理路径只能从公司根租户发起
// （任务114/A25，与 modelService.requireCompanyModelWrite 同构）。部门
// 子租户的 Admin 返回 403 而不是悄悄写出一行本部门可见的数据源——
// 部门私有外部库正是被绕过审计的入口。返回数据源应归属的租户 ID。
func (s *externalDataSourceService) requireCompanyWrite(
	ctx context.Context, tenantID uint64,
) (uint64, error) {
	current := tenantID
	if current == 0 && !types.IsSystemAdminFromContext(ctx) {
		current = types.MustTenantIDFromContext(ctx)
	} else if current == 0 {
		current, _ = types.TenantIDFromContext(ctx)
	}
	if s.tenantService == nil {
		return current, nil
	}
	root, err := s.tenantService.GetCompanyRootTenant(ctx)
	if err != nil {
		return 0, err
	}
	if root == nil {
		return current, nil
	}
	if current == root.ID || types.IsSystemAdminFromContext(ctx) {
		return root.ID, nil
	}
	if ok, err := hasActiveCompanyRootAdminMembership(ctx, s.resolveMemberLookup(), contextActorUserID(ctx), root.ID); err != nil {
		return 0, err
	} else if ok {
		return root.ID, nil
	}
	return 0, apperrors.NewForbiddenError("仅公司管理员可配置外部数据源")
}

// validateInput 检查必填与格式。
func validateInput(in CreateExternalDataSourceInput) error {
	if strings.TrimSpace(in.Name) == "" {
		return fmt.Errorf("%w: name is required", ErrExternalDSInvalid)
	}
	driver := types.ExternalDBDriver(strings.ToLower(strings.TrimSpace(in.Driver)))
	if !driver.Valid() {
		return fmt.Errorf("%w: unsupported driver %q", ErrExternalDSInvalid, in.Driver)
	}
	if strings.TrimSpace(in.Host) == "" {
		return fmt.Errorf("%w: host is required", ErrExternalDSInvalid)
	}
	if in.Port <= 0 || in.Port > 65535 {
		return fmt.Errorf("%w: port out of range", ErrExternalDSInvalid)
	}
	if strings.TrimSpace(in.Database) == "" {
		return fmt.Errorf("%w: database is required", ErrExternalDSInvalid)
	}
	if strings.TrimSpace(in.Username) == "" {
		return fmt.Errorf("%w: username is required", ErrExternalDSInvalid)
	}
	return nil
}

func (s *externalDataSourceService) Create(
	ctx context.Context, tenantID uint64, in CreateExternalDataSourceInput,
) (*types.ExternalDataSource, error) {
	if tenantID == 0 {
		return nil, fmt.Errorf("%w: tenant is required", ErrExternalDSInvalid)
	}
	// 任务114/A25：数据源统一归公司根租户名下；部门子租户写路径 403。
	scope, err := s.requireCompanyWrite(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	tenantID = scope
	if err := validateInput(in); err != nil {
		return nil, err
	}
	cipher, err := utils.EncryptStoredSecret(in.Password)
	if err != nil {
		// 密钥缺失/长度错时必须失败，不能退化成存明文。
		return nil, fmt.Errorf("external datasource: cannot encrypt password: %w", err)
	}
	ds := &types.ExternalDataSource{
		ID: uuid.NewString(), TenantID: tenantID,
		Name:   strings.TrimSpace(in.Name),
		Driver: types.ExternalDBDriver(strings.ToLower(strings.TrimSpace(in.Driver))),
		Host:   strings.TrimSpace(in.Host), Port: in.Port,
		Database:       strings.TrimSpace(in.Database),
		Username:       strings.TrimSpace(in.Username),
		PasswordCipher: cipher,
		TLSMode:        strings.TrimSpace(in.TLSMode),
		Enabled:        false, // 接入前必须先通过只读校验
	}
	if err := s.repo.Create(ctx, ds); err != nil {
		return nil, err
	}
	s.logAudit(ctx, tenantID, ds.ID, types.AuditActionExternalDBCreated, types.AuditOutcomeSuccess, map[string]any{
		"driver": string(ds.Driver), "host": ds.Host, "port": ds.Port, "database": ds.Database,
	})
	return ds, nil
}

func (s *externalDataSourceService) Get(
	ctx context.Context, tenantID uint64, id string,
) (*types.ExternalDataSource, error) {
	// 任务114/A25：数据源是公司级资产，读取也按公司 scope 解析。
	tenantID = s.companyScopeTenantID(ctx, tenantID)
	ds, err := s.repo.Get(ctx, tenantID, id)
	if err != nil {
		return nil, ErrExternalDSNotFound
	}
	return ds, nil
}

func (s *externalDataSourceService) List(
	ctx context.Context, tenantID uint64,
) ([]*types.ExternalDataSource, error) {
	// 任务114/A25：按公司 scope 列表。
	return s.repo.List(ctx, s.companyScopeTenantID(ctx, tenantID))
}

func (s *externalDataSourceService) Update(
	ctx context.Context, tenantID uint64, id string, in CreateExternalDataSourceInput,
) (*types.ExternalDataSource, error) {
	if err := validateInput(in); err != nil {
		return nil, err
	}
	// 任务114/A25：写路径只允许公司根租户。
	scope, err := s.requireCompanyWrite(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	tenantID = scope
	existing, err := s.repo.Get(ctx, tenantID, id)
	if err != nil {
		return nil, ErrExternalDSNotFound
	}
	oldDriver := existing.Driver
	oldHost := existing.Host
	oldPort := existing.Port
	oldDatabase := existing.Database
	oldUsername := existing.Username
	oldTLSMode := existing.TLSMode
	existing.Name = strings.TrimSpace(in.Name)
	newDriver := types.ExternalDBDriver(strings.ToLower(strings.TrimSpace(in.Driver)))
	newHost := strings.TrimSpace(in.Host)
	newDatabase := strings.TrimSpace(in.Database)
	newUsername := strings.TrimSpace(in.Username)
	newTLSMode := strings.TrimSpace(in.TLSMode)
	existing.Driver = newDriver
	existing.Host = newHost
	existing.Port = in.Port
	existing.Database = newDatabase
	existing.Username = newUsername
	existing.TLSMode = newTLSMode
	// 密码留空表示"不修改"：管理员改其它字段时不必重新输入密码。
	if in.Password != "" {
		cipher, err := utils.EncryptStoredSecret(in.Password)
		if err != nil {
			return nil, fmt.Errorf("external datasource: cannot encrypt password: %w", err)
		}
		existing.PasswordCipher = cipher
	}
	// 任务112/A21：连接目标（驱动/主机/端口/库/用户名/TLS）与密码的任何一项
	// 变化都必须让之前的只读校验结论失效。原先只在改密码时重置——管理员用
	// 空密码（"不改密码"）把 Host 改成另一个库，Enabled=true 与 LastTestOK=true
	// 原样保留，等于拿 A 库的只读认证冒充 B 库。
	connChanged := oldDriver != newDriver ||
		oldHost != newHost ||
		oldPort != in.Port ||
		oldDatabase != newDatabase ||
		oldUsername != newUsername ||
		oldTLSMode != newTLSMode ||
		in.Password != ""
	if connChanged {
		// 连接参数/凭据变了 → 之前的只读校验结论失效，必须重新测试。
		existing.Enabled = false
		existing.LastTestOK = nil
		existing.LastTestError = ""
	}
	if err := s.repo.Update(ctx, existing); err != nil {
		return nil, ErrExternalDSNotFound
	}
	s.logAudit(ctx, tenantID, id, types.AuditActionExternalDBUpdated, types.AuditOutcomeSuccess, map[string]any{
		"password_changed": in.Password != "", "enabled": existing.Enabled,
	})
	return existing, nil
}

func (s *externalDataSourceService) Delete(
	ctx context.Context, tenantID uint64, id string,
) error {
	// 任务114/A25：写路径只允许公司根租户。
	scope, err := s.requireCompanyWrite(ctx, tenantID)
	if err != nil {
		return err
	}
	tenantID = scope
	ok, err := s.repo.SoftDelete(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if !ok {
		return ErrExternalDSNotFound
	}
	s.logAudit(ctx, tenantID, id, types.AuditActionExternalDBDeleted, types.AuditOutcomeSuccess, nil)
	return nil
}

// Test 建连 + 只读校验，并把结果写回数据源。
func (s *externalDataSourceService) Test(
	ctx context.Context, tenantID uint64, id string,
) (*ReadOnlyCheckResult, error) {
	// 任务114/A25：写路径只允许公司根租户。
	scope, err := s.requireCompanyWrite(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	tenantID = scope
	ds, err := s.repo.Get(ctx, tenantID, id)
	if err != nil {
		return nil, ErrExternalDSNotFound
	}
	password, err := utils.DecryptStoredSecret(ds.PasswordCipher)
	if err != nil {
		return nil, fmt.Errorf("external datasource: cannot decrypt password: %w", err)
	}

	db, openErr := s.connector.Open(ctx, ds, password)
	now := time.Now()
	ds.LastTestAt = &now
	if openErr != nil {
		ds.LastTestOK = flagPtr(false)
		ds.LastTestError = openErr.Error()
		ds.Enabled = false
		_ = s.repo.Update(ctx, ds)
		s.logAudit(ctx, tenantID, id, types.AuditActionExternalDBTested, types.AuditOutcomeFailed, map[string]any{
			"error": clampErr(openErr.Error()),
		})
		return nil, openErr
	}
	defer db.Close()

	res, verifyErr := s.verifier.Verify(ctx, db, ds)
	if verifyErr != nil {
		ds.LastTestOK = flagPtr(false)
		ds.LastTestError = verifyErr.Error()
		ds.Enabled = false
		_ = s.repo.Update(ctx, ds)
		return nil, verifyErr
	}

	ok := res.ReadOnly
	ds.LastTestOK = &ok
	if ok {
		ds.LastTestError = ""
	} else {
		ds.LastTestError = res.Reason
		ds.Enabled = false // 可写账号一律不得启用
	}
	if err := s.repo.Update(ctx, ds); err != nil {
		return nil, err
	}
	outcome := types.AuditOutcomeSuccess
	if !ok {
		outcome = types.AuditOutcomeFailed
	}
	s.logAudit(ctx, tenantID, id, types.AuditActionExternalDBTested, outcome, map[string]any{
		"read_only": ok, "reason": res.Reason,
	})
	return res, nil
}

func (s *externalDataSourceService) Enable(
	ctx context.Context, tenantID uint64, id string,
) error {
	// 任务114/A25：写路径只允许公司根租户。
	scope, err := s.requireCompanyWrite(ctx, tenantID)
	if err != nil {
		return err
	}
	tenantID = scope
	ds, err := s.repo.Get(ctx, tenantID, id)
	if err != nil {
		return ErrExternalDSNotFound
	}
	// 只允许启用"上次只读校验通过"的数据源。这是 A21 的强制点：
	// 没有这层，管理员可以跳过校验直接开启一个可写账号。
	if ds.LastTestOK == nil || !*ds.LastTestOK {
		return fmt.Errorf("%w: run a connection test first and it must pass", ErrExternalDSInvalid)
	}
	ds.Enabled = true
	if err := s.repo.Update(ctx, ds); err != nil {
		return err
	}
	s.logAudit(ctx, tenantID, id, types.AuditActionExternalDBEnabled, types.AuditOutcomeSuccess, nil)
	return nil
}

func (s *externalDataSourceService) Disable(
	ctx context.Context, tenantID uint64, id string,
) error {
	scope, err := s.requireCompanyWrite(ctx, tenantID)
	if err != nil {
		return err
	}
	tenantID = scope
	ds, err := s.repo.Get(ctx, tenantID, id)
	if err != nil {
		return ErrExternalDSNotFound
	}
	ds.Enabled = false
	if err := s.repo.Update(ctx, ds); err != nil {
		return err
	}
	s.logAudit(ctx, tenantID, id, types.AuditActionExternalDBDisabled, types.AuditOutcomeSuccess, nil)
	return nil
}

func (s *externalDataSourceService) ScanSchema(
	ctx context.Context, tenantID uint64, id string,
) (*types.ExternalDBSchema, error) {
	// 任务114/A25：写路径只允许公司根租户。
	scope, err := s.requireCompanyWrite(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	tenantID = scope
	ds, err := s.repo.Get(ctx, tenantID, id)
	if err != nil {
		return nil, ErrExternalDSNotFound
	}
	password, err := utils.DecryptStoredSecret(ds.PasswordCipher)
	if err != nil {
		return nil, fmt.Errorf("external datasource: cannot decrypt password: %w", err)
	}
	db, err := s.connector.Open(ctx, ds, password)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	schema, err := s.scanner.Scan(ctx, db, ds)
	if err != nil {
		return nil, err
	}
	// 落库时保留管理员已配的 enabled/business_name/sensitive。
	if err := s.schemaRepo.ReplaceSchema(ctx, ds.ID, schema); err != nil {
		return nil, err
	}
	now := time.Now()
	ds.SchemaScannedAt = &now
	_ = s.repo.Update(ctx, ds)
	s.logAudit(ctx, tenantID, id, types.AuditActionExternalDBSchemaScanned, types.AuditOutcomeSuccess, map[string]any{
		"tables": len(schema.Tables), "columns": len(schema.Columns),
	})
	return schema, nil
}

// logAudit 记录数据源操作审计（best-effort）。
func (s *externalDataSourceService) logAudit(
	ctx context.Context, tenantID uint64, dsID string,
	action types.AuditAction, outcome types.AuditOutcome, details map[string]any,
) {
	if s.audit == nil {
		return
	}
	var payload []byte
	if details != nil {
		payload, _ = json.Marshal(details)
	}
	entry := &types.AuditLog{
		TenantID: tenantID, Action: action,
		ScopeType: "external_datasource", ScopeID: dsID,
		Outcome: outcome, Details: types.JSON(payload),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		logger.Warnf(ctx, "external datasource audit failed: action=%s err=%v", action, err)
	}
}

// clampErr 截断错误文本，避免把整段驱动输出写进审计。
func clampErr(s string) string {
	const max = 300
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}

// flagPtr 返回 v 的指针（last_test_ok 需要区分"未测过"与"测过失败"）。
func flagPtr(v bool) *bool { return &v }

// ListTables 返回某数据源探测到的表（含未启用的，管理页要展示全部）。
//
// 任务147 真机走查修复：数据源是公司级资产（任务114/A25），但这里原先用
// `s.repo.Get(tenantID, id)` 直接查调用者租户——部门管理员（如市场部）打开
// 管理页时列表能看到数据源（List 已按公司 scope），点进白名单却报
// "datasource not found"。改为走 s.Get，与 List 同口径解析公司根租户。
func (s *externalDataSourceService) ListTables(
	ctx context.Context, tenantID uint64, id string,
) ([]*types.ExternalDBTable, error) {
	ds, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	return s.schemaRepo.ListTables(ctx, ds.TenantID, ds.ID)
}

// ListColumns 返回某数据源探测到的列。与 ListTables 同口径（见上）。
func (s *externalDataSourceService) ListColumns(
	ctx context.Context, tenantID uint64, id string,
) ([]*types.ExternalDBColumn, error) {
	ds, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	return s.schemaRepo.ListColumns(ctx, ds.TenantID, ds.ID)
}

// SetTableEnabled 勾选/取消一张表。
//
// 只改白名单，不影响数据源本身的启用状态——两者是独立的开关：
// 数据源启用表示"允许查询这个库"，表启用表示"允许问这张表"。
func (s *externalDataSourceService) SetTableEnabled(
	ctx context.Context, tenantID uint64, id, tableName string, enabled bool,
) error {
	// 任务114/A25：白名单配置只允许公司根租户。
	scope, err := s.requireCompanyWrite(ctx, tenantID)
	if err != nil {
		return err
	}
	tenantID = scope
	if _, err := s.repo.Get(ctx, tenantID, id); err != nil {
		return ErrExternalDSNotFound
	}
	ok, err := s.schemaRepo.SetTableEnabled(ctx, tenantID, id, tableName, enabled)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: table %q not found; run a schema scan first",
			ErrExternalDSInvalid, tableName)
	}
	s.logAudit(ctx, tenantID, id, types.AuditActionExternalDBSchemaScanned,
		types.AuditOutcomeSuccess, map[string]any{
			"table": tableName, "enabled": enabled, "change": "whitelist",
		})
	return nil
}

// UpdateColumnMeta 设置列的业务名与敏感标记。
// 敏感标记是 A24 的判定输入：置 true 后该列既不出现在 prompt，
// 也不能出现在生成的 SQL 里（由 SQL 检查器拦截）。
func (s *externalDataSourceService) UpdateColumnMeta(
	ctx context.Context, tenantID uint64, id, tableName, columnName string,
	businessName string, sensitive bool,
) error {
	// 任务114/A25：敏感标记只允许公司根租户改。
	scope, err := s.requireCompanyWrite(ctx, tenantID)
	if err != nil {
		return err
	}
	tenantID = scope
	if _, err := s.repo.Get(ctx, tenantID, id); err != nil {
		return ErrExternalDSNotFound
	}
	ok, err := s.schemaRepo.UpdateColumnMeta(
		ctx, tenantID, id, tableName, columnName, strings.TrimSpace(businessName), sensitive)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: column %q.%q not found", ErrExternalDSInvalid, tableName, columnName)
	}
	s.logAudit(ctx, tenantID, id, types.AuditActionExternalDBSchemaScanned,
		types.AuditOutcomeSuccess, map[string]any{
			"table": tableName, "column": columnName,
			"sensitive": sensitive, "change": "column_meta",
		})
	return nil
}
