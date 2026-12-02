package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

// DingTalkDirectoryClient 是钉钉开放平台通讯录的真实客户端（任务6）：
//   - gettoken（AppKey/AppSecret，缓存至过期前 5 分钟）
//   - /topapi/v2/department/listsub 递归部门树
//   - /topapi/v2/user/list 按部门分页拉取成员（含主管标记）
//
// App 凭据来自环境变量 DINGTALK_APP_KEY / DINGTALK_APP_SECRET；
// 未配置时 NewDingTalkDirectoryClientFromEnv 返回 nil（同步 runner 休眠）。
type DingTalkDirectoryClient struct {
	baseURL   string
	appKey    string
	appSecret string
	http      *http.Client

	mu       sync.Mutex
	token    string
	expireAt time.Time
}

const dingTalkDefaultBaseURL = "https://oapi.dingtalk.com"

// NewDingTalkDirectoryClient constructs the client. baseURL may be overridden
// for tests (httptest server); empty means the production host.
func NewDingTalkDirectoryClient(
	baseURL, appKey, appSecret string, httpClient *http.Client,
) *DingTalkDirectoryClient {
	if baseURL == "" {
		baseURL = dingTalkDefaultBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &DingTalkDirectoryClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		appKey:  appKey, appSecret: appSecret, http: httpClient,
	}
}

// NewDingTalkDirectoryClientFromEnv builds the client from environment
// credentials; nil when either credential is missing (feature disabled).
func NewDingTalkDirectoryClientFromEnv() *DingTalkDirectoryClient {
	key := strings.TrimSpace(os.Getenv("DINGTALK_APP_KEY"))
	secret := strings.TrimSpace(os.Getenv("DINGTALK_APP_SECRET"))
	if key == "" || secret == "" {
		return nil
	}
	return NewDingTalkDirectoryClient("", key, secret, nil)
}

// dingTalkEnvelope is the shared error envelope of the top API.
type dingTalkEnvelope struct {
	ErrCode int    `json:"errcode"`
	ErrMsg  string `json:"errmsg"`
}

func (e dingTalkEnvelope) err(op string) error {
	if e.ErrCode == 0 {
		return nil
	}
	return fmt.Errorf("dingtalk %s failed: errcode=%d errmsg=%s", op, e.ErrCode, e.ErrMsg)
}

// AccessToken returns a cached access token, refreshing it before expiry.
func (c *DingTalkDirectoryClient) AccessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expireAt) {
		return c.token, nil
	}
	url := fmt.Sprintf("%s/gettoken?appkey=%s&appsecret=%s", c.baseURL, c.appKey, c.appSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// 任务189 返工(P1-1)：gettoken 把 appsecret 放在查询串，
		// *url.Error 会把完整 URL 带进 err.Error()，必须脱敏。
		return "", secutils.RedactError(err)
	}
	defer resp.Body.Close()
	var out struct {
		dingTalkEnvelope
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("dingtalk gettoken decode: %w", err)
	}
	if err := out.dingTalkEnvelope.err("gettoken"); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("dingtalk gettoken: empty access_token")
	}
	c.token = out.AccessToken
	ttl := out.ExpiresIn
	if ttl <= 300 {
		ttl = 7200
	}
	c.expireAt = time.Now().Add(time.Duration(ttl-300) * time.Second)
	return c.token, nil
}

// postTopAPI posts a JSON body to one top-api endpoint and decodes result.
func (c *DingTalkDirectoryClient) postTopAPI(
	ctx context.Context, path string, body any, out any,
) error {
	token, err := c.AccessToken(ctx)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s%s?access_token=%s", c.baseURL, path, token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		// 任务189 返工(P1-1)：URL 里带 access_token，错误必须脱敏。
		return secutils.RedactError(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	var env dingTalkEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("dingtalk %s decode: %w", path, err)
	}
	if err := env.err(path); err != nil {
		return err
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("dingtalk %s result decode: %w", path, err)
		}
	}
	return nil
}

// FetchDepartments walks the department tree breadth-first from the root
// (dept 1) and returns every sub-department.
func (c *DingTalkDirectoryClient) FetchDepartments(ctx context.Context) ([]DirectoryDepartment, error) {
	var all []DirectoryDepartment
	queue := []string{"1"}
	visited := map[string]bool{"1": true}
	for len(queue) > 0 {
		parentID := queue[0]
		queue = queue[1:]
		var out struct {
			Result []struct {
				DeptID   int64  `json:"dept_id"`
				Name     string `json:"name"`
				ParentID int64  `json:"parent_id"`
			} `json:"result"`
		}
		if err := c.postTopAPI(ctx, "/topapi/v2/department/listsub",
			map[string]any{"dept_id": parentID}, &out); err != nil {
			return nil, err
		}
		for _, d := range out.Result {
			id := fmt.Sprintf("%d", d.DeptID)
			if visited[id] {
				continue
			}
			visited[id] = true
			all = append(all, DirectoryDepartment{
				DeptID:   id,
				ParentID: fmt.Sprintf("%d", d.ParentID),
				Name:     d.Name,
			})
			queue = append(queue, id)
		}
	}
	return all, nil
}

// FetchUsers lists members of every department (deduplicated by userid) and
// marks department leaders from leader_in_dept.
func (c *DingTalkDirectoryClient) FetchUsers(ctx context.Context) ([]DirectoryUser, error) {
	depts, err := c.FetchDepartments(ctx)
	if err != nil {
		return nil, err
	}
	deptIDs := []string{"1"}
	for _, d := range depts {
		deptIDs = append(deptIDs, d.DeptID)
	}

	users := map[string]*DirectoryUser{}
	order := make([]string, 0, 64)
	for _, deptID := range deptIDs {
		cursor := int64(0)
		for {
			var out struct {
				Result struct {
					HasMore    bool  `json:"has_more"`
					NextCursor int64 `json:"next_cursor"`
					List       []struct {
						UserID  string  `json:"userid"`
						UnionID string  `json:"unionid"`
						Name    string  `json:"name"`
						DeptIDs []int64 `json:"dept_id_list"`
						Leaders []struct {
							DeptID int64 `json:"dept_id"`
							Leader bool  `json:"leader"`
						} `json:"leader_in_dept"`
					} `json:"list"`
				} `json:"result"`
			}
			if err := c.postTopAPI(ctx, "/topapi/v2/user/list", map[string]any{
				"dept_id": deptID, "cursor": cursor, "size": 100,
			}, &out); err != nil {
				return nil, err
			}
			for _, u := range out.Result.List {
				if u.UserID == "" {
					continue
				}
				existing, ok := users[u.UserID]
				if !ok {
					existing = &DirectoryUser{
						ExternalUserID: u.UserID,
						UnionID:        u.UnionID,
						Name:           u.Name,
					}
					users[u.UserID] = existing
					order = append(order, u.UserID)
				}
				for _, d := range u.DeptIDs {
					ds := fmt.Sprintf("%d", d)
					if !dirContains(existing.DeptIDs, ds) {
						existing.DeptIDs = append(existing.DeptIDs, ds)
					}
				}
				for _, l := range u.Leaders {
					if l.Leader {
						existing.Leader = true
					}
				}
			}
			if !out.Result.HasMore {
				break
			}
			cursor = out.Result.NextCursor
		}
	}

	out := make([]DirectoryUser, 0, len(order))
	for _, id := range order {
		out = append(out, *users[id])
	}
	logger.Infof(ctx, "[dingtalk-directory] fetched %d departments, %d users", len(depts), len(out))
	return out, nil
}

func dirContains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}
