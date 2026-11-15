package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 生产侧的身份映射存储适配（M1 任务10）。
//
// 单测里有一个同名用途的 sqliteIdentityStore，但它在测试包内；运行时需要
// 一个基于 repository 的实现，否则 DingTalkSSOService 无法在容器里构造
// （此前正是缺这一层，导致扫码登录从未上线）。
type externalIdentityStore struct {
	repo interfaces.ExternalIdentityRepository
}

// NewDingTalkIdentityStore 用真实仓储构造 SSO 使用的身份映射读端。
func NewDingTalkIdentityStore(repo interfaces.ExternalIdentityRepository) *externalIdentityStore {
	return &externalIdentityStore{repo: repo}
}

func (s *externalIdentityStore) FindByExternalUserID(
	ctx context.Context, source, externalUserID string,
) (*types.ExternalIdentity, error) {
	return s.repo.FindByExternalUserID(ctx, source, externalUserID)
}

func (s *externalIdentityStore) FindByUnionID(
	ctx context.Context, source, unionID string,
) (*types.ExternalIdentity, error) {
	return s.repo.FindByUnionID(ctx, source, unionID)
}

func (s *externalIdentityStore) Create(
	ctx context.Context, identity *types.ExternalIdentity,
) error {
	return s.repo.Create(ctx, identity)
}

// NewDingTalkSSOServiceFromDeps 是容器装配入口：凭据齐全时构造可用的
// 钉钉扫码登录服务，否则返回 nil（调用方据此不注册路由）。
//
// 需要把 interfaces.UserService 还原成具体类型：网关的构造函数接受
// *userService（同包私有类型）。这不是优雅的耦合，但在当前包结构下
// 是让"扫码登录真正能用"的最小改动；若将来 gateway 改为接受接口即可去掉断言。
func NewDingTalkSSOServiceFromDeps(
	users interfaces.UserService,
	tenants interfaces.TenantService,
	identities interfaces.ExternalIdentityRepository,
) *DingTalkSSOService {
	exchanger, err := NewDingTalkSSOClientFromEnv()
	if err != nil || exchanger == nil {
		return nil
	}
	concrete, ok := users.(*userService)
	if !ok || concrete == nil {
		return nil
	}
	return NewDingTalkSSOService(
		NewUserServiceDingTalkGateway(concrete, tenants),
		NewDingTalkIdentityStore(identities),
		exchanger,
	)
}
