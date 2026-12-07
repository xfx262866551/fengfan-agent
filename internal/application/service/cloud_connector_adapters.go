package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/datasource/connector/confluence"
	"github.com/Tencent/WeKnora/internal/datasource/connector/dingtalk"
	feishucore "github.com/Tencent/WeKnora/internal/datasource/connector/feishu/core"
	feishudrive "github.com/Tencent/WeKnora/internal/datasource/connector/feishu/drive"
	feishuwiki "github.com/Tencent/WeKnora/internal/datasource/connector/feishu/wiki"
	"github.com/Tencent/WeKnora/internal/datasource/connector/wecom_drive"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

type cloudStreamCollector struct {
	onEmit       func(context.Context, types.FetchedItem) error
	latestCursor *types.SyncCursor
}

func (c *cloudStreamCollector) Emit(ctx context.Context, item types.FetchedItem) error {
	return c.onEmit(ctx, item)
}

func (c *cloudStreamCollector) Checkpoint(_ context.Context, cur *types.SyncCursor) error {
	if cur != nil {
		raw, err := json.Marshal(cur)
		if err == nil {
			var snap types.SyncCursor
			if json.Unmarshal(raw, &snap) == nil {
				c.latestCursor = &snap
			}
		}
	}
	return nil
}

func decodeConnectorSyncCursor(raw string) *types.SyncCursor {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var cur types.SyncCursor
	if err := json.Unmarshal([]byte(trimmed), &cur); err != nil {
		return nil
	}
	if cur.ConnectorCursor == nil && cur.LastSyncTime.IsZero() && cur.LastSchemaHash == "" {
		return nil
	}
	return &cur
}

func encodeConnectorSyncCursor(cur *types.SyncCursor, fallback string) string {
	if cur == nil {
		return fallback
	}
	raw, err := json.Marshal(cur)
	if err != nil {
		return fallback
	}
	return string(raw)
}

func firstNonEmptyTrimmed(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

// fetchRemoteCloudDocuments delegates remote synchronization to the 4 platform adapters
// (`feishu/wiki` + `feishu/drive`, `dingtalk`, `confluence`, `wecom_drive`) with SSRF-safe HTTP clients.
func (s *CloudConnectorService) fetchRemoteCloudDocuments(
	ctx context.Context,
	conn *types.CloudKnowledgeConnector,
	creds *types.CloudConnectorCredentials,
) ([]CloudDocumentSyncPayload, []string, string, error) {
	if err := s.validateBaseURL(conn.BaseURL); err != nil {
		return nil, nil, conn.SyncCursor, apperrors.NewBadRequestError("SSRF validation rejected base_url")
	}
	if creds == nil {
		creds = &types.CloudConnectorCredentials{}
	}
	prevCursor := decodeConnectorSyncCursor(conn.SyncCursor)

	switch conn.Provider {
	case types.CloudProviderFeishuDocs:
		return s.syncFeishuDocs(ctx, conn, creds, prevCursor)
	case types.CloudProviderDingTalkDocs:
		return s.syncDingTalkDocs(ctx, conn, creds, prevCursor)
	case types.CloudProviderConfluence:
		return s.syncConfluenceDocs(ctx, conn, creds, prevCursor)
	case types.CloudProviderWeComDrive:
		return s.syncWeComDriveDocs(ctx, conn, creds, prevCursor)
	default:
		return nil, nil, conn.SyncCursor, ErrInvalidCloudProvider
	}
}

func isFeishuDriveTarget(spaceOrFolderID string) (string, bool) {
	trimmed := strings.TrimSpace(spaceOrFolderID)
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "drive:"):
		return strings.TrimSpace(trimmed[len("drive:"):]), true
	case strings.HasPrefix(lower, "folder:"):
		return strings.TrimSpace(trimmed[len("folder:"):]), true
	case strings.HasPrefix(lower, "fld"):
		return trimmed, true
	default:
		return strings.TrimPrefix(trimmed, "wiki:"), false
	}
}

