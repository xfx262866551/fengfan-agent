package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	officeKnockCooldown       = 30 * time.Second
	officeKnockTTL            = 2 * time.Hour
	officeKnockMaxPerTarget   = 50
	officeKnockMaxTopicRunes  = 80
	officeKnockMaxTitleRunes  = 80
	officeKnockPubSubChannel  = "weknora:office:knocks:v1"
	officeKnockItemKeyPrefix  = "weknora:office:knock:item:"
	officeKnockInboxKeyPrefix = "weknora:office:knock:inbox:"
)

var (
	// ErrOfficeKnockRateLimited indicates the sender knocked the same colleague within the 30s cooldown (429).
	ErrOfficeKnockRateLimited = errors.New("knock cooldown active: please wait 30 seconds before knocking again")
	// ErrOfficeKnockNotFound indicates the knock ID does not exist or has expired (404).
	ErrOfficeKnockNotFound = errors.New("office knock invitation not found")
)

// OfficeKBReadAuthorizer verifies whether a synthesized caller context has KB-level read access
// (tier gate + borrow grants + org shares). Implemented by *knowledgeBaseService.
type OfficeKBReadAuthorizer interface {
	AuthorizeCallerKBRead(ctx context.Context, kbID string) error
}

type officeKnockClusterEnvelope struct {
	Origin string                 `json:"origin"`
	Kind   string                 `json:"kind"` // "upsert"
	Item   *types.OfficeKnockItem `json:"item"`
}

// OfficeKnockService manages zero-trust spatial light-collaboration ("Knock Huddle") invitations
// in the 3D Digital Office (Task 220 / A126).
type OfficeKnockService struct {
	officeSvc     *OfficeCollaborationService
	members       OfficeMemberReader
	users         OfficeUserReader
	kgRepo        interfaces.KnowledgeRepository
	kbAuth        OfficeKBReadAuthorizer
	docACLChecker DocumentACLChecker
	presence      *TeamPresenceAggregator
	audit         OfficeAuditSink

	mu         sync.Mutex
	byID       map[string]*types.OfficeKnockItem
	byTarget   map[string][]string
	pairLastAt map[string]time.Time
	nowFn      func() time.Time

	redis      *redis.Client
	instanceID string
	stopOnce   sync.Once
	stopCh     chan struct{}
}

func NewOfficeKnockService(
	officeSvc *OfficeCollaborationService,
	members OfficeMemberReader,
	users OfficeUserReader,
	kgRepo interfaces.KnowledgeRepository,
	kbAuth OfficeKBReadAuthorizer,
	docACL DocumentACLChecker,
	presence *TeamPresenceAggregator,
	audit OfficeAuditSink,
) *OfficeKnockService {
	return &OfficeKnockService{
		officeSvc:     officeSvc,
		members:       members,
		users:         users,
		kgRepo:        kgRepo,
		kbAuth:        kbAuth,
		docACLChecker: docACL,
		presence:      presence,
		audit:         audit,
		byID:          make(map[string]*types.OfficeKnockItem),
		byTarget:      make(map[string][]string),
		pairLastAt:    make(map[string]time.Time),
		nowFn:         time.Now,
		instanceID:    uuid.NewString(),
		stopCh:        make(chan struct{}),
	}
}

// WithRedis attaches optional Redis Pub/Sub synchronization across K8s replicas.
func (s *OfficeKnockService) WithRedis(rdb *redis.Client) *OfficeKnockService {
	if s == nil || rdb == nil {
		return s
	}
	s.redis = rdb
	go s.subscribeClusterLoop()
	return s
}

func (s *OfficeKnockService) Close() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
}

