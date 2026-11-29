# 返工单：把 WithPersonalSkills 上提到 SessionService 接口，让签名错误在编译期暴露

> **编制**：复核者（2026-11-29，任务 172 独立复验时发现）
> **上游任务**：任务 172（个人技能，`70d5ec7aa`）
> **性质**：**测试保护缺口**，不是功能缺陷。当前功能正确，缺的是「将来被改坏时能被发现」。
> **定级**：P2（不阻塞签收，建议本次一并收口）

---

## 0 问题现象（复核者负对照实验实测）

任务 172 的容器装配里有这样一段（`internal/container/container.go:961-967`）：

```go
must(container.Invoke(func(sessions interfaces.SessionService, personal *service.PersonalSkillService) {
    if svc, ok := sessions.(interface {
        WithPersonalSkills(service.PersonalSkillLister)
    }); ok {
        svc.WithPersonalSkills(personal)
    }
}))
```

开发交付时称「已加 `TestSessionServiceExposesPersonalSkillHook` 钉住这个缺陷」。**复核者把断言签名改回错误写法后，该测试依然通过**：

```bash
# 复核者实际执行
# 1. 把 WithPersonalSkills(service.PersonalSkillLister) 改成 WithPersonalSkills(*service.PersonalSkillService)
# 2. go test ./internal/application/service -run TestSessionServiceExposesPersonalSkillHook
ok   github.com/Tencent/WeKnora/internal/application/service  0.868s   ← 通过了，没抓住
```

即：**这个测试只钉住了 `sessionService` 的方法签名，没钉住容器的断言签名**——而后者正是任务 172 实际踩过的那个坑。

---

## 1 根因（架构层，非测试写法问题）

```
internal/types/interfaces/session.go 的 SessionService 接口
    └── 没有声明 WithPersonalSkills
            ↓
容器只能用「匿名接口 + 类型断言」注入
            ↓
Go 的类型断言要求签名逐字全等
            ↓
断言写 *PersonalSkillService、方法收 PersonalSkillLister
    → ok 静默为 false
            ↓
① 运行期零报错  ② 无测试报警  ③ 个人技能只进 @技能 选择器、进不了运行期
```

对照同任务里**已有**编译期保护的反例（`internal/application/service/personal_skill.go:80`）：

```go
var _ PersonalSkillReader = (*PersonalSkillService)(nil)
```

那一侧签名不匹配会**编译失败**。`SessionService` 这一侧缺同样的保护。

---

## 2 目标

**让「断言签名写错」这件事在编译期就不可能发生**，而不是靠测试事后发现。

---

## 3 精确改动

### 3.1 把 lister 类型挪到 interfaces（解决循环依赖）

`interfaces` 包不能 import `service` 包（`service` 已经 import `interfaces`）。

现状：`PersonalSkillLister` 定义在 `internal/application/service/personal_skill_effective.go:15`。

**改法**：在 `internal/types/interfaces/session.go` 中新增（或放到 interfaces 包内单独文件）：

```go
// PersonalSkillLister 是运行期注入个人技能所需的唯一能力：列出「当前调用者」
// 启用中的个人技能。刻意只读——写面留给 PersonalSkillService。
//
// 签名里没有 tenantID / userID：归属由实现从认证上下文取。这不是省事，
// 而是把防串权做进类型——一个接收 (tenant_id, user_id) 的接口等于邀请调用方
// 把智能体创建者的 ID 传进来。
PersonalSkillLister interface {
    ListEnabledSkills(ctx context.Context) ([]*types.PersonalSkill, error)
}
```

`service` 包里保留一个别名，避免大面积改引用：

```go
// internal/application/service/personal_skill_effective.go
type PersonalSkillLister = interfaces.PersonalSkillLister
```

> **注意**：别名要用 `=`（类型别名），不是 `type X interfaces.X`（定义新类型）——后者会让 `*PersonalSkillService` 不再满足 `interfaces.PersonalSkillLister`。

### 3.2 在 SessionService 接口上声明

`internal/types/interfaces/session.go` 的 `SessionService` 接口内追加：

```go
	// WithPersonalSkills wires the per-caller personal-skill source. Personal
	// skills are injected at run time as in-memory instruction rows; they never
	// reach the sandbox filesystem. Passing nil disables the feature and leaves
	// behaviour exactly as it was before the feature existed.
	WithPersonalSkills(lister PersonalSkillLister)
```

### 3.3 容器改为直接调用，删掉匿名断言

`internal/container/container.go:961-967` 改为：

```go
	must(container.Invoke(func(sessions interfaces.SessionService, personal *service.PersonalSkillService) {
		sessions.WithPersonalSkills(personal)
	}))
```

**这样签名不匹配时编译直接失败**，不需要任何运行期断言。

### 3.4 补齐 fake 实现

复核者已实测：全仓 `SessionService` 的实现共 **4 处**（`grep -rl "func (.*) GetSessionByID"`）：

