package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	sqlite3migrate "github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/stretchr/testify/require"
)

// versionedSQLiteTables is the set of tables that SQLite migrations must
// create to stay in sync with the versioned (PostgreSQL) migrations:
// 000041 task queue, 000053 system settings, 000055 processing spans,
// 000063 knowledge multi-tags, 000093 browser authorization, 000103 message
// artifacts.
var versionedSQLiteTables = []string{
	"kb_entity_aliases",     // 000081 (任务176/A87)
	"wiki_portals",          // 000083 (任务179/A90)
	"supervisor_directives", // 000084 (任务181/A92)
	"directive_events",      // 000084 (任务181/A92)
	"memory_extraction_sessions",
	"task_pending_ops",
	"task_dead_letters",
	"system_settings",
	"model_catalog_configs",
	"chunk_images",
	"knowledge_processing_spans",
	"knowledge_tag_relations",
	"browser_devices",
	"browser_pairings",
	"browser_task_interruptions",
	"fork_snapshot_leases",
	"mcp_endpoints",
	"mcp_metadata",
	"message_artifacts",
	"tenant_skills",
	"tenant_skill_snapshots",
	"tenant_skill_catalog",
	"tenant_user_env_vars",
	"agent_prompts",
	"agent_run_suspensions",
	"agent_collaborations",
	"agent_grants",
	"automations",
	"automation_runs",
	"notifications",
	"session_sandbox_assignments",
	"sandbox_user_machines",
	"credential_vault_items",
	// 000053 enterprise platform (versioned 000137-000145)
	"external_identities",
	"external_org_nodes",
	"kb_access_requests",
	"llm_usage",
	"enterprise_platform_settings",
	"no_answer_records",
	"ephemeral_session_files",
	"user_memory_entries",
	"message_feedback",
	// 000060 personal storage quota (versioned 000152)
	"user_storage_quotas",
	// 000062 org structure (versioned 000154, 任务54)
	"kb_access_grants",
	"department_join_requests",
	// 000063 borrow requests (versioned 000155, 任务63)
	"kb_borrow_requests",
	// 000072 prompt templates library + scenario cards (versioned 000166, 任务154)
	"prompt_templates_library",
	"workspace_scenario_cards",
	// 000074 finops budget quotas + alert events (versioned 000168, 任务155)
	"budget_quotas",
	"budget_alert_events",
	// 000078 im approval cards (versioned 000172, 任务159)
	"im_approval_cards",
	// 000087 agent workflows (versioned 000184, S1)
	"workflow_definitions",
	"workflow_runs",
	"workflow_node_executions",
	// 000088 S3 + S4 (versioned 000182 + 000183)
	"api_key_usage_records",
	"agent_prompt_versions",
	// 000089 S2 evaluation platform deepening (versioned 000185)
	"eval_deep_runs",
	"eval_prompt_candidates",
	"agent_trajectories",
	// 000094 Stage C cloud connectors & document ACL (versioned 000190, 任务218)
	"cloud_knowledge_connectors",
	"kb_document_acl_rules",
	// 000099 P2-05 monthly log partition policies (versioned 000195)
	"log_partition_policies",
	// 000100 P3-03 transactional outbox (versioned 000196)
	"outbox_events",
	// 000101 P3-04 RLS policy registry (versioned 000197)
	"rls_policy_registry",
}

