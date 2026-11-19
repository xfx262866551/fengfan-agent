package tools

// 任务45/A41（PRD 7.2-43② / 设计 D17.2）：工具白名单默认最小。
//
// 判定口径：
//   - 敏感写域 = 命令执行（shell_exec/shell_exec_async）、沙箱文件写入
//     （write_sandbox_file/edit_sandbox_file）、外部库查询（query_external_db，
//     只读分级但访问客户生产库，同属需显式授予）。
//   - 显式授予 = agent 的 allowed_tools 非 nil 且点名该工具（用户在 agent
//     配置里勾选/保留过 = 场景授予）。
//   - allowed_tools 为 nil（走 DefaultAllowedTools 只读默认集）或空表
//     （什么都不给）时，注册表里实际存在的敏感工具都属于「未授予」。
//
// record 模式只上报 would_block 清单（日志 + 审计），enforce 模式才真正
// 从注册表裁剪——用户要求先观察会拦到谁，再切拦截。

import "sort"

// SensitiveToolNames 返回敏感写域工具名（白名单与二次确认共用）。
func SensitiveToolNames() []string {
	return []string{
		ToolShellExec,        // 命令执行
		ToolShellExecAsync,   // 命令执行（等价工具）
		ToolWriteSandboxFile, // 沙箱文件写入
		ToolEditSandboxFile,  // 沙箱文件修改
		ToolQueryExternalDB,  // 外部库查询（访问客户生产库）
	}
}

// RiskCategoryOf 把工具名映射到风险类别（任务46/A42 的确认按类别锁用）。
// 未知工具返回空串（不属于敏感写域）。
func RiskCategoryOf(name string) string {
	switch name {
	case ToolShellExec, ToolShellExecAsync:
		return "command_exec"
	case ToolWriteSandboxFile, ToolEditSandboxFile:
		return "file_write"
	case ToolQueryExternalDB:
		return "external_db"
	}
	return ""
}

// WouldBlockSensitiveTools 返回 present 中属于敏感写域且未被显式授予的工具
// （排序后输出，保证日志/审计可复现）。
func WouldBlockSensitiveTools(present, explicitlyAllowed []string) []string {
	allowed := make(map[string]bool, len(explicitlyAllowed))
	for _, name := range explicitlyAllowed {
		allowed[name] = true
	}
	sensitive := make(map[string]bool, len(SensitiveToolNames()))
	for _, name := range SensitiveToolNames() {
		sensitive[name] = true
	}
	blocked := make([]string, 0, len(present))
	for _, name := range present {
		if sensitive[name] && !allowed[name] {
			blocked = append(blocked, name)
		}
	}
	sort.Strings(blocked)
	return blocked
}

// RestrictToSensitiveFiltered 从 full 中删去 blocked，返回保留集（enforce 用）。
func RestrictToSensitiveFiltered(full, blocked []string) []string {
	drop := make(map[string]bool, len(blocked))
	for _, name := range blocked {
		drop[name] = true
	}
	kept := make([]string, 0, len(full))
	for _, name := range full {
		if !drop[name] {
			kept = append(kept, name)
		}
	}
	return kept
}
