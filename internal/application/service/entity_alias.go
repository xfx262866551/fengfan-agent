package service

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"unicode"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

// 任务176/A87：企业实体别名归一词表服务（design D1）。
//
// 三条不变式：
//  1. 写权限完全复用既有层级写门 CheckWritableForKB，本服务不另造一套规则
//     （公司库仅公司管理员、部门库仅该部门管理员、个人库仅本人）。越权一律
//     403，且与「不存在」区分开——词表本身就公开可见，遮 404 没有意义。
//  2. 读取面只加载调用者 SearchTargets 交集内的词条（见 LoadExpansions），
//     这是「词表不会成为跨库侧信道」的关键：即使有人往库里写了一条指向他人
//     库的别名，检索也加载不到。
//  3. 每次增删改都写 audit_logs，便于回答「谁改了哪个实体别名」。
type EntityAliasWrite struct {
	ScopeType string
	// TenantID 是租户级作用域（company / department）的目标租户；
	// scope_type = kb 时忽略，由知识库自身归属决定。
	TenantID      uint64
	KBID          string
	CanonicalName string
	AliasName     string
	Enabled       *bool
}

// EntityAliasService 是别名服务的对外接口面。
type EntityAliasService struct {
	repo      repository.EntityAliasRepository
	kbRepo    kbAliasScopeResolver
	writeGate entityAliasWriteGate
	audit     entityAliasAuditSink
	// rootTenants 提供公司根租户判定（任务176/177 返工 P1-5）。
	// nil = 未装配，company 作用域一律 fail-closed（拒绝），避免部门管理员
	// 伪造 scope_type="company" 往公司词表里塞词。
	rootTenants entityAliasRootTenantGetter
}

// entityAliasRootTenantGetter 是根租户读取的窄接口（P1-5）。
//
// 只暴露一个方法：词表越权判定只需要知道「公司根租户是谁」，
// 不需要租户表的其余能力。*tenantRepository 直接满足它。
type entityAliasRootTenantGetter interface {
	GetCompanyRootTenant(ctx context.Context) (*types.Tenant, error)
}

// WithRootTenantGetter 装配根租户读取能力（P1-5）。
//
// 与 WithKBWriteGate 同一写法：由 WireEntityAliasExpansion 在拿到
// *knowledgeBaseService 后，从其 tenantRepo 一并装进来。
func (s *EntityAliasService) WithRootTenantGetter(getter entityAliasRootTenantGetter) {
	if s == nil {
		return
	}
	s.rootTenants = getter
}

// kbAliasScopeResolver 只需按 ID 取库（含租户与层级），与 knowledgeBaseService
// 的宽接口解耦，便于测试注入。
type kbAliasScopeResolver interface {
	GetKnowledgeBaseByIDForCaller(ctx context.Context, id string) (*types.KnowledgeBase, error)
}

// EntityAliasKBWriteChecker 是知识库侧面向容器的「层级写门」窄接口
// （任务176/A87 / 任务174 契约）。
//
// 为什么不复用匿名断言：匿名接口要求方法签名逐字全等，签名漂移时 ok 静默为
// false 且运行期零报错——任务 172/173 正是踩过这个坑。这里用命名接口 +
// NewEntityAliasServiceForContainer 多返回值构造器，签名不匹配直接编译失败。
//
// 本任务只用到 CheckWritableForKB 与 GetKnowledgeBaseByID 两个方法，故单独
// 声明，而不是要求装配方满足 interfaces.KnowledgeBaseService 全量方法集。
type EntityAliasKBWriteChecker interface {
	CheckWritableForKB(ctx context.Context, kbID string, kbTenantID uint64) (bool, error)
	GetKnowledgeBaseByIDForCaller(ctx context.Context, id string) (*types.KnowledgeBase, error)
}

// EntityAliasKBAdapter 把 interfaces.KnowledgeBaseService 适配成词表面板需要的
// 窄接口（任务176/A87）。
//
// 为什么不直接在容器里断言：CheckWritableForKB 不在 interfaces.KnowledgeBaseService
// 上（它只被 HTTP 中间件与服务层写路径以具体类型调用），所以匿名/直接断言都拿不到。
// 这里显式接一个具体实现指针，方法集不匹配时编译期即报错。
type EntityAliasKBAdapter struct {
	svc interfaces.KnowledgeBaseService
	// writeChecker 是层级写门的实际持有者（*knowledgeBaseService）。
	writeChecker EntityAliasKBWriteGateSource
}

