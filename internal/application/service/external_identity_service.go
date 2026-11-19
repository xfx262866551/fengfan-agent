package service

import (
	"context"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ErrInvalidIdentity 身份映射参数非法（source/user 缺失或 source 不受支持）。
var ErrInvalidIdentity = errors.New("external identity: source must be dingtalk/feishu/wecom and external_user_id/user_id are required")

// ExternalIdentityService 管理渠道外部身份到内部用户的映射（任务10/16）：
// 管理员可批量导入/修正映射；渠道消息进来时由身份桥按源解析。
type ExternalIdentityService struct {
	repo interfaces.ExternalIdentityRepository
}

// NewExternalIdentityService constructs the service.
func NewExternalIdentityService(repo interfaces.ExternalIdentityRepository) *ExternalIdentityService {
	return &ExternalIdentityService{repo: repo}
}

// 支持的渠道源（与 external_identities.source 一致）。
func supportedIdentitySource(source string) bool {
	switch source {
	case "dingtalk", "feishu", "wecom":
		return true
	default:
		return false
	}
}

// Upsert 建立/修正一条外部身份映射（仅管理员）。
func (s *ExternalIdentityService) Upsert(
	ctx context.Context, who AdminCaller,
	source, externalUserID, unionID, userID, orgNodeExternalID string,
) (*types.ExternalIdentity, error) {
	if !who.normalize().IsAdmin {
		return nil, ErrForbidden
	}
	source = strings.ToLower(strings.TrimSpace(source))
	externalUserID = strings.TrimSpace(externalUserID)
	userID = strings.TrimSpace(userID)
	if !supportedIdentitySource(source) || externalUserID == "" || userID == "" {
		return nil, ErrInvalidIdentity
	}
	identity := &types.ExternalIdentity{
		Source: source, ExternalUserID: externalUserID,
		ExternalUnionID: unionID, UserID: userID,
		OrgNodeExternalID: orgNodeExternalID,
	}
	if err := s.repo.Upsert(ctx, identity); err != nil {
		return nil, err
	}
	return identity, nil
}

// List 列出某渠道源的映射（仅管理员）。
func (s *ExternalIdentityService) List(
	ctx context.Context, who AdminCaller, source string, limit int,
) ([]*types.ExternalIdentity, error) {
	if !who.normalize().IsAdmin {
		return nil, ErrForbidden
	}
	source = strings.ToLower(strings.TrimSpace(source))
	if !supportedIdentitySource(source) {
		return nil, ErrInvalidIdentity
	}
	return s.repo.ListBySource(ctx, source, limit)
}
