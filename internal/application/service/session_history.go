package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"gorm.io/gorm"
)

// SessionHistoryService 会话历史导出与自助删除（A15 判定面）。
// 纪律：业务历史与审计分离——删除会话不影响审计留痕（≥180 天）。
// 表名对齐上游真实 schema：sessions（000000_init + 000039 加 user_id）、
// messages（000000_init）；软删列为 deleted_at。
type SessionHistoryService struct {
	db *gorm.DB
}

// NewSessionHistoryService constructs the service.
func NewSessionHistoryService(db *gorm.DB) *SessionHistoryService {
	return &SessionHistoryService{db: db}
}

// SessionExport 是导出的会话数据（JSON / Markdown 双格式）。
type SessionExport struct {
	SessionID  string            `json:"session_id"`
	Title      string            `json:"title"`
	UserID     string            `json:"user_id"`
	CreatedAt  time.Time         `json:"created_at"`
	Messages   []ExportedMessage `json:"messages"`
}

// ExportedMessage 是导出中的单条消息。
type ExportedMessage struct {
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// Markdown 将会话导出渲染为 Markdown（design.md：导出格式 Markdown）。
// 标题缺省用「会话 <id>前8位>」；消息按角色分节，保留原文不改写。
func (e *SessionExport) Markdown() string {
	title := e.Title
	if strings.TrimSpace(title) == "" {
		id := e.SessionID
		if len(id) > 8 {
			id = id[:8]
		}
		title = "会话 " + id
	}
	var b strings.Builder
	b.WriteString("# " + title + "\n\n")
	fmt.Fprintf(&b, "- 会话 ID：`%s`\n- 创建时间：%s\n- 消息数：%d\n\n",
		e.SessionID, e.CreatedAt.Format(time.RFC3339), len(e.Messages))
	for _, m := range e.Messages {
		role := m.Role
		if role == "" {
			role = "message"
		}
		b.WriteString("## " + role + " · " + m.CreatedAt.Format("2006-01-02 15:04:05") + "\n\n")
		b.WriteString(m.Content)
		b.WriteString("\n\n")
	}
	return b.String()
}

// ExportSession 导出一个会话的完整消息历史为 JSON。
// 仅会话 owner（user_id 匹配）可导出——权限隔离（A15 判定）。
func (s *SessionHistoryService) ExportSession(
	ctx context.Context, userID, sessionID string,
) (*SessionExport, error) {
	var session struct {
		ID        string
		Title     string
		UserID    string
		CreatedAt time.Time
	}
	// 上游 sessions 表（000039 迁移加 user_id / is_pinned / pinned_at）
	if err := s.db.WithContext(ctx).Table("sessions").
		Select("id, title, user_id, created_at").
		Where("id = ? AND user_id = ? AND deleted_at IS NULL", sessionID, userID).
		Scan(&session).Error; err != nil {
		return nil, fmt.Errorf("session not found or not owned: %w", err)
	}
	if session.ID == "" {
		return nil, fmt.Errorf("session not found")
	}
	var messages []ExportedMessage
	if err := s.db.WithContext(ctx).Table("messages").
		Select("role, content, created_at").
		Where("session_id = ? AND deleted_at IS NULL", sessionID).
		Order("created_at ASC").
		Scan(&messages).Error; err != nil {
		return nil, fmt.Errorf("failed to load messages: %w", err)
	}
	return &SessionExport{
		SessionID: session.ID, Title: session.Title,
		UserID: session.UserID, CreatedAt: session.CreatedAt,
		Messages: messages,
	}, nil
}

// DeleteSession 软删会话（仅 owner 可删；审计留痕不受影响）。
// 注意：生产删除入口是上游 SessionService.DeleteSession（/sessions/:id），
// 它额外处理 sandbox/suggestion/workspace 清理；本方法只覆盖
// sessions.deleted_at 标记，供保留策略测试与内部调用使用。
func (s *SessionHistoryService) DeleteSession(ctx context.Context, userID, sessionID string) error {
	res := s.db.WithContext(ctx).Table("sessions").
		Where("id = ? AND user_id = ?", sessionID, userID).
		Update("deleted_at", time.Now())
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("session not found or not owned by %s", userID)
	}
	logger.Infof(ctx, "session %s soft-deleted by user %s (audit trail preserved)", sessionID, userID)
	return nil
}

// RetentionSweep 清理超过保留期的会话消息（runbook 定期任务；
// 审计表不受影响——业务历史与审计分离）。
func (s *SessionHistoryService) RetentionSweep(ctx context.Context, retentionDays int) (int64, error) {
	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	res := s.db.WithContext(ctx).Table("messages").
		Where("created_at < ?", cutoff).
		Delete(nil)
	return res.RowsAffected, res.Error
}
