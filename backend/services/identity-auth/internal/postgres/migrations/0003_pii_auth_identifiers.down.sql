ALTER TABLE otp_requests DROP CONSTRAINT IF EXISTS otp_identifier_storage_check;
ALTER TABLE pre_auth_tokens DROP CONSTRAINT IF EXISTS pre_auth_identifier_storage_check;
DROP INDEX IF EXISTS otp_requests_identifier_index_created_idx;
ALTER TABLE otp_requests DROP COLUMN IF EXISTS identifier_ciphertext;
ALTER TABLE otp_requests DROP COLUMN IF EXISTS identifier_index;
ALTER TABLE pre_auth_tokens DROP COLUMN IF EXISTS identifier_ciphertext;
ALTER TABLE pre_auth_tokens DROP COLUMN IF EXISTS identifier_index;
ALTER TABLE otp_requests ALTER COLUMN identifier SET NOT NULL;
ALTER TABLE pre_auth_tokens ALTER COLUMN identifier SET NOT NULL;
