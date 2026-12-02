package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

// 任务189/A100（design D6 第 1 条）：飞书 / 企业微信通讯录客户端。
//
// 与钉钉客户端（`dingtalk_directory_client.go`）同构：
//   - 凭据只从环境变量读；未配置时构造函数返回 nil（runner 休眠）；
//   - 全部外呼走 `secutils.NewSSRFSafeHTTPClient`；
//   - 只做"拉快照"（部门 + 用户），对账逻辑完全复用既有引擎。
//
// 字段映射（requirements R6.1）：
//   飞书：`contact/v3/departments`（department_id / parent_department_id / name）
//        `contact/v3/users`（user_id / union_id / name / job_title / email / status）
//   企微：`department/list`（id / parentid / name）
//        `user/list`（userid / name / position / email / status）
//        企微 `status`：1=已激活 2=已禁用 4=未激活 5=退出企业 → 只有 1/4 视为在职。

// FeishuDirectoryClient 是飞书通讯录的真实客户端。
type FeishuDirectoryClient struct {
	appID     string
	appSecret string
	baseURL   string
	http      *http.Client
}

const feishuDefaultDirectoryBaseURL = "https://open.feishu.cn"

// NewFeishuDirectoryClientFromEnv 从环境变量构造；缺任一凭据返回 nil。
func NewFeishuDirectoryClientFromEnv() *FeishuDirectoryClient {
	appID := strings.TrimSpace(getenv(FeishuAppIDEnv))
	appSecret := strings.TrimSpace(getenv(FeishuAppSecretEnv))
	if appID == "" || appSecret == "" {
		return nil
	}
	return NewFeishuDirectoryClient("", appID, appSecret, nil)
}

// NewFeishuDirectoryClient 构造客户端（baseURL/httpClient 可为空，单测注入）。
func NewFeishuDirectoryClient(
	baseURL, appID, appSecret string, httpClient *http.Client,
) *FeishuDirectoryClient {
	if baseURL == "" {
		baseURL = feishuDefaultDirectoryBaseURL
	}
	if httpClient == nil {
		httpClient = secutils.NewSSRFSafeHTTPClient(secutils.DefaultSSRFSafeHTTPClientConfig())
	}
	return &FeishuDirectoryClient{
		appID: appID, appSecret: appSecret,
		baseURL: strings.TrimRight(baseURL, "/"), http: httpClient,
	}
}

// feishuTenantToken 取 tenant_access_token（通讯录读取需要）。
func (c *FeishuDirectoryClient) tenantToken(ctx context.Context) (string, error) {
	payload, err := json.Marshal(map[string]string{
		"app_id": c.appID, "app_secret": c.appSecret,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/open-apis/auth/v3/tenant_access_token/internal",
		strings.NewReader(string(payload)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("feishu directory: tenant token request: %w", secutils.RedactError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("feishu directory: tenant token status %d", resp.StatusCode)
	}
	var out struct {
		feishuEnvelope
		TenantAccessToken string `json:"tenant_access_token"`
	}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&out); decodeErr != nil {
		return "", fmt.Errorf("feishu directory: decode tenant token: %w", decodeErr)
	}
	if envErr := out.err("tenant_access_token"); envErr != nil {
		return "", envErr
	}
	if out.TenantAccessToken == "" {
		return "", fmt.Errorf("feishu directory: empty tenant_access_token")
	}
	return out.TenantAccessToken, nil
}

// FetchDepartments 递归拉取部门树（根部门 ID 为 "0"）。
func (c *FeishuDirectoryClient) FetchDepartments(ctx context.Context) ([]DirectoryDepartment, error) {
	token, err := c.tenantToken(ctx)
	if err != nil {
		return nil, err
	}
	var all []DirectoryDepartment
	queue := []string{"0"}
	visited := map[string]bool{"0": true}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		pageToken := ""
		for {
			q := url.Values{}
			q.Set("parent_department_id", parent)
			q.Set("page_size", "50")
			q.Set("department_id_type", "department_id")
			if pageToken != "" {
				q.Set("page_token", pageToken)
			}
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet,
				c.baseURL+"/open-apis/contact/v3/departments?"+q.Encode(), nil)
			if reqErr != nil {
				return nil, reqErr
			}
			req.Header.Set("Authorization", "Bearer "+token)
			resp, doErr := c.http.Do(req)
			if doErr != nil {
				return nil, fmt.Errorf("feishu directory: list departments: %w", secutils.RedactError(doErr))
			}
			var out struct {
				feishuEnvelope
				Data struct {
					HasMore   bool   `json:"has_more"`
					PageToken string `json:"page_token"`
					Items     []struct {
						DepartmentID       string `json:"department_id"`
						ParentDepartmentID string `json:"parent_department_id"`
						Name               string `json:"name"`
					} `json:"items"`
				} `json:"data"`
			}
			decodeErr := json.NewDecoder(resp.Body).Decode(&out)
			_ = resp.Body.Close()
			if decodeErr != nil {
				return nil, fmt.Errorf("feishu directory: decode departments: %w", decodeErr)
			}
			if envErr := out.err("contact/departments"); envErr != nil {
				return nil, envErr
			}
			for _, d := range out.Data.Items {
				id := strings.TrimSpace(d.DepartmentID)
				if id == "" || visited[id] {
					continue
				}
				visited[id] = true
				all = append(all, DirectoryDepartment{
					DeptID:   id,
					ParentID: strings.TrimSpace(d.ParentDepartmentID),
					Name:     d.Name,
				})
				queue = append(queue, id)
			}
			if !out.Data.HasMore || out.Data.PageToken == "" {
				break
			}
			pageToken = out.Data.PageToken
		}
	}
	return all, nil
}

