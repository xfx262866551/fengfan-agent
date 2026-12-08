package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"strings"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type memFileService struct {
	mu    sync.Mutex
	files map[string][]byte
}

func newMemFileService() *memFileService {
	return &memFileService{files: make(map[string][]byte)}
}

func (m *memFileService) CheckConnectivity(_ context.Context) error { return nil }

func (m *memFileService) SaveFile(
	_ context.Context, _ *multipart.FileHeader, _ uint64, _ string,
) (string, error) {
	return "", fmt.Errorf("not implemented")
}

func (m *memFileService) SaveBytes(
	_ context.Context, data []byte, tenantID uint64, fileName string, _ bool,
) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	url := fmt.Sprintf("local://%d/%s", tenantID, fileName)
	cp := make([]byte, len(data))
	copy(cp, data)
	m.files[url] = cp
	return url, nil
}

func (m *memFileService) GetFile(_ context.Context, filePath string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.files[filePath]
	if !ok {
		return nil, fmt.Errorf("file not found: %s", filePath)
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m *memFileService) DeleteFile(_ context.Context, filePath string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, filePath)
	return nil
}

func (m *memFileService) GetFileURL(_ context.Context, filePath string) (string, error) {
	return filePath, nil
}

func (m *memFileService) CopyFile(_ context.Context, src string, _ uint64, _ string) (string, error) {
	return src, nil
}

func setupArtifactTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.MessageArtifactRecord{}))
	return db
}

// TestMarketingImageToolPersistsArtifactAndFallbacksAcrossRestart 验证任务 136 核心要求 2：
// 1. generate_marketing_image 生成图片后，图片字节落入 FileService 并写入 message_artifacts 表；
// 2. tool_result.data 中保留 image_url 与 artifact_file_name（经 SanitizeToolDataForPersist 剥离 image_data_uri 后仍保留）；
// 3. 进程重启（全新 LastImageCache，内存未命中）后，reference_image="last" 自动回退从 message_artifacts + FileService 读取上一张图片字节转 Base64 data URI 供图生图使用。
func TestMarketingImageToolPersistsArtifactAndFallbacksAcrossRestart(t *testing.T) {
	db := setupArtifactTestDB(t)
	fs := newMemFileService()
	persister := NewDBToolArtifactPersister(fs, db)

	gen := &fakeImageGenerator{res: &types.MarketingImageResult{
		ImageBase64:   fakePNGBase64,
		MediaType:     "image/png",
		Model:         "agnes-image-2.5-flash",
		Size:          "2K",
		Ratio:         "16:9",
		RevisedPrompt: "enterprise blue poster",
	}}

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	ctx = WithToolExecContext(ctx, &ToolExecContext{
		SessionID:          "sess-persist-1",
		AssistantMessageID: "msg-persist-1",
	})

	// 第一轮：生图并落盘 + 入 message_artifacts 表
	toolBeforeRestart := NewMarketingImageTool(gen).WithArtifactPersister(persister)
	res, err := toolBeforeRestart.Execute(ctx, marketingToolArgs(t, MarketingImageToolInput{
		Prompt: "draw an enterprise poster",
		Size:   "2K",
		Ratio:  "16:9",
	}))
	require.NoError(t, err)
	require.True(t, res.Success)

	imageURL, _ := res.Data["image_url"].(string)
	artifactFileName, _ := res.Data["artifact_file_name"].(string)
	require.NotEmpty(t, imageURL, "tool_result.data must include persisted image_url")
	require.True(t, strings.HasSuffix(artifactFileName, ".png"))

	// 验证 message_artifacts 表已写入记录
	var rows []types.MessageArtifactRecord
	require.NoError(t, db.Where("session_id = ? AND message_id = ?", "sess-persist-1", "msg-persist-1").Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, imageURL, rows[0].URL)
	require.Equal(t, ".png", rows[0].FileType)
	require.Greater(t, rows[0].FileSize, int64(0))

	// 验证 ExtractToolArtifactsFromSteps 能提取出该产物供回合结束汇聚
	extracted := ExtractToolArtifactsFromSteps([]types.AgentStep{{
		ToolCalls: []types.ToolCall{{
			Name:   ToolGenerateMarketingImage,
			Result: res,
		}},
	}})
	require.Len(t, extracted, 1)
	require.Equal(t, imageURL, extracted[0].URL)

	// 验证 SanitizeToolDataForPersist 剥离 image_data_uri 但保留 image_url 与 artifact_file_name
	persistedData := SanitizeToolDataForPersist(ToolGenerateMarketingImage, res.Data)
	_, hasBase64 := persistedData["image_data_uri"]
	require.False(t, hasBase64, "image_data_uri must be stripped before DB persist")
	_, hasInternalArt := persistedData["tool_artifact"]
	require.False(t, hasInternalArt, "internal tool_artifact struct must be stripped")
	require.Equal(t, imageURL, persistedData["image_url"], "persisted tool_result.data must keep image_url")
	require.Equal(t, artifactFileName, persistedData["artifact_file_name"])

	// 模拟进程重启：新建 MarketingImageTool（内存 LastImageCache 为空），调用 reference_image="last"
	toolAfterRestart := NewMarketingImageTool(gen).WithArtifactPersister(persister)
	ctxTurn2 := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	ctxTurn2 = WithToolExecContext(ctxTurn2, &ToolExecContext{
		SessionID:          "sess-persist-1",
		AssistantMessageID: "msg-persist-2",
	})
	res2, err := toolAfterRestart.Execute(ctxTurn2, marketingToolArgs(t, MarketingImageToolInput{
		Prompt:         "change background to warm orange",
		ReferenceImage: "last",
	}))
	require.NoError(t, err)
	require.True(t, res2.Success, "reference_image=last must succeed after process restart via DB+FileService fallback")
	require.Len(t, gen.gotInput.ReferenceImages, 1)
	require.Equal(t, "data:image/png;base64,"+fakePNGBase64, gen.gotInput.ReferenceImages[0])
}

