-- Down for 000053_enterprise_platform
DROP TABLE IF EXISTS user_memory_entries;
DROP TABLE IF EXISTS ephemeral_session_files;
DROP TABLE IF EXISTS no_answer_records;
DROP TABLE IF EXISTS enterprise_platform_settings;
DROP TABLE IF EXISTS llm_usage;
DROP TABLE IF EXISTS kb_access_requests;
DROP INDEX IF EXISTS idx_knowledge_bases_hierarchy;
DROP INDEX IF EXISTS idx_knowledge_bases_data_level;
ALTER TABLE knowledge_bases DROP COLUMN data_level;
ALTER TABLE knowledge_bases DROP COLUMN hierarchy;
DROP TABLE IF EXISTS external_org_nodes;
DROP TABLE IF EXISTS external_identities;