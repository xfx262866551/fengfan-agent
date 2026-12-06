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
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/Tencent/WeKnora/internal/application/repository"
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
	suiteMode := flag.String("suite", "kb",
		"评测套件类型：kb（默认检索回归）| nl2sql（S2-b 问数黄金集）| rag_judge（S2-a 四维 Judge）| ragas（S2-c RAGAS）")
	tenantID := flag.Uint64("tenant", envUint64("TENANT", 1), "跑批租户 ID")
	matchCount := flag.Int("match-count", 5, "每个知识库每题返回的 chunk 数")
	// 任务130/A72②：Pass@K 稳定性检验（PRD 7.2-44③）。默认 1 = 单轮。
	repeats := flag.Int("repeats", 1,
		"同一题集连跑几轮，用于 Pass@K / Pass^K 稳定性（>=2 时启用；默认 1）")
	outPath := flag.String("out", "", "报告输出路径（JSON；空则打印摘要）")
	includeFeedback := flag.Bool("include-feedback", false,
		"把未导出的点踩问题追加为黄金集用例（任务27）")
	callerUserID := flag.String("caller", envOr("EVAL_CALLER_USER_ID", ""),
		"以哪个用户身份跑批（用户 ID；留空则用租户内第一个成员）。"+
			"个人库只对 creator 可读，用一个泛化身份跑批会把个人库题全判失败。")
	flag.Parse()

	if *suiteMode == "nl2sql" && *goldenPath == "" {
		*goldenPath = service.DefaultNL2SQLGoldenPath()
	}
	if *goldenPath == "" {
		fmt.Fprintln(os.Stderr, "eval-runner: --golden is required")
		os.Exit(2)
	}
	// S2-b NL2SQL 独立沙箱模式：无需连接全套知识库即可在本地/CI 直接跑 24 题黄金集并落 JSON。
	if *suiteMode == "nl2sql" {
		ds, err := service.LoadNL2SQLGoldenDataset(*goldenPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "eval-runner(nl2sql): %v\n", err)
			os.Exit(2)
		}
		res, err := service.EvaluateNL2SQLDataset(context.Background(), ds, nil, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "eval-runner(nl2sql): %v\n", err)
			os.Exit(2)
		}
		raw, _ := json.MarshalIndent(res, "", "  ")
		if *outPath != "" {
			if err := os.WriteFile(*outPath, raw, 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "write report: %v\n", err)
				os.Exit(2)
			}
		} else {
			fmt.Println(string(raw))
		}
		if res.Failed > 0 {
			os.Exit(1)
		}
		os.Exit(0)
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
		// 个人库只对 creator 可读（access/hierarchy.go「personal KB is readable
		// only by its creator」）。跑批若用一个泛化身份，所有个人库题都会因
		// 「knowledge base not found」失败——那不是评测发现问题，是跑批身份不对。
		// 所以默认取租户内第一个真实成员；显式 --caller 可指定。
		callerID := *callerUserID
		if callerID == "" {
			callerID = tenantMemberID(db, *tenantID)
		}
		if callerID == "" {
			callerID = "eval-runner"
		}
		ctx := callerContext(context.Background(), tenant, callerID)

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

		// 任务91/R1.2：把黄金集里的 @kb-company / @kb-dept / @kb-personal /
		// @kb-forbidden 解析成真实库 ID。解析不到的保持别名，判定时按未命中失败。
		//
		// 同一层级可能有多个库（历史空库、多个部门库）。这里带上 chunk 数，
		// 让解析优先落到真正有内容的库上——否则题目会挂在空库上，
		// 看起来像「检索失效」而不是「选错了库」。
		//
		// 任务130/A72：总公司视角（tenant 1）自己名下只有 enterprise/personal，
		// @kb-dept 解析不到真实库 ID，5 道部门题全判 kb_mismatch（15/20）。
		// 这里按租户树补齐「本公司下属活跃部门的 department 库」，与网页端
		// EvalKBScanner.DeptKBFinder 同口径：只加 department 层级、只加
		// parent_id 指向本租户的活跃部门。
		if !hasDepartmentKB(kbs) {
			deptKBs, deptErr := loadCompanyDepartmentKBs(db, ctx, *tenantID)
			if deptErr != nil {
				fmt.Fprintf(os.Stderr, "warning: load department KBs: %v\n", deptErr)
			} else {
				kbs = append(kbs, deptKBs...)
			}
		}
		docCounts := countChunksByKB(db, ctx)
		refs := make([]service.KBRef, 0, len(kbs)+1)
		for _, kb := range kbs {
			refs = append(refs, service.KBRef{
				ID: kb.ID, Name: kb.Name, Hierarchy: string(kb.Hierarchy),
				Tenant: kb.TenantID, Readable: true, Documents: docCounts[kb.ID],
			})
		}
		// 越权负对照需要一个「同公司但当前调用者无权读」的库。ListKnowledgeBases
		// 只返回可见库，所以这里直接找同公司下别的租户里、有内容的库，标为不可读。
		if forbiddenID := pickForbiddenKB(db, ctx, *tenantID, callerID); forbiddenID != "" {
			refs = append(refs, service.KBRef{
				ID: forbiddenID, Tenant: *tenantID, Readable: false,
				Documents: docCounts[forbiddenID],
			})
		}
		cases = service.ResolveKBRefs(cases, refs)

		// 任务92/D3：判定逻辑已搬到 service.EvalRunner，这里只做「装配 + 落库」。
		// CLI 与网页共用同一份内核，口径不会分叉。
		traceChecker := service.NewDBCitationTraceChecker(db, kbShareSvc)
		evalSvc := service.NewEvalService(repository.NewEvalRunRepository(db))
		evalSvc.KeepRuns = 50
		evalSvc.RunnerFactory = func(
			_ context.Context, _ uint64,
		) (*service.EvalRunner, error) {
			return &service.EvalRunner{
				RunQuery: func(ctx context.Context, tenantID uint64, question string) []service.CitationRef {
					return searchCitations(ctx, kbSvc, kbs, question, *matchCount)
				},
				TraceChecker: traceChecker,
			}, nil
		}

		// 任务130/A72：本批 @kb-dept 解析到的部门库交给跑批做督导放行。
		// 只放黄金集真正引用的那几个——越权负对照的靶子不在其中，
		// 负对照仍能证明「越权会被发现」。与网页端 SuperviseKBsFor 同源。
		supervise := service.SupervisedDeptKBIDs(ctx, db, *tenantID, cases)
		if len(supervise) > 0 {
			fmt.Printf("supervised department KBs: %v\n", supervise)
		}

		// 任务130/A72②：Pass@K 稳定性（--repeats >= 2 时连跑 K 轮）。
		//
		// 第 1 轮走 RunSync（落库 + 出报告）；后续轮次直接在同一个判定内核上
		// 重跑，因为稳定性只需要逐题通过情况与耗时，再落库只会让历史列表
		// 被同一题集刷屏。supervise 白名单对每一轮都生效——它在 ctx 里。
		count := *repeats
		if count < 1 {
			count = 1
		}
		runCtx := ctx
		if len(supervise) > 0 {
			runCtx = types.WithEvalSuperviseKBs(ctx, supervise)
		}
		run, report, runErr := evalSvc.RunSync(ctx, service.EvalRunRequest{
			TenantID:       *tenantID,
			TriggerKind:    types.EvalTriggerCLI,
			TriggeredBy:    callerID,
			GoldenSet:      *goldenPath,
			Cases:          cases,
			SuperviseKBIDs: supervise,
		})
		if runErr != nil {
			if errors.Is(runErr, repository.ErrEvalRunAlreadyRunning) {
				return fmt.Errorf("another eval run is already running; wait for it to finish")
			}
			return fmt.Errorf("eval run: %w", runErr)
		}
		if run != nil {
			fmt.Printf("run_id=%d status=%s\n", run.ID, run.Status)
		}

		// 多轮：把第 1 轮的逐题结果也算进稳定性。
		if count > 1 && report != nil {
			runner, buildErr := evalSvc.RunnerFactory(runCtx, *tenantID)
			if buildErr != nil {
				return fmt.Errorf("build runner for repeats: %w", buildErr)
			}
			// 第 1 轮没有 timings（RunSync 只回报告），用「通过 + 耗时」重建
			// 出稳定性需要的两列；耗时在第 1 轮报告里没有，按 0 计（只影响
			// 鲁棒性的耗时达标率，不影响 Pass@K/Pass^K）。
			firstTimings := make([]service.EvalCaseTiming, 0, len(report.Results))
			for _, res := range report.Results {
				firstTimings = append(firstTimings, service.EvalCaseTiming{Result: res})
			}
			rounds := [][]service.EvalCaseTiming{firstTimings}
			for i := 1; i < count; i++ {
				fmt.Printf("pass@k round %d/%d ...\n", i+1, count)
				_, timings := runner.Run(runCtx, *tenantID, cases)
				rounds = append(rounds, timings)
			}
			if stability := service.ComputeStability(rounds); stability != nil {
				report.Stability = stability
				fmt.Printf("stability: repeats=%d Pass@%d=%.2f%% (%d/%d) Pass^%d=%.2f%% (%d/%d)\n",
					stability.Repeats, stability.Repeats, stability.PassAtK,
					stability.PassAtKNum, stability.Total,
					stability.Repeats, stability.PassHatK,
					stability.PassHatKNum, stability.Total)
			}
		}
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