type stubDocWorkflowService struct{}

func (stubDocWorkflowService) Create(
	_ context.Context, in types.DocumentWorkflowDraftInput,
) (*types.DocumentWorkflowDetail, error) {
	return &types.DocumentWorkflowDetail{
		Workflow: &types.DocumentWorkflow{
			ID:             "wf-1001",
			TenantID:       42,
			Title:          in.Title,
			DocType:        in.DocType,
			Status:         types.DocWorkflowDraft,
			CurrentVersion: 1,
		},
	}, nil
}

func (stubDocWorkflowService) Submit(
	_ context.Context, id string,
) (*types.DocumentWorkflowDetail, error) {
	return &types.DocumentWorkflowDetail{
		Workflow: &types.DocumentWorkflow{
			ID:             id,
			TenantID:       42,
			Title:          "关于2026年国庆节放假安排的通知",
			DocType:        "gongwen",
			Status:         types.DocWorkflowInReview,
			CurrentVersion: 1,
		},
	}, nil
}

// TestDocumentWorkflowToolPersistsMarkdownArtifactAndReplayMeta 验证任务 136 核心要求 3：
// 1. submit_document_workflow 建单/提审后同步将正文保存为 .md 文件并写入 message_artifacts 表；
// 2. tool_result.data 包含 display_type="document_workflow"、summary、artifact_url、workflow_id、status 等；
// 3. SanitizeToolDataForPersist 剥离完整 content，但保留回放卡片所需的全部元数据。
func TestDocumentWorkflowToolPersistsMarkdownArtifactAndReplayMeta(t *testing.T) {
	db := setupArtifactTestDB(t)
	fs := newMemFileService()
	persister := NewDBToolArtifactPersister(fs, db)

	tool := NewDocumentWorkflowTool(stubDocWorkflowService{}).WithArtifactPersister(persister)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	ctx = WithToolExecContext(ctx, &ToolExecContext{
		SessionID:          "sess-doc-1",
		AssistantMessageID: "msg-doc-1",
	})

	bodyContent := "# 关于2026年国庆节放假安排的通知\n\n各部门：\n根据国务院办公厅通知精神，现将放假安排通知如下。"
	rawArgs, err := json.Marshal(DocumentWorkflowToolInput{
		Title:           "关于2026年国庆节放假安排的通知",
		DocType:         "gongwen",
		Content:         bodyContent,
		SubmitForReview: true,
	})
	require.NoError(t, err)

	res, err := tool.Execute(ctx, rawArgs)
	require.NoError(t, err)
	require.True(t, res.Success)
	require.Equal(t, "document_workflow", res.Data["display_type"])
	require.Equal(t, "wf-1001", res.Data["workflow_id"])
	require.Equal(t, types.DocWorkflowInReview, res.Data["status"])
	require.NotEmpty(t, res.Data["summary"])
	require.NotEmpty(t, res.Data["artifact_url"])

	// 验证 message_artifacts 表已写入 .md 记录
	var rows []types.MessageArtifactRecord
	require.NoError(t, db.Where("session_id = ? AND message_id = ?", "sess-doc-1", "msg-doc-1").Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, ".md", rows[0].FileType)
	require.Equal(t, "关于2026年国庆节放假安排的通知.md", rows[0].FileName)

	// 验证 FileService 中能读回完整正文
	rc, err := fs.GetFile(ctx, rows[0].URL)
	require.NoError(t, err)
	savedBytes, err := io.ReadAll(rc)
	_ = rc.Close()
	require.NoError(t, err)
	require.Equal(t, bodyContent, string(savedBytes))

	// 验证持久化消毒后保留回放卡片所需字段，剥离大体积 content
	persisted := SanitizeToolDataForPersist(ToolSubmitDocumentWorkflow, res.Data)
	_, hasContent := persisted["content"]
	require.False(t, hasContent, "full content should be stripped on persist")
	require.Equal(t, "document_workflow", persisted["display_type"])
	require.Equal(t, "wf-1001", persisted["workflow_id"])
	require.Equal(t, "关于2026年国庆节放假安排的通知", persisted["title"])
	require.NotEmpty(t, persisted["summary"])
	require.Equal(t, rows[0].URL, persisted["artifact_url"])
}

