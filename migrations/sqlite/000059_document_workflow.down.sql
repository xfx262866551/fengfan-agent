-- Down migration: 000059_document_workflow
DROP INDEX IF EXISTS idx_document_workflow_versions_workflow;
DROP INDEX IF EXISTS idx_document_workflow_versions_slot;
DROP TABLE IF EXISTS document_workflow_versions;
DROP INDEX IF EXISTS idx_document_workflows_owner;
DROP INDEX IF EXISTS idx_document_workflows_tenant;
DROP TABLE IF EXISTS document_workflows;
