package service

import (
	"context"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/agent/skills"
	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// 任务172/A67：纯指令型个人 Skill。
//
// 绝对个人隔离是本服务的核心不变式：每一次读写都从认证上下文取
// (tenant_id, user_id) 构造查询，任何调用方——包括部门管理员与公司管理员——
// 都只能碰自己名下的技能。他人 ID 与不存在的 ID 得到同一个 ErrAgent-style
// 404，因为「你的 ID 我知道，只是不属于你」本身就是信息泄露。

var (
	// ErrPersonalSkillNotFound is the single answer for a missing row AND for a
	// row that belongs to somebody else. Callers must not distinguish them.
	ErrPersonalSkillNotFound = errors.New("personal skill not found")
	// ErrPersonalSkillNameTaken answers a create/rename that collides with one
	// of the 16 enterprise built-in skills (409) or with the person's own
	// undeleted skill of that name.
	ErrPersonalSkillNameTaken = errors.New("personal skill name is already taken")
	// ErrPersonalSkillLimitReached answers the per-user cap (400).
	ErrPersonalSkillLimitReached = errors.New("too many personal skills")
)

// PersonalSkillWrite is everything one create or update may set. It is a struct
// rather than *types.PersonalSkill so a caller cannot smuggle in TenantID,
// UserID or ID: those come from the context and the path, never the body.
type PersonalSkillWrite struct {
	Name         string
	Description  string
	Instructions string
}

// PersonalSkillReader 是个人技能服务的对外接口面。
type PersonalSkillReader interface {
	// CreateSkill authors one personal skill for the caller. An unset name is a
	// 400; a built-in name is a 409; past the per-user cap is a 400.
	CreateSkill(ctx context.Context, in PersonalSkillWrite) (*types.PersonalSkill, error)
	// GetSkill returns one of the caller's own skills, or ErrPersonalSkill-
	// NotFound for anything else.
	GetSkill(ctx context.Context, id string) (*types.PersonalSkill, error)
	// ListSkills returns every undeleted skill of the caller for the management
	// panel, enabled or not.
	ListSkills(ctx context.Context) ([]*types.PersonalSkill, error)
	// UpdateSkill replaces the three text fields of one owned skill.
	UpdateSkill(ctx context.Context, id string, in PersonalSkillWrite) (*types.PersonalSkill, error)
	// SetEnabled toggles visibility to agents and the @ picker.
	SetEnabled(ctx context.Context, id string, enabled bool) (*types.PersonalSkill, error)
	// DeleteSkill soft-deletes one owned skill.
	DeleteSkill(ctx context.Context, id string) error
	// ListEnabledSkills returns only the caller's enabled skills. It is the
	// PersonalSkillLister the runtime injection reads, which is why it lives on
	// this interface rather than on a second one: the same ownership rule
	// (scope by the context's tenant+user) has to hold for the run path too.
	ListEnabledSkills(ctx context.Context) ([]*types.PersonalSkill, error)
	// ParseSkillMarkdown turns a pasted SKILL.md (YAML frontmatter + body) into
	// a write. A body with no frontmatter is accepted: the name is then the only
	// thing the caller still has to supply, and refusing the paste outright
	// would make the common case (paste instructions, type a name) hostile.
	ParseSkillMarkdown(ctx context.Context, raw string) (*PersonalSkillWrite, error)
}

// PersonalSkillService 是个人技能服务的具体类型。导出是为了让 wire 的 Invoke
// 能按名字引用它——Provide 的返回类型就是它，写未导出名在容器里不可见。
type PersonalSkillService struct {
	repo repository.PersonalSkillRepository
}

// 编译期证明它仍然满足调用方看到的接口面。
var _ PersonalSkillReader = (*PersonalSkillService)(nil)

// NewPersonalSkillService builds the service over the repository.
//
// It returns the concrete type on purpose, matching NewUserEnvService: wire
// resolves a Provide by the function's return type, and an interface return
// leaves it unable to satisfy a dependency declared as the interface. Callers
// that want the interface take it at the Invoke site.
// 参数用 repository.PersonalSkillRepository 而不是 interfaces 里的那个：
// wire 按 Provide 的返回类型解析依赖，而 container.Provide 注册的是
// repository.NewPersonalSkillRepository，它返回 repository 包的具体类型。
// 两者方法集相同，接口在仓储侧才是权威声明。
func NewPersonalSkillService(repo repository.PersonalSkillRepository) *PersonalSkillService {
	return &PersonalSkillService{repo: repo}
}

// callerScope reads the (tenant_id, user_id) pair every query is scoped by.
//
// A synthetic API-key user has no personal skills by definition: there is no
// person behind it to own anything, and treating the synthetic ID as a person
// would let one key's skills show up under another's runs.
func callerSkillScope(ctx context.Context) (uint64, string, error) {
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return 0, "", werrors.NewUnauthorizedError("missing workspace context")
	}
	userID, ok := types.UserIDFromContext(ctx)
	if !ok || userID == "" || types.IsSyntheticUserID(userID) {
		return 0, "", werrors.NewUnauthorizedError("missing user context")
	}
	return tenantID, userID, nil
}