// versionedSQLiteColumns maps each existing table to the columns that the
// versioned migrations add and the SQLite baseline was missing.
var versionedSQLiteColumns = map[string][]string{
	"automation_runs":       {"execution_duration_ms"},                                                                                      // 000048
	"model_catalog_configs": {"version", "overlay", "history", "updated_by", "updated_at"},                                                  // 000031
	"memory_subjects":       {"extraction_state"},                                                                                           // 000094
	"memory_items":          {"replaces_id"},                                                                                                // 000094
	"tenants":               {"api_principal_config", "parent_id", "office_config"},                                                         // 000064, versioned 000149, 000085
	"tenant_members":        {"job_title", "job_category", "seat_index"},                                                                    // 000085
	"custom_agents":         {"office_seat_enabled", "active_prompt_version", "ab_test_config"},                                             // 000085, 000088 (S4)
	"tenant_api_keys":       {"agent_ids", "created_by"},                                                                                    // 000088 (S3), 000090
	"api_key_usage_records": {"session_id", "request_id", "is_estimated"},                                                                   // 000090 (S3)
	"workflow_definitions":  {"published_by"},                                                                                               // 000090 (S1)
	"workflow_runs":         {"graph_snapshot", "session_id", "request_id"},                                                                 // 000090 (S1), 000091 (任务201)
	"eval_deep_runs":        {"agent_id", "prompt_version", "workflow_id", "workflow_version"},                                              // 000091 (任务200/A107)
	"agent_trajectories":    {"request_id"},                                                                                                 // 000091 (任务201/A108)
	"llm_usage":             {"request_id"},                                                                                                 // 000091 (任务201/A108)
	"automations":           {"model_id", "office_seat_enabled"},                                                                            // 000049, 000085
	"supervisor_directives": {"target_kind", "target_entity_id", "execution_session_id"},                                                    // 000086 (任务194/A105)
	"users":                 {"is_system_admin", "tokens_revoked_after", "avatar_variant"},                                                  // 000053, 000171, 000189 (000093)
	"knowledges":            {"pending_subtasks_count", "profile", "expires_at", "expiry_notified_at"},                                      // 000056, 000101, 000169
	"knowledge_bases":       {"profile_config", "generated_profile", "hierarchy", "data_level", "storage_quota", "expiry_retrieval_policy"}, // 000101, 000137, 000061, 000082
	// 000034/085/097/105/119
	"messages": {"attachments", "usage", "sandbox_checkpoint", "context_checkpoint", "run_state"},
	"sessions": {
		"kind",
		"parent_session_id", "forked_from_message_id", "fork_bootstrap", // 000097
		"sandbox_config_tenant_id", // 000027
		"host_workspace_dir",       // 000029
		"owner_auth_source",        // 000046
	},
	"session_sandbox_assignments": {"released_at", "cleanup_due_at"},           // 000047
	"tenant_invitations":          {"token", "accepted_count"},                 // 000054
	"embed_channels":              {"allow_memory"},                            // 000060
	"im_channels":                 {"locale"},                                  // 000030
	"chunks":                      {"source_locators"},                         // 000033
	"mcp_oauth_tokens":            {"principal_type", "principal_id"},          // 000064
	"message_feedback":            {"reason"},                                  // 000169
	"mcp_tool_approvals":          {"enabled", "risk", "observed_risk"},        // 000091, 000126
	"mcp_services":                {"usage_instructions", "governance_config"}, // 000092, 000094 (任务219)
	"message_artifacts":           {"deleted_at"},                              // 000107
	"tenant_skills": {
		"envs", "served", "catalog_id", "install_session_id", "install_message_id",
	}, // 000028
	"tenant_skill_snapshots": {"planned_name"}, // 000028
	"tenant_user_env_vars": {
		"principal_type", "principal_id", "sandbox_config_id", "skill_id", "name", "value",
	}, // 000028
}

// expectedSQLiteMigrationVersion 必须等于 migrations/sqlite/ 下最大的编号。
// 任务132 新增 000069_external_identity_union_unique → 68 升到 69。
// 任务148 新增 000070_model_pools → 69 升到 70。
// 任务148 新增 000071_llm_usage_metering_columns → 70 升到 71。
// 任务154 新增 000072_prompt_templates_library → 71 升到 72。
// 任务154返工新增 000073_prompt_templates_unique_tenant → 72 升到 73。
// 任务155 新增 000074_finops_budget_quotas → 73 升到 74。
// 任务156 新增 000075_feedback_reasons_and_expiry → 74 升到 75。
// 任务156返工新增 000076_feedback_unique_user_message → 75 升到 76。
// 任务157 新增 000077_user_tokens_revoked_after → 76 升到 77。
// 任务159 新增 000078_im_approval_cards → 77 升到 78。
// 任务171 新增 000079_custom_agent_visibility → 78 升到 79。
// 任务172 新增 000080_personal_skills → 79 升到 80。
// 任务176 新增 000081_kb_entity_aliases → 80 升到 81。
// 任务177 为 knowledge_bases 扩列 000082_kb_expiry_retrieval_policy → 81 升到 82。
// 任务179 新增 000083_wiki_portals → 82 升到 83。
// 任务181 新增 000084_supervisor_directives → 83 升到 84。
// 任务184 新增 000085_office_campus_and_profiles → 84 升到 85。
// 任务194 新增 000086_supervisor_directives_ai_target → 85 升到 86。
// S1 新增 000087_agent_workflows → 86 升到 87。
// S3+S4 新增 000088_s3_s4_api_and_prompt_versions → 87 升到 88。
// S2 新增 000089_eval_platform_s2 → 88 升到 89。
// S1-S4 审计修复新增 000090_s1_s4_audit_remediation → 89 升到 90。
// 阶段10 任务200-201 新增 000091_agentops_gate_and_trace → 90 升到 91。
// 任务203 R2 审计加固新增 000092_audit_r2_hardening → 91 升到 92。
// 任务209 新增 000093_member_avatar_variant → 92 升到 93。
// 阶段14 任务218-219 新增 000094_cloud_connectors_and_mcp_governance → 93 升到 94。
// 阶段15 任务221 新增 000095_audit_20261207_schema_hardening → 94 升到 95。
// 阶段16 任务229 新增 000096_prod_readiness_schema_and_indexes → 95 升到 96。
// 生产上线审计 新增 000097_prod_audit_schema_fixes、P2 扩容新增 000098_p2_scale_log_indexes、P2-05 新增 000099_p2_log_monthly_partitions → 升到 99。
// P3-03 新增 000100_p3_transactional_outbox → 升到 100。
// P3-04 新增 000101_p3_tenant_rls_metadata → 升到 101。
const expectedSQLiteMigrationVersion = 103

