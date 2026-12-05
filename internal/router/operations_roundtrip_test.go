package router

// 任务192/A103 二轮返工（R2-P1-2 / R2-TEST）：操作目录的**真实往返**回归。
//
// 上一轮的覆盖测试只校验「ID 在册、风险分级、角色声明」，于是两类真实缺陷
// 全部漏网：
//
//  1. **写操作没有 body 声明** —— `op.Build` 只能产出空 body，真实 handler 的
//     `ShouldBindJSON` 必然 400。目录里看着有这条操作，实际按下去就报错。
//  2. **响应壳与真实回包不符** —— `op.Project` 严格按 Swagger 声明的 root 取字段；
//     声明成 `DataResponse{data=...}` 而真实回包是顶层 `{"departments":[...]}` 时，
//     Project 取到 nil，模型拿到空 `{}`。
//
// 本文件用**真实 handler 的回包样本**跑 `op.Project`，并用 `op.Build` 构造真实
// 请求体断言每个必填参数都真的被声明。任何一条退化都会在这里变红。

import (
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// projectSample 用真实回包样本跑投影，返回投影后的 JSON 字符串。
func projectSample(t *testing.T, opID, body string) string {
	t.Helper()
	op, ok := operations.Builtin().Get(opID)
	require.True(t, ok, "%s 不在目录", opID)
	projected, err := op.Project([]byte(body))
	require.NoError(t, err, "%s 投影失败（响应壳与真实回包不符）", opID)

	raw, err := json.Marshal(projected.Data)
	require.NoError(t, err)
	if list, ok := projected.Data.([]any); ok {
		require.NotEmpty(t, list, "%s 投影出空列表：响应壳或字段名对不上", opID)
	} else {
		obj, ok := projected.Data.(map[string]any)
		require.True(t, ok, "%s 投影结果既不是对象也不是列表", opID)
		require.NotEmpty(t, obj, "%s 投影出空对象：响应壳或字段名对不上", opID)
	}
	return string(raw)
}

// TestEnterpriseReadOperationsProjectRealResponses 逐个读操作断言「真实回包 →
// 非空投影 + 关键业务字段」。样本取自 handler 的 `c.JSON` 实参形状。
func TestEnterpriseReadOperationsProjectRealResponses(t *testing.T) {
	cases := []struct {
		id     string
		body   string
		fields []string
	}{
		{
			// 顶层 {"departments":[...]}，无 success/data 层。
			id:     "org.department_list",
			body:   `{"departments":[{"id":11,"name":"研发部","status":"active","member_count":2}]}`,
			fields: []string{"研发部", "active"},
		},
		{
			// 顶层 {"members":[...]}。
			id:     "org.company_members",
			body:   `{"members":[{"user_id":"u1","username":"张三","email":"z@x.com","tenant_id":11}]}`,
			fields: []string{"张三"},
		},
		{
			// 顶层 {"requests":[...]}。
			id:     "borrow.list_mine",
			body:   `{"requests":[{"id":"r1","kb_id":"kb1","status":"pending","reason":"季度分析"}]}`,
			fields: []string{"r1"},
		},
		{
			// 顶层 {"grants":[...]} —— 键名是 grants 不是 requests。
			id:     "borrow.list_grants_mine",
			body:   `{"grants":[{"id":"g1","kb_id":"kb1","grant_kind":"borrow","status":"active","kb_name":"财务库"}]}`,
			fields: []string{"g1", "财务库"},
		},
		{
			// {"success":true,"data":[...]}。
			id:     "entity_alias.list",
			body:   `{"success":true,"data":[{"id":"a1","canonical_name":"增值税","alias_name":"VAT","scope_type":"company","enabled":true}]}`,
			fields: []string{"增值税", "VAT"},
		},
		{
			// {"success":true,"data":{"expiry_retrieval_policy":...}}。
			id:     "knowledge_base.get_expiry_policy",
			body:   `{"success":true,"data":{"expiry_retrieval_policy":"demote"}}`,
			fields: []string{"demote"},
		},
		{
			// {"success":true,"report":{...}} —— report 与 success 同级。
			id:     "ops.department_stats",
			body:   `{"success":true,"report":{"period":"2026-12","departments":[{"tenant_id":11,"department_name":"研发部","input_tokens":1000}]}}`,
			fields: []string{"研发部"},
		},
		{
			// {"success":true,"data":version} —— 是 Version 不是 Detail。
			id:     "document_workflow.export",
			body:   `{"success":true,"data":{"id":"v1","version":3,"status":"approved","content":"正文","note":"定稿"}}`,
			fields: []string{"正文"},
		},
		{
			// {"success":true,"data":[...]}，表名/启用态白名单。
			id:     "external_ds.list_tables",
			body:   `{"success":true,"data":[{"table_name":"orders","schema_name":"public","enabled":true,"row_estimate":1200}]}`,
			fields: []string{"orders"},
		},
		{
			// {"success":true,"data":{"shares":[...],"total":N}} —— share_id 必须可读。
			id:     "agent.list_shares",
			body:   `{"success":true,"data":{"shares":[{"id":"s1","agent_id":"ag1","organization_id":"o1","organization_name":"研发部","permission":"viewer","created_at":"2026-12-03T00:00:00Z"}],"total":1}}`,
			fields: []string{"s1"},
		},
		{
			// {"success":true,"data":[AutomationGrant]}，Lapse 参与投影。
			id:     "automation.list_grants",
			body:   `{"success":true,"data":[{"grant_key":"g1","label":"读取客户表","risk":"write","lapse":"审批已过期"}]}`,
			fields: []string{"读取客户表"},
		},
		{
			// 阶段10 任务201：近期执行轨迹摘要投影。
			id:     "ops.traces",
			body:   `{"success":true,"data":[{"trace_key":"traj:1","source_kind":"agent_turn","tenant_id":11,"session_id":"sess-1","request_id":"req-1","outcome":"completed","total_steps":3,"retry_count":1,"failover_count":0,"total_tokens":420,"estimated_cost_micros":840,"duration_ms":1250,"created_at":"2026-12-06T00:00:00Z"}]}`,
			fields: []string{"sess-1", "agent_turn"},
		},
		{
			// 阶段10 任务201：跨表统一排障时间线投影。
			id:     "ops.trace_timeline",
			body:   `{"success":true,"data":{"summary":{"session_id":"sess-1","total_duration_ms":980,"bottleneck_kind":"tool_step","bottleneck_name":"search_knowledge","bottleneck_duration_ms":650},"events":[{"kind":"tool_step","title":"search_knowledge","status":"completed","duration_ms":650,"timestamp":"2026-12-06T00:00:00Z"}]}}`,
			fields: []string{"search_knowledge", "tool_step"},
		},
		{
			// 阶段10 任务202：真实业务成果核算与单任务成本投影。
			id:     "ops.outcomes",
			body:   `{"success":true,"data":{"doc_approved_or_published":5,"workflow_runs_completed":8,"automation_runs_succeeded":3,"human_directives_completed":4,"ai_directives_completed":2,"agent_completed_turns":10,"agent_total_turns":10,"autonomous_completion_rate":100,"total_closed_tasks":32,"total_tokens":64000,"total_cost_micros":128000,"avg_tokens_per_closed_task":2000,"avg_cost_micros_per_closed_task":4000,"scene_breakdown":[{"scene":"chat_agent","calls":20,"total_tokens":40000,"estimated_cost_micros":80000}]}}`,
			fields: []string{"chat_agent", "4000"},
		},
		{
			// 阶段10 任务202：知识盲区榜投影（确保 top_unanswered_clusters 不被暴露进投影）。
			id:     "ops.blind_spots",
			body:   `{"success":true,"data":{"total_no_answer":6,"no_answer_by_reason":[{"reason":"no_results","count":4}],"total_thumbs_down":3,"pending_thumbs_down":2,"promoted_faq_count":1,"thumbs_down_by_reason":[{"reason":"outdated","count":2}],"zero_hit_doc_count":1,"zero_hit_docs":[{"knowledge_id":"k1","title":"报销制度2024","knowledge_base_id":"kb1","tenant_id":11,"hit_count":0,"created_at":"2026-12-06T00:00:00Z"}],"top_unanswered_clusters":[{"question_masked":"机密员工提问不应进助手投影","count":4,"dominant_reason":"no_results","last_seen_at":"2026-12-06T00:00:00Z"}]}}`,
			fields: []string{"报销制度2024", "no_results"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			got := projectSample(t, tc.id, tc.body)
			for _, field := range tc.fields {
				assert.Contains(t, got, field, "%s 投影丢失关键字段 %q", tc.id, field)
			}
			if tc.id == "ops.blind_spots" {
				assert.NotContains(t, got, "机密员工提问不应进助手投影", "ops.blind_spots 严禁将用户提问文本暴露进 @x-agent 投影")
			}
		})
	}
}

// TestEnterpriseWriteOperationsBuildUsableBodies 断言每个写操作都能用**模型可见
// 参数**构造出非空请求体——空 body 会让 handler 的 ShouldBindJSON 直接 400。
func TestEnterpriseWriteOperationsBuildUsableBodies(t *testing.T) {
	cases := []struct {
		id     string
		params map[string]any
		// want 是请求体里必须出现的键（证明字段真的进了 body）。
		want []string
	}{
		{
			id:     "agent.share",
			params: map[string]any{"agent_id": "ag1", "organization_id": "o1", "permission": "viewer"},
			want:   []string{"organization_id", "permission"},
		},
		{
			id: "portal.publish",
			params: map[string]any{
				"knowledge_base_id": "kb1", "slug": "handbook",
				"title": "员工手册", "access_mode": "company",
			},
			want: []string{"slug", "title", "access_mode"},
		},
		{
			id: "member.update_profile",
			params: map[string]any{
				"workspace_id": "1", "user_id": "u1",
				"job_title": "后端工程师", "job_category": "engineering", "seat_index": 7,
			},
			want: []string{"job_title", "job_category", "seat_index"},
		},
		{
			id: "knowledge_base.set_expiry_policy",
			params: map[string]any{
				"knowledge_base_id": "kb1", "expiry_retrieval_policy": "demote",
			},
			want: []string{"expiry_retrieval_policy"},
		},
		{
			id: "feedback.promote_faq",
			params: map[string]any{
				"workspace_id": "1", "feedback_id": "f1",
				"kb_id": "kb1", "question": "如何报销", "answer": "走 OA 流程",
			},
			want: []string{"kb_id", "question", "answer"},
		},
		{
			id:     "notification.mark_read",
			params: map[string]any{"scope": "listed", "ids": []string{"n1", "n2"}},
			want:   []string{"scope", "ids"},
		},
		{
			id:     "agent.set_shared_disabled",
			params: map[string]any{"agent_id": "ag1", "disabled": true},
			want:   []string{"agent_id", "disabled"},
		},
		{
			id: "directive.create_ai",
			params: map[string]any{
				"dept_tenant_id": "11", "target_kind": "ai_agent", "target_entity_id": "ag1",
				"directive_type": "instruct", "title": "汇总周报", "content": "整理本周研发进展",
			},
			want: []string{"target_kind", "target_entity_id", "title", "content"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			op, ok := operations.Builtin().Get(tc.id)
			require.True(t, ok, "%s 不在目录", tc.id)

			raw := map[string]json.RawMessage{}
			for k, v := range tc.params {
				encoded, err := json.Marshal(v)
				require.NoError(t, err)
				raw[k] = encoded
			}
			call, err := op.Build(raw)
			require.NoError(t, err, "%s 参数构造失败（缺声明？）", tc.id)
			require.NotEmpty(t, call.Body, "%s 构造出空 body：handler 的 ShouldBindJSON 会 400", tc.id)

			var body map[string]any
			require.NoError(t, json.Unmarshal(call.Body, &body))
			require.NotEmpty(t, body, "%s body 为空对象", tc.id)
			for _, key := range tc.want {
				assert.Contains(t, body, key, "%s 的请求体缺少 %q", tc.id, key)
			}
		})
	}
}

// TestEnterpriseNoMutatingOperationBuildsEmptyBody 是上面两组用例的**兜底**：
// 任何写操作只要它声明了 body 参数，就必须能用一个最小参数集构造出非空 body。
// 这里不逐个列举字段，而是断言「声明的 body 参数不是摆设」。
func TestEnterpriseNoMutatingOperationDeclaresBodyWithoutUsingIt(t *testing.T) {
	for _, op := range operations.Builtin().All() {
		if !op.Risk.Mutates() {
			continue
		}
		var bodyParams int
		for _, p := range op.Params {
			if p.In == operations.InBody {
				bodyParams++
			}
		}
		// 没有 body 参数时，Build 会产出 nil Body ——对纯路径/查询的写操作是正常的
		// （如 automation.pause）。这里只要求"有 body 参数就真的进 body"，
		// 由上一个测试逐条验证；此处抓的是另一种退化：
		// 声明了 body 参数却全部未被使用（= 注解写了但结构体没打 tag）。
		if bodyParams == 0 {
			continue
		}
		args := map[string]json.RawMessage{}
		for _, p := range op.Params {
			if !p.Required {
				continue
			}
			switch p.Type {
			case operations.TypeString:
				args[p.Name] = json.RawMessage(`"x"`)
			case operations.TypeInteger:
				args[p.Name] = json.RawMessage(`1`)
			case operations.TypeNumber:
				args[p.Name] = json.RawMessage(`1`)
			case operations.TypeBoolean:
				args[p.Name] = json.RawMessage(`true`)
			case operations.TypeStringList:
				args[p.Name] = json.RawMessage(`["x"]`)
			case operations.TypeIntegerList:
				args[p.Name] = json.RawMessage(`[1]`)
			}
		}
		call, err := op.Build(args)
		if err != nil {
			// 枚举/范围类约束会拒掉占位值，属正常；这里只关心"能否产出 body"。
			continue
		}
		if len(call.Body) == 0 {
			t.Errorf("%s 声明了 %d 个 body 参数却构造出空 body", op.ID, bodyParams)
		}
	}
}