// TestQueryExternalDBPersistsColumnsAndRowsForCanvasReplay 验证任务 136 核心要求 4：
// query_external_db 的 columns/rows 在 SanitizeToolDataForPersist 后完整保留，供二次打开会话时画布恢复数据透视表。
func TestQueryExternalDBPersistsColumnsAndRowsForCanvasReplay(t *testing.T) {
	data := externalDBResultData(&ExternalDBRunResult{
		DataSourceName: "OA 只读库",
		Tables:         []string{"oa_attendance_records"},
		SQLDigest:      "sha256:123456",
		RowCount:       2,
		Columns:        []string{"dept_name", "late_count"},
		Rows:           [][]string{{"研发部", "1"}, {"市场部", "0"}},
	}, "各部门迟到统计")

	persisted := SanitizeToolDataForPersist(ToolQueryExternalDB, data)
	require.Equal(t, "external_db_query", persisted["display_type"])
	require.Equal(t, []string{"dept_name", "late_count"}, persisted["columns"])
	require.Equal(t, [][]string{{"研发部", "1"}, {"市场部", "0"}}, persisted["rows"])
	require.Equal(t, "OA 只读库", persisted["data_source_name"])
}

type stubToolArtifactCatalog struct {
	interfaces.ResourceCatalog
	registered map[string]string
	metas      map[string]interfaces.ResourceRegistration
	bound      []struct {
		ref      string
		ownerTyp string
		ownerID  string
		relation string
	}
}

