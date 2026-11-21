package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// quotaLayersRepoStub 只实现三层额度判定用到的方法：存在性检查固定「不存在」，
// 写入只记账不落库；其余接口方法由 embedding 的 nil 接口兜底（被调用即 panic，
// 说明测试走到了意料之外的路径）。
type quotaLayersRepoStub struct {
	interfaces.KnowledgeRepository

	kbBytes     map[string]int64
	deptBytes   int64
	createCalls int
	created     *types.Knowledge
}

func (r *quotaLayersRepoStub) CheckKnowledgeExists(
	context.Context, uint64, string, *types.KnowledgeCheckParams,
) (bool, *types.Knowledge, error) {
	return false, nil, nil
}

func (r *quotaLayersRepoStub) CreateKnowledge(_ context.Context, knowledge *types.Knowledge) error {
	r.createCalls++
	copied := *knowledge
	r.created = &copied
	return nil
}

func (r *quotaLayersRepoStub) GetKnowledgeTags(
	context.Context, []string,
) (map[string][]*types.KnowledgeTag, error) {
	return map[string][]*types.KnowledgeTag{}, nil
}

func (r *quotaLayersRepoStub) SumFileSizeByKnowledgeBase(_ context.Context, kbID string) (int64, error) {
	return r.kbBytes[kbID], nil
}

func (r *quotaLayersRepoStub) SumFileSizeByDepartmentKBs(context.Context, uint64) (int64, error) {
	return r.deptBytes, nil
}

func int64Ptr(v int64) *int64 { return &v }

// quotaLayersService 造一个只接了额度判定所需依赖的 knowledgeService。
func quotaLayersService(
	repo *quotaLayersRepoStub, kb *types.KnowledgeBase, tenant *types.Tenant,
) *knowledgeService {
	return &knowledgeService{
		repo:       repo,
		kbService:  &createKnowledgeFileKBServiceStub{kb: kb},
		tenantRepo: &summaryRefreshTenantRepo{tenant: tenant},
		fileSvc:    &createKnowledgeFileServiceStub{},
		task:       &createKnowledgeTaskEnqueuerStub{},
	}
}

// 任务129/A36：第一层——单知识库容量上限。
// 覆盖：nil/0 不限、未超额放行、恰好填满放行、超额拒绝、降额后只拦新上传。
func TestKnowledgeBaseStorageQuotaEnforcedOnUpload(t *testing.T) {
	t.Parallel()

	t.Run("nil 额度表示不限", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{kbBytes: map[string]int64{"kb-1": 10 << 30}}
		kb := &types.KnowledgeBase{ID: "kb-1", Name: "研发资料", StorageQuota: nil}
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7})

		require.NoError(t, svc.checkKnowledgeBaseStorageQuota(context.Background(), kb, 1<<30, 0))
	})

	t.Run("零额度表示不限而不是冻结", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{kbBytes: map[string]int64{"kb-1": 10 << 30}}
		kb := &types.KnowledgeBase{ID: "kb-1", Name: "研发资料", StorageQuota: int64Ptr(0)}
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7})

		require.NoError(t, svc.checkKnowledgeBaseStorageQuota(context.Background(), kb, 1<<30, 0))
	})

	t.Run("未超额放行", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{kbBytes: map[string]int64{"kb-1": 80}}
		kb := &types.KnowledgeBase{ID: "kb-1", Name: "研发资料", StorageQuota: int64Ptr(1000)}
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7})

		require.NoError(t, svc.checkKnowledgeBaseStorageQuota(context.Background(), kb, 100, 0))
	})

	t.Run("恰好填满放行", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{kbBytes: map[string]int64{"kb-1": 80}}
		kb := &types.KnowledgeBase{ID: "kb-1", Name: "研发资料", StorageQuota: int64Ptr(100)}
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7})

		require.NoError(t, svc.checkKnowledgeBaseStorageQuota(context.Background(), kb, 20, 0),
			"used+incoming == quota 仍可写满，只有严格超出才拒绝")
	})

	t.Run("超额拒绝并带库名与数字", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{kbBytes: map[string]int64{"kb-1": 90}}
		kb := &types.KnowledgeBase{ID: "kb-1", Name: "研发资料", StorageQuota: int64Ptr(100)}
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7})

		err := svc.checkKnowledgeBaseStorageQuota(context.Background(), kb, 20, 0)

		require.Error(t, err)
		var quotaErr *types.StorageQuotaExceededError
		require.ErrorAs(t, err, &quotaErr)
		assert.Equal(t, "knowledge_base", quotaErr.Scope)
		assert.Equal(t, "研发资料", quotaErr.Subject)
		assert.Equal(t, int64(90), quotaErr.UsedBytes)
		assert.Equal(t, int64(100), quotaErr.QuotaBytes)
	})

	t.Run("覆盖同名文件时旧字节先抵扣", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{kbBytes: map[string]int64{"kb-1": 95}}
		kb := &types.KnowledgeBase{ID: "kb-1", Name: "研发资料", StorageQuota: int64Ptr(100)}
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7})

		require.NoError(t, svc.checkKnowledgeBaseStorageQuota(context.Background(), kb, 10, 5),
			"替换同尺寸文件不应因旧文件仍计入而误拦")
	})

	// ③ 降额后：已用 900 > 新上限 500，阻塞新上传，但绝不删已有文档，
	// 已用量也不会被改写。
	t.Run("降额后阻止新上传但不删已有内容", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{kbBytes: map[string]int64{"kb-1": 900}}
		kb := &types.KnowledgeBase{ID: "kb-1", Name: "研发资料", StorageQuota: int64Ptr(500)}
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7})

		err := svc.checkKnowledgeBaseStorageQuota(context.Background(), kb, 10, 0)

		require.Error(t, err)
		assert.Equal(t, int64(900), repo.kbBytes["kb-1"], "降额不得改写已用量")
		assert.Zero(t, repo.createCalls, "被拦的上传不得落库")
	})
}

