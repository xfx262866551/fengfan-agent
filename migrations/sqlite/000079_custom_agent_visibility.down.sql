DROP INDEX IF EXISTS idx_custom_agents_tenant_visibility_creator;

-- SQLite 3.35+ 支持 DROP COLUMN；更早版本由 schema 重建路径处理。
ALTER TABLE custom_agents DROP COLUMN visibility;