func (s *CloudConnectorService) syncFeishuDocs(
	ctx context.Context,
	conn *types.CloudKnowledgeConnector,
	creds *types.CloudConnectorCredentials,
	prevCursor *types.SyncCursor,
) ([]CloudDocumentSyncPayload, []string, string, error) {
	credMap := map[string]interface{}{
		"app_id":     strings.TrimSpace(creds.AppID),
		"app_secret": strings.TrimSpace(creds.AppSecret),
		"api_token":  strings.TrimSpace(creds.APIToken),
	}
	if strings.TrimSpace(conn.BaseURL) != "" {
		credMap["base_url"] = strings.TrimSpace(conn.BaseURL)
	}
	settings := map[string]interface{}{
		"parse_mode":          feishucore.ParseModeBlocks,
		"skip_url_validation": s.allowLoopbackForTests,
	}
	if strings.TrimSpace(conn.BaseURL) != "" {
		settings["base_url"] = strings.TrimSpace(conn.BaseURL)
	}

	targetID, useDrive := isFeishuDriveTarget(conn.SpaceOrFolderID)
	dsCfg := &types.DataSourceConfig{
		Type:        types.ConnectorTypeFeishu,
		Credentials: credMap,
		Settings:    settings,
	}
	if targetID != "" {
		dsCfg.ResourceIDs = []string{targetID}
	}

	region := feishucore.RegionFeishu
	if useDrive {
		region = feishucore.RegionFeishuDrive
		dsCfg.Type = types.ConnectorTypeFeishuDrive
	}
	feishuCfg, cfgErr := feishucore.ParseFeishuConfig(dsCfg, region)
	if cfgErr != nil {
		return nil, nil, conn.SyncCursor, cfgErr
	}
	feishuCfg.HTTPClient = s.httpClient
	permClient := feishucore.NewClient(feishuCfg)

	var (
		docs       []CloudDocumentSyncPayload
		deletedIDs []string
	)
	collector := &cloudStreamCollector{
		onEmit: func(emitCtx context.Context, item types.FetchedItem) error {
			if item.IsDeleted {
				deletedIDs = append(deletedIDs, item.ExternalID)
				return nil
			}
			payload := CloudDocumentSyncPayload{
				ExternalDocID: item.ExternalID,
				Title:         item.Title,
				Content:       string(item.Content),
				ACLMode:       types.DocumentACLModeInherit,
			}
			objToken := firstNonEmptyTrimmed(
				item.Metadata["obj_token"],
				item.Metadata["file_token"],
				extractTrailingToken(item.ExternalID),
			)
			objType := firstNonEmptyTrimmed(item.Metadata["obj_type"], "docx")
			if members, restricted, _ := permClient.GetDrivePermissionMembers(emitCtx, objToken, objType); restricted {
				payload.ACLMode = types.DocumentACLModeRestricted
				for _, m := range members {
					mid := strings.TrimSpace(m.MemberID)
					if mid == "" {
						continue
					}
					switch strings.ToLower(strings.TrimSpace(m.MemberType)) {
					case "department_id", "open_department_id", "chat_id":
						s.mapExternalDeptPermission(emitCtx, "feishu", mid, &payload)
					default:
						payload.AllowedExternalIDs = append(payload.AllowedExternalIDs, "feishu:"+mid)
					}
				}
			}
			docs = append(docs, payload)
			return nil
		},
	}

	var (
		nextCur *types.SyncCursor
		syncErr error
	)
	if useDrive {
		driveConn := feishudrive.NewDriveConnector(region).WithHTTPClient(s.httpClient, s.allowLoopbackForTests)
		nextCur, syncErr = driveConn.FetchStream(ctx, dsCfg, prevCursor, collector)
	} else {
		wikiConn := feishuwiki.NewConnector(region).WithHTTPClient(s.httpClient, s.allowLoopbackForTests)
		if len(dsCfg.ResourceIDs) == 0 {
			spaces, listErr := wikiConn.ListResources(ctx, dsCfg, "")
			if listErr != nil {
				return nil, nil, conn.SyncCursor, listErr
			}
			for _, sp := range spaces {
				if sp.ExternalID != "" {
					dsCfg.ResourceIDs = append(dsCfg.ResourceIDs, sp.ExternalID)
				}
			}
		}
		if len(dsCfg.ResourceIDs) > 0 {
			nextCur, syncErr = wikiConn.FetchStream(ctx, dsCfg, prevCursor, collector)
		}
	}
	if syncErr != nil {
		return nil, nil, conn.SyncCursor, syncErr
	}
	if nextCur == nil {
		nextCur = collector.latestCursor
	}
	return docs, deletedIDs, encodeConnectorSyncCursor(nextCur, conn.SyncCursor), nil
}

