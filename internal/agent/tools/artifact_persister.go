package tools

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"path/filepath"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ToolArtifactSourcePrefix 标记由内置工具（而非沙箱）直接落盘的产物来源前缀。
const ToolArtifactSourcePrefix = "tool://"

// ToolArtifactPersistInput 描述内置工具（生图、公文工作流等）要持久化的字节产物。
type ToolArtifactPersistInput struct {
	SessionID          string
	AssistantMessageID string
	TenantID           uint64
	FileName           string
	FileType           string
	SourcePath         string
	Data               []byte
}

// ToolArtifactPersister 将内置工具生成的字节保存到租户 FileService 并写入 message_artifacts 表，
// 同时支持按会话读取最近一条图片产物（用于进程重启后 reference_image="last" 回退）。
type ToolArtifactPersister interface {
	PersistArtifact(ctx context.Context, in ToolArtifactPersistInput) (*types.MessageArtifact, error)
	LoadLastSessionImage(ctx context.Context, sessionID string) (dataURI string, size string, err error)
}

// ToolArtifactFileServiceResolver resolves the storage FileService and backend
// ID for a tenant when writing or reading tool-produced artifacts.
// preferredBackendID is non-empty on reads when the ResourceCatalog recorded a
// specific StorageBackendID for the object.
type ToolArtifactFileServiceResolver func(
	ctx context.Context, tenantID uint64, preferredBackendID string,
) (interfaces.FileService, string, error)

// DBToolArtifactPersister 是基于 FileService 与 GORM message_artifacts 表的默认实现。
type DBToolArtifactPersister struct {
	fileService         interfaces.FileService
	fileServiceResolver ToolArtifactFileServiceResolver
	db                  *gorm.DB
	resourceCatalog     interfaces.ResourceCatalog
}

// NewDBToolArtifactPersister 构造工具产物持久化器。fileService 为 nil 时返回 nil。
func NewDBToolArtifactPersister(fileService interfaces.FileService, db *gorm.DB) *DBToolArtifactPersister {
	if fileService == nil {
		return nil
	}
	return &DBToolArtifactPersister{
		fileService: fileService,
		db:          db,
	}
}

// WithFileServiceResolver 注入租户存储后端解析器，使内置工具落盘与沙箱采集/下载
// 共用同一套租户自定义对象存储（MinIO/OSS/COS）隔离路由。
func (p *DBToolArtifactPersister) WithFileServiceResolver(
	resolver ToolArtifactFileServiceResolver,
) *DBToolArtifactPersister {
	if p != nil {
		p.fileServiceResolver = resolver
	}
	return p
}

func (p *DBToolArtifactPersister) resolveFileService(
	ctx context.Context, tenantID uint64, preferredBackendID string,
) (interfaces.FileService, string) {
	if p == nil {
		return nil, ""
	}
	if p.fileServiceResolver != nil && tenantID != 0 {
		if fs, backendID, err := p.fileServiceResolver(ctx, tenantID, preferredBackendID); err == nil && fs != nil {
			return fs, backendID
		} else if err != nil {
			logger.Warnf(ctx, "[ToolArtifactPersister] resolve tenant file service failed (tenant=%d backend=%s), falling back to default: %v",
				tenantID, preferredBackendID, err)
		}
	}
	return p.fileService, preferredBackendID
}

// WithResourceCatalog 注入 ResourceCatalog，用于在持久化产物时登记资源并绑定消息归属。
func (p *DBToolArtifactPersister) WithResourceCatalog(catalog interfaces.ResourceCatalog) *DBToolArtifactPersister {
	if p != nil {
		p.resourceCatalog = catalog
	}
	return p
}

