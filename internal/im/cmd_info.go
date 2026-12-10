package im

import (
	"context"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// InfoCommand implements /info.
// It shows the bound agent's profile and capabilities so IM users can
// understand what the bot can do without leaving the chat.
type InfoCommand struct {
	kbService interfaces.KnowledgeBaseService
}

func newInfoCommand(kbService interfaces.KnowledgeBaseService) *InfoCommand {
	return &InfoCommand{kbService: kbService}
}

func (c *InfoCommand) Name() string        { return "info" }
func (c *InfoCommand) Description() string { return "查看当前智能体的信息与能力" }

func (c *InfoCommand) Execute(ctx context.Context, cmdCtx *CommandContext, _ []string) (*CommandResult, error) {
	L := func(msg string) string { return i18n.LocalizeDefault(ctx, msg) }
	var sb strings.Builder

	// Note: Feishu card markdown only renders **bold** when it occupies the
	// entire inline segment. "**label：**value" on the same line will show
	// raw asterisks. Always keep bold text self-contained on its own line.

	// ── Header ──
	name := cmdCtx.AgentName
	if name == "" {
		name = L("未命名智能体")
	}
	sb.WriteString(fmt.Sprintf("🤖 **%s**\n", name))
	if cmdCtx.CustomAgent != nil && cmdCtx.CustomAgent.Description != "" {
		sb.WriteString(fmt.Sprintf("> %s\n", cmdCtx.CustomAgent.Description))
	}

	if cmdCtx.CustomAgent == nil {
		sb.WriteString(L("\n未绑定智能体，发送 `/help` 查看可用指令。"))
		return &CommandResult{Content: sb.String()}, nil
	}

	cfg := cmdCtx.CustomAgent.Config

	// ── Mode ──
	if cmdCtx.CustomAgent.IsAgentMode() {
		sb.WriteString(L("\n🧠 **Agent模式**\n"))
		sb.WriteString(L("支持多步思考、工具调用（ReAct）\n"))
	} else {
		sb.WriteString(L("\n🧠 **Agent模式**\n"))
		sb.WriteString(L("基于知识库检索直接回答（RAG）\n"))
	}

	// ── Knowledge bases ──
	// 任务204 P2-1：统一走 ListKnowledgeBases(ctx)（受企业分层门与个人库隔离保护），
	// 严禁按裸 TenantID 全量枚举泄露同部门其他同事的 personal 私有库标题。
	sb.WriteString(L("\n📚 **知识库**\n"))
	if cfg.KBSelectionMode == "all" {
		kbs, err := c.kbService.ListKnowledgeBases(ctx)
		if err == nil && len(kbs) > 0 {
			for _, kb := range kbs {
				sb.WriteString(fmt.Sprintf("  · %s\n", kb.Name))
			}
			sb.WriteString(fmt.Sprintf(L("  共 %d 个（当前权限可见）\n"), len(kbs)))
		} else {
			sb.WriteString(L("  全部启用（按个人权限范围检索）\n"))
		}
	} else if len(cfg.KnowledgeBases) > 0 {
		kbs, err := c.kbService.ListKnowledgeBases(ctx)
		if err == nil {
			nameMap := make(map[string]string, len(kbs))
			for _, kb := range kbs {
				nameMap[kb.ID] = kb.Name
			}
			visibleCount := 0
			for _, id := range cfg.KnowledgeBases {
				if n, ok := nameMap[id]; ok {
					sb.WriteString(fmt.Sprintf("  · %s\n", n))
					visibleCount++
				}
			}
			if visibleCount == 0 {
				sb.WriteString(fmt.Sprintf(L("  已关联 %d 个知识库（按个人权限过滤）\n"), len(cfg.KnowledgeBases)))
			}
		} else {
			sb.WriteString(fmt.Sprintf(L("  已选择 %d 个\n"), len(cfg.KnowledgeBases)))
		}
	} else {
		sb.WriteString(L("  未配置\n"))
	}

	// ── Skills ──
	sb.WriteString(L("\n⚡ **Skills**\n"))
	if cfg.SkillsSelectionMode == "all" {
		sb.WriteString(L("  全部启用\n"))
	} else if cfg.SkillsSelectionMode == "selected" && len(cfg.SelectedSkills) > 0 {
		for _, s := range cfg.SelectedSkills {
			sb.WriteString(fmt.Sprintf("  · %s\n", s))
		}
	} else {
		sb.WriteString(L("  未配置\n"))
	}

	// ── MCP ──
	sb.WriteString(L("\n🔌 **MCP 服务**\n"))
	if cfg.MCPSelectionMode == "all" {
		sb.WriteString(L("  全部接入\n"))
	} else if cfg.MCPSelectionMode == "selected" && len(cfg.MCPServices) > 0 {
		sb.WriteString(fmt.Sprintf(L("  已接入 %d 个服务\n"), len(cfg.MCPServices)))
	} else {
		sb.WriteString(L("  未配置\n"))
	}

	// ── Web search ──
	sb.WriteString(L("\n🌐 **网络搜索**\n"))
	if cfg.WebSearchEnabled {
		sb.WriteString(L("  已启用\n"))
	} else {
		sb.WriteString(L("  未启用\n"))
	}

	// ── Footer ──
	outputLabel := L("流式输出")
	if cmdCtx.ChannelOutputMode == "full" {
		outputLabel = L("完整输出")
	}
	sb.WriteString(fmt.Sprintf("\n⚙️ **%s**\n  %s\n", L("输出模式"), outputLabel))

	sb.WriteString(L("\n---\n发送 `/help` 查看所有可用指令"))

	return &CommandResult{Content: sb.String()}, nil
}
