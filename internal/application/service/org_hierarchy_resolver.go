package service

import (
	"context"
	"reflect"
	"slices"
	"sync"
	"time"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	orgHierarchyMaxDepth        = 16
	orgHierarchyDefaultCacheTTL = 30 * time.Second
)

// OrgHierarchyTenantReader is the minimal tenant-tree port required by OrgHierarchyResolver.
type OrgHierarchyTenantReader interface {
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
	ListChildTenants(ctx context.Context, parentID uint64) ([]*types.Tenant, error)
}

type cachedOrgScope struct {
	rootID       uint64
	departmentID uint64
	chain        []uint64
	expiresAt    time.Time
}

type cachedOrgGroup struct {
	ids       []uint64
	expiresAt time.Time
}

// OrgHierarchyResolver is the unified single-point resolver for organization tenant trees:
//   - Walks full ancestor chains (up to 16 hops with cycle detection) so depth >= 2
//     sub-departments always resolve to the true company root tenant;
//   - Walks full descendant subtrees (BFS, cycle-safe) so company-level budgets and
//     scopes aggregate all nested sub-departments, not just direct 1-hop children;
//   - Caches resolved scopes and company groups with bounded TTL and explicit invalidation.
type OrgHierarchyResolver struct {
	tenants  OrgHierarchyTenantReader
	nowFn    func() time.Time
	cacheTTL time.Duration

	mu         sync.RWMutex
	scopeCache map[uint64]cachedOrgScope
	groupCache map[uint64]cachedOrgGroup
}

