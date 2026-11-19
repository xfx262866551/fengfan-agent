package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// CitationRef 是一条引用的库来源（前端引用卡片的溯源字段）。
type CitationRef struct {
	ChunkID           string `json:"chunk_id"`
	KnowledgeBaseID   string `json:"knowledge_base_id"`
	KnowledgeBaseName string `json:"knowledge_base_name,omitempty"`
	// Content 引用片段正文（黄金集关键词判定用；前端不渲染）。
	Content string `json:"-"`
	// KnowledgeBaseTenantID 该库所属租户（溯源判定用；前端不渲染）。
	KnowledgeBaseTenantID uint64 `json:"-"`
}

// CitationTraceReport 是黄金集跑批对「可溯源 100%」的判定结果（A8）。
type CitationTraceReport struct {
	Total       int      `json:"total"`
	Traceable   int      `json:"traceable"`
	Untraceable []string `json:"untraceable"` // 不可溯源的引用（chunk_id 或 kb_id 缺失/无权）
	Rate        float64  `json:"rate"`        // traceable / total
}

// CitationTraceChecker 判定一条引用是否可溯源：
//  1. 结构完整（chunk_id 与 knowledge_base_id 非空）；
//  2. 该库对发起问答的调用者可读（复用分层门，先鉴权后溯源——
//     无权库的引用即使结构完整也算不可溯源，泄露即失败）。
type CitationTraceChecker struct {
	gates      access.EnterpriseGates
	metaLookup access.KBMetaLookup
}

// NewCitationTraceChecker constructs the checker.
func NewCitationTraceChecker(gates access.EnterpriseGates, metaLookup access.KBMetaLookup) *CitationTraceChecker {
	return &CitationTraceChecker{gates: gates, metaLookup: metaLookup}
}

// CheckTraceability 对一批引用做溯源判定（黄金集 A8：可溯源比例必须 100%）。
func (c *CitationTraceChecker) CheckTraceability(
	ctx context.Context, citations []CitationRef,
) CitationTraceReport {
	report := CitationTraceReport{Total: len(citations)}
	for _, ref := range citations {
		if ref.ChunkID == "" || ref.KnowledgeBaseID == "" {
			report.Untraceable = append(report.Untraceable, ref.ChunkID)
			continue
		}
		meta, ok, err := c.metaLookup.GetKBTierMeta(ctx, ref.KnowledgeBaseID)
		if err != nil || !ok {
			report.Untraceable = append(report.Untraceable, ref.ChunkID)
			continue
		}
		// 无权库的引用 = 泄露，判不可溯源（fail-closed）
		gates := c.gates
		gates.Meta = staticMetaLookup{meta: meta}
		allowed, gateErr := gates.CheckReadableForKB(ctx, ref.KnowledgeBaseID,
			meta.TenantID, types.OrgRoleViewer)
		if gateErr != nil || !allowed {
			report.Untraceable = append(report.Untraceable, ref.ChunkID)
			continue
		}
		report.Traceable++
	}
	if report.Total > 0 {
		report.Rate = float64(report.Traceable) / float64(report.Total)
	}
	return report
}

// staticMetaLookup 单条元数据的桩（避免一次批量查询）。
type staticMetaLookup struct{ meta access.KBMeta }

func (s staticMetaLookup) GetKBTierMeta(
	ctx context.Context, kbID string,
) (access.KBMeta, bool, error) {
	if s.meta.ID != kbID {
		return access.KBMeta{}, false, nil
	}
	return s.meta, true, nil
}

// NewDBCitationTraceChecker 装配生产判定核：db 元数据查询 + 协议开关 +
// 共享判定（与 WireEnterpriseTierGate 同一语义），供黄金集跑批 CLI 使用。
func NewDBCitationTraceChecker(
	db *gorm.DB, kbShareService interfaces.KBShareService,
) *CitationTraceChecker {
	repo := repository.NewEnterpriseTierMetaRepository(db)
	meta := &tierMetaLookupAdapter{repo: repo}
	gates := access.EnterpriseGates{
		Meta: meta,
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			caller := types.CallerFromContext(ctx)
			if caller.TenantID == kbTenantID {
				return true, nil
			}
			if err := access.AuthorizeKBAccess(ctx, kbShareService,
				[]*types.KnowledgeBase{{ID: kbID, TenantID: kbTenantID}}); err != nil {
				return false, nil
			}
			return true, nil
		},
		Agreement: &tierAgreementGateAdapter{repo: repo},
	}
	return NewCitationTraceChecker(gates, meta)
}
