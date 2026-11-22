package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
)

// submit_document_workflow 工具（阶段2 收口 任务116/A67①②）。
//
// 文档工作流（公文/周报的起草→人审→下发）此前只能在独立页面手动填表，
// Agent 在对话里调不到——正是 AGENTS.md「能力接入三分法」点名的反例形态。
// 本工具把「起草稿入库 + 提交人审」接进对话：Agent 在对话或画布里写好的
// 正文直接落库建单，submit_for_review=true 时一并提交进入 in_review。
//
// 审批（Review）刻意不做成工具：审批是管理员的人工决策（职责分离——
// 作者不能自批），必须走人（页面/管理员），不能让模型替人点批准。
//
// 实现走 service.DocumentWorkflowService（经 agentService 注入，与
// query_external_db 的 runner 模式相同，避免 tools ↔ service 循环依赖）。

var documentWorkflowTool = BaseTool{
	name: ToolSubmitDocumentWorkflow,
	description: `Create a document workflow (公文/周报/汇报/合同) from content you
drafted in this conversation, and optionally submit it for review.

Use this when the user asks to 存稿 / 提交审批 / 走审批流程 for a document you
have written here — do NOT tell the user to open the document-workflows page
and paste the text by hand.

Parameters:
- title (required): document title, at most 200 characters.
- doc_type: one of general, gongwen, weekly, report, contract. Default general.
- content (required): the full document body you drafted (plain text).
- submit_for_review: true to immediately submit into the review queue
  (status in_review). The user then waits for an admin to approve; export is
  blocked (409) until approval. Default false keeps it a draft.

Returns the workflow ID, version and current status. Approval itself is done
by an administrator in the document-workflows page — you cannot approve
documents, and neither can the user if they authored this one.`,
	schema: utils.GenerateSchema[DocumentWorkflowToolInput](),
}

// DocumentWorkflowToolInput 是工具入参。
type DocumentWorkflowToolInput struct {
	// Title 文档标题（≤200 字符）。
	Title string `json:"title" jsonschema:"document title, at most 200 characters"`
	// DocType 文档类型：general / gongwen / weekly / report / contract。
	DocType string `json:"doc_type,omitempty" jsonschema:"one of general, gongwen, weekly, report, contract; default general"`
	// Content 完整正文（Agent 在对话或画布里起草的稿子）。
	Content string `json:"content" jsonschema:"full document body drafted in this conversation"`
	// SubmitForReview true = 立即提交进入人审（in_review）。
	SubmitForReview bool `json:"submit_for_review,omitempty" jsonschema:"true to submit into the review queue immediately; default false keeps a draft"`
}

// DocumentWorkflowCreator 由 service.DocumentWorkflowService 实现。
type DocumentWorkflowCreator interface {
	Create(ctx context.Context, in types.DocumentWorkflowDraftInput) (*types.DocumentWorkflowDetail, error)
	Submit(ctx context.Context, id string) (*types.DocumentWorkflowDetail, error)
}

// DocumentWorkflowTool 是 submit_document_workflow 的实现。
type DocumentWorkflowTool struct {
	BaseTool
	svc       DocumentWorkflowCreator
	persister ToolArtifactPersister
}

// NewDocumentWorkflowTool constructs the tool. svc 为 nil 时不注册
// （见 registerTools）：工作流功能关闭的部署看不到这个工具。
func NewDocumentWorkflowTool(svc DocumentWorkflowCreator) *DocumentWorkflowTool {
	return &DocumentWorkflowTool{BaseTool: documentWorkflowTool, svc: svc}
}

// WithArtifactPersister 注入文档快照产物持久化器（任务136/A69⑦）：
// 建单/提审成功后同步保存 .md 只读快照到 FileService 并写入 message_artifacts 表。
func (t *DocumentWorkflowTool) WithArtifactPersister(p ToolArtifactPersister) *DocumentWorkflowTool {
	if p != nil {
		t.persister = p
	}
	return t
}