func (s *CloudConnectorService) syncDingTalkDocs(
	ctx context.Context,
	conn *types.CloudKnowledgeConnector,
	creds *types.CloudConnectorCredentials,
	prevCursor *types.SyncCursor,
) ([]CloudDocumentSyncPayload, []string, string, error) {
	operatorID := firstNonEmptyTrimmed(creds.Username, conn.CreatedBy, "system")
	dsCfg := &types.DataSourceConfig{
		Type: types.ConnectorTypeDingTalk,
		Credentials: map[string]interface{}{
			"client_id":     strings.TrimSpace(creds.AppID),
			"client_secret": strings.TrimSpace(creds.AppSecret),
			"api_token":     strings.TrimSpace(creds.APIToken),
			"operator_id":   operatorID,
		},
		Settings: map[string]interface{}{
			"skip_url_validation":    s.allowLoopbackForTests,
			"include_uploaded_files": false,
		},
	}
	if strings.TrimSpace(conn.BaseURL) != "" {
		dsCfg.Settings["base_url"] = strings.TrimSpace(conn.BaseURL)
	}
	if target := strings.TrimSpace(conn.SpaceOrFolderID); target != "" {
		dsCfg.ResourceIDs = []string{target}
	}

	dtConn := dingtalk.NewConnectorWithHTTPClient(s.httpClient, s.allowLoopbackForTests)
	items, nextCur, err := dtConn.FetchIncremental(ctx, dsCfg, prevCursor)
	if err != nil {
		return nil, nil, conn.SyncCursor, err
	}

	var (
		docs       []CloudDocumentSyncPayload
		deletedIDs []string
	)
	for _, item := range items {
		if item.IsDeleted {
			deletedIDs = append(deletedIDs, item.ExternalID)
			continue
		}
		payload := CloudDocumentSyncPayload{
			ExternalDocID: item.ExternalID,
			Title:         item.Title,
			Content:       string(item.Content),
			ACLMode:       types.DocumentACLModeInherit,
		}
		nodeID := firstNonEmptyTrimmed(item.Metadata["node_id"], extractTrailingToken(item.ExternalID))
		if members, restricted := dingtalk.QueryNodePermissions(
			ctx, dsCfg, s.httpClient, s.allowLoopbackForTests, nodeID,
		); restricted {
			payload.ACLMode = types.DocumentACLModeRestricted
			for _, m := range members {
				if m.DepartmentID > 0 || strings.EqualFold(m.Type, "DEPARTMENT") {
					extDeptID := strings.TrimSpace(m.ID)
					if m.DepartmentID > 0 {
						extDeptID = strconv.FormatUint(m.DepartmentID, 10)
					}
					if extDeptID != "" {
						s.mapExternalDeptPermission(ctx, "dingtalk", extDeptID, &payload)
					}
				} else if uid := strings.TrimSpace(m.ID); uid != "" {
					payload.AllowedExternalIDs = append(payload.AllowedExternalIDs, "dingtalk:"+uid)
				}
			}
		}
		docs = append(docs, payload)
	}
	return docs, deletedIDs, encodeConnectorSyncCursor(nextCur, conn.SyncCursor), nil
}