// PersistArtifact 将字节写入 FileService，并在有会话/消息上下文时同步写入 message_artifacts 表。
func (p *DBToolArtifactPersister) PersistArtifact(
	ctx context.Context, in ToolArtifactPersistInput,
) (*types.MessageArtifact, error) {
	if p == nil || p.fileService == nil {
		return nil, fmt.Errorf("artifact persister file service is not configured")
	}
	if len(in.Data) == 0 {
		return nil, fmt.Errorf("artifact data is empty")
	}

	meta, _ := ToolExecFromContext(ctx)
	sessionID := strings.TrimSpace(in.SessionID)
	messageID := strings.TrimSpace(in.AssistantMessageID)
	if meta != nil {
		if sessionID == "" {
			sessionID = strings.TrimSpace(meta.SessionID)
		}
		if messageID == "" {
			messageID = strings.TrimSpace(meta.AssistantMessageID)
		}
	}

	tenantID := in.TenantID
	if tenantID == 0 {
		if tid, ok := types.TenantIDFromContext(ctx); ok && tid != 0 {
			tenantID = tid
		}
	}

	fileName := sanitizeArtifactFileName(in.FileName)
	ext := strings.ToLower(strings.TrimSpace(in.FileType))
	if ext == "" {
		ext = strings.ToLower(filepath.Ext(fileName))
	}
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if ext != "" && !strings.HasSuffix(strings.ToLower(fileName), ext) {
		fileName += ext
	}

	sourcePath := strings.TrimSpace(in.SourcePath)
	if sourcePath == "" {
		sourcePath = ToolArtifactSourcePrefix + fileName
	}
	isDocWorkflowArtifact := isDocumentWorkflowArtifactSourcePath(sourcePath)

	storagePrefix := "artifact_"
	if isDocWorkflowArtifact {
		// Document workflow drafts must only be exported through approval-gated
		// DownloadMessageArtifact, never via generic /files or message /files proxy.
		storagePrefix = DocumentWorkflowGatedStoragePrefix
	}
	storageName := storagePrefix + uuid.NewString() + "_" + fileName
	fs, backendID := p.resolveFileService(ctx, tenantID, "")
	if fs == nil {
		return nil, fmt.Errorf("artifact persister file service is not configured")
	}
	storageURL, err := fs.SaveBytes(ctx, in.Data, tenantID, storageName, false)
	if err != nil {
		return nil, fmt.Errorf("save artifact bytes: %w", err)
	}

	sum := sha256.Sum256(in.Data)
	hash := hex.EncodeToString(sum[:])
	if !isDocWorkflowArtifact {
		storageURL = p.ensureResourceBinding(ctx, storageURL, tenantID, backendID, messageID, fileName, ext, hash, int64(len(in.Data)))
	}
	now := time.Now().UTC()

	art := &types.MessageArtifact{
		URL:         storageURL,
		FileName:    fileName,
		FileType:    ext,
		FileSize:    int64(len(in.Data)),
		ContentHash: hash,
		SourcePath:  sourcePath,
		ModTime:     now,
		CreatedAt:   now,
	}

	if p.db != nil && sessionID != "" && messageID != "" {
		if err := p.insertArtifactRow(ctx, sessionID, messageID, art); err != nil {
			logger.Warnf(ctx, "[ToolArtifactPersister] insert message_artifacts row failed: session=%s message=%s err=%v",
				sessionID, messageID, err)
		}
	}

	return art, nil
}

// DocumentWorkflowGatedStoragePrefix marks persisted draft blobs belonging to
// submit_document_workflow so generic /files proxies refuse direct unapproved reads.
const DocumentWorkflowGatedStoragePrefix = "docwf_gated_artifact_"

func isDocumentWorkflowArtifactSourcePath(sourcePath string) bool {
	return strings.HasPrefix(strings.TrimSpace(sourcePath), ToolArtifactSourcePrefix+"submit_document_workflow/")
}

func (p *DBToolArtifactPersister) ensureResourceBinding(
	ctx context.Context,
	storageURL string,
	tenantID uint64,
	storageBackendID, messageID, fileName, ext, contentHash string,
	size int64,
) string {
	if p == nil || p.resourceCatalog == nil || strings.TrimSpace(storageURL) == "" {
		return storageURL
	}
	if _, isHandle := types.ParseResourcePath(storageURL); !isHandle && tenantID != 0 {
		ref, err := p.resourceCatalog.Register(
			ctx, tenantID, storageURL, toolArtifactResourceMeta(storageBackendID, fileName, ext, contentHash, size),
		)
		if err != nil {
			logger.Warnf(ctx, "[ToolArtifactPersister] register resource failed: path=%s err=%v", storageURL, err)
		} else if ref != "" {
			storageURL = ref
		}
	}
	if messageID != "" {
		if _, isHandle := types.ParseResourcePath(storageURL); isHandle {
			if err := p.resourceCatalog.Bind(
				ctx, storageURL, types.ResourceOwnerMessage, messageID, types.ResourceRelationArtifact,
			); err != nil {
				logger.Warnf(ctx, "[ToolArtifactPersister] bind artifact resource failed: message=%s ref=%s err=%v",
					messageID, storageURL, err)
			}
		}
	}
	return storageURL
}

