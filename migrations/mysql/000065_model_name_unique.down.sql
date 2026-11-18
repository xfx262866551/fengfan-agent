-- Migration: 000065_model_name_unique (down)
DROP INDEX idx_models_tenant_type_name ON models;
ALTER TABLE models DROP COLUMN name_key;
