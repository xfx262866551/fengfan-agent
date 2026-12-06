package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/types"
)

// Browser-authorized local folder project CRUD tools (Proposal §9).
// All file reads/writes execute strictly inside the initiator's own browser
// FileSystemDirectoryHandle via the PageActor callback channel:
//   - Zero host server disk access;
//   - Strict relative path traversal guard (no .. or absolute paths);
//   - Write/edit honor user's 3-tier mode (confirm / auto_edit / full_access);
//   - Delete ALWAYS triggers mandatory secondary confirmation in the browser.
const (
	ToolLocalProjectList   = "local_project_list"
	ToolLocalProjectRead   = "local_project_read"
	ToolLocalProjectWrite  = "local_project_write"
	ToolLocalProjectEdit   = "local_project_edit"
	ToolLocalProjectDelete = "local_project_delete"

	localProjectInteractiveTimeout = 90 * time.Second
)

const localProjectListDesc = "" +
	"List files and subdirectories inside the local folder project the user authorized in their browser. " +
	"Use this first to inspect project structure before reading, creating, or editing files. " +
	"If the user has not authorized a local folder yet, the tool explains how they can click the '本地项目' folder button in the chat bar."

const localProjectListSchema = `{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Relative directory path inside the project (leave empty for project root)."
    },
    "recursive": {
      "type": "boolean",
      "description": "Whether to recursively list nested subdirectories (up to 200 entries)."
    }
  },
  "additionalProperties": false
}`

const localProjectReadDesc = "" +
	"Read a text/code file with line numbers OR search text across files in the user's browser-authorized local project folder. " +
	"Pass 'path' to read a specific file (with optional start_line and line_count), or pass 'query' to search keywords across project files."

const localProjectReadSchema = `{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Relative file path to read (e.g. 'README.md' or 'src/index.ts')."
    },
    "query": {
      "type": "string",
      "description": "Optional keyword to search across text files in the local project when path is omitted."
    },
    "start_line": {
      "type": "integer",
      "minimum": 1,
      "description": "First line number to read (1-indexed, default 1)."
    },
    "line_count": {
      "type": "integer",
      "minimum": 1,
      "maximum": 400,
      "description": "Number of lines to return (default 200, max 400)."
    }
  },
  "additionalProperties": false
}`

const localProjectWriteDesc = "" +
	"Create a new file or replace the contents of a file inside the user's browser-authorized local project folder. " +
	"Parent directories are created automatically when create_dirs is true. In 'confirm' mode the user reviews and approves the write in their browser."

const localProjectWriteSchema = `{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Relative file path inside the project (e.g. 'docs/plan.md' or 'src/utils/helper.ts')."
    },
    "content": {
      "type": "string",
      "description": "Complete text content to write to the file."
    },
    "create_dirs": {
      "type": "boolean",
      "description": "Create missing parent directories automatically (default true)."
    }
  },
  "required": ["path", "content"],
  "additionalProperties": false
}`

const localProjectEditDesc = "" +
	"Modify an existing file in the user's browser-authorized local project folder by replacing an exact unique snippet (old_text -> new_text). " +
	"Always read the file first with local_project_read so old_text matches uniquely."

const localProjectEditSchema = `{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Relative file path inside the project."
    },
    "old_text": {
      "type": "string",
      "description": "Exact existing text to replace (must occur once in the file)."
    },
    "new_text": {
      "type": "string",
      "description": "Replacement text."
    }
  },
  "required": ["path", "old_text", "new_text"],
  "additionalProperties": false
}`

const localProjectDeleteDesc = "" +
	"Delete a file or empty directory inside the user's browser-authorized local project folder. " +
	"By safety policy, the browser ALWAYS asks the user for explicit secondary confirmation before deleting."

const localProjectDeleteSchema = `{
  "type": "object",
  "properties": {
    "path": {
      "type": "string",
      "description": "Relative file or empty directory path to delete."
    }
  },
  "required": ["path"],
  "additionalProperties": false
}`