func (c *stubToolArtifactCatalog) Register(
	_ context.Context, _ uint64, physicalPath string, meta interfaces.ResourceRegistration,
) (string, error) {
	if c.registered == nil {
		c.registered = make(map[string]string)
	}
	if c.metas == nil {
		c.metas = make(map[string]interfaces.ResourceRegistration)
	}
	ref := types.BuildResourcePath(strings.Repeat("c", types.ResourceHandleLength))
	c.registered[ref] = physicalPath
	c.metas[ref] = meta
	return ref, nil
}

func (c *stubToolArtifactCatalog) ResolvePath(
	_ context.Context, value string,
) (string, *types.StoredResource, error) {
	if physical, ok := c.registered[value]; ok {
		meta := c.metas[value]
		return physical, &types.StoredResource{
			Handle:           strings.TrimPrefix(value, "resource://"),
			PhysicalPath:     physical,
			StorageBackendID: meta.StorageBackendID,
		}, nil
	}
	return value, nil, nil
}

func (c *stubToolArtifactCatalog) Bind(
	_ context.Context, ref, ownerType, ownerID, relation string,
) error {
	c.bound = append(c.bound, struct {
		ref      string
		ownerTyp string
		ownerID  string
		relation string
	}{ref: ref, ownerTyp: ownerType, ownerID: ownerID, relation: relation})
	return nil
}

func TestPersistArtifactWithResourceCatalogRegistersBindsAndReloads(t *testing.T) {
	db := setupArtifactTestDB(t)
	fs := newMemFileService()
	catalog := &stubToolArtifactCatalog{}
	persister := NewDBToolArtifactPersister(fs, db).WithResourceCatalog(catalog)

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	ctx = WithToolExecContext(ctx, &ToolExecContext{
		SessionID:          "sess-cat-1",
		AssistantMessageID: "msg-cat-1",
	})

	art, err := persister.PersistArtifact(ctx, ToolArtifactPersistInput{
		FileName: "poster.png",
		FileType: ".png",
		Data:     []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A},
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(art.URL, "resource://"))
	require.Len(t, catalog.bound, 1)
	require.Equal(t, art.URL, catalog.bound[0].ref)
	require.Equal(t, types.ResourceOwnerMessage, catalog.bound[0].ownerTyp)
	require.Equal(t, "msg-cat-1", catalog.bound[0].ownerID)
	require.Equal(t, types.ResourceRelationArtifact, catalog.bound[0].relation)

	var row types.MessageArtifactRecord
	require.NoError(t, db.Where("message_id = ?", "msg-cat-1").Take(&row).Error)
	require.Equal(t, art.URL, row.URL)

	dataURI, _, err := persister.LoadLastSessionImage(ctx, "sess-cat-1")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(dataURI, "data:image/png;base64,"))
}

func TestDocumentWorkflowToolStripsKBTagsPreservingMarkdownAndKbd(t *testing.T) {
	db := setupArtifactTestDB(t)
	fs := newMemFileService()
	persister := NewDBToolArtifactPersister(fs, db)

	tool := NewDocumentWorkflowTool(stubDocWorkflowService{}).WithArtifactPersister(persister)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	ctx = WithToolExecContext(ctx, &ToolExecContext{
		SessionID:          "sess-kb-strip",
		AssistantMessageID: "msg-kb-strip",
	})

	rawBody := "# 审批制度说明\n\n- 依据条款：<kb doc=\"doc-1\" chunk_id=\"c1\" />第三条执行\n- 快捷键：<kbd>Ctrl+S</kbd> 保存<kb id=\"c2\">引用内容</kb>\n\n| 项目 | 说明 |\n| --- | --- |\n| 状态 | 正常<KB /> |\n"
	expectedClean := "# 审批制度说明\n\n- 依据条款：第三条执行\n- 快捷键：<kbd>Ctrl+S</kbd> 保存引用内容\n\n| 项目 | 说明 |\n| --- | --- |\n| 状态 | 正常 |\n"

	rawArgs, err := json.Marshal(DocumentWorkflowToolInput{
		Title:   "审批制度说明",
		DocType: "report",
		Content: rawBody,
	})
	require.NoError(t, err)

	res, err := tool.Execute(ctx, rawArgs)
	require.NoError(t, err)
	require.True(t, res.Success)

	summary, _ := res.Data["summary"].(string)
	require.NotRegexp(t, `(?i)<kb\b`, summary)
	require.NotContains(t, strings.ToLower(summary), "</kb>")
	require.Contains(t, summary, "<kbd>Ctrl+S</kbd>")
	require.Contains(t, summary, "引用内容")

	artifactURL, _ := res.Data["artifact_url"].(string)
	require.NotEmpty(t, artifactURL)
	rc, err := fs.GetFile(ctx, artifactURL)
	require.NoError(t, err)
	savedBytes, err := io.ReadAll(rc)
	_ = rc.Close()
	require.NoError(t, err)
	require.Equal(t, expectedClean, string(savedBytes))
}