func TestSQLiteMigrationsCreateVersionedSchema(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)
	chdirAndRestore(t, repoRoot)

	dbPath := filepath.Join(t.TempDir(), "fresh.db")
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	db := openSQLiteDB(t, dbPath)
	version, dirty := sqliteMigrationState(t, db)
	require.Equal(t, expectedSQLiteMigrationVersion, version)
	require.False(t, dirty)

	for _, table := range versionedSQLiteTables {
		require.Truef(t, sqliteTableExists(t, db, table), "SQLite migrations must create table %s", table)
	}
	for table, columns := range versionedSQLiteColumns {
		for _, column := range columns {
			require.Truef(
				t,
				sqliteColumnExists(t, db, table, column),
				"SQLite migrations must add column %s.%s",
				table,
				column,
			)
		}
	}

	// 任务177/A88：策略列默认值必须是 remind_only——写成别的等于升级即行为变更。
	var policyDefault string
	require.NoError(t, db.QueryRow(
		"SELECT COALESCE((SELECT dflt_value FROM pragma_table_info('knowledge_bases') WHERE name = 'expiry_retrieval_policy'), '')",
	).Scan(&policyDefault))
	require.Contains(t, policyDefault, "remind_only",
		"expiry_retrieval_policy default must be remind_only, got %q", policyDefault)

	require.True(t, sqliteIndexExists(t, db, "idx_messages_session_created_id"),
		"SQLite migrations must add the session/created_at index") // 000106
	require.True(t, sqliteIndexExists(t, db, "uq_workflow_node_exec_run_node"),
		"SQLite migrations must enforce unique (run_id, node_id) on workflow_node_executions") // 000092
	require.True(t, sqliteIndexExists(t, db, "idx_messages_live_attachments"),
		"SQLite migrations must index live user message references")

	// 任务181/A92：指令台账的两个查询索引与事件流水的索引。
	// 台账主路径是「公司 + 部门 + 时间倒序」，缺它会让追溯查询全表扫。
	require.True(t, sqliteIndexExists(t, db, "idx_supervisor_directives_company_dept_sent"),
		"supervisor_directives needs the company/dept/sent_at DESC index")
	require.True(t, sqliteIndexExists(t, db, "idx_supervisor_directives_target_status"),
		"supervisor_directives needs the target user + status index")
	require.True(t, sqliteIndexExists(t, db, "idx_directive_events_directive_created"),
		"directive_events needs the directive + created_at index")
	// 默认状态必须是 sent：指令落库即「已下发」，写成别的会让状态机起点错位。
	var directiveStatusDefault string
	require.NoError(t, db.QueryRow(
		"SELECT COALESCE((SELECT dflt_value FROM pragma_table_info('supervisor_directives') WHERE name = 'status'), '')",
	).Scan(&directiveStatusDefault))
	require.Contains(t, directiveStatusDefault, "sent",
		"supervisor_directives.status default must be sent, got %q", directiveStatusDefault)

	// 任务194/A105：AI 目标三列必须存在且默认值正确。
	var targetKindDefault, targetEntityDefault, execSessionDefault string
	require.NoError(t, db.QueryRow(
		"SELECT COALESCE((SELECT dflt_value FROM pragma_table_info('supervisor_directives') WHERE name = 'target_kind'), '')",
	).Scan(&targetKindDefault))
	require.Contains(t, targetKindDefault, "human",
		"supervisor_directives.target_kind default must be human, got %q", targetKindDefault)
	require.NoError(t, db.QueryRow(
		"SELECT COALESCE((SELECT dflt_value FROM pragma_table_info('supervisor_directives') WHERE name = 'target_entity_id'), '')",
	).Scan(&targetEntityDefault))
	require.NotEmpty(t, targetEntityDefault,
		"supervisor_directives.target_entity_id must default to an empty string, not NULL")
	require.NoError(t, db.QueryRow(
		"SELECT COALESCE((SELECT dflt_value FROM pragma_table_info('supervisor_directives') WHERE name = 'execution_session_id'), '')",
	).Scan(&execSessionDefault))
	require.NotEmpty(t, execSessionDefault,
		"supervisor_directives.execution_session_id must default to an empty string, not NULL")

	// 任务184/A95：岗位与 AI 工位新列必须带安全默认值，升级后既有数据行为不变。
	var jobCategoryDefault, agentSeatDefault, automationSeatDefault string
	require.NoError(t, db.QueryRow(
		"SELECT COALESCE((SELECT dflt_value FROM pragma_table_info('tenant_members') WHERE name = 'job_category'), '')",
	).Scan(&jobCategoryDefault))
	require.Contains(t, jobCategoryDefault, "general", "job_category default must be general")
	require.NoError(t, db.QueryRow(
		"SELECT COALESCE((SELECT dflt_value FROM pragma_table_info('custom_agents') WHERE name = 'office_seat_enabled'), '')",
	).Scan(&agentSeatDefault))
	require.Contains(t, strings.ToLower(agentSeatDefault), "false", "AI agent seats must default off")
	require.NoError(t, db.QueryRow(
		"SELECT COALESCE((SELECT dflt_value FROM pragma_table_info('automations') WHERE name = 'office_seat_enabled'), '')",
	).Scan(&automationSeatDefault))
	require.Contains(t, strings.ToLower(automationSeatDefault), "false", "AI automation seats must default off")

	// 任务179/A90：wiki_portals 的两个唯一约束是门户语义的基础。
	// kb_id 唯一 = 一个知识库只有一个门户（重复发布走更新，不新建第二行）；
	// slug 唯一 = 对外寻址不会撞车（撞车等于串到别人的门户）。
	require.True(t, sqliteIndexExists(t, db, "idx_wiki_portals_kb_id"),
		"wiki_portals.kb_id must be unique: one portal per knowledge base")
	require.True(t, sqliteIndexExists(t, db, "idx_wiki_portals_slug"),
		"wiki_portals.slug must be unique: it is the public address")
	// token_hash 必须是可空串而非存储明文；这里断言列存在且默认空串，
	// 明文不入库的约束由服务层 + 单测保证。
	var tokenDefault string
	require.NoError(t, db.QueryRow(
		"SELECT COALESCE((SELECT dflt_value FROM pragma_table_info('wiki_portals') WHERE name = 'token_hash'), '')",
	).Scan(&tokenDefault))
	require.NotEmpty(t, tokenDefault, "wiki_portals.token_hash must default to an empty string, not NULL")
	// 默认访问档位是 department_auth：最保守的可用档，避免误把公司库当公开门户。
	var accessDefault string
	require.NoError(t, db.QueryRow(
		"SELECT COALESCE((SELECT dflt_value FROM pragma_table_info('wiki_portals') WHERE name = 'access_mode'), '')",
	).Scan(&accessDefault))
	require.Contains(t, accessDefault, "department_auth",
		"access_mode default must be department_auth, got %q", accessDefault)
	// 000076：同用户同消息唯一（任务156返工 P1-1）。空串 message_id 不纳入约束。
	require.True(t, sqliteIndexExists(t, db, "uq_message_feedback_user_message"),
		"SQLite migrations must add the per-user-per-message feedback unique index")
	assertSQLiteAgentHistoryQueriesUseTheIndex(t, db)

	var catalogVersion int
	var catalogOverlay string
	catalogRow := db.QueryRow("SELECT version, overlay FROM model_catalog_configs WHERE id = 1")
	require.NoError(t, catalogRow.Scan(&catalogVersion, &catalogOverlay))
	require.Zero(t, catalogVersion)
	require.JSONEq(t, `{"providers":{}}`, catalogOverlay)

	assertSQLiteShareLinkInvitationsWork(t, db)
	assertSQLiteMCPOAuthPrincipalUpsertWorks(t, db)
	assertSQLiteExternalIdentityUnionUniqueWorks(t, db)
	assertSQLitePromptTemplateTenantUniqueWorks(t, db)
	assertSQLiteBudgetQuotasWork(t, db)
	assertSQLiteIMApprovalCardsWork(t, db)
	require.False(t, sqliteColumnExists(t, db, "knowledges", "tag_id"),
		"SQLite migrations must drop legacy knowledges.tag_id after multi-tag migration")
}

