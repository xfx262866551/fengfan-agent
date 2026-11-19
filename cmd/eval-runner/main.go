// eval-runner 黄金集回归跑批（A16 生产入口；阶段1 运维任务26）。
// 用法：
//
//	GOLDEN=/path/黄金集-阶段1.yaml TENANT=1 go run ./cmd/eval-runner -out report.json
//
// 复用容器装配（与 server 同一套服务图），对租户内全部可见知识库逐题检索，
// 判定：引用 100% 可溯源 + 期望库命中 + 关键短语命中，输出 JSON 报告。
// 退出码：0 全部通过；1 有失败用例；2 基础设施错误。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/container"
	"github.com/Tencent/WeKnora/internal/envfile"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

func main() {
	goldenPath := flag.String("golden", os.Getenv("GOLDEN"),
		"黄金集 YAML 路径（或环境变量 GOLDEN）")
	tenantID := flag.Uint64("tenant", envUint64("TENANT", 1), "跑批租户 ID")
	matchCount := flag.Int("match-count", 5, "每个知识库每题返回的 chunk 数")
	outPath := flag.String("out", "", "报告输出路径（JSON；空则打印摘要）")
	includeFeedback := flag.Bool("include-feedback", false,
		"把未导出的点踩问题追加为黄金集用例（任务27）")
	flag.Parse()

	if *goldenPath == "" {
		fmt.Fprintln(os.Stderr, "eval-runner: --golden is required")
		os.Exit(2)
	}
	// 与 server 相同的启动前置：dotenv → logger → 容器
	if err := envfile.Load(false); err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v\n", err)
	}
	logger.ConfigureFromEnv()
	c := container.BuildContainer(runtime.GetContainer())

	err := c.Invoke(func(
		cfg *config.Config,
		kbSvc interfaces.KnowledgeBaseService,
		kbShareSvc interfaces.KBShareService,
		tenantSvc interfaces.TenantService,
		feedbackSvc *service.FeedbackService,
		db *gorm.DB,
	) error {
		cases, err := service.LoadGoldenSet(*goldenPath)
		if err != nil {
			return err
		}
		tenant, err := tenantSvc.GetTenantByID(context.Background(), *tenantID)
		if err != nil || tenant == nil {
			return fmt.Errorf("load tenant %d: %w", *tenantID, err)
		}
		ctx := callerContext(context.Background(), tenant)

		// 任务27：点踩问题追加为用例（题目去重；跑完后标记已导出）
		var feedbackIDs []string
		if *includeFeedback {
			rows, fbErr := feedbackSvc.GoldenCandidates(ctx, *tenantID, 200)
			if fbErr != nil {
				return fmt.Errorf("load feedback candidates: %w", fbErr)
			}
			seen := make(map[string]bool, len(cases))
			for _, c := range cases {
				seen[c.Question] = true
			}
			for _, row := range rows {
				if seen[row.Question] {
					feedbackIDs = append(feedbackIDs, row.ID)
					continue
				}
				seen[row.Question] = true
				cases = append(cases, service.EvalCase{Question: row.Question})
				feedbackIDs = append(feedbackIDs, row.ID)
			}
			fmt.Printf("feedback candidates appended: %d\n", len(feedbackIDs))
		}

		kbs, err := kbSvc.ListKnowledgeBases(ctx)
		if err != nil {
			return fmt.Errorf("list tenant knowledge bases: %w", err)
		}
		if len(kbs) == 0 {
			return fmt.Errorf("tenant %d has no knowledge bases", *tenantID)
		}

		pipeline := &service.EvalPipeline{
			RunQuery: func(ctx context.Context, tenantID uint64, question string) []service.CitationRef {
				return searchCitations(ctx, kbSvc, kbs, question, *matchCount)
			},
			TraceChecker: service.NewDBCitationTraceChecker(db, kbShareSvc),
		}
		report := pipeline.RunEval(ctx, *tenantID, cases)
		printSummary(report)
		// 导出成功（用例已进入本次跑批）后标记反馈已消费，避免下次重复追加
		if len(feedbackIDs) > 0 {
			if markErr := feedbackSvc.MarkExported(ctx, *tenantID, feedbackIDs); markErr != nil {
				fmt.Fprintf(os.Stderr, "warning: mark feedback exported: %v\n", markErr)
			} else {
				fmt.Printf("feedback candidates marked exported: %d\n", len(feedbackIDs))
			}
		}
		if *outPath != "" {
			if err := report.WriteReport(*outPath); err != nil {
				return fmt.Errorf("write report: %w", err)
			}
			fmt.Printf("report written: %s\n", *outPath)
		}
		if report.Failed > 0 {
			os.Exit(1)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "eval-runner: %v\n", err)
		os.Exit(2)
	}
}

// callerContext 注入租户管理员调用者与 TenantInfo（服务层按上下文取租户/角色；
// 检索链路要求 TenantInfo，见 middleware/auth_context.go）。
func callerContext(ctx context.Context, tenant *types.Tenant) context.Context {
	tenantID := tenant.ID
	ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	ctx = context.WithValue(ctx, types.UserIDContextKey, "eval-runner")
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, tenant)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "eval-runner"})
	return types.WithCaller(ctx, types.Caller{
		TenantID: tenantID, UserID: "eval-runner", Role: types.TenantRoleAdmin,
	})
}

// searchCitations 对租户内每个知识库跑一次检索，映射为引用列表。
func searchCitations(
	ctx context.Context, kbSvc interfaces.KnowledgeBaseService,
	kbs []*types.KnowledgeBase, question string, matchCount int,
) []service.CitationRef {
	var citations []service.CitationRef
	for _, kb := range kbs {
		results, err := kbSvc.HybridSearch(ctx, kb.ID, types.SearchParams{
			QueryText: question, MatchCount: matchCount,
		})
		if err != nil {
			logger.Warnf(ctx, "eval search failed: kb=%s question=%q err=%v",
				kb.ID, question, err)
			continue
		}
		for _, r := range results {
			if r == nil {
				continue
			}
			citations = append(citations, service.CitationRef{
				ChunkID: r.ID, KnowledgeBaseID: kb.ID,
				KnowledgeBaseName: kb.Name, KnowledgeBaseTenantID: kb.TenantID,
				Content: r.Content,
			})
		}
	}
	return citations
}

// printSummary 打印可读摘要（完整明细写报告文件）。
func printSummary(r *service.EvalReport) {
	fmt.Printf("eval: total=%d passed=%d failed=%d traceable=%d\n",
		r.Total, r.Passed, r.Failed, r.Traceable)
	for _, res := range r.Results {
		status := "PASS"
		if !res.Passed {
			status = "FAIL"
		}
		fmt.Printf("  [%s] %s", status, res.Question)
		if res.Detail != "" {
			fmt.Printf(" — %s", res.Detail)
		}
		fmt.Println()
	}
}

func envUint64(key string, fallback uint64) uint64 {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	var v uint64
	if _, err := fmt.Sscanf(raw, "%d", &v); err != nil {
		return fallback
	}
	return v
}
