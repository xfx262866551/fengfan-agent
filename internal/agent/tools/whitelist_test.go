package tools

// 任务45/A41 工具白名单策略的单元测试。
// 验收口径：record 模式只报不减；显式授予的敏感工具保留；未显式授予的全列。

import (
	"reflect"
	"testing"
)

func TestWouldBlockSensitiveTools_DefaultAgentBlocked(t *testing.T) {
	// 默认集 agent（allowed=nil 等价空串）且注册表里有 shell/沙箱写/外部库
	// → 全部列为会拦。
	present := []string{
		ToolSearchKnowledge, ToolReadDocument,
		ToolShellExec, ToolShellExecAsync, ToolWriteSandboxFile, ToolEditSandboxFile, ToolQueryExternalDB,
	}
	got := WouldBlockSensitiveTools(present, nil)
	want := []string{
		ToolEditSandboxFile, ToolQueryExternalDB, ToolShellExec, ToolShellExecAsync, ToolWriteSandboxFile,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("默认集应全拦敏感工具\n got=%v\nwant=%v", got, want)
	}
}

func TestWouldBlockSensitiveTools_ExplicitGrantKept(t *testing.T) {
	// agent 显式点名 shell_exec → 只拦未点名的其余敏感工具。
	present := []string{ToolShellExec, ToolShellExecAsync, ToolWriteSandboxFile, ToolQueryExternalDB}
	got := WouldBlockSensitiveTools(present, []string{ToolShellExec, ToolSearchKnowledge})
	want := []string{ToolQueryExternalDB, ToolShellExecAsync, ToolWriteSandboxFile}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("显式授予判定错误\n got=%v\nwant=%v", got, want)
	}
}

func TestWouldBlockSensitiveTools_NoSensitivePresent(t *testing.T) {
	// 只读 agent：注册表没有敏感工具 → nothing to block（record 无噪声）。
	got := WouldBlockSensitiveTools([]string{ToolSearchKnowledge, ToolReadDocument}, nil)
	if len(got) != 0 {
		t.Fatalf("无敏感工具时不应报拦截: %v", got)
	}
}

func TestRestrictToSensitiveFiltered_KeepsNonSensitive(t *testing.T) {
	full := []string{ToolSearchKnowledge, ToolShellExec, ToolReadDocument}
	kept := RestrictToSensitiveFiltered(full, []string{ToolShellExec})
	if !reflect.DeepEqual(kept, []string{ToolSearchKnowledge, ToolReadDocument}) {
		t.Fatalf("裁剪结果错误: %v", kept)
	}
}

func TestRiskCategoryOf(t *testing.T) {
	cases := map[string]string{
		ToolShellExec:        "command_exec",
		ToolShellExecAsync:   "command_exec",
		ToolWriteSandboxFile: "file_write",
		ToolEditSandboxFile:  "file_write",
		ToolQueryExternalDB:  "external_db",
		ToolSearchKnowledge:  "",
	}
	for name, want := range cases {
		if got := RiskCategoryOf(name); got != want {
			t.Errorf("%s: got %q want %q", name, got, want)
		}
	}
}