// FetchUsers 拉取全部用户（按 department_id 分页）。
func (c *FeishuDirectoryClient) FetchUsers(ctx context.Context) ([]DirectoryUser, error) {
	depts, err := c.FetchDepartments(ctx)
	if err != nil {
		return nil, err
	}
	token, err := c.tenantToken(ctx)
	if err != nil {
		return nil, err
	}
	deptIDs := []string{"0"}
	for _, d := range depts {
		deptIDs = append(deptIDs, d.DeptID)
	}
	users := map[string]*DirectoryUser{}
	order := make([]string, 0, 64)
	for _, deptID := range deptIDs {
		pageToken := ""
		for {
			q := url.Values{}
			q.Set("department_id", deptID)
			q.Set("page_size", "50")
			q.Set("user_id_type", "user_id")
			if pageToken != "" {
				q.Set("page_token", pageToken)
			}
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet,
				c.baseURL+"/open-apis/contact/v3/users?"+q.Encode(), nil)
			if reqErr != nil {
				return nil, reqErr
			}
			req.Header.Set("Authorization", "Bearer "+token)
			resp, doErr := c.http.Do(req)
			if doErr != nil {
				return nil, fmt.Errorf("feishu directory: list users: %w", secutils.RedactError(doErr))
			}
			var out struct {
				feishuEnvelope
				Data struct {
					HasMore   bool   `json:"has_more"`
					PageToken string `json:"page_token"`
					Items     []struct {
						UserID   string `json:"user_id"`
						UnionID  string `json:"union_id"`
						OpenID   string `json:"open_id"`
						Name     string `json:"name"`
						JobTitle string `json:"job_title"`
						Email    string `json:"email"`
						Status   *struct {
							IsResigned  bool `json:"is_resigned"`
							IsActivated bool `json:"is_activated"`
						} `json:"status"`
					} `json:"items"`
				} `json:"data"`
			}
			decodeErr := json.NewDecoder(resp.Body).Decode(&out)
			_ = resp.Body.Close()
			if decodeErr != nil {
				return nil, fmt.Errorf("feishu directory: decode users: %w", decodeErr)
			}
			if envErr := out.err("contact/users"); envErr != nil {
				return nil, envErr
			}
			for _, u := range out.Data.Items {
				id := strings.TrimSpace(u.UserID)
				if id == "" {
					id = strings.TrimSpace(u.UnionID)
				}
				if id == "" {
					id = strings.TrimSpace(u.OpenID)
				}
				if id == "" {
					continue
				}
				existing, ok := users[id]
				if !ok {
					existing = &DirectoryUser{
						ExternalUserID: id,
						UnionID:        strings.TrimSpace(u.UnionID),
						Name:           u.Name,
						JobTitle:       u.JobTitle,
						Email:          strings.TrimSpace(u.Email),
					}
					// 离职标记：飞书 status.is_resigned=true 表示已离职。
					if u.Status != nil && u.Status.IsResigned {
						existing.Inactive = true
					}
					users[id] = existing
					order = append(order, id)
				}
				// 任务188/189 收口(P1-B①)：**保留直属企业根部门 "0" 的归属**。
				// `department_id=0`（非递归）拉到的正是直属根部门的在职高管/员工；
				// 过滤掉根 ID 会让他们的 DeptIDs 变空，进而被引擎判成"无有效
				// 部门"并在建号当轮吊销。根 ID → rootTenantID 的映射由同步引擎补。
				if !dirContains(existing.DeptIDs, deptID) {
					existing.DeptIDs = append(existing.DeptIDs, deptID)
				}
			}
			if !out.Data.HasMore || out.Data.PageToken == "" {
				break
			}
			pageToken = out.Data.PageToken
		}
	}
	result := make([]DirectoryUser, 0, len(order))
	for _, id := range order {
		result = append(result, *users[id])
	}
	logger.Infof(ctx, "[feishu-directory] fetched %d departments, %d users", len(depts), len(result))
	return result, nil
}