func (s *PersonalSkillService) CreateSkill(
	ctx context.Context, in PersonalSkillWrite,
) (*types.PersonalSkill, error) {
	tenantID, userID, err := callerSkillScope(ctx)
	if err != nil {
		return nil, err
	}
	name, description, instructions, err := s.normalize(ctx, in)
	if err != nil {
		return nil, err
	}

	// 预检重名。部分唯一索引 (tenant_id, user_id, name) WHERE deleted_at IS NULL
	// 是最终防线，但只有它是不够的：没有这道预检，竞态之外的普通重复也要靠驱动
	// 错误反推，而两个后端对同一冲突的措辞不同，容易被误判成内部错误。
	taken, err := s.repo.GetSkillByName(ctx, tenantID, userID, name)
	if err != nil {
		return nil, err
	}
	if taken != nil {
		return nil, werrors.NewConflictError("personal skill name is already taken")
	}

	count, err := s.repo.CountSkills(ctx, tenantID, userID)
	if err != nil {
		return nil, err
	}
	if count >= types.MaxPersonalSkillsPerUser {
		return nil, werrors.NewBadRequestError(
			"personal skills are capped at 50 per person; delete one before adding another")
	}

	row := &types.PersonalSkill{
		ID:           uuid.New().String(),
		TenantID:     tenantID,
		UserID:       userID,
		Name:         name,
		Description:  description,
		Instructions: instructions,
		Enabled:      true,
	}
	if err := s.repo.CreateSkill(ctx, row); err != nil {
		// The partial unique index (tenant_id, user_id, name) WHERE deleted_at
		// IS NULL is what makes a duplicate name impossible, so this is where a
		// race between two creates of the same name lands.
		if isPersonalSkillDuplicate(err) {
			return nil, werrors.NewConflictError("personal skill name is already taken")
		}
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"skill_name": name})
		return nil, werrors.NewInternalServerError("Failed to create personal skill")
	}
	logger.Infof(ctx, "Personal skill created: id=%s tenant=%d name=%s bytes=%d",
		row.ID, tenantID, name, len(instructions))
	return row, nil
}

func (s *PersonalSkillService) GetSkill(ctx context.Context, id string) (*types.PersonalSkill, error) {
	tenantID, userID, err := callerSkillScope(ctx)
	if err != nil {
		return nil, err
	}
	row, err := s.repo.GetSkill(ctx, tenantID, userID, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrPersonalSkillNotFound
	}
	return row, nil
}

func (s *PersonalSkillService) ListSkills(ctx context.Context) ([]*types.PersonalSkill, error) {
	tenantID, userID, err := callerSkillScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListSkills(ctx, tenantID, userID)
}

func (s *PersonalSkillService) UpdateSkill(
	ctx context.Context, id string, in PersonalSkillWrite,
) (*types.PersonalSkill, error) {
	tenantID, userID, err := callerSkillScope(ctx)
	if err != nil {
		return nil, err
	}
	name, description, instructions, err := s.normalize(ctx, in)
	if err != nil {
		return nil, err
	}

	existing, err := s.repo.GetSkill(ctx, tenantID, userID, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrPersonalSkillNotFound
	}
	if existing.Name != name {
		taken, err := s.repo.GetSkillByName(ctx, tenantID, userID, name)
		if err != nil {
			return nil, err
		}
		if taken != nil && taken.ID != existing.ID {
			return nil, werrors.NewConflictError("personal skill name is already taken")
		}
	}

	existing.Name = name
	existing.Description = description
	existing.Instructions = instructions
	if err := s.repo.UpdateSkill(ctx, existing); err != nil {
		if isPersonalSkillDuplicate(err) {
			return nil, werrors.NewConflictError("personal skill name is already taken")
		}
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"skill_id": id})
		return nil, werrors.NewInternalServerError("Failed to update personal skill")
	}
	return existing, nil
}