func (s *CloudConnectorService) syncConfluenceDocs(
	ctx context.Context,
	conn *types.CloudKnowledgeConnector,
	creds *types.CloudConnectorCredentials,
	prevCursor *types.SyncCursor,
) ([]CloudDocumentSyncPayload, []string, string, error) {
	baseURL := strings.TrimSpace(conn.BaseURL)
	if baseURL == "" {
		return nil, nil, conn.SyncCursor, apperrors.NewBadRequestError("confluence connector requires base_url")
	}
	parsed, parseErr := url.Parse(baseURL)
	isCloud := parseErr == nil && parsed != nil &&
		(strings.EqualFold(parsed.Hostname(), "atlassian.net") ||
			strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".atlassian.net"))

	credMap := map[string]interface{}{}
	settings := map[string]interface{}{
		"base_url": baseURL,
	}
	secret := firstNonEmptyTrimmed(creds.APIToken, creds.AppSecret)
	username := strings.TrimSpace(creds.Username)
	switch {
	case isCloud:
		settings["edition"] = "cloud"
		credMap["username"] = username
		credMap["api_token"] = secret
	case username != "":
		settings["edition"] = "server"
		credMap["username"] = username
		credMap["password"] = firstNonEmptyTrimmed(creds.AppSecret, creds.APIToken)
	default:
		settings["edition"] = "server"
		credMap["token"] = secret
	}

	dsCfg := &types.DataSourceConfig{
		Type:        types.ConnectorTypeConfluence,
		Credentials: credMap,
		Settings:    settings,
	}
	confConn := confluence.NewConnectorWithHTTPClient(s.httpClient, s.allowLoopbackForTests)

	targetSpace := strings.TrimSpace(conn.SpaceOrFolderID)
	spaces, listErr := confConn.ListResources(ctx, dsCfg, "")
	if listErr != nil {
		return nil, nil, conn.SyncCursor, listErr
	}
	if targetSpace == "" {
		for _, sp := range spaces {
			if sp.ExternalID != "" {
				dsCfg.ResourceIDs = append(dsCfg.ResourceIDs, sp.ExternalID)
			}
		}
	} else {
		matched := false
		for _, sp := range spaces {
			spaceKey, _ := sp.Metadata["space_key"].(string)
			if sp.ExternalID == targetSpace || strings.EqualFold(spaceKey, targetSpace) {
				dsCfg.ResourceIDs = []string{sp.ExternalID}
				matched = true
				break
			}
		}
		if !matched {
			dsCfg.ResourceIDs = []string{targetSpace}
		}
	}

	var (
		docs       []CloudDocumentSyncPayload
		deletedIDs []string
	)
	collector := &cloudStreamCollector{
		onEmit: func(emitCtx context.Context, item types.FetchedItem) error {
			if item.IsDeleted {
				deletedIDs = append(deletedIDs, item.ExternalID)
				return nil
			}
			payload := CloudDocumentSyncPayload{
				ExternalDocID: item.ExternalID,
				Title:         item.Title,
				Content:       string(item.Content),
				ACLMode:       types.DocumentACLModeInherit,
			}
			pageID := firstNonEmptyTrimmed(item.Metadata["page_id"], extractTrailingToken(item.ExternalID))
			if allowedExt, restricted := confConn.QueryPageRestrictedUsers(emitCtx, dsCfg, pageID); restricted {
				payload.ACLMode = types.DocumentACLModeRestricted
				payload.AllowedExternalIDs = allowedExt
			}
			docs = append(docs, payload)
			return nil
		},
	}

	var (
		nextCur *types.SyncCursor
		syncErr error
	)
	if len(dsCfg.ResourceIDs) > 0 {
		nextCur, syncErr = confConn.FetchStream(ctx, dsCfg, prevCursor, collector)
		if syncErr != nil {
			return nil, nil, conn.SyncCursor, syncErr
		}
	}
	if nextCur == nil {
		nextCur = collector.latestCursor
	}
	return docs, deletedIDs, encodeConnectorSyncCursor(nextCur, conn.SyncCursor), nil
}

