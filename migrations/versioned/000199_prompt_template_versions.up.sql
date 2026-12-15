-- R18: append-only template snapshots; deliberately no cascading foreign key.
ALTER TABLE prompt_templates_library
    ADD COLUMN current_version INT NOT NULL DEFAULT 1 CHECK (current_version > 0);

CREATE TABLE prompt_template_versions (
    id VARCHAR(64) PRIMARY KEY,
    template_id VARCHAR(36) NOT NULL,
    version INT NOT NULL CHECK (version > 0),
    title VARCHAR(128) NOT NULL,
    group_name VARCHAR(64),
    body TEXT NOT NULL,
    variables TEXT NOT NULL DEFAULT '[]',
    sort_order INT NOT NULL DEFAULT 100,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    actor_user_id VARCHAR(36) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    operation VARCHAR(16) NOT NULL CHECK (operation IN ('baseline', 'create', 'update', 'rollback')),
    restored_from_version INT CHECK (restored_from_version > 0),
    UNIQUE (template_id, version)
);
CREATE INDEX idx_prompt_template_versions_history ON prompt_template_versions (template_id, version DESC);

-- Includes soft-deleted templates. The historical actor is unknown, not necessarily the creator.
INSERT INTO prompt_template_versions
    (id, template_id, version, title, group_name, body, variables, sort_order, enabled,
     actor_user_id, created_at, operation)
SELECT 'baseline-' || id, id, 1, title, group_name, body, variables, sort_order, enabled,
       '', updated_at, 'baseline'
FROM prompt_templates_library;
