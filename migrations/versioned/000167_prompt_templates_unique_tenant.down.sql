-- 任务154返工回滚：恢复 000166 原唯一索引定义。

DROP INDEX IF EXISTS uq_prompt_templates_library_title;

CREATE UNIQUE INDEX IF NOT EXISTS uq_prompt_templates_library_title
    ON prompt_templates_library (
        scope,
        COALESCE(department_tenant_id, 0),
        COALESCE(owner_user_id, ''),
        lower(title)
    )
    WHERE deleted_at IS NULL;