// WeComDirectoryClient 是企业微信通讯录的真实客户端。
type WeComDirectoryClient struct {
	corpID    string
	appSecret string
	baseURL   string
	http      *http.Client
}

const weComDefaultDirectoryBaseURL = "https://qyapi.weixin.qq.com"

// NewWeComDirectoryClientFromEnv 从环境变量构造；缺任一凭据返回 nil。
//
// 通讯录读取只需要 corpid + corpsecret（不需要 agentid）。
func NewWeComDirectoryClientFromEnv() *WeComDirectoryClient {
	corpID := strings.TrimSpace(getenv(WeComCorpIDEnv))
	appSecret := strings.TrimSpace(getenv(WeComAppSecretEnv))
	if corpID == "" || appSecret == "" {
		return nil
	}
	return NewWeComDirectoryClient("", corpID, appSecret, nil)
}

// NewWeComDirectoryClient 构造客户端（baseURL/httpClient 可为空，单测注入）。
func NewWeComDirectoryClient(
	baseURL, corpID, appSecret string, httpClient *http.Client,
) *WeComDirectoryClient {
	if baseURL == "" {
		baseURL = weComDefaultDirectoryBaseURL
	}
	if httpClient == nil {
		httpClient = secutils.NewSSRFSafeHTTPClient(secutils.DefaultSSRFSafeHTTPClientConfig())
	}
	return &WeComDirectoryClient{
		corpID: corpID, appSecret: appSecret,
		baseURL: strings.TrimRight(baseURL, "/"), http: httpClient,
	}
}

// accessToken 取并缓存一次调用内的 access_token（同步是短流程，不跨调用缓存）。
func (c *WeComDirectoryClient) accessToken(ctx context.Context) (string, error) {
	q := url.Values{}
	q.Set("corpid", c.corpID)
	q.Set("corpsecret", c.appSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/cgi-bin/gettoken?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("wecom directory: token request: %w", secutils.RedactError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("wecom directory: token status %d", resp.StatusCode)
	}
	var out struct {
		weComEnvelope
		AccessToken string `json:"access_token"`
	}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&out); decodeErr != nil {
		return "", fmt.Errorf("wecom directory: decode token: %w", decodeErr)
	}
	if envErr := out.err("gettoken"); envErr != nil {
		return "", envErr
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("wecom directory: empty access_token")
	}
	return out.AccessToken, nil
}