func (s *OfficeKnockService) now() time.Time {
	if s != nil && s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

func sanitizeKnockLabel(raw string, maxRunes int) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if unicode.IsControl(r) {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	cleaned := strings.Join(strings.Fields(b.String()), " ")
	if utf8.RuneCountInString(cleaned) > maxRunes {
		runes := []rune(cleaned)
		cleaned = string(runes[:maxRunes])
	}
	return cleaned
}

func (s *OfficeKnockService) buildUserPermissionContext(
	baseCtx context.Context, userID string, primaryTenantID uint64, role types.TenantRole,
) context.Context {
	ctx := context.WithoutCancel(baseCtx)
	u := &types.User{ID: userID}
	if s.users != nil {
		if m, err := s.users.GetUsersByIDs(ctx, []string{userID}); err == nil && m[userID] != nil {
			u = m[userID]
		}
	}
	ctx = context.WithValue(ctx, types.UserContextKey, u)
	ctx = context.WithValue(ctx, types.TenantIDContextKey, primaryTenantID)
	ctx = types.WithCaller(ctx, types.Caller{
		UserID:   userID,
		TenantID: primaryTenantID,
		Role:     role,
	})
	ctx = context.WithValue(ctx, types.TenantRoleContextKey, role)
	return ctx
}

func (s *OfficeKnockService) verifyBothPartiesCanReadKnowledge(
	ctx context.Context,
	senderCaller types.Caller,
	targetMember *types.TenantMember,
	knowledgeID string,
) (*types.Knowledge, error) {
	if s.kgRepo == nil {
		return nil, ErrOfficeForbidden
	}
	doc, err := s.kgRepo.GetKnowledgeByIDOnly(ctx, knowledgeID)
	if err != nil || doc == nil || doc.ID == "" || doc.KnowledgeBaseID == "" {
		return nil, ErrOfficeForbidden
	}

	// 1. Verify SENDER can read BOTH the KnowledgeBase AND the Document ACL.
	senderCtx := s.buildUserPermissionContext(ctx, senderCaller.UserID, senderCaller.TenantID, senderCaller.Role)
	if s.kbAuth != nil {
		if authErr := s.kbAuth.AuthorizeCallerKBRead(senderCtx, doc.KnowledgeBaseID); authErr != nil {
			return nil, ErrOfficeForbidden
		}
	}
	if s.docACLChecker != nil {
		ok, aclErr := s.docACLChecker.CanCallerReadKnowledge(senderCtx, doc.KnowledgeBaseID, doc.ID)
		if aclErr != nil || !ok {
			return nil, ErrOfficeForbidden
		}
	}

	// 2. Verify TARGET recipient ALSO has independent read permission on BOTH the KnowledgeBase AND the Document ACL!
	// This prevents leaking private personal KBs, unborrowed cross-dept KBs, or restricted cloud docs via knock cards.
	targetCtx := s.buildUserPermissionContext(ctx, targetMember.UserID, targetMember.TenantID, targetMember.Role)
	if s.kbAuth != nil {
		if authErr := s.kbAuth.AuthorizeCallerKBRead(targetCtx, doc.KnowledgeBaseID); authErr != nil {
			return nil, ErrOfficeForbidden
		}
	}
	if s.docACLChecker != nil {
		ok, aclErr := s.docACLChecker.CanCallerReadKnowledge(targetCtx, doc.KnowledgeBaseID, doc.ID)
		if aclErr != nil || !ok {
			return nil, ErrOfficeForbidden
		}
	}
	return doc, nil
}

// SendKnock validates colleague visibility, 30s pair rate-limit, and dual-party zero-trust KB/ACL access
// before delivering a spatial knock huddle card (Task 220 / A126).
func (s *OfficeKnockService) SendKnock(
	ctx context.Context, pathTenantID uint64, req types.OfficeKnockCreateRequest,
) (*types.OfficeKnockItem, error) {
	if s == nil || s.officeSvc == nil {
		return nil, ErrOfficeForbidden
	}
	scope, err := s.officeSvc.ResolveScope(ctx, pathTenantID, 0)
	if err != nil {
		return nil, err
	}
	if scope.Unassigned {
		return nil, ErrOfficeForbidden
	}

	caller := types.CallerFromContext(ctx)
	targetUserID := strings.TrimSpace(req.TargetUserID)
	if targetUserID == "" || targetUserID == caller.UserID || strings.HasPrefix(targetUserID, "ai:") {
		return nil, ErrOfficeInvalid
	}
	topic := sanitizeKnockLabel(req.Topic, officeKnockMaxTopicRunes)
	if topic == "" {
		return nil, ErrOfficeInvalid
	}

	// Verify targetUserID is an active human colleague inside caller's visible OfficeScope.
	targetMember, visibleErr := s.officeSvc.FindVisibleHumanMember(ctx, scope, targetUserID)
	if visibleErr != nil || targetMember == nil {
		s.recordDeniedAudit(ctx, caller, targetUserID, "target_not_in_visible_scope")
		return nil, ErrOfficeForbidden
	}

	// Zero-trust resource sharing check: BOTH sender and recipient must have read access!
	var (
		resolvedDocID   string
		resolvedKBID    string
		resolvedDocName string
	)
	if kid := strings.TrimSpace(req.KnowledgeID); kid != "" {
		doc, docErr := s.verifyBothPartiesCanReadKnowledge(ctx, caller, targetMember, kid)
		if docErr != nil {
			s.recordDeniedAudit(ctx, caller, targetUserID, "shared_knowledge_not_readable_by_both_parties")
			return nil, ErrOfficeForbidden
		}
		resolvedDocID = doc.ID
		resolvedKBID = doc.KnowledgeBaseID
		resolvedDocName = sanitizeKnockLabel(doc.Title, officeKnockMaxTitleRunes)
	}

	now := s.now()
	pairKey := fmt.Sprintf("%d:%s->%s", scope.CompanyTenantID, caller.UserID, targetUserID)

	// Resolve sender display name OUTSIDE `s.mu` so slow DB reads never block concurrent knock operations!
	senderName := caller.UserID
	if s.users != nil {
		if um, uErr := s.users.GetUsersByIDs(ctx, []string{caller.UserID}); uErr == nil && um[caller.UserID] != nil {
			if strings.TrimSpace(um[caller.UserID].Username) != "" {
				senderName = strings.TrimSpace(um[caller.UserID].Username)
			}
		}
	}

	// Enforce 30s cooldown globally across K8s pods via Redis SET NX EX 30 when Redis is configured.
	if s.redis != nil {
		rctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		allowed, rErr := s.redis.SetNX(rctx, "weknora:office:knock_rl:"+pairKey, "1", officeKnockCooldown).Result()
		cancel()
		if rErr == nil && !allowed {
			return nil, ErrOfficeKnockRateLimited
		}
	}

	s.mu.Lock()
	s.pruneExpiredLocked(now)
	if s.redis == nil {
		if lastAt, exists := s.pairLastAt[pairKey]; exists && now.Sub(lastAt) < officeKnockCooldown {
			s.mu.Unlock()
			return nil, ErrOfficeKnockRateLimited
		}
		s.pairLastAt[pairKey] = now
	}

	item := &types.OfficeKnockItem{
		ID:                 uuid.NewString(),
		CompanyTenantID:    scope.CompanyTenantID,
		SenderUserID:       caller.UserID,
		SenderName:         senderName,
		SenderDeptID:       caller.TenantID,
		TargetUserID:       targetUserID,
		Topic:              topic,
		KnowledgeID:        resolvedDocID,
		KnowledgeBaseID:    resolvedKBID,
		KnowledgeTitle:     resolvedDocName,
		CanvasTitle:        sanitizeKnockLabel(req.CanvasTitle, officeKnockMaxTitleRunes),
		SessionHint:        sanitizeKnockLabel(req.SessionHint, 64),
		RecipientFocusMode: s.presence != nil && s.presence.IsUserFocusing(targetUserID),
		Status:             types.OfficeKnockStatusPending,
		CreatedAt:          now.UTC().Format(time.RFC3339),
		ExpiresAt:          now.Add(officeKnockTTL).UTC().Format(time.RFC3339),
	}
	s.upsertLocked(item)
	cp := *item
	s.mu.Unlock()

	s.persistKnockToRedis(cp, now)
	s.publishCluster(cp)
	if s.presence != nil {
		s.presence.NotifyChanged()
	}
	s.recordSuccessAudit(ctx, caller, "office.knock_sent", cp.ID, map[string]any{
		"target_user_id": cp.TargetUserID,
		"has_knowledge":  cp.KnowledgeID != "",
		"has_canvas":     cp.CanvasTitle != "",
	})
	return &cp, nil
}

// ListInbox returns active non-expired knock invitations addressed strictly to the authenticated caller.
func (s *OfficeKnockService) ListInbox(
	ctx context.Context, pathTenantID uint64,
) ([]*types.OfficeKnockItem, error) {
	if s == nil || s.officeSvc == nil {
		return []*types.OfficeKnockItem{}, nil
	}
	scope, err := s.officeSvc.ResolveScope(ctx, pathTenantID, 0)
	if err != nil {
		return nil, err
	}
	if scope.Unassigned {
		return []*types.OfficeKnockItem{}, nil
	}
	callerID := types.CallerFromContext(ctx).UserID
	now := s.now()

	// Multi-replica authoritative read: query Redis inbox ZSET + item keys when Redis is enabled
	// so newly scaled/restarted pods never serve empty inboxes.
	if items, ok := s.listInboxFromRedis(callerID, scope.CompanyTenantID, now); ok {
		return items, nil
	}

	s.mu.Lock()
	s.pruneExpiredLocked(now)
	ids := s.byTarget[callerID]
	out := make([]*types.OfficeKnockItem, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		if row := s.byID[ids[i]]; row != nil &&
			row.Status == types.OfficeKnockStatusPending &&
			row.CompanyTenantID == scope.CompanyTenantID {
			cp := *row
			out = append(out, &cp)
		}
	}
	s.mu.Unlock()
	return out, nil
}

// AckKnock marks an incoming knock invitation as accepted or dismissed (recipient only!).
func (s *OfficeKnockService) AckKnock(
	ctx context.Context, pathTenantID uint64, knockID, action string,
) (*types.OfficeKnockItem, error) {
	if s == nil || s.officeSvc == nil {
		return nil, ErrOfficeForbidden
	}
	scope, err := s.officeSvc.ResolveScope(ctx, pathTenantID, 0)
	if err != nil {
		return nil, err
	}
	act := strings.ToLower(strings.TrimSpace(action))
	var nextStatus types.OfficeKnockStatus
	switch act {
	case "accept", "accepted":
		nextStatus = types.OfficeKnockStatusAccepted
	case "dismiss", "dismissed", "decline":
		nextStatus = types.OfficeKnockStatusDismissed
	default:
		return nil, ErrOfficeInvalid
	}

	caller := types.CallerFromContext(ctx)
	now := s.now()
	id := strings.TrimSpace(knockID)

	// Load authoritative knock state from Redis when configured so AckKnock on a peer
	// or freshly restarted pod never returns spurious 404 or stale status.
	var redisRow *types.OfficeKnockItem
	if s.redis != nil && id != "" {
		if fetched, ok := s.getKnockFromRedis(id, now); ok {
			redisRow = fetched
		}
	}

	s.mu.Lock()
	s.pruneExpiredLocked(now)
	row := s.byID[id]
	if redisRow != nil {
		s.upsertLocked(redisRow)
		row = s.byID[id]
	}
	if row == nil {
		s.mu.Unlock()
		return nil, ErrOfficeKnockNotFound
	}
	if row.TargetUserID != caller.UserID || row.CompanyTenantID != scope.CompanyTenantID {
		s.mu.Unlock()
		s.recordDeniedAudit(ctx, caller, row.TargetUserID, "ack_foreign_knock")
		return nil, ErrOfficeForbidden
	}
	row.Status = nextStatus
	cp := *row
	s.mu.Unlock()

	s.persistKnockToRedis(cp, now)
	s.publishCluster(cp)
	if s.presence != nil {
		s.presence.NotifyChanged()
	}
	s.recordSuccessAudit(ctx, caller, "office.knock_ack", cp.ID, map[string]any{
		"status": cp.Status,
	})
	return &cp, nil
}

func (s *OfficeKnockService) upsertLocked(item *types.OfficeKnockItem) {
	if item == nil || item.ID == "" || item.TargetUserID == "" {
		return
	}
	_, existed := s.byID[item.ID]
	cp := *item
	s.byID[item.ID] = &cp
	if !existed {
		list := append(s.byTarget[item.TargetUserID], item.ID)
		if len(list) > officeKnockMaxPerTarget {
			evicted := list[0]
			list = list[1:]
			delete(s.byID, evicted)
		}
		s.byTarget[item.TargetUserID] = list
	}
}

func (s *OfficeKnockService) pruneExpiredLocked(now time.Time) {
	for id, row := range s.byID {
		if row == nil {
			delete(s.byID, id)
			continue
		}
		if exp, err := time.Parse(time.RFC3339, row.ExpiresAt); err == nil && !now.Before(exp) {
			delete(s.byID, id)
		}
	}
	for target, ids := range s.byTarget {
		kept := ids[:0]
		for _, id := range ids {
			if s.byID[id] != nil {
				kept = append(kept, id)
			}
		}
		if len(kept) == 0 {
			delete(s.byTarget, target)
		} else {
			s.byTarget[target] = kept
		}
	}
	if len(s.pairLastAt) > 1024 {
		for k, ts := range s.pairLastAt {
			if now.Sub(ts) >= officeKnockCooldown {
				delete(s.pairLastAt, k)
			}
		}
	}
}

func (s *OfficeKnockService) persistKnockToRedis(item types.OfficeKnockItem, now time.Time) {
	if s == nil || s.redis == nil || item.ID == "" || item.TargetUserID == "" {
		return
	}
	raw, err := json.Marshal(item)
	if err != nil {
		return
	}
	ttl := officeKnockTTL
	if exp, perr := time.Parse(time.RFC3339, item.ExpiresAt); perr == nil {
		if rem := exp.Sub(now); rem > 0 && rem < ttl {
			ttl = rem
		}
	}
	if ttl < time.Second {
		ttl = time.Second
	}
	score := float64(now.UnixNano())
	if created, cerr := time.Parse(time.RFC3339, item.CreatedAt); cerr == nil {
		score = float64(created.UnixNano())
	}
	rctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	inboxKey := officeKnockInboxKeyPrefix + item.TargetUserID
	pipe := s.redis.Pipeline()
	pipe.Set(rctx, officeKnockItemKeyPrefix+item.ID, raw, ttl)
	pipe.ZAdd(rctx, inboxKey, redis.Z{Score: score, Member: item.ID})
	pipe.ZRemRangeByRank(rctx, inboxKey, 0, -int64(officeKnockMaxPerTarget)-1)
	pipe.Expire(rctx, inboxKey, officeKnockTTL)
	_, _ = pipe.Exec(rctx)
}

func (s *OfficeKnockService) getKnockFromRedis(id string, now time.Time) (*types.OfficeKnockItem, bool) {
	if s == nil || s.redis == nil || id == "" {
		return nil, false
	}
	rctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	raw, err := s.redis.Get(rctx, officeKnockItemKeyPrefix+id).Bytes()
	if err != nil {
		return nil, false
	}
	var item types.OfficeKnockItem
	if json.Unmarshal(raw, &item) != nil || item.ID == "" {
		return nil, false
	}
	if exp, perr := time.Parse(time.RFC3339, item.ExpiresAt); perr == nil && !now.Before(exp) {
		return nil, false
	}
	return &item, true
}

func (s *OfficeKnockService) listInboxFromRedis(
	targetUserID string, companyTenantID uint64, now time.Time,
) ([]*types.OfficeKnockItem, bool) {
	if s == nil || s.redis == nil || targetUserID == "" {
		return nil, false
	}
	rctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
	defer cancel()
	inboxKey := officeKnockInboxKeyPrefix + targetUserID
	ids, err := s.redis.ZRevRange(rctx, inboxKey, 0, officeKnockMaxPerTarget-1).Result()
	if err != nil {
		return nil, false
	}
	if len(ids) == 0 {
		return []*types.OfficeKnockItem{}, true
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = officeKnockItemKeyPrefix + id
	}
	vals, err := s.redis.MGet(rctx, keys...).Result()
	if err != nil {
		return nil, false
	}
	out := make([]*types.OfficeKnockItem, 0, len(vals))
	var staleIDs []any
	for i, v := range vals {
		if v == nil {
			staleIDs = append(staleIDs, ids[i])
			continue
		}
		str, ok := v.(string)
		if !ok {
			continue
		}
		var item types.OfficeKnockItem
		if json.Unmarshal([]byte(str), &item) != nil || item.ID == "" {
			staleIDs = append(staleIDs, ids[i])
			continue
		}
		if exp, perr := time.Parse(time.RFC3339, item.ExpiresAt); perr == nil && !now.Before(exp) {
			staleIDs = append(staleIDs, ids[i])
			continue
		}
		if item.Status == types.OfficeKnockStatusPending && item.CompanyTenantID == companyTenantID {
			cp := item
			out = append(out, &cp)
		}
	}
	if len(staleIDs) > 0 {
		_ = s.redis.ZRem(rctx, inboxKey, staleIDs...).Err()
	}
	return out, true
}

func (s *OfficeKnockService) publishCluster(item types.OfficeKnockItem) {
	if s == nil || s.redis == nil {
		return
	}
	raw, err := json.Marshal(officeKnockClusterEnvelope{
		Origin: s.instanceID,
		Kind:   "upsert",
		Item:   &item,
	})
	if err != nil {
		return
	}
	pctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	_ = s.redis.Publish(pctx, officeKnockPubSubChannel, raw).Err()
	cancel()
}

func (s *OfficeKnockService) subscribeClusterLoop() {
	for {
		select {
		case <-s.stopCh:
			return
		default:
		}
		subCtx, cancel := context.WithCancel(context.Background())
		go func() {
			select {
			case <-s.stopCh:
				cancel()
			case <-subCtx.Done():
			}
		}()
		pubsub := s.redis.Subscribe(subCtx, officeKnockPubSubChannel)
		ch := pubsub.Channel()
		for msg := range ch {
			var env officeKnockClusterEnvelope
			if json.Unmarshal([]byte(msg.Payload), &env) != nil || env.Origin == s.instanceID || env.Item == nil {
				continue
			}
			s.mu.Lock()
			s.upsertLocked(env.Item)
			s.mu.Unlock()
		}
		_ = pubsub.Close()
		cancel()
		select {
		case <-s.stopCh:
			return
		case <-time.After(time.Second):
		}
	}
}

func (s *OfficeKnockService) recordDeniedAudit(
	ctx context.Context, caller types.Caller, targetUserID, reason string,
) {
	if s == nil || s.audit == nil {
		return
	}
	raw, _ := json.Marshal(map[string]any{
		"reason":         reason,
		"target_user_id": targetUserID,
	})
	_ = s.audit.Log(ctx, &types.AuditLog{
		TenantID:    caller.TenantID,
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      types.AuditActionAccessDenied,
		ScopeType:   "office_knock",
		TargetType:  "user",
		TargetID:    targetUserID,
		Outcome:     types.AuditOutcomeDenied,
		Details:     types.JSON(raw),
	})
}

func (s *OfficeKnockService) recordSuccessAudit(
	ctx context.Context, caller types.Caller, action, knockID string, details map[string]any,
) {
	if s == nil || s.audit == nil {
		return
	}
	raw, _ := json.Marshal(details)
	_ = s.audit.Log(ctx, &types.AuditLog{
		TenantID:    caller.TenantID,
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      types.AuditAction(fmt.Sprintf("%s", action)),
		ScopeType:   "office_knock",
		TargetType:  "office_knock",
		TargetID:    knockID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     types.JSON(raw),
	})
}
