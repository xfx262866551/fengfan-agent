// Package wecom_drive implements the Enterprise WeChat WeDrive (企业微信微盘) OpenAPI connector.
package wecom_drive

import (
	"net/http"
	"strings"
)

const (
	defaultBaseURL        = "https://qyapi.weixin.qq.com"
	maxJSONResponseBytes  = 16 << 20
	maxDownloadBytes      = 16 << 20
	maxPaginationPages    = 200
	maxTraversalNodes     = 10000
	wecomFileTypeFolder   = 1
	wecomAuthTypeMember   = 1
	wecomAuthTypeDept     = 2
	wecomExternalIDPrefix = "wecom:"
)

// Config holds Enterprise WeChat WeDrive connection settings and credentials.
type Config struct {
	CorpID            string       `json:"corp_id"`
	CorpSecret        string       `json:"corp_secret"`
	AppID             string       `json:"app_id,omitempty"`
	AppSecret         string       `json:"app_secret,omitempty"`
	APIToken          string       `json:"api_token,omitempty"`
	BaseURL           string       `json:"base_url,omitempty"`
	HTTPClient        *http.Client `json:"-"`
	SkipURLValidation bool         `json:"-"`
}

func (c *Config) effectiveCorpID() string {
	if s := strings.TrimSpace(c.CorpID); s != "" {
		return s
	}
	return strings.TrimSpace(c.AppID)
}

func (c *Config) effectiveCorpSecret() string {
	if s := strings.TrimSpace(c.CorpSecret); s != "" {
		return s
	}
	return strings.TrimSpace(c.AppSecret)
}

func (c *Config) effectiveBaseURL() string {
	if u := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/"); u != "" {
		return u
	}
	return defaultBaseURL
}

type apiResponse struct {
	ErrCode int    `json:"errcode"`
	ErrMsg  string `json:"errmsg"`
}

type tokenResponse struct {
	apiResponse
	AccessToken string `json:"access_token"`
	ExpiresIn   int64  `json:"expires_in"`
}

// FileItem represents a file or folder returned by POST /cgi-bin/wedrive/file_list.
type FileItem struct {
	FileID     string `json:"fileid"`
	FileName   string `json:"file_name"`
	SpaceID    string `json:"spaceid"`
	FatherID   string `json:"fatherid"`
	FileSize   int64  `json:"file_size"`
	CTime      int64  `json:"ctime"`
	MTime      int64  `json:"mtime"`
	FileType   int    `json:"file_type"` // 1=folder, others=file/wedoc
	FileStatus int    `json:"file_status"`
	URL        string `json:"url,omitempty"`
}

func (f FileItem) isFolder() bool {
	return f.FileType == wecomFileTypeFolder
}

type fileListPayload struct {
	Item []FileItem `json:"item"`
}

type fileListResponse struct {
	apiResponse
	HasMore   bool            `json:"has_more"`
	NextStart int             `json:"next_start"`
	FileList  fileListPayload `json:"file_list"`
	Items     []FileItem      `json:"items,omitempty"`
}

// FileAuthMember represents one collaborator entry on a WeDrive file ACL.
type FileAuthMember struct {
	Type         int    `json:"type"` // 1=user, 2=department
	UserID       string `json:"userid,omitempty"`
	DepartmentID uint64 `json:"departmentid,omitempty"`
	Auth         int    `json:"auth,omitempty"`
}

// FileACLResponse represents the response of POST /cgi-bin/wedrive/file_acl_list.
type FileACLResponse struct {
	apiResponse
	AuthFlag          int              `json:"auth_flag,omitempty"`
	InheritFatherAuth *bool            `json:"inherit_father_auth,omitempty"`
	Restricted        *bool            `json:"restricted,omitempty"`
	AuthList          []FileAuthMember `json:"auth_list,omitempty"`
}

type fileDownloadResponse struct {
	apiResponse
	DownloadURL string `json:"download_url,omitempty"`
	CookieName  string `json:"cookie_name,omitempty"`
	CookieValue string `json:"cookie_value,omitempty"`
	Content     string `json:"content,omitempty"`
}

// ResolvedFileACL is the normalized ACL extracted from WeDrive file permissions.
type ResolvedFileACL struct {
	ACLMode            string
	AllowedExternalIDs []string
	AllowedDeptIDs     []uint64
}
