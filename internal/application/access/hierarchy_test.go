package access

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

type stubMetaLookup struct{ metas map[string]KBMeta }

func (s stubMetaLookup) GetKBTierMeta(ctx context.Context, kbID string) (KBMeta, bool, error) {
	m, ok := s.metas[kbID]
	return m, ok, nil
}

type errMetaLookup struct{}

func (errMetaLookup) GetKBTierMeta(ctx context.Context, kbID string) (KBMeta, bool, error) {
	return KBMeta{}, false, errors.New("db down")
}

func gateFor(metas map[string]KBMeta, signed bool) EnterpriseGates {
	return gateWithShare(metas, signed, true)
}

// gateWithShare 构造带注入式共享判定的 gates；shareGranted 控制共享路径放行与否。
func gateWithShare(metas map[string]KBMeta, signed bool, shareGranted bool) EnterpriseGates {
	return EnterpriseGates{
		Meta: stubMetaLookup{metas: metas},
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			return shareGranted, nil
		},
		Agreement: StaticAgreementGate{Signed: signed},
	}
}

func callerCtx(tenant uint64, userID string) context.Context {
	return types.WithCaller(context.Background(),
		types.Caller{TenantID: tenant, UserID: userID, Role: types.TenantRoleAdmin})
}

const (
	deptKB  = "kb-dept-1"
	sensKB  = "kb-sensitive-1"
	persKB  = "kb-personal-1"
	missKB  = "kb-missing"
	otherKB = "kb-other"
)

func baseMetas() map[string]KBMeta {
	return map[string]KBMeta{
		deptKB: {ID: deptKB, Hierarchy: types.KBHierarchyDepartment, DataLevel: types.DataLevelNormal},
		sensKB: {ID: sensKB, Hierarchy: types.KBHierarchyDepartment, DataLevel: types.DataLevelSensitive},
		persKB: {ID: persKB, Hierarchy: types.KBHierarchyPersonal, DataLevel: types.DataLevelNormal, CreatorID: "creator-1"},
	}
}

// 正例：部门库 + 已共享 + 普通 + 协议已签 → 可读
func TestReadableDepartmentShared(t *testing.T) {
	g := gateFor(baseMetas(), true)
	ok, reason, err := g.CheckReadable(callerCtx(100, "viewer-1"), deptKB, 100, types.OrgRoleViewer)
	if err != nil || !ok || reason != "" {
		t.Fatalf("want readable, got ok=%v reason=%q err=%v", ok, reason, err)
	}
}

// A5 负对照：敏感库 + 协议未签 → 管理员也被拦（fail-safe）
func TestSensitiveBlockedWithoutAgreement(t *testing.T) {
	g := gateFor(baseMetas(), false)
	ok, reason, err := g.CheckReadable(callerCtx(100, "viewer-1"), sensKB, 100, types.OrgRoleAdmin)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if ok || reason != "sensitive KB blocked until enterprise agreement signed" {
		t.Fatalf("want blocked, got ok=%v reason=%q", ok, reason)
	}
}

// A5 正例：协议签妥后敏感库放行
func TestSensitiveReadableWithAgreement(t *testing.T) {
	g := gateFor(baseMetas(), true)
	ok, _, err := g.CheckReadable(callerCtx(100, "viewer-1"), sensKB, 100, types.OrgRoleAdmin)
	if err != nil || !ok {
		t.Fatalf("want readable after signing, got ok=%v err=%v", ok, err)
	}
}

// D1 修订三④ 正例：个人库创建者本人可读（哪怕跨租户访问自己的库）
func TestPersonalCreatorReadable(t *testing.T) {
	g := gateFor(baseMetas(), true)
	ok, _, err := g.CheckReadable(callerCtx(100, "creator-1"), persKB, 100, types.OrgRoleViewer)
	if err != nil || !ok {
		t.Fatalf("want readable for creator, got ok=%v err=%v", ok, err)
	}
}