| 文件 | 类型 |
|:--|:--|
| `internal/application/service/session.go` | 真实实现（已有该方法，无需改） |
| `internal/application/service/tenant_skill_install_test.go` | fake |
| `internal/handler/embed_chat_body_limit_test.go` | fake |
| `internal/handler/embed_session_test.go` | fake |

三个 fake 各补一个空实现：

```go
func (f *fakeXxx) WithPersonalSkills(lister interfaces.PersonalSkillLister) {}
```

> 若 `go build ./...` / `go vet ./...` 报出更多实现（如 `internal/agent/collaboration` 里的 stub），按报错逐个补齐即可——编译器会完整列出。

### 3.5 测试调整

现有 `TestSessionServiceExposesPersonalSkillHook`（`personal_skill_test.go:416`）：

- **保留**它对「hook 真的存了 lister」的断言（有价值）。
- **删除**它对匿名接口的断言部分（改完后不需要了）。
- **改法**：直接 `svc.WithPersonalSkills(&stubPersonalSkillLister{})`，因为接口已声明，不需要断言。

**新增一条真正的保护**（可选但推荐）：在 container 包或 service 包加：

```go
// 编译期断言：SessionService 必须声明 WithPersonalSkills。
// 若有人从接口里删掉它，容器那句 Invoke 会直接编译失败——本断言是双保险。
var _ interface{ WithPersonalSkills(interfaces.PersonalSkillLister) } = interfaces.SessionService(nil)
```

---

## 4 验收

| # | 验收条 | 怎么验 |
|:--|:--|:--|
| ① | 容器不再有匿名接口断言 | `grep -n "WithPersonalSkills(service.PersonalSkillLister)" internal/container/container.go` 应只出现在 Invoke 的调用里，不再是 `interface { ... }` 形式 |
| ② | **负对照：改坏签名必须编译失败** | 把 `SessionService` 接口里的 `WithPersonalSkills(lister PersonalSkillLister)` 改成 `WithPersonalSkills(lister *service.PersonalSkillService)`（或直接删掉该方法），`go build ./internal/container` 必须**报错**，不得静默通过 |
| ③ | 全仓编译与 vet | `go build -tags sqlite_fts5 ./...`、`go vet -tags sqlite_fts5 ./...` 干净 |
| ④ | 个人技能仍打进运行期 | 起 `:18080`，真实 agent 问答，日志应有 `Skills manager initialized with 16 skills`（含 1 条个人技能时） |
| ⑤ | 门禁 | `python scripts/verify-enterprise.py` 全绿；`check-trace.py` 退出码 0 |
| ⑥ | 三个 fake 已补方法 | `grep -rn "func (.*) WithPersonalSkills" internal/ --include="*_test.go"` 应有 3 处 |

---

## 5 边界（不要做的事）

- **不要改任何功能逻辑**：注入时机、归属来源、隔离规则一律不动。这只是把「运行期断言」换成「编译期契约」。
- **不要放宽接口**：`PersonalSkillLister` 仍然只读、仍然不带 tenant/user 参数（这是防串权的核心，别"顺手"加参数）。
- **不要给 `SessionService` 加其他方法**：本次只加 `WithPersonalSkills` 一个。
- 如果发现除了 `WithPersonalSkills` 之外还有别的「匿名接口断言注入」（同类隐患），**记下来另报**，不要在本单内顺手改——避免扩大验证面。

---

## 6 提交

```bash
git add internal/types/interfaces/session.go \
        internal/application/service/personal_skill_effective.go \
        internal/application/service/personal_skill_test.go \
        internal/container/container.go \
        internal/application/service/tenant_skill_install_test.go \
        internal/handler/embed_chat_body_limit_test.go \
        internal/handler/embed_session_test.go
# 逐个文件 add，不要用 git add -A（同工作区多会话，见 AGENTS.md）
```

提交信息：

```
refactor(skill): WithPersonalSkills 上提接口，签名错误改由编译期暴露（任务173/返工172）

根因：container.Invoke 用匿名接口断言注入个人技能来源，而 Go 的类型断言要求
签名逐字全等——断言写 *PersonalSkillService、方法收 PersonalSkillLister 时
ok 静默为 false，个人技能只进 @技能 选择器、进不了运行期，且运行期零报错。
任务 172 已踩过此坑；现有测试只钉住方法签名，钉不住容器断言签名（复核者
负对照实验确认：改回错误签名后测试仍通过）。

改法：PersonalSkillLister 移到 interfaces 包（service 保留类型别名避免大面积
改引用），SessionService 接口声明 WithPersonalSkills，容器改为直接调用，
删除匿名断言；三个 fake 实现补空方法；测试删去匿名断言部分、保留「hook 真
存了 lister」断言。此后再改坏签名，容器那句 Invoke 直接编译失败。

影响面：仅接口声明与容器装配；不改注入时机、不改归属来源、不改隔离规则。
```

**不要自签 ✅**，交复核者独立复验（重点跑验收 ② 负对照）。
