package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// EphemeralFileStore 临时文件存储端口（实现见 repository）。
type EphemeralFileStore interface {
	Create(ctx context.Context, file *types.EphemeralSessionFile) error
	// ListBySession 按租户+会话查询（pipeline 上下文注入用）。
	ListBySession(ctx context.Context, tenantID uint64, sessionID string) ([]*types.EphemeralSessionFile, error)
	// ListBySessionForUser 按租户+用户+会话查询（API 展示用）。
	ListBySessionForUser(ctx context.Context, tenantID uint64, userID, sessionID string) ([]*types.EphemeralSessionFile, error)
	MarkParsed(ctx context.Context, id string, contentText string) error
	SweepExpired(ctx context.Context, now time.Time) (int64, error)
}

// DocreaderParseParser 是文件解析端口：docreader gRPC 服务的封装
// （生产接线传 docreader 客户端；测试传假实现）。
type FileContentParser interface {
	ParseText(ctx context.Context, fileName string, rawBytes []byte) (text string, err error)
}

// EphemeralFileService 会话级临时文件问答（tasks.md 任务15；A20）。
// 纪律：
//   - 不入知识库索引、不进向量库、不写 chunk 表——与 KB 检索完全隔离；
//   - 引用标注「临时会话文件」（EphemeralFileSourceLabel）；
//   - TTL 到期由 sweep 清理（默认 24h）。
type EphemeralFileService struct {
	store    EphemeralFileStore
	parser   FileContentParser
	ttl      time.Duration
	maxBytes int64
	now      func() time.Time
}

// NewEphemeralFileService constructs the service (default TTL 24h, max 20MB).
func NewEphemeralFileService(store EphemeralFileStore, parser FileContentParser) *EphemeralFileService {
	return &EphemeralFileService{store: store, parser: parser, ttl: 24 * time.Hour, maxBytes: 20 << 20, now: time.Now}
}

// WithTTL overrides the TTL (tests / config tuning).
func (s *EphemeralFileService) WithTTL(d time.Duration) *EphemeralFileService {
	s.ttl = d
	return s
}

// Upload 接收文件→触发解析→存会话文本。不写任何知识库表。
func (s *EphemeralFileService) Upload(
	ctx context.Context, tenantID uint64, userID, sessionID, fileName string, rawBytes []byte,
) (*types.EphemeralSessionFile, error) {
	if int64(len(rawBytes)) > s.maxBytes {
		return nil, errors.New("ephemeral_files: file exceeds size limit")
	}
	file := &types.EphemeralSessionFile{
		ID: uuid.NewString(), TenantID: tenantID, UserID: userID,
		SessionID: sessionID, FileName: fileName,
		FileSizeBytes: int64(len(rawBytes)),
		ParseStatus:   types.EphemeralParsePending,
		ExpiresAt:     s.now().Add(s.ttl),
	}
	text, parseErr := s.parser.ParseText(ctx, fileName, rawBytes)
	if parseErr != nil {
		file.ParseStatus = types.EphemeralParseFailed
		logger.Errorf(ctx, "ephemeral file parse failed: file=%s err=%v", fileName, parseErr)
	} else {
		file.ContentText = text
		file.ParseStatus = types.EphemeralParseParsed
	}
	if err := s.store.Create(ctx, file); err != nil {
		return nil, err
	}
	return file, nil
}

// ListBySession 返回会话内**本人**的临时文件（前端展示 + 引用标注）。
// userID 必填：会话 id 单独不足以读取他人上传内容（跨用户/跨租户隔离）。
func (s *EphemeralFileService) ListBySession(
	ctx context.Context, tenantID uint64, userID, sessionID string,
) ([]*types.EphemeralSessionFile, error) {
	return s.store.ListBySessionForUser(ctx, tenantID, userID, sessionID)
}

// BuildContextBlock 把会话内所有已解析文件拼成上下文块（chat pipeline 调用），
// 每个文件标注「临时会话文件」来源（A20 判定面）。
// 作用域为该会话所属租户：pipeline 内没有终端用户身份，但仍必须按租户隔离，
// 否则一个已知 session id 就能把别家租户的文件注入到本次回答里。
func (s *EphemeralFileService) BuildContextBlock(
	ctx context.Context, tenantID uint64, sessionID string,
) (string, error) {
	files, err := s.store.ListBySession(ctx, tenantID, sessionID)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, f := range files {
		if f.ParseStatus != types.EphemeralParseParsed {
			continue
		}
		sb.WriteString("[" + types.EphemeralFileSourceLabel + ": " + f.FileName + "]\n")
		sb.WriteString(f.ContentText)
		sb.WriteString("\n\n")
	}
	return sb.String(), nil
}

// SweepExpired 清理过期文件（sweep job 调用；对齐 AuditLogRetentionRunner 模式）。
func (s *EphemeralFileService) SweepExpired(ctx context.Context) (int64, error) {
	return s.store.SweepExpired(ctx, s.now())
}
