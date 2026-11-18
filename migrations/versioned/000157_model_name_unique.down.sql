-- Migration: 000157_model_name_unique (down)
-- 移除同名唯一索引。清理产生的软删除行不恢复（保留审计轨迹）。
DROP INDEX IF EXISTS idx_models_tenant_type_name;