func toolArtifactResourceMeta(
	storageBackendID, fileName, ext, contentHash string, size int64,
) interfaces.ResourceRegistration {
	mimeType := mime.TypeByExtension(strings.ToLower(ext))
	if mimeType == "" {
		mimeType = mime.TypeByExtension(strings.ToLower(filepath.Ext(fileName)))
	}
	kind := "file"
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		kind = "image"
	case strings.HasPrefix(mimeType, "audio/"):
		kind = "audio"
	case strings.HasPrefix(mimeType, "video/"):
		kind = "video"
	}
	return interfaces.ResourceRegistration{
		StorageBackendID: storageBackendID,
		Kind:             kind,
		MimeType:         mimeType,
		OriginalName:     filepath.Base(fileName),
		Size:             size,
		ContentHash:      contentHash,
		Temporary:        false,
	}
}

func (p *DBToolArtifactPersister) insertArtifactRow(
	ctx context.Context, sessionID, messageID string, art *types.MessageArtifact,
) error {
	return p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing types.MessageArtifactRecord
		err := tx.Where("message_id = ? AND url = ? AND deleted_at IS NULL", messageID, art.URL).
			Take(&existing).Error
		if err == nil {
			return nil
		}
		var maxPos int
		if err := tx.Model(&types.MessageArtifactRecord{}).
			Where("message_id = ?", messageID).
			Select("COALESCE(MAX(position), -1)").
			Scan(&maxPos).Error; err != nil {
			return err
		}
		row := types.MessageArtifactRecord{
			ID:          uuid.NewString(),
			SessionID:   sessionID,
			MessageID:   messageID,
			Position:    maxPos + 1,
			URL:         art.URL,
			FileName:    art.FileName,
			FileType:    art.FileType,
			FileSize:    art.FileSize,
			ContentHash: art.ContentHash,
			SourcePath:  art.SourcePath,
			ModTime:     types.FormatArtifactModTime(art.ModTime),
			CreatedAt:   art.CreatedAt,
		}
		return tx.Create(&row).Error
	})
}

var imageArtifactExtensions = []string{".png", ".jpg", ".jpeg", ".webp", ".gif"}

// LoadLastSessionImage 从 message_artifacts 表读取本会话最近一条未删除的图片产物，
// 并从 FileService 读取字节编码为 data URI，供进程重启后 reference_image="last" 回退改图。
func (p *DBToolArtifactPersister) LoadLastSessionImage(
	ctx context.Context, sessionID string,
) (string, string, error) {
	if p == nil || p.db == nil || p.fileService == nil {
		return "", "", fmt.Errorf("artifact persister is not fully configured")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return "", "", fmt.Errorf("session_id is required")
	}

	var row types.MessageArtifactRecord
	// 优先关联未软删的 messages 表（排除已回滚/删除的消息产物）。
	err := p.db.WithContext(ctx).
		Table("message_artifacts AS ma").
		Select("ma.*").
		Joins("LEFT JOIN messages m ON m.id = ma.message_id").
		Where("ma.session_id = ? AND ma.deleted_at IS NULL AND (m.id IS NULL OR m.deleted_at IS NULL)", sessionID).
		Where("LOWER(ma.file_type) IN ?", imageArtifactExtensions).
		Order("ma.created_at DESC, ma.position DESC").
		Take(&row).Error
	if err != nil {
		// 若测试环境未建 messages 表，回退直接查询 message_artifacts 表。
		fallbackErr := p.db.WithContext(ctx).
			Where("session_id = ? AND deleted_at IS NULL AND LOWER(file_type) IN ?", sessionID, imageArtifactExtensions).
			Order("created_at DESC, position DESC").
			Take(&row).Error
		if fallbackErr != nil {
			return "", "", fallbackErr
		}
	}
	if strings.TrimSpace(row.URL) == "" {
		return "", "", fmt.Errorf("artifact storage url is empty")
	}

	readTenantID, _ := types.TenantIDFromContext(ctx)
	preferredBackendID := ""
	targetPath := row.URL
	if p.resourceCatalog != nil {
		if _, ok := types.ParseResourcePath(row.URL); ok {
			if physical, res, resolveErr := p.resourceCatalog.ResolvePath(ctx, row.URL); resolveErr == nil {
				if res != nil {
					if res.TenantID != 0 {
						readTenantID = res.TenantID
					}
					preferredBackendID = res.StorageBackendID
				}
				if physical != "" {
					targetPath = physical
				}
			}
		}
	}
	fs, _ := p.resolveFileService(ctx, readTenantID, preferredBackendID)
	if fs == nil {
		fs = p.fileService
	}
	reader, err := fs.GetFile(ctx, row.URL)
	if err != nil && targetPath != "" && targetPath != row.URL {
		reader, err = fs.GetFile(ctx, targetPath)
	}
	if err != nil {
		return "", "", fmt.Errorf("read artifact file %s: %w", row.URL, err)
	}
	defer reader.Close()

	const maxPersistedArtifactReadBytes = 64 << 20
	raw, err := io.ReadAll(io.LimitReader(reader, maxPersistedArtifactReadBytes+1))
	if err != nil {
		return "", "", fmt.Errorf("read artifact bytes: %w", err)
	}
	if int64(len(raw)) > maxPersistedArtifactReadBytes {
		return "", "", fmt.Errorf("artifact file exceeds maximum allowed size (%d bytes)", maxPersistedArtifactReadBytes)
	}
	if len(raw) == 0 {
		return "", "", fmt.Errorf("artifact file is empty")
	}

	mediaType := mediaTypeFromExt(row.FileType)
	dataURI := "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(raw)
	return dataURI, "", nil
}

