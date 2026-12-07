package wecom_drive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

// Client communicates with the Enterprise WeChat WeDrive OpenAPI over an SSRF-safe HTTP client.
type Client struct {
	baseURL           string
	corpID            string
	corpSecret        string
	staticToken       string
	skipURLValidation bool
	httpClient        *http.Client

	tokenMu     sync.Mutex
	cachedToken string
	tokenExpiry time.Time
}

// NewClient constructs a WeDrive OpenAPI client with SSRF validation.
func NewClient(cfg *Config) (*Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("%w: wecom_drive config is nil", datasource.ErrInvalidConfig)
	}
	baseURL := cfg.effectiveBaseURL()
	if !cfg.SkipURLValidation {
		if err := datasource.ValidateConnectorBaseURL(baseURL); err != nil {
			return nil, err
		}
	}
	staticToken := strings.TrimSpace(cfg.APIToken)
	corpID := cfg.effectiveCorpID()
	corpSecret := cfg.effectiveCorpSecret()
	if staticToken == "" && (corpID == "" || corpSecret == "") {
		return nil, fmt.Errorf("%w: wecom_drive requires api_token or corp_id + corp_secret",
			datasource.ErrInvalidCredentials)
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = datasource.NewConnectorHTTPClient(30 * time.Second)
	}
	return &Client{
		baseURL:           baseURL,
		corpID:            corpID,
		corpSecret:        corpSecret,
		staticToken:       staticToken,
		skipURLValidation: cfg.SkipURLValidation,
		httpClient:        hc,
	}, nil
}

// GetAccessToken returns a valid WeCom access_token via static token or /cgi-bin/gettoken.
func (c *Client) GetAccessToken(ctx context.Context) (string, error) {
	if c.staticToken != "" {
		return c.staticToken, nil
	}
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()

	if c.cachedToken != "" && time.Now().Before(c.tokenExpiry) {
		return c.cachedToken, nil
	}
	q := url.Values{}
	q.Set("corpid", c.corpID)
	q.Set("corpsecret", c.corpSecret)
	endpoint := c.baseURL + "/cgi-bin/gettoken?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("create wecom gettoken request: %s", c.redactErrorString(err.Error()))
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("request wecom gettoken: %s", c.redactErrorString(err.Error()))
	}
	defer resp.Body.Close()

	body, err := readBounded(resp.Body, maxJSONResponseBytes)
	if err != nil {
		return "", fmt.Errorf("read wecom gettoken response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("wecom gettoken HTTP %d", resp.StatusCode)
	}
	var tok tokenResponse
	if err := json.Unmarshal(body, &tok); err != nil {
		return "", fmt.Errorf("decode wecom gettoken response: %w", err)
	}
	if tok.ErrCode != 0 || strings.TrimSpace(tok.AccessToken) == "" {
		return "", fmt.Errorf("wecom gettoken error: errcode=%d errmsg=%s", tok.ErrCode, tok.ErrMsg)
	}
	ttl := time.Duration(tok.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 90 * time.Minute
	}
	if ttl > 5*time.Minute {
		ttl -= 5 * time.Minute
	}
	c.cachedToken = strings.TrimSpace(tok.AccessToken)
	c.tokenExpiry = time.Now().Add(ttl)
	return c.cachedToken, nil
}

