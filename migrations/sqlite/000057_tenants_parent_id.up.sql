-- Migration: 000057_tenants_parent_id
-- Description: 租户层级（SQLite 版，对应 versioned/000149）
ALTER TABLE tenants ADD COLUMN parent_id INTEGER NULL;

CREATE INDEX IF NOT EXISTS idx_tenants_parent_id ON tenants(parent_id);