// Execute 落库建单，可选立即提交人审。
func (t *DocumentWorkflowTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if t.svc == nil {
		return &types.ToolResult{
			Success: false, Error: "document workflow is not enabled in this workspace",
		}, nil
	}
	var in DocumentWorkflowToolInput
	if err := json.Unmarshal(args, &in); err != nil {
		return &types.ToolResult{Success: false, Error: "invalid arguments: " + err.Error()}, nil
	}
	if strings.TrimSpace(in.Title) == "" {
		return &types.ToolResult{Success: false, Error: "title is required"}, nil
	}
	if strings.TrimSpace(in.Content) == "" {
		return &types.ToolResult{Success: false, Error: "content is required"}, nil
	}
	cleanContent := stripKBTags(in.Content)
	if strings.TrimSpace(cleanContent) == "" {
		return &types.ToolResult{Success: false, Error: "content is required"}, nil
	}
	created, err := t.svc.Create(ctx, types.DocumentWorkflowDraftInput{
		Title:   strings.TrimSpace(in.Title),
		DocType: strings.TrimSpace(in.DocType),
		Content: cleanContent,
		Note:    "submitted via agent conversation",
	})
	if err != nil {
		return &types.ToolResult{Success: false, Error: err.Error()}, nil
	}
	status := created.Workflow.Status
	version := created.Workflow.CurrentVersion
	if in.SubmitForReview {
		submitted, err := t.svc.Submit(ctx, created.Workflow.ID)
		if err != nil {
			// 建单成功但提交失败：如实报告两条状态，稿子没丢。
			return &types.ToolResult{
				Success: false,
				Error: fmt.Sprintf("workflow %s (v%d) was created as draft, but submit failed: %v",
					created.Workflow.ID, created.Workflow.CurrentVersion, err),
			}, nil
		}
		status = submitted.Workflow.Status
		version = submitted.Workflow.CurrentVersion
	}
	summary := summarizeDocumentContent(cleanContent, 160)
	data, _ := json.Marshal(map[string]any{
		"workflow_id": created.Workflow.ID,
		"title":       created.Workflow.Title,
		"doc_type":    created.Workflow.DocType,
		"version":     version,
		"status":      status,
		"summary":     summary,
	})
	resultData := map[string]any{
		"display_type": "document_workflow",
		"workflow_id":  created.Workflow.ID,
		"title":        created.Workflow.Title,
		"doc_type":     created.Workflow.DocType,
		"content":      cleanContent,
		"summary":      summary,
		"version":      version,
		"status":       status,
		"payload":      string(data),
	}

	if t.persister != nil {
		meta, _ := ToolExecFromContext(ctx)
		sessionID := ""
		assistantMessageID := ""
		if meta != nil {
			sessionID = meta.SessionID
			assistantMessageID = meta.AssistantMessageID
		}
		fileName := sanitizeArtifactFileName(created.Workflow.Title) + ".md"
		sourcePath := fmt.Sprintf("%ssubmit_document_workflow/%s.md", ToolArtifactSourcePrefix, created.Workflow.ID)
		art, persistErr := t.persister.PersistArtifact(ctx, ToolArtifactPersistInput{
			SessionID:          sessionID,
			AssistantMessageID: assistantMessageID,
			TenantID:           created.Workflow.TenantID,
			FileName:           fileName,
			FileType:           ".md",
			SourcePath:         sourcePath,
			Data:               []byte(cleanContent),
		})
		if persistErr != nil {
			logger.Warnf(ctx, "[DocumentWorkflowTool] persist markdown artifact failed: workflow=%s err=%v",
				created.Workflow.ID, persistErr)
		} else if art != nil {
			resultData["artifact_url"] = art.URL
			resultData["artifact_file_name"] = art.FileName
			resultData["artifact_source_path"] = art.SourcePath
			resultData["tool_artifact"] = art
		}
	}

	return &types.ToolResult{
		Success: true,
		Output: fmt.Sprintf("document workflow created: id=%s status=%s version=%d",
			created.Workflow.ID, status, version),
		Data: resultData,
	}, nil
}

var (
	kbOpenOrSelfCloseTagRe = regexp.MustCompile(`(?is)<kb\b[^>]*\/?>`)
	kbCloseTagRe           = regexp.MustCompile(`(?is)</kb\s*>`)
)

// stripKBTags removes inline knowledge-base citation tags (<kb ...>, <kb .../>, </kb>)
// while preserving surrounding Markdown structure and non-kb tags like <kbd>.
func stripKBTags(content string) string {
	if content == "" {
		return ""
	}
	cleaned := kbOpenOrSelfCloseTagRe.ReplaceAllString(content, "")
	return kbCloseTagRe.ReplaceAllString(cleaned, "")
}

func summarizeDocumentContent(content string, maxRunes int) string {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" || maxRunes <= 0 {
		return ""
	}
	compact := strings.Join(strings.Fields(trimmed), " ")
	runes := []rune(compact)
	if len(runes) <= maxRunes {
		return compact
	}
	return string(runes[:maxRunes]) + "..."
}