type localProjectTool struct {
	BaseTool
	actor approval.PageActor
}

type LocalProjectListTool struct{ localProjectTool }
type LocalProjectReadTool struct{ localProjectTool }
type LocalProjectWriteTool struct{ localProjectTool }
type LocalProjectEditTool struct{ localProjectTool }
type LocalProjectDeleteTool struct{ localProjectTool }

func NewLocalProjectListTool(actor approval.PageActor) *LocalProjectListTool {
	return &LocalProjectListTool{localProjectTool{
		BaseTool: NewBaseTool(ToolLocalProjectList, localProjectListDesc, json.RawMessage(localProjectListSchema)),
		actor:    actor,
	}}
}

func NewLocalProjectReadTool(actor approval.PageActor) *LocalProjectReadTool {
	return &LocalProjectReadTool{localProjectTool{
		BaseTool: NewBaseTool(ToolLocalProjectRead, localProjectReadDesc, json.RawMessage(localProjectReadSchema)),
		actor:    actor,
	}}
}

func NewLocalProjectWriteTool(actor approval.PageActor) *LocalProjectWriteTool {
	return &LocalProjectWriteTool{localProjectTool{
		BaseTool: NewBaseTool(ToolLocalProjectWrite, localProjectWriteDesc, json.RawMessage(localProjectWriteSchema)),
		actor:    actor,
	}}
}

func NewLocalProjectEditTool(actor approval.PageActor) *LocalProjectEditTool {
	return &LocalProjectEditTool{localProjectTool{
		BaseTool: NewBaseTool(ToolLocalProjectEdit, localProjectEditDesc, json.RawMessage(localProjectEditSchema)),
		actor:    actor,
	}}
}

func NewLocalProjectDeleteTool(actor approval.PageActor) *LocalProjectDeleteTool {
	return &LocalProjectDeleteTool{localProjectTool{
		BaseTool: NewBaseTool(ToolLocalProjectDelete, localProjectDeleteDesc, json.RawMessage(localProjectDeleteSchema)),
		actor:    actor,
	}}
}

func (t *localProjectTool) dispatch(
	ctx context.Context,
	action types.PageActionPromptRequest,
	timeout time.Duration,
	displayType string,
) (*types.ToolResult, error) {
	if err := action.Validate(); err != nil {
		return operationFailure(err.Error()), nil
	}
	meta, _ := ToolExecFromContext(ctx)
	if t.actor == nil || !meta.Attended() || meta.EventBus == nil {
		return operationFailure("local project operations require the initiator's active web session"), nil
	}
	res, err := t.actor.RequestPageAction(ctx, approval.PageActionRequest{
		TenantID:           types.CallerFromContext(ctx).TenantID,
		UserID:             meta.UserID,
		SessionID:          meta.SessionID,
		AssistantMessageID: meta.AssistantMessageID,
		RequestID:          meta.RequestID,
		ToolCallID:         meta.ToolCallID,
		EventBus:           meta.EventBus,
		Action:             action,
		Timeout:            timeout,
	})
	if err != nil {
		return operationFailure(fmt.Sprintf("local project channel error: %v", err)), nil
	}
	if !res.Answered {
		reason := res.Reason
		if reason == "" {
			reason = "no response from browser"
		}
		return operationFailure(fmt.Sprintf("browser local project did not respond (%s); ensure the page stays open", reason)), nil
	}
	if res.Response.Declined {
		return operationFailure("the user declined or canceled this local file operation"), nil
	}
	if res.Response.Error != "" {
		return operationFailure(res.Response.Error), nil
	}
	return &types.ToolResult{
		Success: true,
		Output:  quoteLocalProjectOutput(res.Response.Location, res.Response.Snapshot),
		Data: map[string]interface{}{
			"display_type": displayType,
			"project":      res.Response.Location,
		},
	}, nil
}

func quoteLocalProjectOutput(project, body string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<local_project name=\"%s\">\n", escapePageAttr(project))
	b.WriteString(strings.ReplaceAll(body, "</local_project", "&lt;/local_project"))
	b.WriteString("\n</local_project>")
	return b.String()
}