// ListSpaceFiles recursively lists non-folder files inside spaceOrFolderID via POST /cgi-bin/wedrive/file_list.
func (c *Client) ListSpaceFiles(ctx context.Context, spaceOrFolderID string) ([]FileItem, error) {
	rootID := strings.TrimSpace(spaceOrFolderID)
	spaceID := rootID
	fatherID := rootID
	if idx := strings.Index(rootID, ":"); idx > 0 {
		spaceID = strings.TrimSpace(rootID[:idx])
		fatherID = strings.TrimSpace(rootID[idx+1:])
	}

	type queueEntry struct {
		spaceID  string
		fatherID string
	}
	queue := []queueEntry{{spaceID: spaceID, fatherID: fatherID}}
	visitedFolders := map[string]bool{}
	var files []FileItem

	for len(queue) > 0 {
		if len(files)+len(visitedFolders) >= maxTraversalNodes {
			return nil, errors.New("wecom_drive traversal exceeded maximum node cap")
		}
		cur := queue[0]
		queue = queue[1:]
		folderKey := cur.spaceID + ":" + cur.fatherID
		if visitedFolders[folderKey] {
			continue
		}
		visitedFolders[folderKey] = true

		items, err := c.listFolderPages(ctx, cur.spaceID, cur.fatherID)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if strings.TrimSpace(item.FileID) == "" {
				continue
			}
			if item.isFolder() {
				nextSpace := item.SpaceID
				if nextSpace == "" {
					nextSpace = cur.spaceID
				}
				queue = append(queue, queueEntry{spaceID: nextSpace, fatherID: item.FileID})
				continue
			}
			files = append(files, item)
		}
	}
	return files, nil
}

func (c *Client) listFolderPages(ctx context.Context, spaceID, fatherID string) ([]FileItem, error) {
	var all []FileItem
	start := 0
	for page := 0; page < maxPaginationPages; page++ {
		token, err := c.GetAccessToken(ctx)
		if err != nil {
			return nil, err
		}
		payload := map[string]any{
			"spaceid":   spaceID,
			"fatherid":  fatherID,
			"sort_type": 1,
			"start":     start,
			"limit":     100,
		}
		var out fileListResponse
		status, err := c.postJSON(ctx, "/cgi-bin/wedrive/file_list", token, payload, &out)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, fmt.Errorf("wecom file_list HTTP %d", status)
		}
		if out.ErrCode != 0 {
			return nil, fmt.Errorf("wecom file_list error: errcode=%d errmsg=%s", out.ErrCode, out.ErrMsg)
		}
		batch := out.FileList.Item
		if len(batch) == 0 && len(out.Items) > 0 {
			batch = out.Items
		}
		all = append(all, batch...)
		if !out.HasMore || out.NextStart <= start {
			break
		}
		start = out.NextStart
	}
	return all, nil
}

// GetFileACL queries POST /cgi-bin/wedrive/file_acl_list and normalizes collaborators into ResolvedFileACL.
func (c *Client) GetFileACL(ctx context.Context, fileID string) (ResolvedFileACL, error) {
	defaultACL := ResolvedFileACL{ACLMode: types.DocumentACLModeInherit}
	if strings.TrimSpace(fileID) == "" {
		return defaultACL, nil
	}
	token, err := c.GetAccessToken(ctx)
	if err != nil {
		return defaultACL, err
	}
	var out FileACLResponse
	status, err := c.postJSON(ctx, "/cgi-bin/wedrive/file_acl_list", token, map[string]string{"fileid": fileID}, &out)
	if status == http.StatusNotFound {
		return defaultACL, nil
	}
	if err != nil {
		return defaultACL, err
	}
	if status < 200 || status >= 300 {
		return defaultACL, fmt.Errorf("wecom file_acl_list HTTP %d", status)
	}
	if out.ErrCode != 0 {
		return defaultACL, fmt.Errorf("wecom file_acl_list error: errcode=%d errmsg=%s", out.ErrCode, out.ErrMsg)
	}

	isRestricted := false
	switch {
	case out.Restricted != nil:
		isRestricted = *out.Restricted
	case out.InheritFatherAuth != nil:
		isRestricted = !*out.InheritFatherAuth
	case len(out.AuthList) > 0:
		isRestricted = true
	}
	if !isRestricted {
		return defaultACL, nil
	}

	extSeen := make(map[string]struct{})
	deptSeen := make(map[uint64]struct{})
	res := ResolvedFileACL{ACLMode: types.DocumentACLModeRestricted}
	for _, m := range out.AuthList {
		if uid := strings.TrimSpace(m.UserID); uid != "" && (m.Type == 0 || m.Type == wecomAuthTypeMember) {
			normalized := uid
			if !strings.Contains(normalized, ":") {
				normalized = wecomExternalIDPrefix + normalized
			}
			if _, ok := extSeen[normalized]; !ok {
				extSeen[normalized] = struct{}{}
				res.AllowedExternalIDs = append(res.AllowedExternalIDs, normalized)
			}
		}
		if m.DepartmentID > 0 && (m.Type == 0 || m.Type == wecomAuthTypeDept) {
			if _, ok := deptSeen[m.DepartmentID]; !ok {
				deptSeen[m.DepartmentID] = struct{}{}
				res.AllowedDeptIDs = append(res.AllowedDeptIDs, m.DepartmentID)
			}
		}
	}
	return res, nil
}

