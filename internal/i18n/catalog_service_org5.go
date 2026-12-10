package i18n

// catalog_service_org5.go – i18n catalog for system_setting.go registry
// Description fields (continued, part 3).

func init() {
	RegisterExact(map[string]string{
		// ── sandbox.docker_enabled ─────────────────────────────────────
		"是否允许 Docker 沙箱后端。本机 docker.sock 等同宿主机 root，默认关闭。" +
			"仅系统管理员可打开；打开后立即生效，无需重启。私有化单机且已挂载 daemon socket，或配置了带 TLS 的远程 tcp:// 时再启用。": "Whether to allow the Docker sandbox backend. The local docker.sock is equivalent to host root; disabled by default. " +
			"Only system admins can enable it. Changes take effect immediately without restart.",

		// ── auth.registration_mode ────────────────────────────────────
		"注册模式。self_serve = 开放注册；invite_register = 仅持有效邀请链接的新用户可注册；" +
			"invite_only = 禁止注册，邀请仅供已有账号加入空间。保存后立即生效。": "Registration mode. self_serve = open registration; invite_register = only users with a valid invite link can register; " +
			"invite_only = registration disabled, invites only add existing accounts to workspaces. Changes take effect immediately.",

		// ── auth.default_tenant_mode ──────────────────────────────────
		"公开注册成功后的默认空间策略。create_personal = 自动创建个人空间并设为 Owner；" +
			"tenantless = 仅创建用户，等待接受邀请或主动创建空间。修改后只影响新注册用户。": "Default workspace policy after public registration. create_personal = auto-create a personal workspace and set as Owner; " +
			"tenantless = create user only, await invitation or manual workspace creation. Only affects new registrations.",

		// ── auth.complex_password_enabled ─────────────────────────────
		"是否启用复杂密码。开启后密码必须包含大小写字母、数字和特殊字符。" +
			"修改后立即生效，只影响新注册用户或新密码修改/重置操作。特殊字符包含：!@#$%^&*()_+-=[]{}|;:,.<>?": "Whether to enable complex passwords. When enabled, passwords must contain upper and lowercase letters, digits, and special characters. " +
			"Changes take effect immediately, only affecting new registrations or password changes/resets.",

		// ── gallery.policy ────────────────────────────────────────────
		"图库属性策略（JSON，可选）。可启停属性来源（sources）或按属性 ID 覆盖用法" +
			"（overrides，字段级：in_filter / in_searchfield / in_sortfield），例如：" +
			"{\"overrides\":{\"system:contain.text\":{\"in_searchfield\":true}}}。" +
			"留空 = 完全使用来源端声明。修改后立即生效，刷新图库页可见。": "Gallery attribute policy (JSON, optional). Toggle attribute sources or override per-attribute usage (overrides, field-level: in_filter / in_searchfield / in_sortfield). " +
			"Leave empty to use source declarations as-is. Changes take effect immediately.",

		// ── tenant.max_owned_per_user ─────────────────────────────────
		"每个非超管用户通过自助创建可拥有的最大空间数。每次创建空间时实时读取，" +
			"修改后立即生效。0 表示使用内置默认值 10；负数表示完全关闭限制（不建议在公开部署使用）。": "Maximum number of workspaces a non-superuser can own via self-service creation. " +
			"Read at each creation; changes take effect immediately. 0 = use built-in default (10); negative = disable the cap.",

		// ── tenant.self_service_creation_enabled ──────────────────────
		"是否允许非超管用户主动创建空间。关闭后，普通用户只能通过邀请加入已有空间；" +
			"跨空间超管仍可创建。修改后立即生效。": "Whether non-superusers can create workspaces. When disabled, regular users can only join existing workspaces via invitation. Changes take effect immediately.",

		// ── tenant.default_storage_quota_gb ───────────────────────────
		"新建空间时默认分配的存储配额（GB），包含向量、原文、文本、索引等。" +
			"仅在创建时读取，修改后只对之后新建的空间生效，不会回写已存在的空间。" +
			"0 或负数表示使用内置默认值 10GB。": "Default storage quota (GB) for new workspaces, covering vectors, originals, text, and indexes. " +
			"Read only at creation; changes affect only subsequently created workspaces. 0 or negative = use built-in default (10 GB).",

		// ── tenant.default_storage_quota_mb ───────────────────────────
		"新空间默认存储配额（MB），包括注册自动创建的个人空间。" +
			"正数优先于 GB 配额；0 或负数沿用 GB 设置。仅新建空间时读取，不自动修改现有空间。": "Default storage quota (MB) for new workspaces, including auto-created personal workspaces. " +
			"Positive values take precedence over the GB quota; 0 or negative falls back to the GB setting. Read only at creation.",

		// ── tenant.auto_create_api_key ────────────────────────────────
		"创建空间时是否自动生成一个全量权限（full_access）的 API Key，并在创建接口的响应中返回其明文 token。" +
			"用于兼容旧版本「创建空间即下发默认 API Key」的行为（属于破坏性变更的回退开关）。" +
			"每次创建空间时实时读取，修改后立即生效。默认 false（不自动创建，需通过 API Key 管理显式创建）。": "Whether to auto-generate a full_access API Key when creating a workspace and return its plaintext token in the response. " +
			"Compatibility toggle for the legacy behavior. Read at each creation; changes take effect immediately. Default false.",

		// ── tenant.auto_accept_invitation ─────────────────────────────
		"全局开关：开启后，空间管理员通过邮箱邀请已注册用户加入空间时，" +
			"被邀请人将被立即自动加入（直接写入成员关系），无需在收件箱手动接受，也不再生成待接受的邀请记录。" +
			"关闭时保持原有「发出邀请 \u2192 被邀请人收件箱确认」流程。每次邀请时实时读取，修改后立即生效。默认 false。": "Global toggle: when enabled, inviting a registered user by email auto-joins them immediately without inbox confirmation. " +
			"When disabled, the existing invite-then-accept flow is kept. Read at each invitation; changes take effect immediately. Default false.",

		// ── asynq.core_concurrency ────────────────────────────────────
		"文档解析、手工重解析等核心任务的每实例保底并发。可额外使用共享弹性池；修改后需重启。": "Per-instance guaranteed concurrency for core tasks (document parsing, manual re-parsing). " +
			"Can additionally use the shared elastic pool. Restart required after changes.",

		// ── asynq.postprocess_concurrency ─────────────────────────────
		"解析完成后的轻量编排与富化扇出专用并发，避免被长时间文档解析阻塞；修改后需重启。": "Dedicated concurrency for lightweight post-parse orchestration and enrichment fan-out, " +
			"preventing blocking by long-running document parsing. Restart required after changes.",

		// ── asynq.enrichment_concurrency ──────────────────────────────
		"摘要、图片、图谱和问题生成的每实例保底并发。可额外使用共享弹性池；修改后需重启。": "Per-instance guaranteed concurrency for summary, image, graph, and question generation. " +
			"Can additionally use the shared elastic pool. Restart required after changes.",

		// ── asynq.maintenance_concurrency ─────────────────────────────
		"数据源同步、批处理、移动和删除清理的每实例保底并发，与用户面流水线硬隔离；修改后需重启。": "Per-instance guaranteed concurrency for data source sync, batch processing, move, and delete cleanup, " +
			"hard-isolated from user-facing pipelines. Restart required after changes.",

		// ── asynq.shared_concurrency ──────────────────────────────────
		"核心解析与内容富化共用的每实例弹性并发。空闲容量由有积压的一侧借用；修改后需重启。": "Per-instance elastic concurrency shared between core parsing and content enrichment. " +
			"Idle capacity is borrowed by the side with backlog. Restart required after changes.",

		// ── asynq.wiki_concurrency ────────────────────────────────────
		"Wiki 生成专用池的 worker 并发数（与文档解析池相互隔离）。" +
			"Wiki 生成以合成大模型调用为主，独立并发预算可避免上传高峰期被解析任务饿死，" +
			"同时不会因 Wiki 洪峰拖慢用户面解析。修改后需重启服务进程方可生效。": "Worker concurrency for the dedicated Wiki generation pool (isolated from the document parsing pool). " +
			"Wiki generation relies heavily on LLM calls; a separate concurrency budget avoids starvation during upload peaks. Restart required after changes.",

		// ── model.max_concurrency ─────────────────────────────────────
		"后台任务（文档入库/富化）对单个模型的默认并发上限，按模型 ID 全副本共享。" +
			"每次调用实时读取，修改后立即生效、无需重启。0 或负数表示关闭默认限制" +
			"（各模型仍会尊重自身在模型管理里配置的上限）。仅影响后台任务，不影响交互式对话。": "Default per-model concurrency cap for background tasks (ingestion/enrichment), shared across all replicas by model ID. " +
			"Read at every call; changes take effect immediately. 0 or negative disables the default cap. Only affects background tasks.",

		// ── enterprise.security_watermark_enabled ─────────────────────
		"动态员工水印开关（任务158/A84）：开启后在主对话回答区、右侧画布与文档预览叠加" +
			"含当前员工姓名/账号与时间的平铺防截图水印，仅公司管理员可配置。": "Dynamic employee watermark toggle: when enabled, a tiled anti-screenshot watermark " +
			"containing the current employee's name/account and time is overlaid on the main chat, canvas, and document preview. Only company admins can configure.",
	})
}