func TestPersistArtifactRoutesToTenantStorageBackendAndLoadsBack(t *testing.T) {
	db := setupArtifactTestDB(t)
	defaultFS := newMemFileService()
	tenantFS := newMemFileService()
	catalog := &stubToolArtifactCatalog{}

	var resolvedBackends []string
	persister := NewDBToolArtifactPersister(defaultFS, db).
		WithResourceCatalog(catalog).
		WithFileServiceResolver(func(_ context.Context, tenantID uint64, preferredBackendID string) (interfaces.FileService, string, error) {
			resolvedBackends = append(resolvedBackends, fmt.Sprintf("%d:%s", tenantID, preferredBackendID))
			if tenantID == 99 {
				return tenantFS, "minio-tenant-99", nil
			}
			return defaultFS, "", nil
		})

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(99))
	ctx = WithToolExecContext(ctx, &ToolExecContext{
		SessionID:          "sess-tenant-store",
		AssistantMessageID: "msg-tenant-store",
	})

	png := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	art, err := persister.PersistArtifact(ctx, ToolArtifactPersistInput{
		FileName: "custom.png",
		FileType: ".png",
		Data:     png,
	})
	require.NoError(t, err)
	require.Empty(t, defaultFS.files, "default storage must stay untouched when tenant backend is configured")
	require.Len(t, tenantFS.files, 1, "bytes must land on tenant storage backend")
	require.Equal(t, "minio-tenant-99", catalog.metas[art.URL].StorageBackendID)

	dataURI, _, err := persister.LoadLastSessionImage(ctx, "sess-tenant-store")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(dataURI, "data:image/png;base64,"))
	require.Contains(t, resolvedBackends, "99:minio-tenant-99")
}

type stubExternalDBRunner struct {
	res *ExternalDBRunResult
}

func (s stubExternalDBRunner) RunQuery(
	_ context.Context, _ uint64, _, _, _ string,
) (*ExternalDBRunResult, error) {
	return s.res, nil
}