// NewEntityAliasKBAdapter 构造适配器。writeChecker 必须由装配方传入具体实现，
// 传 nil 时写门判定一律 fail-closed（返回 false）。
func NewEntityAliasKBAdapter(
	svc interfaces.KnowledgeBaseService, writeChecker EntityAliasKBWriteGateSource,
) *EntityAliasKBAdapter {
	return &EntityAliasKBAdapter{svc: svc, writeChecker: writeChecker}
}

// GetKnowledgeBaseByIDForCaller 透传读门版本的知识库查询。
func (a *EntityAliasKBAdapter) GetKnowledgeBaseByIDForCaller(
	ctx context.Context, id string,
) (*types.KnowledgeBase, error) {
	return a.svc.GetKnowledgeBaseByIDForCaller(ctx, id)
}

// CheckWritableForKB 透传层级写门。
func (a *EntityAliasKBAdapter) CheckWritableForKB(
	ctx context.Context, kbID string, kbTenantID uint64,
) (bool, error) {
	if a == nil || a.writeChecker == nil {
		return false, nil
	}
	return a.writeChecker.CheckWritableForKB(ctx, kbID, kbTenantID)
}

// EntityAliasKBWriteGateSource 是容器侧提供「层级写门实体」的窄接口。
// *knowledgeBaseService 直接满足它（CheckWritableForKB 是它的方法）。
type EntityAliasKBWriteGateSource interface {
	CheckWritableForKB(ctx context.Context, kbID string, kbTenantID uint64) (bool, error)
}

// NewEntityAliasKBAdapterForContainer 用「写门实体」+ 主接口构造适配器。
func NewEntityAliasKBAdapterForContainer(
	svc interfaces.KnowledgeBaseService, gate EntityAliasKBWriteGateSource,
) *EntityAliasKBAdapter {
	return &EntityAliasKBAdapter{svc: svc, writeChecker: gate}
}

// WithKBWriteGate 装配层级写门。
//
// 之所以做成 setter：CheckWritableForKB 只存在于 *knowledgeBaseService 上，
// 不在 interfaces.KnowledgeBaseService 里，容器无法把它作为独立 Provider 解析。
// 由 WireEntityAliasExpansion 在同一个 Invoke 内把写门与检索扩容器一起装好。
func (s *EntityAliasService) WithKBWriteGate(gate EntityAliasKBWriteGateSource) {
	if s == nil {
		return
	}
	s.writeGate = gate
}

// NewEntityAliasService 用具体依赖构造服务（容器用）。
//
// 参数刻意是**具体类型**而不是两个未导出窄接口：容器按函数签名解析依赖，
// 未导出接口没有可匹配的 Provider，启动时会直接 panic（本任务实测踩到）。
// 装配期再适配成检索链路需要的窄接口（见 container.go 的 Provide 工厂）。
func NewEntityAliasService(
	repo repository.EntityAliasRepository,
	kbReader interfaces.KnowledgeBaseService,
	audit interfaces.AuditLogService,
) *EntityAliasService {
	var sink entityAliasAuditSink
	if audit != nil {
		sink = audit
	}
	svc := &EntityAliasService{repo: repo, kbRepo: kbReader, audit: sink}
	// 写门先按「读门同一实现」兜底；WireEntityAliasExpansion 会在拿到具体
	// *knowledgeBaseService 后把它换成真正的层级写门。兜底实现只做读门
	// 查询，CheckWritableForKB 返回 false（fail-closed），不会误放行。
	if gate, ok := kbReader.(EntityAliasKBWriteGateSource); ok {
		svc.writeGate = gate
	}
	return svc
}

// NewEntityAliasServiceForContainer 同时暴露主服务与别名扩展窄接口，
// 供容器在一次 Provide 里拿到两个类型（任务174 单例同指针契约）。
func NewEntityAliasServiceForContainer(
	repo repository.EntityAliasRepository,
	kbReader interfaces.KnowledgeBaseService,
	audit interfaces.AuditLogService,
) (*EntityAliasService, EntityAliasExpansionSource) {
	svc := NewEntityAliasService(repo, kbReader, audit)
	return svc, svc
}

