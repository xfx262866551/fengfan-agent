package im

import (
	"context"

	"github.com/Tencent/WeKnora/internal/i18n"
)

// ClearCommand implements /clear.
// It soft-deletes the current ChannelSession and clears the LLM context so
// the next message starts a completely fresh conversation.
type ClearCommand struct{}

func newClearCommand() *ClearCommand { return &ClearCommand{} }

func (c *ClearCommand) Name() string { return "clear" }
func (c *ClearCommand) Description() string {
	return "清空对话记忆，下次消息将开始全新会话"
}

// Execute clears the conversation and reports that a fresh session will start.
func (c *ClearCommand) Execute(ctx context.Context, _ *CommandContext, _ []string) (*CommandResult, error) {
	return &CommandResult{
		Content: i18n.LocalizeDefault(ctx, "✅ 对话已清空，下次消息将开始全新会话。"),
		Action:  ActionClear,
	}, nil
}
