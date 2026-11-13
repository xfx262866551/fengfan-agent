package types

// DingTalkUserInfo 是钉钉扫码登录后换取到的用户信息（api.dingtalk.com）。
type DingTalkUserInfo struct {
	// UserID 是钉钉企业内 userid（orgScope 内唯一）。
	UserID string `json:"user_id"`
	// UnionID 是钉钉跨应用唯一 ID（同一用户在同一企业开发者账号下稳定）。
	UnionID string `json:"union_id"`
	// Name 是用户展示名。
	Name string `json:"name"`
	// Email 可能为空（钉钉通讯录不一定有邮箱）；空时以占位邮箱建号。
	Email string `json:"email"`
}