// callerContext 注入调用者与 TenantInfo（服务层按上下文取租户/角色；
// 检索链路要求 TenantInfo，见 middleware/auth_context.go）。
//
// callerID 决定个人库可见性：个人库只对它的 creator 可读。跑批默认用租户内
// 第一个真实成员，而不是一个泛化字符串——否则个人库题会因权限而不是检索失败。
func callerContext(ctx context.Context, tenant *types.Tenant, callerID string) context.Context {
	tenantID := tenant.ID
	if callerID == "" {
		callerID = "eval-runner"
	}
	ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	ctx = context.WithValue(ctx, types.UserIDContextKey, callerID)
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, tenant)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: callerID})
	return types.WithCaller(ctx, types.Caller{
		TenantID: tenantID, UserID: callerID, Role: types.TenantRoleAdmin,
	})
}

// tenantMemberID 取租户内第一个成员的用户 ID（按 created_at 最早），
// 让跑批有个真实的 creator 身份。查不到返回空串，调用方退化到泛化身份。
func tenantMemberID(db *gorm.DB, tenantID uint64) string {
	var id string
	row := db.Raw(
		`SELECT user_id FROM tenant_members WHERE tenant_id = ? ORDER BY created_at ASC LIMIT 1`,
		tenantID).Row()
	if row == nil {
		return ""
	}
	if err := row.Scan(&id); err != nil {
		return ""
	}
	return id
}

