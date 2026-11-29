package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// PersonalSkillLister 是运行时注入需要的唯一能力：列出「当前调用者」启用中
// 的个人技能。刻意不开 List/Count/Delete——运行期只读，把写面留给 service。
//
// 真身住在 interfaces 包（SessionService 接口要声明 WithPersonalSkills，而
// interfaces 不能 import service），这里留一个**类型别名**保持原有引用不变。
// 必须用 `=`：写成 `type X interfaces.X` 会定义一个新类型，*PersonalSkillService
// 就不再满足 interfaces.PersonalSkillLister，容器那句 Invoke 会莫名编译不过。
type PersonalSkillLister = interfaces.PersonalSkillLister

// callerPersonalSkillRows 把「当前请求发起者」启用中的个人技能转成内存指令行。
//
// 防串权红线（任务172/A67）：
//
//	(tenant_id, user_id) 永远取自认证上下文（types.TenantIDFromContext /
//	types.UserIDFromContext），**绝不**取自智能体的 created_by 或 agent.TenantID。
//	因此同事 B 运行 A 的部门共享智能体、或 A 跨组织共享给 B 的智能体时，
//	拿到的是 B 自己的个人技能；A 的个人技能既不会进 B 的运行，也不会进 B 的
//	@技能 列表。这条规则由 TestCallerPersonalSkillRowsScopesToCaller 锁死。
//
// 合成 API-key 用户没有个人技能：它背后没有"人"可拥有任何东西，把合成 ID 当
// 成一个人会让一把 key 的技能出现在另一把 key 的运行里。
func callerPersonalSkillRows(
	ctx context.Context, lister PersonalSkillLister,
) []*types.TenantSkillEntity {
	if lister == nil {
		return nil
	}
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return nil
	}
	userID, ok := types.UserIDFromContext(ctx)
	if !ok || userID == "" || types.IsSyntheticUserID(userID) {
		return nil
	}
	rows, err := lister.ListEnabledSkills(ctx)
	if err != nil {
		// 读不到个人技能不能让整个问答失败：它是增强，不是前置条件。
		logger.Warnf(ctx, "[skill] list personal skills of user %s failed: %v", userID, err)
		return nil
	}
	if len(rows) == 0 {
		return nil
	}
	out := make([]*types.TenantSkillEntity, 0, len(rows))
	for _, row := range rows {
		if row == nil || !row.Enabled || !types.IsValidPersonalSkillName(row.Name) {
			continue
		}
		out = append(out, &types.TenantSkillEntity{
			// 前缀让日志与排查能一眼看出这是个人技能，而不是某条租户安装记录。
			ID:       "personal:" + row.ID,
			TenantID: tenantID,
			// Builtin 是关键：它让 TenantSkillSource.LoadSkillFile 直接拒访
			// 宿主/沙箱文件（该行没有压缩包可读），正文只从 row.Instructions
			// 内存直供——零文件系统面、零代码执行面。
			Builtin:      true,
			Name:         row.Name,
			Description:  row.Description,
			Instructions: row.Instructions,
			Enabled:      true,
			Status:       types.SkillStatusReady,
		})
	}
	return out
}

// mergePersonalSkills 把个人技能并进公共技能集合，公共技能在同名时优先。
//
// 优先级方向与企业内置/租户安装技能一致：绝不让个人技能覆盖公共技能。一个把
// office-gongwen 改名重写的员工，不该让全部门用上他的版本——哪怕重名已被创建
// 入口挡掉，这里仍是第二道闸。
//
// 顺序也重要：NewTenantSkillSourceAt 按首次出现去重，公共技能必须排在前面。
func mergePersonalSkills(
	public, personal []*types.TenantSkillEntity,
) []*types.TenantSkillEntity {
	return mergeBuiltinSkills(public, personal)
}
