# 任务90：修 `internal/middleware` 测试编译失败（既有缺陷）

状态：已完成（2026-11-19）　档位：C　来源：2026-11-19 格式检查时发现
严重程度：**中**（只影响测试，不影响生产构建；但会让整个 middleware 包的测试跑不起来）

> **完成记录**：`fakeTenantService` 补 `GetCompanyRootTenant` 返回 `f.tenant`；
> 顺带修了同包 `multipart_cleanup_test.go` 的 Windows 临时目录设置（`TMPDIR`
> 在 Windows 不生效，补 `TMP`/`TEMP`）。`go test ./internal/middleware/` 全绿；
> 全仓库 `go test -run '^$' ./...` 无任何 `build failed`。

## 1 现象

```
internal/middleware/auth_internal_dispatch_test.go:43:3: cannot use &fakeTenantService{…}
  as interfaces.TenantService value in argument to Auth:
  *fakeTenantService does not implement interfaces.TenantService
  (missing method GetCompanyRootTenant)
```

同样的错误在 6 个测试文件里重复出现：

- `auth_internal_dispatch_test.go:43`
- `auth_platform_api_key_test.go:75`
- `auth_role_test.go:290`
- `auth_role_test.go:306`
- `auth_tenantless_test.go:49`
- `embed_auth_test.go:393`

`go test ./internal/middleware/` 直接 `build failed`，**该包所有测试都跑不了**。

## 2 根因

任务 73/74 给 `interfaces.TenantService` 接口加了 `GetCompanyRootTenant` 方法
（`internal/types/interfaces/tenant.go:23`），但测试用的假实现 `fakeTenantService`
（定义在 `internal/middleware/embed_auth_test.go:136`）没有同步补上。

**这是既有缺陷，与 2026-11-19 的 gofmt 批量格式化无关**——格式化前后错误完全一致
（`git show HEAD:internal/middleware/auth_role_test.go | grep -c GetCompanyRootTenant` = 0）。

## 3 改法

在 `internal/middleware/embed_auth_test.go` 的 `fakeTenantService` 上加一个方法：

```go
// GetCompanyRootTenant 对应 interfaces.TenantService 在任务73 新增的方法。
// 测试里只有一个假租户，把它当成公司根租户返回即可。
func (f *fakeTenantService) GetCompanyRootTenant(ctx context.Context) (*types.Tenant, error) {
	return f.tenant, nil
}
```

返回 `f.tenant` 而不是 `nil`，是因为部分测试走「公司根租户」分支；返回 `nil`
会让相关断言出现空指针，掩盖真实断言目标。

如果某个测试明确需要"没有根租户"的场景，在那个测试里单独构造
`&fakeTenantService{tenant: nil}`，不要改通用实现去返回 nil。

## 4 验证

```bash
source scripts/dev-env.sh
go test -tags sqlite_fts5 -count=1 ./internal/middleware/ 2>&1 | tail -20
```

要求：
1. **编译通过**（`ok  ...internal/middleware` 或具体测试失败，但不再是 `build failed`）。
2. 原有的鉴权/角色/租户字段测试全部通过。
3. 若个别测试因返回假租户而非 nil 而失败，逐个看是不是断言假设了"没有根租户"——是则改该测试的构造，不是改实现。

## 5 顺带要做：全仓库测试编译体检

这次只查了 19 个受影响包，就发现 `internal/middleware` 编译不了。**其余包没查**。
建议同批跑一次：

```bash
source scripts/dev-env.sh
go test -tags sqlite_fts5 -run '^$' -count=1 ./... 2>&1 | grep -E '^(FAIL|ok|---)' | grep -v '^ok'
```

预期：除已知的 Windows 环境失败（ParadeDB、DOC 类样本 SKIP）外，不应再有 `build failed`。
**每发现一个 `build failed`，都按本任务的模式登记并修**——接口改了没同步 mock 是最常见的一类。

## 6 风险与回滚

- 风险：**极低**。只改 `_test.go` 文件，不影响生产代码。
- 回滚：删掉新增的 `GetCompanyRootTenant` 方法即可，回到当前状态（测试编译失败）。