func (s *PersonalSkillService) SetEnabled(
	ctx context.Context, id string, enabled bool,
) (*types.PersonalSkill, error) {
	tenantID, userID, err := callerSkillScope(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := s.repo.GetSkill(ctx, tenantID, userID, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrPersonalSkillNotFound
	}
	if err := s.repo.SetEnabled(ctx, tenantID, userID, id, enabled); err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"skill_id": id})
		return nil, werrors.NewInternalServerError("Failed to update personal skill")
	}
	existing.Enabled = enabled
	return existing, nil
}

func (s *PersonalSkillService) ListEnabledSkills(
	ctx context.Context,
) ([]*types.PersonalSkill, error) {
	tenantID, userID, err := callerSkillScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListEnabledSkills(ctx, tenantID, userID)
}

func (s *PersonalSkillService) DeleteSkill(ctx context.Context, id string) error {
	tenantID, userID, err := callerSkillScope(ctx)
	if err != nil {
		return err
	}
	existing, err := s.repo.GetSkill(ctx, tenantID, userID, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrPersonalSkillNotFound
	}
	if err := s.repo.DeleteSkill(ctx, tenantID, userID, id); err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{"skill_id": id})
		return werrors.NewInternalServerError("Failed to delete personal skill")
	}
	return nil
}

// normalize validates the three text fields and enforces the built-in name
// reservation.
//
// The built-in check is case-insensitive on purpose: skill names are addressed
// verbatim by the model, so "Office-Gongwen" and "office-gongwen" would be two
// different rows that read as the same skill to a human — exactly the confusion
// the reservation exists to prevent.
func (s *PersonalSkillService) normalize(
	ctx context.Context, in PersonalSkillWrite,
) (name, description, instructions string, err error) {
	if err := types.ValidatePersonalSkillFields(in.Name, in.Description, in.Instructions); err != nil {
		return "", "", "", werrors.NewBadRequestError(err.Error())
	}
	name = strings.TrimSpace(in.Name)
	description = strings.TrimSpace(in.Description)
	instructions = strings.TrimSpace(in.Instructions)

	builtin := BuiltinSkillNames(ctx)
	for builtinName := range builtin {
		if strings.EqualFold(name, builtinName) {
			return "", "", "", werrors.NewConflictError(
				"skill name collides with an enterprise built-in skill: " + builtinName)
		}
	}
	return name, description, instructions, nil
}

// ParseSkillMarkdown accepts a pasted SKILL.md and splits it into the three
// fields the API takes.
//
// Only the name and description come from frontmatter; the body is the
// instructions verbatim. Anything else in the frontmatter (allowed-tools,
// version, metadata) is deliberately dropped rather than stored: this table has
// no column for it, and a personal skill must not be able to declare tool
// permissions the sandbox skills declare explicitly.
func (s *PersonalSkillService) ParseSkillMarkdown(
	ctx context.Context, raw string,
) (*PersonalSkillWrite, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, werrors.NewBadRequestError("paste a SKILL.md to import")
	}
	parsed, err := skills.ParseSkillFile(trimmed)
	if err != nil {
		// No usable frontmatter. The body is still worth keeping: treat the
		// whole paste as instructions and let the caller name the skill.
		logger.Infof(ctx, "Pasted skill markdown has no usable frontmatter: %v", err)
		if len(trimmed) > types.MaxPersonalSkillInstructionsBytes {
			return nil, werrors.NewBadRequestError("skill instructions must not exceed 65536 bytes")
		}
		return &PersonalSkillWrite{Instructions: trimmed}, nil
	}
	instructions := strings.TrimSpace(parsed.Instructions)
	if instructions == "" {
		instructions = trimmed
	}
	return &PersonalSkillWrite{
		Name:         strings.TrimSpace(parsed.Name),
		Description:  strings.TrimSpace(parsed.Description),
		Instructions: instructions,
	}, nil
}

// isPersonalSkillDuplicate reports whether a driver error is the partial unique
// index firing. Both backends word it differently, so both spellings are
// matched rather than one.
func isPersonalSkillDuplicate(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "uq_personal_skills_tenant_user_name") ||
		strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "SQLSTATE 23505")
}
