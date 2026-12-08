ALTER TABLE otp_requests
    ALTER COLUMN identifier DROP NOT NULL,
    ADD COLUMN identifier_ciphertext bytea,
    ADD COLUMN identifier_index text;
CREATE INDEX otp_requests_identifier_index_created_idx
    ON otp_requests (identifier_index, created_at DESC)
    WHERE identifier_index IS NOT NULL;

ALTER TABLE pre_auth_tokens
    ALTER COLUMN identifier DROP NOT NULL,
    ADD COLUMN identifier_ciphertext bytea,
    ADD COLUMN identifier_index text;

ALTER TABLE otp_requests
    ADD CONSTRAINT otp_identifier_storage_check CHECK (
        (identifier IS NOT NULL AND identifier_ciphertext IS NULL AND identifier_index IS NULL)
        OR
        (identifier IS NULL AND identifier_ciphertext IS NOT NULL AND identifier_index IS NOT NULL)
    );
ALTER TABLE pre_auth_tokens
    ADD CONSTRAINT pre_auth_identifier_storage_check CHECK (
        (identifier IS NOT NULL AND identifier_ciphertext IS NULL AND identifier_index IS NULL)
        OR
        (identifier IS NULL AND identifier_ciphertext IS NOT NULL AND identifier_index IS NOT NULL)
    );