// entityAliasWriteGate 是 A32 层级写门的窄接口（CheckWritableForKB）。
// 用窄接口而不是 *knowledgeBaseService：容器装配与测试都只需要这一个方法。
type entityAliasWriteGate interface {
	CheckWritableForKB(ctx context.Context, kbID string, kbTenantID uint64) (bool, error)
}

type entityAliasAuditSink interface {
	Log(ctx context.Context, entry *types.AuditLog) error
}

// ListAliases 返回某个管理面看到的词表（enabled 与否都返回）。
//
// scopeType=company 时 scopeTenant 为公司根租户；=department 时为部门租户；
// =kb 时额外要求 kbID。
//
// 任务176/177 返工（P1-4 + P2-1）：三档**都做读权限校验**，但 kb 档只看读门，
// 不看写门。原实现用 authorizeKBScope（写门）导致公司库只读成员一打开面板就
// 403；而 department/company 档此前零校验，普通员工改个 scope_tenant_id 就能
// 读任意他部门词表。写操作（Create/Update/SetEnabled/Delete）仍死守写门不变。
func (s *EntityAliasService) ListAliases(
	ctx context.Context, scopeType string, scopeTenant uint64, kbID string,
) ([]*types.EntityAlias, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("entity alias service is not configured")
	}
	if !types.IsValidEntityAliasScope(scopeType) {
		return nil, types.ErrEntityAliasInvalid
	}
	if scopeType == types.EntityAliasScopeKB {
		// 库级词表：只要**能读这个库**就能只读浏览词表（读门，不是写门）。
		readable, err := s.readableKBScope(ctx, kbID)
		if err != nil {
			return nil, err
		}
		// 租户必须以库本身为准：调用者所在租户可能是部门租户，而库可能属于
		// 公司根租户（公司库/借调库）。用前端传来的 scopeTenant 会查不到行。
		scopeTenant = readable.TenantID
		return s.repo.ListByScope(ctx, scopeTenant, scopeType, kbID)
	}
	if scopeTenant == 0 {
		return nil, types.ErrEntityAliasInvalid
	}
	if err := s.authorizeReadTenantScope(ctx, scopeType, scopeTenant); err != nil {
		return nil, err
	}
	return s.repo.ListByScope(ctx, scopeTenant, scopeType, kbID)
}

// CreateAlias 新增一条别名。写权限按作用域校验后落库并写审计。
func (s *EntityAliasService) CreateAlias(
	ctx context.Context, in EntityAliasWrite,
) (*types.EntityAlias, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("entity alias service is not configured")
	}
	tenantID, kbID, canonical, alias, enabled, err := s.prepareWrite(ctx, in)
	if err != nil {
		return nil, err
	}

	// 同一作用域内别名唯一：已绑定其他标准实体则 409，避免同名简称指向两个实体。
	if existing, fErr := s.repo.FindByAlias(ctx, tenantID, kbID, alias); fErr != nil {
		return nil, fErr
	} else if existing != nil {
		return nil, types.ErrEntityAliasConflict
	}

	row := &types.EntityAlias{
		ID:            uuid.NewString(),
		TenantID:      tenantID,
		KBID:          kbID,
		ScopeType:     in.ScopeType,
		CanonicalName: canonical,
		AliasName:     alias,
		Enabled:       enabled,
		CreatedBy:     types.CallerFromContext(ctx).UserID,
	}
	if err := s.repo.Create(ctx, row); err != nil {
		return nil, err
	}
	s.emitAudit(ctx, "entityalias.created", tenantID, kbID, row, nil)
	return row, nil
}