func isNilOrgTenantReader(r OrgHierarchyTenantReader) bool {
	if r == nil {
		return true
	}
	v := reflect.ValueOf(r)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

// NewOrgHierarchyResolver constructs an OrgHierarchyResolver (normalizing typed-nil readers).
func NewOrgHierarchyResolver(tenants OrgHierarchyTenantReader) *OrgHierarchyResolver {
	if isNilOrgTenantReader(tenants) {
		tenants = nil
	}
	return &OrgHierarchyResolver{
		tenants:    tenants,
		nowFn:      time.Now,
		cacheTTL:   orgHierarchyDefaultCacheTTL,
		scopeCache: make(map[uint64]cachedOrgScope),
		groupCache: make(map[uint64]cachedOrgGroup),
	}
}

func (r *OrgHierarchyResolver) now() time.Time {
	if r != nil && r.nowFn != nil {
		return r.nowFn()
	}
	return time.Now()
}

func (r *OrgHierarchyResolver) ttl() time.Duration {
	if r != nil && r.cacheTTL > 0 {
		return r.cacheTTL
	}
	return orgHierarchyDefaultCacheTTL
}

// ResolveRootAndDepartment walks up from tenantID to the company root tenant.
// For a root tenant (ParentID == nil or 0), rootID == tenantID and deptID == 0.
// For any department/sub-department tenant, rootID is the top-most valid ancestor
// (matching chain[len(chain)-1]) and deptID == tenantID.
// Transient DB errors are returned directly without caching partial results.
func (r *OrgHierarchyResolver) ResolveRootAndDepartment(
	ctx context.Context, tenantID uint64,
) (rootID uint64, deptID uint64, chain []uint64, err error) {
	if tenantID == 0 {
		return 0, 0, nil, werrors.NewBadRequestError("缺少有效的工作空间上下文")
	}
	if r == nil || isNilOrgTenantReader(r.tenants) {
		return tenantID, 0, []uint64{tenantID}, nil
	}
	now := r.now()
	r.mu.RLock()
	cached, ok := r.scopeCache[tenantID]
	r.mu.RUnlock()
	if ok && now.Before(cached.expiresAt) {
		return cached.rootID, cached.departmentID, append([]uint64(nil), cached.chain...), nil
	}

	t, err := r.tenants.GetTenantByID(ctx, tenantID)
	if err != nil {
		return 0, 0, nil, err
	}
	if t == nil {
		return 0, 0, nil, werrors.NewNotFoundError("工作空间不存在")
	}

	chain = []uint64{t.ID}
	rootID = t.ID
	if t.ParentID == nil || *t.ParentID == 0 {
		deptID = 0
	} else {
		deptID = t.ID
		visited := map[uint64]bool{t.ID: true}
		nextID := *t.ParentID
		for depth := 0; depth < orgHierarchyMaxDepth; depth++ {
			if nextID == 0 || visited[nextID] {
				break
			}
			parent, pErr := r.tenants.GetTenantByID(ctx, nextID)
			if pErr != nil {
				// Never cache truncated partial walks on transient DB failures.
				return 0, 0, nil, pErr
			}
			if parent == nil {
				break
			}
			visited[nextID] = true
			rootID = nextID
			chain = append(chain, nextID)
			if parent.ParentID == nil || *parent.ParentID == 0 {
				break
			}
			nextID = *parent.ParentID
		}
	}

	r.mu.Lock()
	if r.scopeCache == nil {
		r.scopeCache = make(map[uint64]cachedOrgScope)
	}
	r.scopeCache[tenantID] = cachedOrgScope{
		rootID:       rootID,
		departmentID: deptID,
		chain:        append([]uint64(nil), chain...),
		expiresAt:    now.Add(r.ttl()),
	}
	r.mu.Unlock()
	return rootID, deptID, chain, nil
}

// ResolveCompanyTenantIDs returns rootID plus all recursive descendant department tenant IDs
// (up to orgHierarchyMaxDepth levels, cycle-safe) so company-wide policies include sub-departments.
func (r *OrgHierarchyResolver) ResolveCompanyTenantIDs(
	ctx context.Context, rootID uint64,
) ([]uint64, error) {
	if rootID == 0 {
		return nil, nil
	}
	if r == nil || isNilOrgTenantReader(r.tenants) {
		return []uint64{rootID}, nil
	}
	now := r.now()
	r.mu.RLock()
	cached, ok := r.groupCache[rootID]
	r.mu.RUnlock()
	if ok && now.Before(cached.expiresAt) {
		return append([]uint64(nil), cached.ids...), nil
	}

	visited := map[uint64]bool{rootID: true}
	ids := []uint64{rootID}
	frontier := []uint64{rootID}

	for depth := 0; depth < orgHierarchyMaxDepth && len(frontier) > 0; depth++ {
		var nextFrontier []uint64
		for _, parentID := range frontier {
			children, err := r.tenants.ListChildTenants(ctx, parentID)
			if err != nil {
				return nil, err
			}
			for _, ch := range children {
				if ch == nil || ch.ID == 0 || visited[ch.ID] {
					continue
				}
				visited[ch.ID] = true
				ids = append(ids, ch.ID)
				nextFrontier = append(nextFrontier, ch.ID)
			}
		}
		frontier = nextFrontier
	}

	r.mu.Lock()
	if r.groupCache == nil {
		r.groupCache = make(map[uint64]cachedOrgGroup)
	}
	r.groupCache[rootID] = cachedOrgGroup{
		ids:       append([]uint64(nil), ids...),
		expiresAt: now.Add(r.ttl()),
	}
	r.mu.Unlock()
	return ids, nil
}

// InvalidateTenant clears all cached hierarchy scopes and company groups affected by
// tenantID — including mid-level department mutations that affect both ancestor company
// groupCache[rootID] and descendant sub-department scopeCache entries.
func (r *OrgHierarchyResolver) InvalidateTenant(tenantID uint64) {
	if r == nil || tenantID == 0 {
		return
	}
	r.mu.Lock()
	affectedRoots := map[uint64]bool{tenantID: true}
	if sc, ok := r.scopeCache[tenantID]; ok && sc.rootID != 0 {
		affectedRoots[sc.rootID] = true
	}
	for tid, sc := range r.scopeCache {
		if tid == tenantID || sc.rootID == tenantID || slices.Contains(sc.chain, tenantID) {
			if sc.rootID != 0 {
				affectedRoots[sc.rootID] = true
			}
			delete(r.scopeCache, tid)
		}
	}
	for gid, gc := range r.groupCache {
		if affectedRoots[gid] || slices.Contains(gc.ids, tenantID) {
			delete(r.groupCache, gid)
		}
	}
	r.mu.Unlock()
}

// InvalidateAll drops all cached organization hierarchy entries.
func (r *OrgHierarchyResolver) InvalidateAll() {
	if r == nil {
		return
	}
	r.mu.Lock()
	clear(r.scopeCache)
	clear(r.groupCache)
	r.mu.Unlock()
}
