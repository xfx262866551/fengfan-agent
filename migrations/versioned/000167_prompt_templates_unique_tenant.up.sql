-- 任务154返工（P1-3）：将 prompt_templates_library 唯一索引扩展为包含 tenant_id，
-- 避免多根租户/跨租户场景下不同根租户的同标题公司级模板相互冲突。

DROP INDEX IF EXISTS uq_prompt_templates_library_title;

CREATE UNIQUE INDEX IF NOT EXISTS uq_prompt_templates_library_title
    ON prompt_templates_library (
        tenant_id,
        scope,
        COALESCE(department_tenant_id, 0),
        COALESCE(owner_user_id, ''),
        lower(title)
    )
    WHERE deleted_at IS NULL;
