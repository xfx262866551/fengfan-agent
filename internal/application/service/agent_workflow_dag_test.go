package service

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestAgentWorkflowValidateGraph_ValidAndCycles(t *testing.T) {
	t.Run("builtin templates are all valid DAGs", func(t *testing.T) {
		templates := BuiltinWorkflowTemplates()
		require.GreaterOrEqual(t, len(templates), 3)
		for _, tpl := range templates {
			res := ValidateWorkflowGraph(tpl.Graph)
			require.Truef(t, res.Valid, "template %s invalid: %+v", tpl.ID, res.Errors)
			require.Len(t, res.TopologicalOrder, len(tpl.Graph.Nodes))
		}
	})

	t.Run("detects 3-node cycle via Kahn topological sort", func(t *testing.T) {
		g := types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger, Label: "Start"},
				{ID: "a", Type: types.WorkflowNodeVariable, Label: "A"},
				{ID: "b", Type: types.WorkflowNodeVariable, Label: "B"},
				{ID: "c", Type: types.WorkflowNodeVariable, Label: "C"},
			},
			Edges: []types.WorkflowEdge{
				{ID: "e0", Source: "t1", Target: "a"},
				{ID: "e1", Source: "a", Target: "b"},
				{ID: "e2", Source: "b", Target: "c"},
				{ID: "e3", Source: "c", Target: "a"},
			},
		}
		res := ValidateWorkflowGraph(g)
		require.False(t, res.Valid)
		require.NotEmpty(t, res.Errors)
		require.Equal(t, "CYCLE_DETECTED", res.Errors[0].Code)
	})

	t.Run("rejects self-loop, missing trigger, duplicate trigger, invalid cron, invalid node type", func(t *testing.T) {
		selfLoop := ValidateWorkflowGraph(types.WorkflowGraph{
			Nodes: []types.WorkflowNode{{ID: "t1", Type: types.WorkflowNodeTrigger}},
			Edges: []types.WorkflowEdge{{ID: "e1", Source: "t1", Target: "t1"}},
		})
		require.False(t, selfLoop.Valid)
		require.Equal(t, "SELF_LOOP", selfLoop.Errors[0].Code)

		noTrigger := ValidateWorkflowGraph(types.WorkflowGraph{
			Nodes: []types.WorkflowNode{{ID: "o1", Type: types.WorkflowNodeOutput}},
		})
		require.False(t, noTrigger.Valid)
		require.Equal(t, "MISSING_TRIGGER", noTrigger.Errors[0].Code)

		twoTriggers := ValidateWorkflowGraph(types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger},
				{ID: "t2", Type: types.WorkflowNodeTrigger},
			},
		})
		require.False(t, twoTriggers.Valid)
		require.Equal(t, "MULTIPLE_TRIGGERS", twoTriggers.Errors[0].Code)

		badCron := ValidateWorkflowGraph(types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{
					ID:     "t1",
					Type:   types.WorkflowNodeTrigger,
					Config: map[string]any{"trigger_type": "scheduled", "cron": "not a cron"},
				},
			},
		})
		require.False(t, badCron.Valid)
		require.Equal(t, "INVALID_CRON", badCron.Errors[0].Code)

		badType := ValidateWorkflowGraph(types.WorkflowGraph{
			Nodes: []types.WorkflowNode{
				{ID: "t1", Type: types.WorkflowNodeTrigger},
				{ID: "x1", Type: "malicious_exec"},
			},
		})
		require.False(t, badType.Valid)
		require.Equal(t, "INVALID_NODE_TYPE", badType.Errors[0].Code)
	})
}

func TestAgentWorkflowTemplateAndConditions(t *testing.T) {
	state := newWorkflowRuntimeState(
		map[string]any{"user": "张三", "score": 85, "items": []any{"alpha", "beta"}},
		map[string]any{"stage": "review"},
	)
	state.SetNodeOutput("llm_1", map[string]any{"text": "合同风险较高", "risk": 90})

	require.Equal(t, "张三/review/合同风险较高",
		RenderWorkflowTemplate("{{input.user}}/{{vars.stage}}/{{llm_1.text}}", state))

	rawItems := ResolveWorkflowExpr("{{input.items}}", state)
	slice, ok := rawItems.([]any)
	require.True(t, ok)
	require.Equal(t, []any{"alpha", "beta"}, slice)

	// Nested array index
	require.Equal(t, "beta", RenderWorkflowTemplate("{{input.items.1}}", state))

	// If/else numeric comparison
	h, details, err := evaluateCondition(map[string]any{
		"mode":       "if_else",
		"left_expr":  "{{llm_1.risk}}",
		"operator":   "gte",
		"right_expr": "80",
	}, state)
	require.NoError(t, err)
	require.Equal(t, "true", h)
	require.Equal(t, true, details["result"])

	// Switch matching & default fallback
	hSwitch, _, err := evaluateCondition(map[string]any{
		"mode":      "switch",
		"left_expr": "{{vars.stage}}",
		"cases": []any{
			map[string]any{"value": "draft", "handle": "branch_draft"},
			map[string]any{"value": "review", "handle": "branch_review"},
		},
	}, state)
	require.NoError(t, err)
	require.Equal(t, "branch_review", hSwitch)

	hDefault, _, err := evaluateCondition(map[string]any{
		"mode":      "switch",
		"left_expr": "unknown",
		"cases":     []any{map[string]any{"value": "draft", "handle": "branch_draft"}},
	}, state)
	require.NoError(t, err)
	require.Equal(t, "default", hDefault)
}
