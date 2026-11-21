-- Migration: 000068_external_identity_union_unique (down)
DROP INDEX uq_external_identities_source_union ON external_identities;
ALTER TABLE external_identities DROP COLUMN union_key;