func TestSQLiteMigrationsUpgradeV4PreservesData(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)

	// Build a legacy v4 migration root (000000_init .. 000004_memory) so we
	// can prove the new migrations upgrade an existing Lite database without
	// replaying the baseline.
	legacyRoot := copySQLiteMigrationsV4(t, repoRoot)
	chdirAndRestore(t, legacyRoot)

	dbPath := filepath.Join(t.TempDir(), "upgrade.db")
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	db := openSQLiteDB(t, dbPath)
	versionBefore, dirtyBefore := sqliteMigrationState(t, db)
	require.Equal(t, 4, versionBefore)
	require.False(t, dirtyBefore)
	_, err := db.Exec("INSERT INTO tenants (name, business) VALUES (?, ?)", "upgrade-sentinel", "migration-test")
	require.NoError(t, err)
	_, err = db.Exec(
		"INSERT INTO knowledges (id, tenant_id, knowledge_base_id, type, title, source, tag_id) "+
			"VALUES (?, 1, ?, 'document', 'tagged-doc', 'manual', ?)",
		"legacy-knowledge-1", "legacy-kb-1", "legacy-tag-1",
	)
	require.NoError(t, err)

	// Run the full migration set from the repo root.
	chdirAndRestore(t, repoRoot)
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	db = openSQLiteDB(t, dbPath)
	versionAfter, dirtyAfter := sqliteMigrationState(t, db)
	require.Equal(t, expectedSQLiteMigrationVersion, versionAfter)
	require.False(t, dirtyAfter)

	for _, table := range versionedSQLiteTables {
		require.Truef(t, sqliteTableExists(t, db, table), "upgraded SQLite DB must have table %s", table)
	}
	for table, columns := range versionedSQLiteColumns {
		for _, column := range columns {
			require.Truef(
				t,
				sqliteColumnExists(t, db, table, column),
				"upgraded SQLite DB must have column %s.%s",
				table,
				column,
			)
		}
	}

	var sentinelName string
	require.NoError(t, db.QueryRow("SELECT name FROM tenants WHERE business = ?", "migration-test").Scan(&sentinelName))
	require.Equal(t, "upgrade-sentinel", sentinelName)

	var relationCount int
	require.NoError(t, db.QueryRow(
		"SELECT COUNT(*) FROM knowledge_tag_relations WHERE knowledge_id = ? AND tag_id = ?",
		"legacy-knowledge-1", "legacy-tag-1",
	).Scan(&relationCount))
	require.Equal(t, 1, relationCount)
	require.False(t, sqliteColumnExists(t, db, "knowledges", "tag_id"))
}