func TestQueryExternalDBToolPersistsSanitizedCSVArtifact(t *testing.T) {
	db := setupArtifactTestDB(t)
	fs := newMemFileService()
	persister := NewDBToolArtifactPersister(fs, db)

	tool := NewExternalDBQueryTool(stubExternalDBRunner{
		res: &ExternalDBRunResult{
			DataSourceName: "OA 只读库",
			Tables:         []string{"oa_expense"},
			RowCount:       2,
			Columns:        []string{"部门", "公式测试"},
			Rows:           [][]string{{"研发部", "=SUM(A1:A2)"}, {"市场部", "1200"}},
		},
	}).WithArtifactPersister(persister)

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	ctx = context.WithValue(ctx, types.UserIDContextKey, "u1")
	ctx = WithToolExecContext(ctx, &ToolExecContext{
		SessionID:          "sess-csv-1",
		AssistantMessageID: "msg-csv-1",
	})

	args, _ := json.Marshal(ExternalDBQueryInput{Question: "各部门报销汇总"})
	res, err := tool.Execute(ctx, args)
	require.NoError(t, err)
	require.True(t, res.Success)

	artifactURL, _ := res.Data["artifact_url"].(string)
	require.NotEmpty(t, artifactURL)
	fileName, _ := res.Data["artifact_file_name"].(string)
	require.True(t, strings.HasSuffix(fileName, ".csv"))

	rc, err := fs.GetFile(ctx, artifactURL)
	require.NoError(t, err)
	rawCSV, err := io.ReadAll(rc)
	_ = rc.Close()
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(rawCSV, []byte{0xEF, 0xBB, 0xBF}), "CSV must include UTF-8 BOM")
	require.Contains(t, string(rawCSV), "'=SUM(A1:A2)", "CSV formula cell must be neutralized")

	sanitized := SanitizeToolDataForClient(ToolQueryExternalDB, res.Data)
	_, leaked := sanitized["tool_artifact"]
	require.False(t, leaked, "client payload must strip internal tool_artifact")
}

type stubAgentWorkflowRunner struct {
	run *AgentWorkflowRunSummary
}

func (s stubAgentWorkflowRunner) ListPublishedWorkflowsForTool(_ context.Context) ([]AgentWorkflowSummary, error) {
	return nil, nil
}

func (s stubAgentWorkflowRunner) RunWorkflowForTool(
	_ context.Context, _ string, _ map[string]any,
) (*AgentWorkflowRunSummary, error) {
	return s.run, nil
}

func TestAgentWorkflowToolPersistsMarkdownReportArtifact(t *testing.T) {
	db := setupArtifactTestDB(t)
	fs := newMemFileService()
	persister := NewDBToolArtifactPersister(fs, db)

	tool := NewAgentWorkflowTool(stubAgentWorkflowRunner{
		run: &AgentWorkflowRunSummary{
			RunID:        "run-42",
			WorkflowID:   "wf-42",
			WorkflowName: "合规巡检日报",
			Status:       types.WorkflowRunCompleted,
			Output:       map[string]any{"summary": "巡检通过，0 条高危异常"},
		},
	}).WithArtifactPersister(persister)

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(42))
	ctx = WithToolExecContext(ctx, &ToolExecContext{
		SessionID:          "sess-wf-1",
		AssistantMessageID: "msg-wf-1",
	})

	args, _ := json.Marshal(AgentWorkflowToolInput{Action: "run", WorkflowID: "wf-42"})
	res, err := tool.Execute(ctx, args)
	require.NoError(t, err)
	require.True(t, res.Success)

	artifactURL, _ := res.Data["artifact_url"].(string)
	require.NotEmpty(t, artifactURL)
	rc, err := fs.GetFile(ctx, artifactURL)
	require.NoError(t, err)
	md, err := io.ReadAll(rc)
	_ = rc.Close()
	require.NoError(t, err)
	require.Contains(t, string(md), "# 合规巡检日报")
	require.Contains(t, string(md), "巡检通过，0 条高危异常")

	sanitized := SanitizeToolDataForPersist(ToolRunAgentWorkflow, res.Data)
	_, leaked := sanitized["tool_artifact"]
	require.False(t, leaked, "persisted payload must strip internal tool_artifact")
}

func TestLastImageCacheDeleteInvalidatesSession(t *testing.T) {
	cache := NewLastImageCache()
	cache.put("sess-del-1", "data:image/png;base64,AAAA", "1K")
	cache.put("sess-keep-2", "data:image/png;base64,BBBB", "1K")

	cache.Delete("sess-del-1")
	_, ok := cache.get("sess-del-1")
	require.False(t, ok, "deleted session must be evicted from LastImageCache")
	entry, ok := cache.get("sess-keep-2")
	require.True(t, ok)
	require.Equal(t, "data:image/png;base64,BBBB", entry.dataURI)
}