// DownloadFileContent fetches document content via POST /cgi-bin/wedrive/file_download (and GET download_url).
func (c *Client) DownloadFileContent(ctx context.Context, fileID string) ([]byte, error) {
	token, err := c.GetAccessToken(ctx)
	if err != nil {
		return nil, err
	}
	var dl fileDownloadResponse
	status, err := c.postJSON(ctx, "/cgi-bin/wedrive/file_download", token, map[string]string{"fileid": fileID}, &dl)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("wecom file_download HTTP %d", status)
	}
	if dl.ErrCode != 0 {
		return nil, fmt.Errorf("wecom file_download error: errcode=%d errmsg=%s", dl.ErrCode, dl.ErrMsg)
	}
	if strings.TrimSpace(dl.Content) != "" {
		return []byte(dl.Content), nil
	}
	dlURL := strings.TrimSpace(dl.DownloadURL)
	if dlURL == "" {
		return nil, nil
	}
	if !c.skipURLValidation {
		if err := secutils.ValidateURLForSSRF(dlURL); err != nil {
			return nil, fmt.Errorf("wecom download_url SSRF validation failed: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create wecom download request: %w", err)
	}
	if strings.TrimSpace(dl.CookieName) != "" {
		req.AddCookie(&http.Cookie{Name: strings.TrimSpace(dl.CookieName), Value: dl.CookieValue})
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute wecom download: %s", c.redactErrorString(err.Error()))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("wecom download_url HTTP %d", resp.StatusCode)
	}
	return readBounded(resp.Body, maxDownloadBytes)
}

func (c *Client) postJSON(
	ctx context.Context, path, accessToken string, payload any, out any,
) (int, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("encode wecom request: %w", err)
	}
	endpoint := c.baseURL + path + "?access_token=" + url.QueryEscape(accessToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return 0, fmt.Errorf("create wecom request %s: %s", path, c.redactErrorString(err.Error(), accessToken))
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("wecom request %s failed: %s", path, c.redactErrorString(err.Error(), accessToken))
	}
	defer resp.Body.Close()
	body, err := readBounded(resp.Body, maxJSONResponseBytes)
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && out != nil && len(body) > 0 {
		if err := json.Unmarshal(body, out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode wecom response %s: %w", path, err)
		}
	}
	return resp.StatusCode, nil
}

func readBounded(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("wecom response exceeds %d bytes limit", limit)
	}
	return data, nil
}

var wecomQuerySecretPattern = regexp.MustCompile(`(?i)(corpsecret|access_token|secret|token)=([^&\s"']+)`)

func (c *Client) redactErrorString(msg string, extraSecrets ...string) string {
	if msg == "" {
		return ""
	}
	out := wecomQuerySecretPattern.ReplaceAllString(msg, "$1=[REDACTED]")
	candidates := append([]string{c.corpSecret, c.staticToken, c.cachedToken}, extraSecrets...)
	for _, secret := range candidates {
		s := strings.TrimSpace(secret)
		if s == "" {
			continue
		}
		out = strings.ReplaceAll(out, s, "[REDACTED]")
		if esc := url.QueryEscape(s); esc != "" && esc != s {
			out = strings.ReplaceAll(out, esc, "[REDACTED]")
		}
	}
	return out
}
