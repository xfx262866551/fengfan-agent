package wecom_drive

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/types"
)

var (
	_ datasource.Connector          = (*Connector)(nil)
	_ datasource.StreamingConnector = (*Connector)(nil)
)

// Connector implements datasource.StreamingConnector for Enterprise WeChat WeDrive.
type Connector struct {
	httpClient        *http.Client
	skipURLValidation bool
}

// NewConnector creates a WeCom WeDrive connector backed by an SSRF-safe HTTP client.
func NewConnector() *Connector {
	return &Connector{}
}

// WithHTTPClient overrides the HTTP client (and optionally skips static URL IP checks for loopback tests).
func (c *Connector) WithHTTPClient(hc *http.Client, skipURLValidation bool) *Connector {
	c.httpClient = hc
	c.skipURLValidation = skipURLValidation
	return c
}

// Type returns the connector type identifier.
func (c *Connector) Type() string {
	return types.ConnectorTypeWeComDrive
}

func (c *Connector) parseConfig(ds *types.DataSourceConfig) (*Config, error) {
	if ds == nil {
		return nil, fmt.Errorf("%w: config is nil", datasource.ErrInvalidConfig)
	}
	raw, err := json.Marshal(ds.Credentials)
	if err != nil {
		return nil, fmt.Errorf("%w: marshal wecom_drive credentials: %v", datasource.ErrInvalidCredentials, err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("%w: decode wecom_drive credentials: %v", datasource.ErrInvalidCredentials, err)
	}
	if cfg.BaseURL == "" && ds.Settings != nil {
		if u, ok := ds.Settings["base_url"].(string); ok {
			cfg.BaseURL = strings.TrimSpace(u)
		}
	}
	cfg.HTTPClient = c.httpClient
	cfg.SkipURLValidation = c.skipURLValidation
	return &cfg, nil
}

// Validate checks connectivity and credentials against WeCom OpenAPI.
func (c *Connector) Validate(ctx context.Context, ds *types.DataSourceConfig) error {
	cfg, err := c.parseConfig(ds)
	if err != nil {
		return err
	}
	cli, err := NewClient(cfg)
	if err != nil {
		return err
	}
	_, err = cli.GetAccessToken(ctx)
	return err
}

// ListResources lists direct files/folders under parentID (or configured root space).
func (c *Connector) ListResources(
	ctx context.Context, ds *types.DataSourceConfig, parentID string,
) ([]types.Resource, error) {
	cfg, err := c.parseConfig(ds)
	if err != nil {
		return nil, err
	}
	cli, err := NewClient(cfg)
	if err != nil {
		return nil, err
	}
	target := strings.TrimSpace(parentID)
	if target == "" && len(ds.ResourceIDs) > 0 {
		target = strings.TrimSpace(ds.ResourceIDs[0])
	}
	items, err := cli.listFolderPages(ctx, target, target)
	if err != nil {
		return nil, err
	}
	out := make([]types.Resource, 0, len(items))
	for _, item := range items {
		resType := "document"
		if item.isFolder() {
			resType = "folder"
		}
		var modAt time.Time
		if item.MTime > 0 {
			modAt = time.Unix(item.MTime, 0)
		}
		out = append(out, types.Resource{
			ExternalID:  item.FileID,
			ParentID:    parentID,
			Name:        item.FileName,
			Type:        resType,
			URL:         item.URL,
			ModifiedAt:  modAt,
			HasChildren: item.isFolder(),
		})
	}
	return out, nil
}

// ResolveResourceAncestors returns nil (flat IDs addressed directly).
func (c *Connector) ResolveResourceAncestors(
	_ context.Context, _ *types.DataSourceConfig, _ []string,
) ([]string, error) {
	return nil, nil
}

// FetchAll syncs all documents under resourceIDs.
func (c *Connector) FetchAll(
	ctx context.Context, ds *types.DataSourceConfig, resourceIDs []string,
) ([]types.FetchedItem, error) {
	cp := *ds
	if len(resourceIDs) > 0 {
		cp.ResourceIDs = resourceIDs
	}
	items, _, err := c.FetchIncremental(ctx, &cp, nil)
	return items, err
}

// FetchIncremental performs mtime-based incremental sync and deletion detection.
func (c *Connector) FetchIncremental(
	ctx context.Context, ds *types.DataSourceConfig, cursor *types.SyncCursor,
) ([]types.FetchedItem, *types.SyncCursor, error) {
	var collected []types.FetchedItem
	nextCur, err := c.FetchStream(ctx, ds, cursor, streamCollector{
		emit: func(_ context.Context, item types.FetchedItem) error {
			collected = append(collected, item)
			return nil
		},
	})
	if err != nil {
		return nil, nil, err
	}
	return collected, nextCur, nil
}

type streamCollector struct {
	emit func(context.Context, types.FetchedItem) error
}

func (s streamCollector) Emit(ctx context.Context, item types.FetchedItem) error {
	return s.emit(ctx, item)
}

func (s streamCollector) Checkpoint(context.Context, *types.SyncCursor) error {
	return nil
}

// FetchStream streams changed/new/deleted WeDrive documents along with serialized ACL metadata.
func (c *Connector) FetchStream(
	ctx context.Context,
	ds *types.DataSourceConfig,
	cursor *types.SyncCursor,
	h datasource.StreamHandler,
) (*types.SyncCursor, error) {
	cfg, err := c.parseConfig(ds)
	if err != nil {
		return nil, err
	}
	cli, err := NewClient(cfg)
	if err != nil {
		return nil, err
	}

	prevMTimes := decodeFileMTimes(cursor)
	nextMTimes := make(map[string]int64, len(prevMTimes))
	roots := ds.ResourceIDs
	if len(roots) == 0 {
		roots = []string{""}
	}

	seenIDs := make(map[string]struct{})
	for _, root := range roots {
		files, err := cli.ListSpaceFiles(ctx, root)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if _, dup := seenIDs[f.FileID]; dup {
				continue
			}
			seenIDs[f.FileID] = struct{}{}
			nextMTimes[f.FileID] = f.MTime

			if prevMTime, had := prevMTimes[f.FileID]; had && f.MTime > 0 && prevMTime == f.MTime {
				continue
			}
			content, err := cli.DownloadFileContent(ctx, f.FileID)
			if err != nil {
				return nil, err
			}
			acl, aclErr := cli.GetFileACL(ctx, f.FileID)
			if aclErr != nil {
				return nil, aclErr
			}

			meta := map[string]string{
				"acl_mode": acl.ACLMode,
			}
			if len(acl.AllowedExternalIDs) > 0 {
				if raw, mErr := json.Marshal(acl.AllowedExternalIDs); mErr == nil {
					meta["allowed_external_ids"] = string(raw)
				}
			}
			if len(acl.AllowedDeptIDs) > 0 {
				if raw, mErr := json.Marshal(acl.AllowedDeptIDs); mErr == nil {
					meta["allowed_dept_ids"] = string(raw)
				}
			}

			title := strings.TrimSpace(f.FileName)
			if title == "" {
				title = f.FileID
			}
			var updatedAt time.Time
			if f.MTime > 0 {
				updatedAt = time.Unix(f.MTime, 0)
			}
			item := types.FetchedItem{
				ExternalID:       f.FileID,
				Title:            title,
				Content:          content,
				ContentType:      "text/markdown",
				FileName:         title,
				URL:              f.URL,
				UpdatedAt:        updatedAt,
				Metadata:         meta,
				SourceResourceID: root,
			}
			if err := h.Emit(ctx, item); err != nil {
				return nil, err
			}
		}
	}

	for oldID := range prevMTimes {
		if _, stillPresent := seenIDs[oldID]; !stillPresent {
			if err := h.Emit(ctx, types.FetchedItem{
				ExternalID: oldID,
				IsDeleted:  true,
			}); err != nil {
				return nil, err
			}
		}
	}

	encoded := make(map[string]interface{}, len(nextMTimes))
	for k, v := range nextMTimes {
		encoded[k] = strconv.FormatInt(v, 10)
	}
	nextCursor := &types.SyncCursor{
		LastSyncTime: time.Now().UTC(),
		ConnectorCursor: map[string]interface{}{
			"file_mtimes": encoded,
		},
	}
	_ = h.Checkpoint(ctx, nextCursor)
	return nextCursor, nil
}

func decodeFileMTimes(cursor *types.SyncCursor) map[string]int64 {
	out := make(map[string]int64)
	if cursor == nil || cursor.ConnectorCursor == nil {
		return out
	}
	rawMap, ok := cursor.ConnectorCursor["file_mtimes"].(map[string]interface{})
	if !ok {
		return out
	}
	for k, v := range rawMap {
		switch tv := v.(type) {
		case string:
			if n, err := strconv.ParseInt(tv, 10, 64); err == nil {
				out[k] = n
			}
		case float64:
			out[k] = int64(tv)
		case int64:
			out[k] = tv
		}
	}
	return out
}