func (s *CloudConnectorService) syncWeComDriveDocs(
	ctx context.Context,
	conn *types.CloudKnowledgeConnector,
	creds *types.CloudConnectorCredentials,
	prevCursor *types.SyncCursor,
) ([]CloudDocumentSyncPayload, []string, string, error) {
	dsCfg := &types.DataSourceConfig{
		Type: types.ConnectorTypeWeComDrive,
		Credentials: map[string]interface{}{
			"corp_id":     strings.TrimSpace(creds.AppID),
			"corp_secret": strings.TrimSpace(creds.AppSecret),
			"api_token":   strings.TrimSpace(creds.APIToken),
		},
		Settings: map[string]interface{}{},
	}
	if strings.TrimSpace(conn.BaseURL) != "" {
		dsCfg.Settings["base_url"] = strings.TrimSpace(conn.BaseURL)
	}
	if target := strings.TrimSpace(conn.SpaceOrFolderID); target != "" {
		dsCfg.ResourceIDs = []string{target}
	}

	wcConn := wecom_drive.NewConnector().WithHTTPClient(s.httpClient, s.allowLoopbackForTests)
	var (
		docs       []CloudDocumentSyncPayload
		deletedIDs []string
	)
	collector := &cloudStreamCollector{
		onEmit: func(emitCtx context.Context, item types.FetchedItem) error {
			if item.IsDeleted {
				deletedIDs = append(deletedIDs, item.ExternalID)
				return nil
			}
			mode := firstNonEmptyTrimmed(item.Metadata["acl_mode"], types.DocumentACLModeInherit)
			var extIDs []string
			if raw := item.Metadata["allowed_external_ids"]; raw != "" {
				_ = json.Unmarshal([]byte(raw), &extIDs)
			}
			var rawDeptIDs []uint64
			if raw := item.Metadata["allowed_dept_ids"]; raw != "" {
				_ = json.Unmarshal([]byte(raw), &rawDeptIDs)
			}
			payload := CloudDocumentSyncPayload{
				ExternalDocID:      item.ExternalID,
				Title:              item.Title,
				Content:            string(item.Content),
				ACLMode:            mode,
				AllowedExternalIDs: extIDs,
			}
			for _, rawDeptID := range rawDeptIDs {
				if rawDeptID > 0 {
					s.mapExternalDeptPermission(emitCtx, "wecom", strconv.FormatUint(rawDeptID, 10), &payload)
				}
			}
			docs = append(docs, payload)
			return nil
		},
	}

	nextCur, err := wcConn.FetchStream(ctx, dsCfg, prevCursor, collector)
	if err != nil {
		return nil, nil, conn.SyncCursor, fmt.Errorf("wecom_drive sync failed: %w", err)
	}
	if nextCur == nil {
		nextCur = collector.latestCursor
	}
	return docs, deletedIDs, encodeConnectorSyncCursor(nextCur, conn.SyncCursor), nil
}

func (s *CloudConnectorService) mapExternalDeptPermission(
	ctx context.Context, source, externalDeptID string, payload *CloudDocumentSyncPayload,
) {
	mid := strings.TrimSpace(externalDeptID)
	if mid == "" || payload == nil {
		return
	}
	if s != nil && s.repo != nil {
		if localTenantID, ok, err := s.repo.ResolveExternalDeptTenantID(ctx, source, mid); err == nil && ok && localTenantID > 0 {
			for _, existing := range payload.AllowedDeptIDs {
				if existing == localTenantID {
					return
				}
			}
			payload.AllowedDeptIDs = append(payload.AllowedDeptIDs, localTenantID)
			return
		}
	}
	// Fail-closed: never place raw external integer department IDs into internal AllowedDeptIDs
	// where they could collide with unrelated local tenants.id rows (PROD-P0-01).
	token := strings.ToLower(strings.TrimSpace(source)) + "_dept:" + mid
	payload.AllowedExternalIDs = append(payload.AllowedExternalIDs, token)
}

func extractTrailingToken(externalID string) string {
	trimmed := strings.TrimSpace(externalID)
	if idx := strings.LastIndex(trimmed, ":"); idx >= 0 && idx+1 < len(trimmed) {
		return trimmed[idx+1:]
	}
	return trimmed
}

var _ datasource.StreamHandler = (*cloudStreamCollector)(nil)