func TestSQLiteMigrationsUpgradeV16AddsSessionForkColumns(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)

	legacyRoot := copySQLiteMigrationsThrough(t, repoRoot, 16)
	chdirAndRestore(t, legacyRoot)

	dbPath := filepath.Join(t.TempDir(), "upgrade-v16.db")
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	db := openSQLiteDB(t, dbPath)
	versionBefore, dirtyBefore := sqliteMigrationState(t, db)
	require.Equal(t, 16, versionBefore)
	require.False(t, dirtyBefore)
	require.False(t, sqliteColumnExists(t, db, "sessions", "parent_session_id"))
	require.False(t, sqliteColumnExists(t, db, "sessions", "forked_from_message_id"))
	require.False(t, sqliteColumnExists(t, db, "sessions", "fork_bootstrap"))
	require.False(t, sqliteColumnExists(t, db, "messages", "sandbox_checkpoint"))

	chdirAndRestore(t, repoRoot)
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	db = openSQLiteDB(t, dbPath)
	versionAfter, dirtyAfter := sqliteMigrationState(t, db)
	require.Equal(t, expectedSQLiteMigrationVersion, versionAfter)
	require.False(t, dirtyAfter)
	for _, column := range versionedSQLiteColumns["sessions"] {
		require.Truef(
			t,
			sqliteColumnExists(t, db, "sessions", column),
			"upgraded SQLite DB must have column sessions.%s",
			column,
		)
	}
	require.True(t, sqliteColumnExists(t, db, "messages", "sandbox_checkpoint"))
}

// The allocation migration must come back off cleanly: both tables disappear,
// and applying it again restores them including the partial indexes.
func TestSQLiteSandboxAllocationMigrationRollsBack(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)
	chdirAndRestore(t, repoRoot)

	dbPath := filepath.Join(t.TempDir(), "down.db")
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	db := openSQLiteDB(t, dbPath)
	version, dirty := sqliteMigrationState(t, db)
	require.Equal(t, expectedSQLiteMigrationVersion, version)
	require.False(t, dirty)
	for _, table := range []string{"session_sandbox_assignments", "sandbox_user_machines"} {
		require.Truef(t, sqliteTableExists(t, db, table), "up must create %s", table)
	}
	require.True(t, sqliteIndexExists(t, db, "idx_session_sandbox_assignments_live_machine"))
	require.True(t, sqliteIndexExists(t, db, "idx_session_sandbox_assignments_cleanup_due"))
	require.True(t, sqliteIndexExists(t, db, "idx_sandbox_user_machines_empty"))
	require.NoError(t, db.Close())

	sqlDB, err := sql.Open("sqlite3", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	driver, err := sqlite3migrate.WithInstance(sqlDB, &sqlite3migrate.Config{})
	require.NoError(t, err)
	m, err := migrate.NewWithDatabaseInstance("file://migrations/sqlite", "sqlite3", driver)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })

	// Target the allocation migration even when newer migrations exist.
	require.NoError(t, m.Migrate(46))
	version, dirty = sqliteMigrationState(t, sqlDB)
	require.Equal(t, 46, version)
	require.False(t, dirty)
	for _, table := range []string{"session_sandbox_assignments", "sandbox_user_machines"} {
		require.Falsef(t, sqliteTableExists(t, sqlDB, table), "down must drop %s", table)
	}
	require.True(t, sqliteColumnExists(t, sqlDB, "sessions", "owner_auth_source"),
		"rolling back the allocation tables keeps the owner source of 000046")

	require.NoError(t, m.Migrate(47))
	version, dirty = sqliteMigrationState(t, sqlDB)
	require.Equal(t, 47, version)
	require.False(t, dirty)
	require.True(t, sqliteTableExists(t, sqlDB, "session_sandbox_assignments"))
	require.True(t, sqliteTableExists(t, sqlDB, "sandbox_user_machines"))
	require.True(t, sqliteIndexExists(t, sqlDB, "idx_session_sandbox_assignments_live_machine"))
}

