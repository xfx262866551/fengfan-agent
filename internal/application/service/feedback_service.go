package service

import (
	"context"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ErrInvalidFeedback 反馈参数非法（rating 非 up/down 或问题为空）。
var ErrInvalidFeedback = errors.New("feedback: rating must be up or down and question is required")

// FeedbackService 答案反馈（点踩/点赞）与黄金集候选（tasks.md 任务27）。
type FeedbackService struct {
	repo interfaces.MessageFeedbackRepository
}

// NewFeedbackService constructs the service.
func NewFeedbackService(repo interfaces.MessageFeedbackRepository) *FeedbackService {
	return &FeedbackService{repo: repo}
}

// Submit records one answer feedback. Down votes with a question become
// golden-set candidates.
func (s *FeedbackService) Submit(
	ctx context.Context, tenantID uint64, userID, sessionID, messageID, question, rating, comment string,
) (*types.MessageFeedback, error) {
	rating = strings.ToLower(strings.TrimSpace(rating))
	question = strings.TrimSpace(question)
	if (rating != types.FeedbackRatingUp && rating != types.FeedbackRatingDown) || question == "" {
		return nil, ErrInvalidFeedback
	}
	fb := &types.MessageFeedback{
		TenantID: tenantID, UserID: userID,
		SessionID: sessionID, MessageID: messageID,
		Question: question, Rating: rating, Comment: comment,
	}
	if err := s.repo.Create(ctx, fb); err != nil {
		return nil, err
	}
	return fb, nil
}

// GoldenCandidates returns the tenant's not-yet-exported disliked questions.
func (s *FeedbackService) GoldenCandidates(
	ctx context.Context, tenantID uint64, limit int,
) ([]*types.MessageFeedback, error) {
	return s.repo.ListDisliked(ctx, tenantID, limit)
}

// MarkExported flags candidates after the eval runner appended them.
// tenantID scopes the write to the workspace the candidates came from.
func (s *FeedbackService) MarkExported(ctx context.Context, tenantID uint64, ids []string) error {
	return s.repo.MarkUsedInGolden(ctx, tenantID, ids)
}