// UpdateAlias 改写一条别名的标准名/别名/启停。
func (s *EntityAliasService) UpdateAlias(
	ctx context.Context, id string, in EntityAliasWrite,
) (*types.EntityAlias, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("entity alias service is not configured")
	}
	tenantID, kbID, canonical, alias, enabled, err := s.prepareWrite(ctx, in)
	if err != nil {
		return nil, err
	}
	existing, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, types.ErrEntityAliasNotFound
	}
	// 任务176/177 返工（P1-3）：目标行必须**真的属于**这次校验过的
	// (scope_type, kb_id)。否则同租户员工可以借自己个人库的 kb_id 过写门，
	// 再去改部门公共库或同事个人库的词条（复核者 :18081 实测 200）。
	if err := assertAliasScope(existing, in.ScopeType, kbID); err != nil {
		return nil, err
	}
	// 改名时同样要做作用域唯一校验（排除自身）。
	if dup, fErr := s.repo.FindByAlias(ctx, tenantID, kbID, alias); fErr != nil {
		return nil, fErr
	} else if dup != nil && dup.ID != existing.ID {
		return nil, types.ErrEntityAliasConflict
	}

	before := map[string]interface{}{
		"canonical_name": existing.CanonicalName,
		"alias_name":     existing.AliasName,
		"enabled":        existing.Enabled,
	}
	existing.CanonicalName = canonical
	existing.AliasName = alias
	existing.Enabled = enabled
	if err := s.repo.Update(ctx, existing); err != nil {
		return nil, err
	}
	s.emitAudit(ctx, "entityalias.updated", tenantID, kbID, existing, before)
	return existing, nil
}

// SetEnabled 只切换参与检索的开关，不动文本。
func (s *EntityAliasService) SetEnabled(
	ctx context.Context, scopeType string, scopeTenant uint64, kbID, id string, enabled bool,
) (*types.EntityAlias, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("entity alias service is not configured")
	}
	if !types.IsValidEntityAliasScope(scopeType) || scopeTenant == 0 {
		return nil, types.ErrEntityAliasInvalid
	}
	if scopeType == types.EntityAliasScopeKB {
		kb, authErr := s.authorizeKBScope(ctx, kbID)
		if authErr != nil {
			return nil, authErr
		}
		scopeTenant = kb.TenantID
	} else if err := s.authorizeTenantScope(ctx, scopeType, scopeTenant); err != nil {
		return nil, err
	}
	row, err := s.repo.GetByID(ctx, scopeTenant, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, types.ErrEntityAliasNotFound
	}
	// P1-3：作用域必须与本次校验过的目标一致（见 UpdateAlias 的说明）。
	if err := assertAliasScope(row, scopeType, kbID); err != nil {
		return nil, err
	}
	if err := s.repo.SetEnabled(ctx, scopeTenant, scopeType, kbID, id, enabled); err != nil {
		return nil, err
	}
	row.Enabled = enabled
	s.emitAudit(ctx, "entityalias.enabled_changed", scopeTenant, kbID, row, nil)
	return row, nil
}

// DeleteAlias 软删一条别名。
func (s *EntityAliasService) DeleteAlias(
	ctx context.Context, scopeType string, scopeTenant uint64, kbID, id string,
) error {
	if s == nil || s.repo == nil {
		return werrors.NewServiceUnavailableError("entity alias service is not configured")
	}
	if !types.IsValidEntityAliasScope(scopeType) || scopeTenant == 0 {
		return types.ErrEntityAliasInvalid
	}
	if scopeType == types.EntityAliasScopeKB {
		kb, authErr := s.authorizeKBScope(ctx, kbID)
		if authErr != nil {
			return authErr
		}
		scopeTenant = kb.TenantID
	} else if err := s.authorizeTenantScope(ctx, scopeType, scopeTenant); err != nil {
		return err
	}
	row, err := s.repo.GetByID(ctx, scopeTenant, id)
	if err != nil {
		return err
	}
	if row == nil {
		return types.ErrEntityAliasNotFound
	}
	// P1-3：作用域必须与本次校验过的目标一致（见 UpdateAlias 的说明）。
	if err := assertAliasScope(row, scopeType, kbID); err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, scopeTenant, scopeType, kbID, id); err != nil {
		return err
	}
	s.emitAudit(ctx, "entityalias.deleted", scopeTenant, kbID, row, nil)
	return nil
}