func sqliteRepoRoot(t *testing.T) string {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	return repoRoot
}

func chdirAndRestore(t *testing.T, dir string) {
	t.Helper()
	previousDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(dir))
	t.Cleanup(func() { _ = os.Chdir(previousDir) })
}

func openSQLiteDB(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func sqliteMigrationState(t *testing.T, db *sql.DB) (version int, dirty bool) {
	t.Helper()
	require.NoError(t, db.QueryRow("SELECT version, dirty FROM schema_migrations").Scan(&version, &dirty))
	return version, dirty
}

func sqliteTableExists(t *testing.T, db *sql.DB, table string) bool {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?",
		table,
	).Scan(&n))
	return n == 1
}

// assertSQLiteAgentHistoryQueriesUseTheIndex checks the two per-turn agent
// history queries walk idx_messages_session_created_id in order instead of
// sorting every message of the session.
func assertSQLiteAgentHistoryQueriesUseTheIndex(t *testing.T, db *sql.DB) {
	t.Helper()
	for name, query := range map[string]string{
		"backwards page": `SELECT * FROM messages WHERE session_id = 's'
			AND (created_at < '2026-01-01' OR (created_at = '2026-01-01' AND id < 'x'))
			AND deleted_at IS NULL ORDER BY created_at DESC, id DESC LIMIT 200`,
		"newest checkpoint": `SELECT id FROM messages WHERE session_id = 's' AND role = 'assistant'
			AND context_checkpoint IS NOT NULL AND deleted_at IS NULL
			ORDER BY created_at DESC, id DESC LIMIT 1`,
	} {
		rows, err := db.Query("EXPLAIN QUERY PLAN " + query)
		require.NoError(t, err, name)
		var plan strings.Builder
		for rows.Next() {
			var id, parent, unused int
			var detail string
			require.NoError(t, rows.Scan(&id, &parent, &unused, &detail), name)
			plan.WriteString(detail + "\n")
		}
		require.NoError(t, rows.Err(), name)
		require.NoError(t, rows.Close(), name)
		require.Contains(t, plan.String(), "idx_messages_session_created_id", "%s plan:\n%s", name, plan.String())
		require.NotContains(t, plan.String(), "TEMP B-TREE", "%s must not sort:\n%s", name, plan.String())
	}
}

func sqliteIndexExists(t *testing.T, db *sql.DB, index string) bool {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?",
		index,
	).Scan(&n))
	return n == 1
}

func sqliteColumnExists(t *testing.T, db *sql.DB, table, column string) bool {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(
		"SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?",
		table,
		column,
	).Scan(&n))
	return n == 1
}

func assertSQLiteShareLinkInvitationsWork(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec("INSERT INTO tenants (name, business) VALUES (?, ?)", "share-link-tenant", "share-link-test")
	require.NoError(t, err)

	expiresAt := "2099-01-01 00:00:00"
	shareLinkInsert := "INSERT INTO tenant_invitations " +
		"(tenant_id, invitee_user_id, token, role, status, expires_at) " +
		"VALUES (1, '', ?, 'member', 'pending', ?)"
	_, err = db.Exec(shareLinkInsert, "token-a", expiresAt)
	require.NoError(t, err)
	_, err = db.Exec(shareLinkInsert, "token-b", expiresAt)
	require.NoError(t, err)

	var count int
	require.NoError(t, db.QueryRow(
		"SELECT COUNT(*) FROM tenant_invitations WHERE tenant_id = 1 AND invitee_user_id = '' AND status = 'pending'",
	).Scan(&count))
	require.Equal(t, 2, count)
}

