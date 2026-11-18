-- Migration: 000065_model_name_unique (down)
DROP INDEX IF EXISTS idx_models_tenant_type_name;