// D1 修订三④ 负对照：非创建者（含同租户管理员）不可读个人库
func TestPersonalNonCreatorBlocked(t *testing.T) {
	g := gateFor(baseMetas(), true)
	ok, reason, err := g.CheckReadable(callerCtx(100, "someone-else"), persKB, 100, types.OrgRoleAdmin)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if ok || reason != "personal KB is readable only by its creator" {
		t.Fatalf("want blocked, got ok=%v reason=%q", ok, reason)
	}
}

// 未共享 → 组织共享判定拦截
func TestUnsharedBlocked(t *testing.T) {
	metas := baseMetas()
	g := gateWithShare(metas, true, false)
	ok, _, err := g.CheckReadable(callerCtx(100, "viewer-1"), deptKB, 100, types.OrgRoleViewer)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if ok {
		t.Fatal("want blocked when share missing")
	}
}

// 元数据缺失 → fail-closed 拦截
func TestMissingMetaBlocked(t *testing.T) {
	g := gateFor(baseMetas(), true)
	ok, reason, err := g.CheckReadable(callerCtx(100, "viewer-1"), missKB, 100, types.OrgRoleViewer)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if ok || reason != "kb tier metadata missing" {
		t.Fatalf("want fail-closed blocked, got ok=%v reason=%q", ok, reason)
	}
}

// 元数据查询出错 → 返回错误（调用方按 500 处理，不放行不假装）
func TestMetaLookupError(t *testing.T) {
	g := EnterpriseGates{Meta: errMetaLookup{},
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			return true, nil
		},
		Agreement: StaticAgreementGate{Signed: true}}
	if _, _, err := g.CheckReadable(callerCtx(100, "viewer-1"), deptKB, 100, types.OrgRoleViewer); err == nil {
		t.Fatal("want error from meta lookup")
	}
}

// 目录层：可见不可读分区正确
func TestFilterVisiblePartitions(t *testing.T) {
	g := EnterpriseGates{
		Meta: stubMetaLookup{metas: map[string]KBMeta{
			deptKB:  {ID: deptKB, Hierarchy: types.KBHierarchyDepartment, DataLevel: types.DataLevelNormal},
			sensKB:  {ID: sensKB, Hierarchy: types.KBHierarchyDepartment, DataLevel: types.DataLevelSensitive},
			otherKB: {ID: otherKB, Hierarchy: types.KBHierarchyDepartment, DataLevel: types.DataLevelNormal},
		}},
		// 只放行租户 100 的库：跨租户库走共享判定被拦（对齐 ResolveKB 语义）
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			return kbTenantID == 100, nil
		},
		Agreement: StaticAgreementGate{Signed: false},
	}
	readable, blocked, err := FilterVisibleKBs(g, callerCtx(100, "viewer-1"), []KBMeta{
		g.Meta.(stubMetaLookup).metas[deptKB],
		g.Meta.(stubMetaLookup).metas[sensKB],
		g.Meta.(stubMetaLookup).metas[otherKB],
	}, map[string]uint64{deptKB: 100, sensKB: 100, otherKB: 200})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(readable) != 1 || readable[0].ID != deptKB {
		t.Fatalf("want only deptKB readable, got %+v", readable)
	}
	if len(blocked) != 2 {
		t.Fatalf("want sensKB+otherKB blocked, got %+v", blocked)
	}
}

// 目录层：租户映射缺失 fail-closed 进 blocked
func TestFilterVisibleMissingTenant(t *testing.T) {
	g := gateFor(baseMetas(), true)
	readable, blocked, err := FilterVisibleKBs(g, callerCtx(100, "viewer-1"), []KBMeta{
		g.Meta.(stubMetaLookup).metas[persKB],
	}, map[string]uint64{})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(readable) != 0 || len(blocked) != 1 {
		t.Fatalf("want fail-closed blocked, got readable=%d blocked=%d", len(readable), len(blocked))
	}
}
