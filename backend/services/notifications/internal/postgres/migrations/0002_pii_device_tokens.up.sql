-- Device push tokens are personal data. Keep nullable compatibility columns
-- for an explicit backfill, then normal service startup refuses plaintext.
ALTER TABLE devices
    ALTER COLUMN token DROP NOT NULL,
    ADD COLUMN token_ciphertext bytea,
    ADD COLUMN token_index text;

ALTER TABLE devices
    ADD CONSTRAINT device_token_storage_check CHECK (
        (token IS NOT NULL AND token_ciphertext IS NULL AND token_index IS NULL)
        OR
        (token IS NULL AND token_ciphertext IS NOT NULL AND token_index IS NOT NULL)
    );

CREATE UNIQUE INDEX devices_active_token_index
    ON devices (token_index) WHERE removed_at IS NULL AND token_index IS NOT NULL;

-- The old index remains during migration to preserve uniqueness among legacy
-- rows. It becomes inert once the explicit backfill has completed.
