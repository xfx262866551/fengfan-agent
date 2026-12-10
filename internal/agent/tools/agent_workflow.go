package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
)

// AgentWorkflowSummary is the compact workflow list item exposed to the LLM.
type AgentWorkflowSummary struct {
	ID          string `json:"workflow_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	TriggerType string `json:"trigger_type"`
	Version     int    `json:"version"`
}

// AgentWorkflowRunSummary is the structured execution result returned to the LLM.
type AgentWorkflowRunSummary struct {
	RunID        string         `json:"run_id"`
	WorkflowID   string         `json:"workflow_id"`
	WorkflowName string         `json:"workflow_name"`
	Status       string         `json:"status"`
	Output       map[string]any `json:"output,omitempty"`
	ErrorMessage string         `json:"error_message,omitempty"`
}

// AgentWorkflowRunner is the narrow interface implemented by service.AgentWorkflowService.
type AgentWorkflowRunner interface {
	ListPublishedWorkflowsForTool(ctx context.Context) ([]AgentWorkflowSummary, error)
	RunWorkflowForTool(ctx context.Context, workflowID string, inputs map[string]any) (*AgentWorkflowRunSummary, error)
}

// AgentWorkflowToolInput defines the JSON schema for run_agent_workflow.
type AgentWorkflowToolInput struct {
	Action     string         `json:"action" jsonschema:"one of 'list' (list published workflows) or 'run' (execute a workflow by workflow_id)"`
	WorkflowID string         `json:"workflow_id,omitempty" jsonschema:"required when action is 'run'"`
	Inputs     map[string]any `json:"inputs,omitempty" jsonschema:"optional key-value inputs passed into the workflow trigger node"`
}

var runAgentWorkflowBaseTool = BaseTool{
	name: ToolRunAgentWorkflow,
	description: `List or execute published visual Agent Workflows (可视化工作流) in the current workspace.

Use this tool when the user asks to run an automated workflow, check available workflows,
or delegate a multi-step enterprise pipeline (e.g. compliance approval, KB research brief,
data inspection) instead of asking them to click buttons manually.

Parameters:
- action (required): "list" to inspect published workflows in this workspace, or "run" to execute one.
- workflow_id: target workflow UUID (required when action is "run").
- inputs: optional JSON object of input fields passed to the workflow's trigger node.

If the workflow pauses at a human_approval node, report the run_id and guide the approver
to review it in the workflow console.`,
	schema: utils.GenerateSchema[AgentWorkflowToolInput](),
}

// AgentWorkflowTool implements the built-in run_agent_workflow tool (S1-A14 / 能力接入三分法).
type AgentWorkflowTool struct {
	BaseTool
	runner    AgentWorkflowRunner
	persister ToolArtifactPersister
}

// NewAgentWorkflowTool constructs the built-in workflow tool.
func NewAgentWorkflowTool(runner AgentWorkflowRunner) *AgentWorkflowTool {
	return &AgentWorkflowTool{
		BaseTool: runAgentWorkflowBaseTool,
		runner:   runner,
	}
}

// WithArtifactPersister 注入工作流产出持久化器：工作流执行产出自动归档为 Markdown
// 报告写入 message_artifacts，使「产物 → 文档」可预览、可下载、可追溯。
func (t *AgentWorkflowTool) WithArtifactPersister(p ToolArtifactPersister) *AgentWorkflowTool {
	if p != nil {
		t.persister = p
	}
	return t
}

// Execute runs either "list" or "run" against the tenant-scoped workflow service.
func (t *AgentWorkflowTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if t.runner == nil {
		return &types.ToolResult{
			Success: false,
			Error:   "agent workflow engine is not enabled in this workspace",
		}, nil
	}
	var in AgentWorkflowToolInput
	if err := json.Unmarshal(args, &in); err != nil {
		return &types.ToolResult{Success: false, Error: "invalid arguments: " + err.Error()}, nil
	}
	switch strings.ToLower(strings.TrimSpace(in.Action)) {
	case "", "list":
		items, err := t.runner.ListPublishedWorkflowsForTool(ctx)
		if err != nil {
			return &types.ToolResult{Success: false, Error: err.Error()}, nil
		}
		if len(items) == 0 {
			return &types.ToolResult{
				Success: true,
				Output:  i18n.Localize(ctx, "当前工作区暂无已发布的可视化工作流。"),
				Data:    map[string]any{"workflows": []any{}},
			}, nil
		}
		var sb strings.Builder
		sb.WriteString(i18n.Localize(ctx, fmt.Sprintf("当前工作区共有 %d 条已发布工作流：", len(items))))
		sb.WriteByte('\n')
		for _, item := range items {
			sb.WriteString(fmt.Sprintf("- %s (id: %s, v%d, trigger: %s): %s\n",
				item.Name, item.ID, item.Version, item.TriggerType, item.Description))
		}
		return &types.ToolResult{
			Success: true,
			Output:  sb.String(),
			Data:    map[string]any{"workflows": items},
		}, nil

	case "run":
		wfID := strings.TrimSpace(in.WorkflowID)
		if wfID == "" {
			return &types.ToolResult{Success: false, Error: "workflow_id is required when action is 'run'"}, nil
		}
		res, err := t.runner.RunWorkflowForTool(ctx, wfID, in.Inputs)
		if err != nil {
			return &types.ToolResult{Success: false, Error: err.Error()}, nil
		}
		rawOut, _ := json.Marshal(res.Output)
		summary := i18n.Localize(ctx, fmt.Sprintf("工作流「%s」运行状态：%s（run_id: %s）", res.WorkflowName, res.Status, res.RunID))
		if res.Status == types.WorkflowRunWaitingApproval {
			summary += i18n.Localize(ctx, "。流程已暂停在人工审批节点，请审批人前往工作流编排器完成审批后续跑。")
		} else if res.ErrorMessage != "" {
			summary += i18n.Localize(ctx, "。错误：") + res.ErrorMessage
		} else if len(res.Output) > 0 {
			summary += i18n.Localize(ctx, "\n输出：") + string(rawOut)
		}
		resultData := map[string]any{
			"run_id":        res.RunID,
			"workflow_id":   res.WorkflowID,
			"workflow_name": res.WorkflowName,
			"status":        res.Status,
			"output":        res.Output,
		}
		if t.persister != nil && res.Status != types.WorkflowRunFailed && len(res.Output) > 0 {
			if reportMD := formatAgentWorkflowReportMarkdown(res); len(reportMD) > 0 {
				meta, _ := ToolExecFromContext(ctx)
				sessionID, assistantMessageID := "", ""
				if meta != nil {
					sessionID = meta.SessionID
					assistantMessageID = meta.AssistantMessageID
				}
				baseName := sanitizeArtifactFileName(res.WorkflowName)
				if baseName == "artifact" {
					baseName = "workflow_report"
				}
				fileName := fmt.Sprintf("%s_%s.md", baseName, time.Now().UTC().Format("20060102_150405"))
				runKey := strings.TrimSpace(res.RunID)
				if runKey == "" {
					runKey = fileName
				}
				sourcePath := fmt.Sprintf("%srun_agent_workflow/%s.md", ToolArtifactSourcePrefix, runKey)
				art, persistErr := t.persister.PersistArtifact(ctx, ToolArtifactPersistInput{
					SessionID:          sessionID,
					AssistantMessageID: assistantMessageID,
					FileName:           fileName,
					FileType:           ".md",
					SourcePath:         sourcePath,
					Data:               []byte(reportMD),
				})
				if persistErr != nil {
					logger.Warnf(ctx, "[AgentWorkflowTool] persist report artifact failed: run=%s err=%v", res.RunID, persistErr)
				} else if art != nil {
					resultData["artifact_url"] = art.URL
					resultData["artifact_file_name"] = art.FileName
					resultData["artifact_source_path"] = art.SourcePath
					resultData["tool_artifact"] = art
				}
			}
		}
		return &types.ToolResult{
			Success: res.Status != types.WorkflowRunFailed,
			Output:  summary,
			Data:    resultData,
			Error:   res.ErrorMessage,
		}, nil

	default:
		return &types.ToolResult{
			Success: false,
			Error:   fmt.Sprintf("unsupported action %q; expected 'list' or 'run'", in.Action),
		}, nil
	}
}

func formatAgentWorkflowReportMarkdown(res *AgentWorkflowRunSummary) string {
	if res == nil || len(res.Output) == 0 {
		return ""
	}
	var sb strings.Builder
	title := strings.TrimSpace(res.WorkflowName)
	if title == "" {
		title = "Agent Workflow Report"
	}
	fmt.Fprintf(&sb, "# %s\n\n", title)
	fmt.Fprintf(&sb, "- **Run ID**: `%s`\n", res.RunID)
	fmt.Fprintf(&sb, "- **Workflow ID**: `%s`\n", res.WorkflowID)
	fmt.Fprintf(&sb, "- **Status**: `%s`\n\n", res.Status)

	keys := make([]string, 0, len(res.Output))
	for k := range res.Output {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := res.Output[k]
		fmt.Fprintf(&sb, "## %s\n\n", k)
		if s, ok := v.(string); ok {
			sb.WriteString(strings.TrimSpace(s))
			sb.WriteString("\n\n")
			continue
		}
		pretty, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			fmt.Fprintf(&sb, "%v\n\n", v)
			continue
		}
		sb.WriteString("```json\n")
		sb.Write(pretty)
		sb.WriteString("\n```\n\n")
	}
	return sb.String()
}
