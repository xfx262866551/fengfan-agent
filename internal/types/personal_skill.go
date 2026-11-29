package types

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

// 任务172/A67：纯指令型个人 Skill。
//
// 员工自建的「纯 Markdown 工作流技能」：只有 name / description / instructions
// 三个文本字段，**没有** zip、脚本或任何附属文件，因此完全不触碰沙箱配置与镜像
// 快照。它复用内置纯指令技能的通道（TenantSkillEntity{Builtin: true} +
// TenantSkillSource.LoadSkillInstructions 内存直供），LoadSkillFile 对
// Builtin=true 直接拒访宿主/沙箱文件——零文件系统面、零代码执行面。
//
// 可见性是绝对个人隔离：仓储与服务层始终从认证上下文强制取
// (tenant_id, user_id) 构造查询，任何用户（含部门/公司管理员）都只能读写删改
// 自己名下的个人技能，他人 ID 一律按不存在处理。
type PersonalSkill struct {
	// ID 是行主键（UUID）。
	ID string `gorm:"type:varchar(36);primaryKey"`
	// TenantID + UserID 共同界定归属，任何查询都必须带上这两个条件。
	TenantID uint64 `gorm:"not null;index"`
	UserID   string `gorm:"type:varchar(36);not null;index"`
	// Name 是技能名，也是模型侧 skill:// 的名字。受
	// IsValidPersonalSkillName 约束，且不得与 16 个企业内置技能重名。
	Name string `gorm:"type:varchar(64);not null"`
	// Description 进 Level 1 发现元数据，控制长度避免目录注入膨胀输入 Token。
	Description string `gorm:"type:varchar(1024);not null;default:''"`
	// Instructions 是 SKILL.md 正文（Level 2 披露），纯文本。
	Instructions string `gorm:"type:text;not null"`
	// Enabled 只影响对智能体与 @ 选择器的可见性，不影响数据本身。
	Enabled bool `gorm:"not null;default:true"`

	CreatedAt time.Time      `gorm:"autoCreateTime"`
	UpdatedAt time.Time      `gorm:"autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"index"`
}

// TableName binds PersonalSkill to the personal_skills table.
func (PersonalSkill) TableName() string {
	return "personal_skills"
}

// 个人技能的硬限制。 instructions 按字节计（UTF-8 中文一字三字节），
// 避免一条技能把整个系统提示词挤出上下文窗口。
const (
	// MaxPersonalSkillNameLen mirrors personal_skills.name (varchar(64)).
	MaxPersonalSkillNameLen = 64
	// MaxPersonalSkillDescriptionLen mirrors personal_skills.description.
	MaxPersonalSkillDescriptionLen = 1024
	// MaxPersonalSkillInstructionsBytes bounds the SKILL.md body.
	MaxPersonalSkillInstructionsBytes = 65536
	// MaxPersonalSkillsPerUser caps how many one person may keep. Past this the
	// skill list stops being a personal shortcut and starts being a shadow
	// catalog nobody can navigate.
	MaxPersonalSkillsPerUser = 50
)

// personalSkillNamePattern 要求全小写 kebab-case：与沙箱技能名同一套形态，
// 模型读到的是一个统一命名空间，不会把个人技能误认成另一类东西。
// 同时天然排除路径分隔符与 ".."，配合 sandbox.IsValidSkillName 双保险。
var personalSkillNamePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// IsValidPersonalSkillName reports whether name is an acceptable personal skill
// name. The empty string is invalid: a caller that meant "no name" gets a 400
// rather than a row that can never be addressed.
func IsValidPersonalSkillName(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || len(trimmed) > MaxPersonalSkillNameLen {
		return false
	}
	return personalSkillNamePattern.MatchString(trimmed)
}

// ValidatePersonalSkillFields checks the three text fields a personal skill
// carries. It returns a plain error naming the offending field; the service
// layer wraps it into the API's 400 so the caller gets something actionable.
//
// A plain error rather than an *errors.AppError on purpose: internal/errors
// imports internal/types, so types cannot import it back.
//
// instructions is measured in bytes, not runes: the limit exists to bound what
// reaches the model, and that is bytes.
func ValidatePersonalSkillFields(name, description, instructions string) error {
	if !IsValidPersonalSkillName(name) {
		return errors.New(
			"skill name must be lowercase kebab-case (letters, digits, single hyphens), " +
				"at most 64 characters")
	}
	if len([]rune(strings.TrimSpace(description))) > MaxPersonalSkillDescriptionLen {
		return errors.New("skill description must not exceed 1024 characters")
	}
	if strings.TrimSpace(instructions) == "" {
		return errors.New("skill instructions are required")
	}
	if len(instructions) > MaxPersonalSkillInstructionsBytes {
		return errors.New("skill instructions must not exceed 65536 bytes")
	}
	return nil
}