func mediaTypeFromExt(ext string) string {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "image/png"
	}
}

func extFromMediaType(mediaType string) string {
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	switch {
	case strings.Contains(mt, "jpeg") || strings.Contains(mt, "jpg"):
		return ".jpg"
	case strings.Contains(mt, "webp"):
		return ".webp"
	case strings.Contains(mt, "gif"):
		return ".gif"
	default:
		return ".png"
	}
}

func sanitizeArtifactFileName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "artifact"
	}
	var b strings.Builder
	for _, r := range name {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\r', '\n', '\t', 0:
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	res := strings.Trim(b.String(), " ._")
	if res == "" {
		return "artifact"
	}
	runes := []rune(res)
	if len(runes) > 80 {
		res = string(runes[:80])
	}
	return res
}

// ExtractToolArtifactsFromSteps 从本回合的 AgentStep 列表中提取内置工具生成的 MessageArtifact。
// 在 SanitizeAgentStepsForStorage 剥离 tool_artifact 前调用，使完整回合流程与无沙箱部署均能把
// 工具产物汇聚到 Message.Artifacts 与 SSE complete 事件中。
func ExtractToolArtifactsFromSteps(steps []types.AgentStep) types.MessageArtifacts {
	if len(steps) == 0 {
		return nil
	}
	var out types.MessageArtifacts
	seen := make(map[string]struct{})
	for _, step := range steps {
		for _, tc := range step.ToolCalls {
			if tc.Result == nil || !tc.Result.Success || tc.Result.Data == nil {
				continue
			}
			art, ok := extractArtifactFromToolData(tc.Result.Data)
			if !ok || strings.TrimSpace(art.URL) == "" {
				continue
			}
			if _, dup := seen[art.URL]; dup {
				continue
			}
			seen[art.URL] = struct{}{}
			out = append(out, art)
		}
	}
	return out
}

func extractArtifactFromToolData(data map[string]interface{}) (types.MessageArtifact, bool) {
	raw, ok := data["tool_artifact"]
	if !ok || raw == nil {
		return types.MessageArtifact{}, false
	}
	switch v := raw.(type) {
	case *types.MessageArtifact:
		if v != nil {
			return *v, true
		}
	case types.MessageArtifact:
		return v, true
	case map[string]interface{}:
		url := stringField(v, "url")
		if url == "" {
			return types.MessageArtifact{}, false
		}
		return types.MessageArtifact{
			URL:         url,
			FileName:    stringField(v, "file_name"),
			FileType:    stringField(v, "file_type"),
			FileSize:    int64(intField(v, "file_size")),
			ContentHash: stringField(v, "content_hash"),
			SourcePath:  stringField(v, "source_path"),
			CreatedAt:   time.Now().UTC(),
		}, true
	}
	return types.MessageArtifact{}, false
}