// assertAliasScope 校验目标行的归属与本次请求校验过的 (scope_type, kb_id) 一致。
//
// 任务176/177 返工（P1-3）的核心：写权限判定只看「调用者能不能写这个 kb_id」，
// 而目标行是按 (id, tenant_id) 取的——两者一脱钩就出现跨库 IDOR。这里把
// 「校验的库」与「要改的行的库」钉死在一起；租户级作用域（company/department）
// 的 kb_id 恒为空串，因此 expectedKBID 为空时也要求行本身 kb_id 为空。
//
// 返回 ErrEntityAliasNotFound 而不是 Forbidden：行确实不在这个作用域里，
// 与「换了个 kb_id 就查不到」的语义一致，也避免泄露出别的库有这条词条。
func assertAliasScope(row *types.EntityAlias, scopeType, expectedKBID string) error {
	if row == nil {
		return types.ErrEntityAliasNotFound
	}
	if row.ScopeType != scopeType {
		return types.ErrEntityAliasNotFound
	}
	if row.KBID != expectedKBID {
		return types.ErrEntityAliasNotFound
	}
	return nil
}

// prepareWrite 校验并归一化写入载荷，同时完成作用域写权限判定。
func (s *EntityAliasService) prepareWrite(
	ctx context.Context, in EntityAliasWrite,
) (tenantID uint64, kbID, canonical, alias string, enabled bool, err error) {
	if !types.IsValidEntityAliasScope(in.ScopeType) {
		return 0, "", "", "", false, types.ErrEntityAliasInvalid
	}
	canonical, cErr := types.ValidateEntityAliasName(in.CanonicalName)
	if cErr != nil {
		return 0, "", "", "", false, types.ErrEntityAliasInvalid
	}
	alias, aErr := types.ValidateEntityAliasName(in.AliasName)
	if aErr != nil {
		return 0, "", "", "", false, types.ErrEntityAliasInvalid
	}
	enabled = true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	switch in.ScopeType {
	case types.EntityAliasScopeKB:
		kb, authErr := s.authorizeKBScope(ctx, in.KBID)
		if authErr != nil {
			return 0, "", "", "", false, authErr
		}
		return kb.TenantID, kb.ID, canonical, alias, enabled, nil
	case types.EntityAliasScopeDepartment:
		// 部门词表落在部门租户上；写权限要求调用者是该部门管理员。
		if err := s.authorizeTenantScope(ctx, in.ScopeType, in.TenantID); err != nil {
			return 0, "", "", "", false, err
		}
		return in.TenantID, "", canonical, alias, enabled, nil
	default: // company
		if err := s.authorizeTenantScope(ctx, in.ScopeType, in.TenantID); err != nil {
			return 0, "", "", "", false, err
		}
		return in.TenantID, "", canonical, alias, enabled, nil
	}
}

// authorizeKBScope 复用 A32 层级写门判定调用者能否改这个库的词表。
// 返回库本身（含 TenantID），供上层填 scope 租户。
func (s *EntityAliasService) authorizeKBScope(
	ctx context.Context, kbID string,
) (*types.KnowledgeBase, error) {
	if kbID == "" {
		return nil, types.ErrEntityAliasInvalid
	}
	if s.kbRepo == nil {
		return nil, werrors.NewServiceUnavailableError("knowledge base lookup is not configured")
	}
	kb, err := s.kbRepo.GetKnowledgeBaseByIDForCaller(ctx, kbID)
	if err != nil {
		return nil, err
	}
	if kb == nil {
		return nil, werrors.NewNotFoundError("knowledge base not found")
	}
	if s.writeGate == nil {
		// 未装配写门时 fail-closed：宁可拒绝，也不静默放行跨库词表写入。
		return nil, types.ErrEntityAliasForbidden
	}
	allowed, gErr := s.writeGate.CheckWritableForKB(ctx, kb.ID, kb.TenantID)
	if gErr != nil {
		return nil, gErr
	}
	if !allowed {
		return nil, types.ErrEntityAliasForbidden
	}
	return kb, nil
}