func (t *LocalProjectListTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	var input struct {
		Path      string `json:"path"`
		Recursive *bool  `json:"recursive"`
	}
	if len(bytes.TrimSpace(args)) > 0 {
		if err := decodeStrict(args, &input); err != nil {
			return operationFailure(fmt.Sprintf("invalid arguments: %v", err)), nil
		}
	}
	recursive := true
	if input.Recursive != nil {
		recursive = *input.Recursive
	}
	return t.dispatch(ctx, types.PageActionPromptRequest{
		Action: types.PageActionLocalList,
		LocalFS: &types.LocalFSAction{
			Path:      input.Path,
			Recursive: &recursive,
		},
	}, approval.DefaultPageActionTimeout, ToolLocalProjectList)
}

func (t *LocalProjectReadTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	var input struct {
		Path      string `json:"path"`
		Query     string `json:"query"`
		StartLine int    `json:"start_line"`
		LineCount int    `json:"line_count"`
	}
	if len(bytes.TrimSpace(args)) > 0 {
		if err := decodeStrict(args, &input); err != nil {
			return operationFailure(fmt.Sprintf("invalid arguments: %v", err)), nil
		}
	}
	if strings.TrimSpace(input.Path) == "" && strings.TrimSpace(input.Query) == "" {
		return operationFailure("provide either 'path' to read a file or 'query' to search across project files"), nil
	}
	if input.StartLine == 0 {
		input.StartLine = 1
	}
	if input.LineCount == 0 {
		input.LineCount = 200
	}
	return t.dispatch(ctx, types.PageActionPromptRequest{
		Action: types.PageActionLocalRead,
		LocalFS: &types.LocalFSAction{
			Path:      input.Path,
			Query:     strings.TrimSpace(input.Query),
			StartLine: input.StartLine,
			LineCount: input.LineCount,
		},
	}, approval.DefaultPageActionTimeout, ToolLocalProjectRead)
}

func (t *LocalProjectWriteTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	input := struct {
		Path       string `json:"path"`
		Content    string `json:"content"`
		CreateDirs *bool  `json:"create_dirs"`
	}{}
	if err := decodeStrict(args, &input); err != nil {
		return operationFailure(fmt.Sprintf("invalid arguments: %v", err)), nil
	}
	createDirs := true
	if input.CreateDirs != nil {
		createDirs = *input.CreateDirs
	}
	return t.dispatch(ctx, types.PageActionPromptRequest{
		Action: types.PageActionLocalWrite,
		LocalFS: &types.LocalFSAction{
			Path:       input.Path,
			Content:    input.Content,
			CreateDirs: &createDirs,
		},
	}, localProjectInteractiveTimeout, ToolLocalProjectWrite)
}

func (t *LocalProjectEditTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	var input struct {
		Path    string `json:"path"`
		OldText string `json:"old_text"`
		NewText string `json:"new_text"`
	}
	if err := decodeStrict(args, &input); err != nil {
		return operationFailure(fmt.Sprintf("invalid arguments: %v", err)), nil
	}
	return t.dispatch(ctx, types.PageActionPromptRequest{
		Action: types.PageActionLocalEdit,
		LocalFS: &types.LocalFSAction{
			Path:    input.Path,
			OldText: input.OldText,
			NewText: input.NewText,
		},
	}, localProjectInteractiveTimeout, ToolLocalProjectEdit)
}

func (t *LocalProjectDeleteTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	var input struct {
		Path string `json:"path"`
	}
	if err := decodeStrict(args, &input); err != nil {
		return operationFailure(fmt.Sprintf("invalid arguments: %v", err)), nil
	}
	return t.dispatch(ctx, types.PageActionPromptRequest{
		Action: types.PageActionLocalDelete,
		LocalFS: &types.LocalFSAction{
			Path: input.Path,
		},
	}, localProjectInteractiveTimeout, ToolLocalProjectDelete)
}