// 任务129/A36：第二层——部门级存储额度。
func TestDepartmentStorageQuotaEnforcedOnUpload(t *testing.T) {
	t.Parallel()

	departmentKB := func() *types.KnowledgeBase {
		return &types.KnowledgeBase{
			ID: "kb-dept", Name: "研发部库", TenantID: 7,
			Hierarchy: types.KBHierarchyDepartment,
		}
	}

	t.Run("非部门库不参与部门额度", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{deptBytes: 1 << 30}
		kb := departmentKB()
		kb.Hierarchy = types.KBHierarchyPersonal
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7, StorageQuota: 10})

		require.NoError(t, svc.checkDepartmentStorageQuota(context.Background(), kb, 1<<20, 0))
	})

	t.Run("部门未设额度表示不限", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{deptBytes: 1 << 30}
		kb := departmentKB()
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7, StorageQuota: 0})

		require.NoError(t, svc.checkDepartmentStorageQuota(context.Background(), kb, 1<<20, 0))
	})

	t.Run("未超额放行", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{deptBytes: 80}
		kb := departmentKB()
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7, Name: "研发部", StorageQuota: 100})

		require.NoError(t, svc.checkDepartmentStorageQuota(context.Background(), kb, 20, 0))
	})

	t.Run("超额拒绝并带部门名", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{deptBytes: 90}
		kb := departmentKB()
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7, Name: "研发部", StorageQuota: 100})

		err := svc.checkDepartmentStorageQuota(context.Background(), kb, 20, 0)

		require.Error(t, err)
		var quotaErr *types.StorageQuotaExceededError
		require.ErrorAs(t, err, &quotaErr)
		assert.Equal(t, "department", quotaErr.Scope)
		assert.Equal(t, "研发部", quotaErr.Subject)
		assert.Equal(t, int64(90), quotaErr.UsedBytes)
		assert.Equal(t, int64(100), quotaErr.QuotaBytes)
	})

	t.Run("租户读取失败不阻塞上传", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{deptBytes: 90}
		kb := departmentKB()
		svc := &knowledgeService{
			repo: repo,
			tenantRepo: &summaryRefreshTenantRepo{
				err: assert.AnError,
			},
		}

		require.NoError(t, svc.checkDepartmentStorageQuota(context.Background(), kb, 20, 0),
			"额度服务故障按「未设额度」降级，不能把上传全卡死")
	})
}

// 任务129：闸门必须真的接在上传路径上——超额时 CreateKnowledgeFromFile
// 在落库前就返回，未超额时正常落库一次。
func TestUploadPathRejectsOverQuotaBeforePersisting(t *testing.T) {
	t.Parallel()

	newKB := func(quota *int64) *types.KnowledgeBase {
		return &types.KnowledgeBase{ID: "kb-1", Name: "研发资料", StorageQuota: quota}
	}
	content := strings.Repeat("a", 20)

	t.Run("单库超额时上传被拒且不落库", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{kbBytes: map[string]int64{"kb-1": 90}}
		svc := quotaLayersService(repo, newKB(int64Ptr(100)), &types.Tenant{ID: 7})

		knowledge, err := svc.CreateKnowledgeFromFile(
			newCreateKnowledgeFileContext(), "kb-1",
			newMultipartFileHeader(t, "doc.txt", content),
			nil, nil, "", nil, "", nil,
		)

		require.Error(t, err)
		require.Nil(t, knowledge)
		var quotaErr *types.StorageQuotaExceededError
		require.ErrorAs(t, err, &quotaErr)
		assert.Equal(t, "knowledge_base", quotaErr.Scope)
		assert.Zero(t, repo.createCalls)
	})

	t.Run("单库未超额时正常落库", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{kbBytes: map[string]int64{"kb-1": 10}}
		svc := quotaLayersService(repo, newKB(int64Ptr(100)), &types.Tenant{ID: 7})

		knowledge, err := svc.CreateKnowledgeFromFile(
			newCreateKnowledgeFileContext(), "kb-1",
			newMultipartFileHeader(t, "doc.txt", content),
			nil, nil, "", nil, "", nil,
		)

		require.NoError(t, err)
		require.NotNil(t, knowledge)
		assert.Equal(t, 1, repo.createCalls)
	})

	t.Run("部门超额时上传被拒且不落库", func(t *testing.T) {
		t.Parallel()
		repo := &quotaLayersRepoStub{deptBytes: 90}
		kb := &types.KnowledgeBase{
			ID: "kb-1", Name: "研发部库", TenantID: 7,
			Hierarchy: types.KBHierarchyDepartment,
		}
		svc := quotaLayersService(repo, kb, &types.Tenant{ID: 7, Name: "研发部", StorageQuota: 100})

		knowledge, err := svc.CreateKnowledgeFromFile(
			newCreateKnowledgeFileContext(), "kb-1",
			newMultipartFileHeader(t, "doc.txt", content),
			nil, nil, "", nil, "", nil,
		)

		require.Error(t, err)
		require.Nil(t, knowledge)
		var quotaErr *types.StorageQuotaExceededError
		require.ErrorAs(t, err, &quotaErr)
		assert.Equal(t, "department", quotaErr.Scope)
		assert.Zero(t, repo.createCalls)
	})
}