// readableKBScope 判定调用者能否**读**这个库（任务176/177 返工 P1-4/P2-1）。
//
// 与 authorizeKBScope（写门）分开：只读成员要能浏览词表，否则前端一打开面板
// 就弹 403（P2-1）。读门用 GetKnowledgeBaseByIDForCaller，它内部走
// CheckReadableForKB 分层读门，跨部门/未授权个人库都会被拒。
func (s *EntityAliasService) readableKBScope(
	ctx context.Context, kbID string,
) (*types.KnowledgeBase, error) {
	if kbID == "" {
		return nil, types.ErrEntityAliasInvalid
	}
	if s.kbRepo == nil {
		return nil, werrors.NewServiceUnavailableError("knowledge base lookup is not configured")
	}
	kb, err := s.kbRepo.GetKnowledgeBaseByIDForCaller(ctx, kbID)
	if err != nil {
		// 读门拒绝时保持它自己的 403，不要改写成 404：前端要能区分两者。
		return nil, err
	}
	if kb == nil {
		return nil, werrors.NewNotFoundError("knowledge base not found")
	}
	return kb, nil
}

// authorizeReadTenantScope 判定调用者能否**读**某个租户级词表（P1-4）。
//
// 与写门 authorizeTenantScope 的区别：读不要求 Admin/Owner，但要求调用者确实
// 属于这个作用域——部门成员可读本部门词表，公司根租户管理员可读任意部门词表，
// 其余一律 403（原实现完全不判，普通员工改个 scope_tenant_id 就能读他部门）。
func (s *EntityAliasService) authorizeReadTenantScope(
	ctx context.Context, scopeType string, scopeTenant uint64,
) error {
	if scopeTenant == 0 {
		return types.ErrEntityAliasInvalid
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" {
		return werrors.NewUnauthorizedError("missing user context")
	}
	root := s.companyRootTenant(ctx)
	isRootAdmin := root != nil && caller.TenantID == root.ID &&
		(caller.Role == types.TenantRoleOwner || caller.Role == types.TenantRoleAdmin)

	switch scopeType {
	case types.EntityAliasScopeCompany:
		// 公司词表只对根租户生效；非根租户 ID 一律视为非法作用域。
		if root == nil || scopeTenant != root.ID {
			return types.ErrEntityAliasForbidden
		}
		// 本公司有效成员（根租户自身）或根租户管理员可读。
		if caller.TenantID == root.ID || isRootAdmin {
			return nil
		}
		// 部门成员也是本公司成员：租户层级上其 parent 指向根租户。
		if s.callerBelongsToCompany(ctx, caller.TenantID, root.ID) {
			return nil
		}
		return types.ErrEntityAliasForbidden
	default: // department
		if root != nil && scopeTenant == root.ID {
			// 根租户不是「部门」，把公司 ID 当部门查一律拒。
			return types.ErrEntityAliasForbidden
		}
		if caller.TenantID == scopeTenant || isRootAdmin {
			return nil
		}
		return types.ErrEntityAliasForbidden
	}
}

// companyRootTenant 读公司根租户（nil 安全；未装配或查询失败返回 nil）。
func (s *EntityAliasService) companyRootTenant(ctx context.Context) *types.Tenant {
	if s == nil || s.rootTenants == nil {
		return nil
	}
	root, err := s.rootTenants.GetCompanyRootTenant(ctx)
	if err != nil {
		logger.Warnf(ctx, "entity alias: company root tenant lookup failed: %v", err)
		return nil
	}
	return root
}

// callerBelongsToCompany 判断 callerTenant 是否为本公司成员租户。
//
// 部门是根租户的子租户（阶段1d D1：tenants.parent_id）。这里只做一层判定：
// 根租户自身、或其直接子租户。多层嵌套部门同样以顶层根为准，因此再向上
// 追一层即可覆盖当前组织模型。
func (s *EntityAliasService) callerBelongsToCompany(
	ctx context.Context, callerTenant, rootID uint64,
) bool {
	if callerTenant == 0 || rootID == 0 {
		return false
	}
	if callerTenant == rootID {
		return true
	}
	getter, ok := s.rootTenants.(entityAliasTenantParentGetter)
	if !ok {
		return false
	}
	tenant, err := getter.GetTenantByID(ctx, callerTenant)
	if err != nil || tenant == nil || tenant.ParentID == nil {
		return false
	}
	return *tenant.ParentID == rootID
}

// entityAliasTenantParentGetter 是「查单个租户看 parent_id」的可选能力。
// *tenantRepository 满足它；提供不了时 callerBelongsToCompany 退回严格判定
// （只有根租户自身算本公司成员），不会误放行。
type entityAliasTenantParentGetter interface {
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
}