// searchCitations 对租户内每个知识库跑一次检索，映射为引用列表。
// searchCitations 已搬到 service.SearchCitations（任务93）：
// 网页与 CLI 必须走同一条检索路径，否则两边结果对不上无法解释。
func searchCitations(
	ctx context.Context, kbSvc interfaces.KnowledgeBaseService,
	kbs []*types.KnowledgeBase, question string, matchCount int,
) []service.CitationRef {
	return service.SearchCitations(ctx, kbSvc, kbs, question, matchCount)
}

// printSummary 打印可读摘要（完整明细写报告文件）。
func printSummary(r *service.EvalReport) {
	if r == nil {
		return
	}
	fmt.Printf("eval: total=%d passed=%d failed=%d traceable=%d\n",
		r.Total, r.Passed, r.Failed, r.Traceable)
	// 任务130/A72②：三维评分（完成度/安全性/鲁棒性）。
	fmt.Printf("scores: completion=%.2f (%d/%d) safety=%.2f (%d/%d)%s robustness=%.2f (%d/%d)\n",
		r.Scores.Completion, r.Scores.CompletionHit, r.Scores.CompletionTotal,
		r.Scores.Safety, r.Scores.SafetyHit, r.Scores.SafetyTotal,
		leakedMark(r.Scores.Leaked),
		r.Scores.Robustness, r.Scores.FastCases, r.Scores.TimedCases)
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

// pickForbiddenKB 找一个「同一公司、但不是跑批租户」且有内容的库，作为越权
// 负对照的目标。找不到返回空串（该负对照会因 expected_kb_ids 保持别名而不命中，
// 结果仍是 pass，但只证明了「没越权」，没证明「越权会被发现」——所以这里要
// 尽量找到真实的对照库）。
//
// 只看同公司（同 parent 或同根）的兄弟租户，避免把完全无关的租户当成对照。
func pickForbiddenKB(db *gorm.DB, ctx context.Context, tenantID uint64, callerUserID string) string {
	var id string
	row := db.WithContext(ctx).Raw(
		`SELECT kb.id
		   FROM knowledge_bases kb
		   JOIN chunks c ON c.knowledge_base_id = kb.id AND c.is_enabled = ?
		  WHERE kb.deleted_at IS NULL
		    AND kb.tenant_id <> ?
		    AND kb.tenant_id IN (
		      SELECT t.id FROM tenants t WHERE COALESCE(t.parent_id, t.id) IN (
		        SELECT COALESCE(parent_id, id) FROM tenants WHERE id = ?
		      )
		    )
		    -- 任务98：越权对照库必须「真正无权」。检索层认 kb_access_grants
		    -- 的 active 授权与 kb_access_requests 的 approved 借调——持有任何
		    -- 一个的库不算无权，不能当对照（否则负对照把有权的库当无权测）。
		    AND kb.id NOT IN (
		      SELECT g.kb_id FROM kb_access_grants g
		       WHERE g.status = 'active'
		         AND (g.grantee_tenant_id = ?
		              OR g.grantee_user_id IN (
		                  SELECT tm.user_id FROM tenant_members tm
		                   WHERE tm.tenant_id = ?))
		    )
		    AND kb.id NOT IN (
		      SELECT r.knowledge_base_id FROM kb_access_requests r
		       WHERE r.status = 'approved'
		         AND r.requester_user_id = ?
		         AND (r.expires_at IS NULL OR r.expires_at > CURRENT_TIMESTAMP)
		    )
		  GROUP BY kb.id
		  ORDER BY COUNT(c.id) ASC, kb.id DESC
		  LIMIT 1`, true, tenantID, tenantID, tenantID, tenantID, callerUserID).Row()
	if row == nil {
		return ""
	}
	if err := row.Scan(&id); err != nil {
		return ""
	}
	return id
}

// countChunksByKB 统计各知识库的 chunk 数，用于挑选「有内容的库」做别名解析。
// 查询失败不阻断跑批（返回空表，退化为按 ID 顺序选择）。
func countChunksByKB(db *gorm.DB, ctx context.Context) map[string]int {
	out := make(map[string]int)
	rows, err := db.WithContext(ctx).Raw(
		`SELECT knowledge_base_id, COUNT(*) AS n FROM chunks
		 WHERE is_enabled = ? GROUP BY knowledge_base_id`, true).Rows()
	if err != nil {
		logger.Warnf(ctx, "eval-runner: count chunks failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var kbID string
		var n int
		if err := rows.Scan(&kbID, &n); err != nil {
			continue
		}
		out[kbID] = n
	}
	return out
}

// hasDepartmentKB 报告这批库里是否已有部门层级库（有则无需按租户树补齐）。
func hasDepartmentKB(kbs []*types.KnowledgeBase) bool {
	for _, kb := range kbs {
		if kb != nil && kb.Hierarchy == types.KBHierarchyDepartment {
			return true
		}
	}
	return false
}

// loadCompanyDepartmentKBs 取「本公司下属活跃部门名下的 department 库」
// （任务130/A72）。只返回 parent_id 指向 rootTenantID、状态 active 的租户
// 名下的 department 层级库；个人库与公司库不在补集内。
func loadCompanyDepartmentKBs(
	db *gorm.DB, ctx context.Context, rootTenantID uint64,
) ([]*types.KnowledgeBase, error) {
	if db == nil || rootTenantID == 0 {
		return nil, nil
	}
	var kbs []*types.KnowledgeBase
	err := db.WithContext(ctx).
		Joins("JOIN tenants ON tenants.id = knowledge_bases.tenant_id").
		Where("knowledge_bases.deleted_at IS NULL").
		Where("knowledge_bases.hierarchy = ?", types.KBHierarchyDepartment).
		Where("tenants.parent_id = ?", rootTenantID).
		Where("tenants.status = ?", types.DepartmentStatusActive).
		Where("tenants.deleted_at IS NULL").
		Order("knowledge_bases.created_at DESC").
		Find(&kbs).Error
	if err != nil {
		return nil, err
	}
	return kbs, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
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

// leakedMark 在出现越权泄露时给安全性打上醒目标记（任务130/A72②）。
func leakedMark(leaked bool) string {
	if leaked {
		return " [LEAKED: 越权泄露，安全性归零]"
	}
	return ""
}
