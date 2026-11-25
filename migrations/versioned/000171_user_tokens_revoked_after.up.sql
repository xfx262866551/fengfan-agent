DO $$ BEGIN RAISE NOTICE '[Migration 000171] adding users.tokens_revoked_after...'; END $$;

ALTER TABLE users ADD COLUMN IF NOT EXISTS tokens_revoked_after TIMESTAMPTZ;

COMMENT ON COLUMN users.tokens_revoked_after IS 'Watermark timestamp: JWTs with iat <= tokens_revoked_after are rejected immediately (Task 157/A83)';

DO $$ BEGIN RAISE NOTICE '[Migration 000171] users.tokens_revoked_after ready.'; END $$;