// authorizeTenantScope 判定调用者能否改某个租户级的词表。
//
// 规则与层级写门同源但作用在租户上：
//   - company  作用域必须是公司根租户，且调用者是该根租户的 Owner/Admin；
//   - department 作用域必须是调用者本人所在、且其为 Admin/Owner 的部门租户。
//
// 之所以不直接调 CheckWritableForKB：它按库判定，而租户级词表没有对应库。
// 这里显式复用同一套角色口径（TenantRoleOwner / TenantRoleAdmin）+ 根租户判定。
//
// 任务176/177 返工（P1-5）：company 分支必须校验 scopeTenant 就是公司根租户。
// 原实现只比 caller.TenantID == scopeTenant，部门管理员传 (company, 11) 就能
// 往「公司词表」里写——复核者 :18081 实测 201。现在非根租户 ID 一律 403。
func (s *EntityAliasService) authorizeTenantScope(
	ctx context.Context, scopeType string, scopeTenant uint64,
) error {
	if scopeTenant == 0 {
		return types.ErrEntityAliasInvalid
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" {
		return werrors.NewUnauthorizedError("missing user context")
	}
	isAdmin := caller.Role == types.TenantRoleOwner || caller.Role == types.TenantRoleAdmin
	if !isAdmin {
		return types.ErrEntityAliasForbidden
	}
	switch scopeType {
	case types.EntityAliasScopeCompany:
		// P1-5：company 只能落在公司根租户上，且写者必须是根租户的管理员。
		root := s.companyRootTenant(ctx)
		if root == nil || scopeTenant != root.ID {
			return types.ErrEntityAliasForbidden
		}
		if caller.TenantID != root.ID {
			return types.ErrEntityAliasForbidden
		}
		return nil
	default: // department
		// 部门词表不能占用根租户 ID（那是公司作用域）。
		if root := s.companyRootTenant(ctx); root != nil && scopeTenant == root.ID {
			return types.ErrEntityAliasForbidden
		}
		if caller.TenantID != scopeTenant {
			return types.ErrEntityAliasForbidden
		}
		return nil
	}
}

// emitAudit 写一条词表变更审计。审计失败只记日志：变更本身已落库，不应因为
// 审计写入失败而回滚业务（与既有 audit 调用口径一致）。
func (s *EntityAliasService) emitAudit(
	ctx context.Context, action string, tenantID uint64, kbID string,
	row *types.EntityAlias, before map[string]interface{},
) {
	if s.audit == nil || row == nil {
		return
	}
	detailBytes, marshalErr := json.Marshal(map[string]interface{}{
		"alias_id":       row.ID,
		"scope_type":     row.ScopeType,
		"kb_id":          kbID,
		"canonical_name": row.CanonicalName,
		"alias_name":     row.AliasName,
		"enabled":        row.Enabled,
		"before":         before,
	})
	if marshalErr != nil {
		logger.Warnf(ctx, "entity alias audit detail marshal failed: alias=%s err=%v", row.ID, marshalErr)
		return
	}
	details := types.JSON(detailBytes)
	caller := types.CallerFromContext(ctx)
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      types.AuditAction(action),
		TargetType:  "entity_alias",
		TargetID:    row.ID,
		Details:     details,
		Outcome:     types.AuditOutcomeSuccess,
	}); err != nil {
		logger.Warnf(ctx, "entity alias audit write failed: alias=%s action=%s err=%v", row.ID, action, err)
	}
}