func assertSQLiteMCPOAuthPrincipalUpsertWorks(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(
		"INSERT INTO mcp_services (id, tenant_id, name, transport_type) VALUES (?, 1, 'svc', 'http')",
		"svc-migration-1",
	)
	require.NoError(t, err)

	tokenInsertPrefix := "INSERT INTO mcp_oauth_tokens " +
		"(id, tenant_id, user_id, service_id, principal_type, principal_id, access_token) "
	_, err = db.Exec(
		tokenInsertPrefix +
			"VALUES ('tok-1', 1, 'u1', 'svc-migration-1', 'web_user', 'u1', 'token-1')",
	)
	require.NoError(t, err)

	_, err = db.Exec(
		tokenInsertPrefix +
			"VALUES ('tok-2', 1, 'u1', 'svc-migration-1', 'web_user', 'u1', 'token-2') " +
			"ON CONFLICT(tenant_id, principal_type, principal_id, service_id) " +
			"DO UPDATE SET access_token = excluded.access_token",
	)
	require.NoError(t, err)

	var accessToken string
	require.NoError(t, db.QueryRow(
		"SELECT access_token FROM mcp_oauth_tokens "+
			"WHERE tenant_id = 1 AND principal_type = 'web_user' "+
			"AND principal_id = 'u1' AND service_id = 'svc-migration-1'",
	).Scan(&accessToken))
	require.Equal(t, "token-2", accessToken)

	var rowCount int
	require.NoError(t, db.QueryRow(
		"SELECT COUNT(*) FROM mcp_oauth_tokens WHERE tenant_id = 1 AND service_id = 'svc-migration-1'",
	).Scan(&rowCount))
	require.Equal(t, 1, rowCount)
}

