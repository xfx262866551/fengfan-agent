package im

import (
	"context"

	"github.com/Tencent/WeKnora/internal/i18n"
)

// StopCommand implements /stop.
// It cancels the in-flight QA request for the current user+chat, allowing the
// user to abort a long-running ReAct reasoning chain without waiting for it to
// complete. If no request is in progress the command simply acknowledges.
type StopCommand struct{}

func newStopCommand() *StopCommand { return &StopCommand{} }

func (c *StopCommand) Name() string        { return "stop" }
func (c *StopCommand) Description() string { return "中止当前正在进行的回答" }

// Execute asks the in-flight answer to stop.
func (c *StopCommand) Execute(ctx context.Context, _ *CommandContext, _ []string) (*CommandResult, error) {
	return &CommandResult{
		Content: i18n.LocalizeDefault(ctx, "✅ 已请求中止当前回答。"),
		Action:  ActionStop,
	}, nil
}