// LoadExpansions 是检索链路唯一入口：在给定 SearchTargets 交集内，从查询里
// 识别命中的别名并给出标准名扩展。
//
// 只做「词面匹配 + 返回标准名」，不触达任何文档内容；调用方拿到标准名后自行
// 决定怎么用（拼补充检索词 / 调图谱）。查询与别名都先归一化（去空白、转小写），
// 匹配要求别名是查询的完整词段而非子串，避免「云」命中「云南」这类噪声。
func (s *EntityAliasService) LoadExpansions(
	ctx context.Context, targets types.SearchTargets, query string,
) ([]types.EntityAliasExpansion, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	normalizedQuery := types.NormalizeEntityAliasName(query)
	if normalizedQuery == "" || len(targets) == 0 {
		return nil, nil
	}

	// 构造授权范围：只取 SearchTargets 里的 kb_id 与租户，绝不由调用者自报。
	kbSeen := make(map[string]bool, len(targets))
	tenantSeen := make(map[uint64]bool, len(targets))
	kbIDs := make([]string, 0, len(targets))
	tenantIDs := make([]uint64, 0, len(targets))
	for _, t := range targets {
		if t == nil || t.KnowledgeBaseID == "" {
			continue
		}
		if !kbSeen[t.KnowledgeBaseID] {
			kbSeen[t.KnowledgeBaseID] = true
			kbIDs = append(kbIDs, t.KnowledgeBaseID)
		}
		if t.TenantID != 0 && !tenantSeen[t.TenantID] {
			tenantSeen[t.TenantID] = true
			tenantIDs = append(tenantIDs, t.TenantID)
		}
	}

	rows, err := s.repo.ListActiveForSearch(ctx, types.EntityAliasSearchScope{
		KBIDs: kbIDs, TenantIDs: tenantIDs,
	})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}

	// 词段集合：按空白与常见中文/英文标点切分，同时保留整串，保证
	// 「华为云 WeLink」这种含空格的查询也能整体命中。
	segments := querySegments(normalizedQuery)
	out := make([]types.EntityAliasExpansion, 0, len(rows))
	seenAlias := make(map[string]bool, len(rows))
	for _, row := range rows {
		if row == nil || row.AliasName == "" || row.CanonicalName == "" {
			continue
		}
		if seenAlias[row.AliasName] {
			continue
		}
		if !aliasMatchesQuery(segments, normalizedQuery, row.AliasName) {
			continue
		}
		seenAlias[row.AliasName] = true
		out = append(out, types.EntityAliasExpansion{
			MatchedAlias:  row.AliasName,
			CanonicalName: row.CanonicalName,
			AliasID:       row.ID,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].MatchedAlias < out[j].MatchedAlias })
	return out, nil
}

// querySegments 把一个已归一化的查询切成词段集合。
//
// 归一化已把连续空白压成一个空格，所以先按空格切；再对每个片段按标点二次
// 切分（中英文标点都可能出现在提问里）。之所以不用子串包含：单字/短别名
// 用子串会命中大量无关词（design D1 风险表点名过）。
func querySegments(normalizedQuery string) map[string]bool {
	segments := make(map[string]bool)
	segments[normalizedQuery] = true
	splitter := func(r rune) bool {
		if unicode.IsSpace(r) {
			return true
		}
		switch r {
		case ',', '.', ';', ':', '!', '?', '"', '\'', '(', ')', '[', ']',
			'，', '。', '；', '：', '！', '？', '“', '”', '‘', '’', '（', '）',
			'、', '《', '》', '/', '\\', '|', '\n', '\t':
			return true
		}
		return false
	}
	for _, part := range strings.FieldsFunc(normalizedQuery, splitter) {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			segments[trimmed] = true
		}
	}
	return segments
}

// aliasMatchesQuery 判断别名是否出现在查询里。
//
// 中文没有空格分词，纯词段匹配会让「研发制度是什么」整句成为一个词段，
// 从而漏掉别名「研发制度」。所以规则是：
//   - 词段精确相等 → 命中（英文/空格分隔场景，边界干净）；
//   - 别名是归一化查询的子串，且别名长度 ≥ 3 rune → 命中。
//
// 子串要求最小 3 字，正是为了压住 design D1 点名的风险：两字通用简称
// （「云」「会议」）用子串会大量误命中，长度门槛把它们挡在门外。
func aliasMatchesQuery(segments map[string]bool, normalizedQuery, aliasName string) bool {
	if segments[aliasName] {
		return true
	}
	if len([]rune(aliasName)) < 3 {
		return false
	}
	return strings.Contains(normalizedQuery, aliasName)
}

// isGraphHybridRetrievalEnabled 供检索链路读开关的辅助（nil 安全）。
func isGraphHybridRetrievalEnabled(fn func(context.Context) bool, ctx context.Context) bool {
	if fn == nil {
		return false
	}
	return fn(ctx)
}
