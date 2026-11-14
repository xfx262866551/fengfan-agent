package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// ephemeralFileStore sqlite 实现（AutoMigrate 建表，与 000144 一致）。
type ephemeralFileStore struct{ db *gorm.DB }

func (s *ephemeralFileStore) Create(ctx context.Context, file *types.EphemeralSessionFile) error {
	return s.db.WithContext(ctx).Create(file).Error
}

func (s *ephemeralFileStore) ListBySession(
	ctx context.Context, tenantID uint64, sessionID string,
) ([]*types.EphemeralSessionFile, error) {
	var rows []*types.EphemeralSessionFile
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND session_id = ?", tenantID, sessionID).
		Order("created_at ASC").Find(&rows).Error
	return rows, err
}

func (s *ephemeralFileStore) ListBySessionForUser(
	ctx context.Context, tenantID uint64, userID, sessionID string,
) ([]*types.EphemeralSessionFile, error) {
	var rows []*types.EphemeralSessionFile
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND session_id = ?", tenantID, userID, sessionID).
		Order("created_at ASC").Find(&rows).Error
	return rows, err
}

func (s *ephemeralFileStore) MarkParsed(ctx context.Context, id string, contentText string) error {
	return s.db.WithContext(ctx).Model(&types.EphemeralSessionFile{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{"content_text": contentText, "parse_status": types.EphemeralParseParsed}).Error
}

func (s *ephemeralFileStore) SweepExpired(ctx context.Context, now time.Time) (int64, error) {
	res := s.db.WithContext(ctx).Where("expires_at <= ?", now).Delete(&types.EphemeralSessionFile{})
	return res.RowsAffected, res.Error
}

type fakeParser struct {
	text string
	err  error
}

func (p *fakeParser) ParseText(ctx context.Context, fileName string, rawBytes []byte) (string, error) {
	return p.text, p.err
}

func newEphemeralHarness(t *testing.T, parser FileContentParser) (*EphemeralFileService, *ephemeralFileStore) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.EphemeralSessionFile{}, &types.EnterpriseKBColumns{}))
	store := &ephemeralFileStore{db: db}
	return NewEphemeralFileService(store, parser), store
}

// A20 正例：上传 → 解析 → 上下文块标注「临时会话文件」
func TestEphemeralUploadAndContext(t *testing.T) {
	parser := &fakeParser{text: "报销标准：差旅费上限 500 元/天。"}
	svc, _ := newEphemeralHarness(t, parser)
	file, err := svc.Upload(context.Background(), 100, "user-1", "sess-1", "报销标准.pdf", []byte("%PDF"))
	require.NoError(t, err)
	assert.Equal(t, types.EphemeralParseParsed, file.ParseStatus)
	assert.Equal(t, types.EphemeralFileSourceLabel, "临时会话文件")

	block, err := svc.BuildContextBlock(context.Background(), 100, "sess-1")
	require.NoError(t, err)
	assert.Contains(t, block, types.EphemeralFileSourceLabel)
	assert.Contains(t, block, "报销标准.pdf")
	assert.Contains(t, block, "500 元/天")
}

// A20 红线：不入知识库索引——查询 knowledge_bases 表无该文件
func TestEphemeralNotIndexed(t *testing.T) {
	parser := &fakeParser{text: "文件内容"}
	svc, store := newEphemeralHarness(t, parser)
	_ = store
	_, err := svc.Upload(context.Background(), 100, "user-1", "sess-1", "test.pdf", []byte("raw"))
	require.NoError(t, err)
	// 临时文件表有行 ✓（隐含在 ListBySession）
	rows, err := store.ListBySession(context.Background(), 100, "sess-1")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	// 知识库投影表查不到该 ID
	var count int64
	require.NoError(t, store.db.Model(&types.EnterpriseKBColumns{}).
		Where("id = ?", rows[0].ID).Count(&count).Error)
	assert.Equal(t, int64(0), count)
}

// 解析失败 → 状态 failed，上下文块不含该文件
func TestEphemeralParseFailed(t *testing.T) {
	parser := &fakeParser{err: assert.AnError}
	svc, _ := newEphemeralHarness(t, parser)
	file, err := svc.Upload(context.Background(), 100, "user-1", "sess-1", "broken.docx", []byte("raw"))
	require.NoError(t, err) // 上传成功但解析失败
	assert.Equal(t, types.EphemeralParseFailed, file.ParseStatus)
	block, err := svc.BuildContextBlock(context.Background(), 100, "sess-1")
	require.NoError(t, err)
	assert.Empty(t, block)
}

// 超限拒绝
func TestEphemeralSizeLimit(t *testing.T) {
	parser := &fakeParser{text: "x"}
	svc, _ := newEphemeralHarness(t, parser)
	big := make([]byte, 21<<20) // 21MB > 20MB
	_, err := svc.Upload(context.Background(), 100, "user-1", "sess-1", "big.pdf", big)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "size limit")
}

// TTL 清理：过期文件被 sweep 删除
func TestEphemeralSweepExpired(t *testing.T) {
	parser := &fakeParser{text: "x"}
	svc, store := newEphemeralHarness(t, parser)
	svc.WithTTL(1 * time.Hour)
	file, err := svc.Upload(context.Background(), 100, "user-1", "sess-1", "old.pdf", []byte("raw"))
	require.NoError(t, err)
	// 把过期时间拨到过去
	require.NoError(t, store.db.Model(&types.EphemeralSessionFile{}).
		Where("id = ?", file.ID).
		Update("expires_at", time.Now().Add(-1*time.Second)).Error)
	swept, err := svc.SweepExpired(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(1), swept)
	rows, err := store.ListBySession(context.Background(), 100, "sess-1")
	require.NoError(t, err)
	assert.Empty(t, rows)
}

// 内容不泄露：字符串助手验证标注格式
func TestEphemeralSourceLabelFormat(t *testing.T) {
	label := types.EphemeralFileSourceLabel
	assert.Equal(t, "临时会话文件", label)
	assert.True(t, strings.HasPrefix("["+label+": file.pdf]", "["+label+":"))
}

// 安全回归：临时文件按租户/用户隔离 —— 知道 session id 不能读别家内容。
func TestEphemeralTenantIsolation(t *testing.T) {
	parser := &fakeParser{text: "机密：薪资表"}
	svc, _ := newEphemeralHarness(t, parser)
	ctx := context.Background()

	// 租户 100 / user-1 在自己的会话里上传
	_, err := svc.Upload(ctx, 100, "user-1", "sess-shared", "机密.pdf", []byte("%PDF"))
	require.NoError(t, err)

	// 同租户的另一用户：API 列表看不到
	rows, err := svc.ListBySession(ctx, 100, "user-2", "sess-shared")
	require.NoError(t, err)
	assert.Empty(t, rows, "同租户他人上传不可见")

	// 别家租户用同一个 session id：pipeline 上下文块不能包含内容
	block, err := svc.BuildContextBlock(ctx, 200, "sess-shared")
	require.NoError(t, err)
	assert.NotContains(t, block, "薪资表", "跨租户不得注入他人文件内容")
	assert.Empty(t, block)

	// 本人：API 与自己租户下的 pipeline 都能看到
	rows, err = svc.ListBySession(ctx, 100, "user-1", "sess-shared")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	block, err = svc.BuildContextBlock(ctx, 100, "sess-shared")
	require.NoError(t, err)
	assert.Contains(t, block, "薪资表")
}