func assertSQLiteExternalIdentityUnionUniqueWorks(t *testing.T, db *sql.DB) {
	t.Helper()
	require.True(t, sqliteIndexExists(t, db, "uq_external_identities_source_union"),
		"SQLite migrations must add uq_external_identities_source_union")

	// Empty / NULL external_union_id rows are excluded from the partial index.
	_, err := db.Exec(`INSERT INTO external_identities (id, user_id, source, external_user_id, external_union_id)
		VALUES ('ei-empty-1', 'u-empty-1', 'dingtalk', 'dt-empty-1', '')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO external_identities (id, user_id, source, external_user_id, external_union_id)
		VALUES ('ei-empty-2', 'u-empty-2', 'dingtalk', 'dt-empty-2', '')`)
	require.NoError(t, err)

	// Non-empty external_union_id is strictly 1-to-1 per source for live rows.
	_, err = db.Exec(`INSERT INTO external_identities (id, user_id, source, external_user_id, external_union_id)
		VALUES ('ei-u-1', 'u-1', 'dingtalk', 'dt-u-1', 'union-shared')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO external_identities (id, user_id, source, external_user_id, external_union_id)
		VALUES ('ei-u-2', 'u-2', 'dingtalk', 'dt-u-2', 'union-shared')`)
	require.Error(t, err, "duplicate live (source, external_union_id) must fail")

	// Soft-deleted row must not block rebinding the same union_id.
	_, err = db.Exec(`UPDATE external_identities SET deleted_at = CURRENT_TIMESTAMP WHERE id = 'ei-u-1'`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO external_identities (id, user_id, source, external_user_id, external_union_id)
		VALUES ('ei-u-3', 'u-2', 'dingtalk', 'dt-u-2', 'union-shared')`)
	require.NoError(t, err)
}

func copySQLiteMigrationsV4(t *testing.T, repoRoot string) string {
	t.Helper()
	return copySQLiteMigrationsThrough(t, repoRoot, 4)
}

func copySQLiteMigrationsThrough(t *testing.T, repoRoot string, maxVersion int) string {
	t.Helper()
	dest := t.TempDir()
	srcDir := filepath.Join(repoRoot, "migrations", "sqlite")
	destDir := filepath.Join(dest, "migrations", "sqlite")
	require.NoError(t, os.MkdirAll(destDir, 0o755))

	entries, err := os.ReadDir(srcDir)
	require.NoError(t, err)
	copied := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		var version int
		_, scanErr := fmt.Sscanf(name, "%d_", &version)
		require.NoError(t, scanErr, "sqlite migration filename %s", name)
		if version > maxVersion {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(srcDir, name))
		require.NoError(t, readErr)
		require.NoError(t, os.WriteFile(filepath.Join(destDir, name), data, 0o600))
		copied++
	}
	require.Greater(t, copied, 0)
	return dest
}

func TestSQLiteSessionKindBackfillAndRollback(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)
	chdirAndRestore(t, copySQLiteMigrationsThrough(t, repoRoot, 38))
	dbPath := filepath.Join(t.TempDir(), "session-kind.db")
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))
	db := openSQLiteDB(t, dbPath)
	configs := []any{
		nil, "invalid JSON", `{"agent_id":"builtin-weknora-assistant"}`, `{}`, `null`, `[]`,
		`{"agent_id":"another-agent"}`, `{"agent_id":`,
	}
	for i, config := range configs {
		_, err := db.Exec("INSERT INTO sessions (id, tenant_id, agent_config) VALUES (?, 1, ?)", fmt.Sprint(i), config)
		require.NoError(t, err)
	}
	chdirAndRestore(t, copySQLiteMigrationsThrough(t, repoRoot, 39))
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))
	for i := range configs {
		var kind string
		require.NoError(t, db.QueryRow("SELECT kind FROM sessions WHERE id = ?", fmt.Sprint(i)).Scan(&kind))
		if i == 2 {
			require.Equal(t, "assistant", kind)
		} else {
			require.Empty(t, kind)
		}
	}
	require.True(t, sqliteIndexExists(t, db, "idx_sessions_tenant_kind_user_updated"))
	down, err := os.ReadFile(filepath.Join(repoRoot, "migrations/sqlite/000039_session_kind.down.sql"))
	require.NoError(t, err)
	_, err = db.Exec(string(down))
	require.NoError(t, err)
	require.False(t, sqliteColumnExists(t, db, "sessions", "kind"))
	require.False(t, sqliteIndexExists(t, db, "idx_sessions_tenant_kind_user_updated"))
	var count int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&count))
	require.Equal(t, len(configs), count)
}

func assertSQLitePromptTemplateTenantUniqueWorks(t *testing.T, db *sql.DB) {
	t.Helper()
	require.True(t, sqliteIndexExists(t, db, "uq_prompt_templates_library_title"),
		"SQLite migrations must preserve uq_prompt_templates_library_title")

	// 不同 tenant_id 的同标题 company 模板允许共存（000073 修复多根租户冲突）。
	_, err := db.Exec(`INSERT INTO prompt_templates_library (id, tenant_id, scope, title, body)
		VALUES ('tpl-t1', 1, 'company', '合同审查', 'body-1')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO prompt_templates_library (id, tenant_id, scope, title, body)
		VALUES ('tpl-t2', 2, 'company', '合同审查', 'body-2')`)
	require.NoError(t, err)

	// 同一 tenant_id 同作用域大小写等价标题必须冲突失败。
	_, err = db.Exec(`INSERT INTO prompt_templates_library (id, tenant_id, scope, title, body)
		VALUES ('tpl-t1-dup', 1, 'company', '合同审查', 'body-dup')`)
	require.Error(t, err, "duplicate (tenant_id, scope, title) on live row must fail")
}

func assertSQLiteBudgetQuotasWork(t *testing.T, db *sql.DB) {
	t.Helper()
	require.True(t, sqliteIndexExists(t, db, "uq_budget_quotas_scope"),
		"SQLite migrations must create uq_budget_quotas_scope")
	require.True(t, sqliteIndexExists(t, db, "uq_budget_alert_events_once_per_month"),
		"SQLite migrations must create uq_budget_alert_events_once_per_month")
	require.True(t, sqliteIndexExists(t, db, "idx_llm_usage_user_time"),
		"SQLite migrations must ensure idx_llm_usage_user_time")

	_, err := db.Exec(`INSERT INTO budget_quotas (id, root_tenant_id, scope_type, scope_id, monthly_token_limit, over_limit_action)
		VALUES ('bq-1', 1, 'company', '1', 100000, 'warn_only')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO budget_quotas (id, root_tenant_id, scope_type, scope_id, monthly_token_limit, over_limit_action)
		VALUES ('bq-dup', 1, 'company', '1', 200000, 'block')`)
	require.Error(t, err, "duplicate live budget_quotas scope must fail")

	_, err = db.Exec(`INSERT INTO budget_alert_events (id, quota_id, root_tenant_id, scope_type, scope_id, month_key, threshold)
		VALUES ('bae-1', 'bq-1', 1, 'company', '1', '2026-11', 80)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO budget_alert_events (id, quota_id, root_tenant_id, scope_type, scope_id, month_key, threshold)
		VALUES ('bae-dup', 'bq-1', 1, 'company', '1', '2026-11', 80)`)
	require.Error(t, err, "duplicate monthly budget alert event must fail")
}

func assertSQLiteIMApprovalCardsWork(t *testing.T, db *sql.DB) {
	t.Helper()
	require.True(t, sqliteIndexExists(t, db, "uq_im_approval_cards_action_nonce"),
		"SQLite migrations must create uq_im_approval_cards_action_nonce")
	_, err := db.Exec(`INSERT INTO im_approval_cards (id, action_nonce, channel, approval_type, business_id, tenant_id, status, expires_at)
		VALUES ('card-1', 'nonce-unique-1', 'dingtalk', 'join_request', 'req-1', 11, 'pending', '2099-01-01 00:00:00')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO im_approval_cards (id, action_nonce, channel, approval_type, business_id, tenant_id, status, expires_at)
		VALUES ('card-2', 'nonce-unique-1', 'dingtalk', 'join_request', 'req-1', 11, 'pending', '2099-01-01 00:00:00')`)
	require.Error(t, err, "duplicate action_nonce must fail unique constraint")
}