// FetchDepartments 拉取部门列表（企微一次返回全量，无分页）。
func (c *WeComDirectoryClient) FetchDepartments(ctx context.Context) ([]DirectoryDepartment, error) {
	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"/cgi-bin/department/list?access_token="+url.QueryEscape(token), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("wecom directory: list departments: %w", secutils.RedactError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wecom directory: list departments status %d", resp.StatusCode)
	}
	var out struct {
		weComEnvelope
		Department []struct {
			ID       int64  `json:"id"`
			ParentID int64  `json:"parentid"`
			Name     string `json:"name"`
		} `json:"department"`
	}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&out); decodeErr != nil {
		return nil, fmt.Errorf("wecom directory: decode departments: %w", decodeErr)
	}
	if envErr := out.err("department/list"); envErr != nil {
		return nil, envErr
	}
	all := make([]DirectoryDepartment, 0, len(out.Department))
	for _, d := range out.Department {
		if d.ID == 0 {
			continue
		}
		all = append(all, DirectoryDepartment{
			DeptID:   fmt.Sprintf("%d", d.ID),
			ParentID: fmt.Sprintf("%d", d.ParentID),
			Name:     d.Name,
		})
	}
	return all, nil
}

// FetchUsers 拉取全部成员（按部门逐个拉取并去重）。
func (c *WeComDirectoryClient) FetchUsers(ctx context.Context) ([]DirectoryUser, error) {
	depts, err := c.FetchDepartments(ctx)
	if err != nil {
		return nil, err
	}
	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	deptIDs := make([]string, 0, len(depts)+1)
	deptIDs = append(deptIDs, "1") // 企微根部门固定为 1
	for _, d := range depts {
		deptIDs = append(deptIDs, d.DeptID)
	}
	users := map[string]*DirectoryUser{}
	order := make([]string, 0, 64)
	for _, deptID := range deptIDs {
		q := url.Values{}
		q.Set("access_token", token)
		q.Set("department_id", deptID)
		q.Set("fetch_child", "0")
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet,
			c.baseURL+"/cgi-bin/user/list?"+q.Encode(), nil)
		if reqErr != nil {
			return nil, reqErr
		}
		resp, doErr := c.http.Do(req)
		if doErr != nil {
			return nil, fmt.Errorf("wecom directory: list users: %w", secutils.RedactError(doErr))
		}
		var out struct {
			weComEnvelope
			UserList []struct {
				UserID   string `json:"userid"`
				Name     string `json:"name"`
				Position string `json:"position"`
				Email    string `json:"email"`
				Status   int    `json:"status"`
			} `json:"userlist"`
		}
		decodeErr := json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		if decodeErr != nil {
			return nil, fmt.Errorf("wecom directory: decode users: %w", decodeErr)
		}
		// 部门不存在（60003）之类按空处理，不中断整体同步。
		if out.ErrCode != 0 && out.ErrCode != 60003 {
			return nil, out.err("user/list")
		}
		for _, u := range out.UserList {
			id := strings.TrimSpace(u.UserID)
			if id == "" {
				continue
			}
			existing, ok := users[id]
			if !ok {
				existing = &DirectoryUser{
					ExternalUserID: id,
					Name:           u.Name,
					JobTitle:       strings.TrimSpace(u.Position),
					Email:          strings.TrimSpace(u.Email),
					// 企微 status：1=已激活 2=已禁用 4=未激活 5=退出企业。
					// 只有 2（禁用）与 5（退出）算离职；4（未激活）仍是在职未激活。
					Inactive: u.Status == 2 || u.Status == 5,
				}
				users[id] = existing
				order = append(order, id)
			}
			// 任务188/189 收口(P1-B①)：**保留直属企业根部门 "1" 的归属**。
			// 企微 `department_id=1&fetch_child=0` 拉到的正是直属总部的成员；
			// 过滤掉根 ID 会让他们的 DeptIDs 变空并被引擎判成"无有效部门"吊销。
			// 根 ID → rootTenantID 的映射由同步引擎补。
			if !dirContains(existing.DeptIDs, deptID) {
				existing.DeptIDs = append(existing.DeptIDs, deptID)
			}
		}
	}
	result := make([]DirectoryUser, 0, len(order))
	for _, id := range order {
		result = append(result, *users[id])
	}
	logger.Infof(ctx, "[wecom-directory] fetched %d departments, %d users", len(depts), len(result))
	return result, nil
}

// getenv 是 os.Getenv 的薄包装（集中一处，便于测试与静态检查）。
var getenv = os.Getenv
