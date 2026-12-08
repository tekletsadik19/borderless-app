DROP INDEX IF EXISTS users_identifier_index_unique;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_identifier_storage_check;
ALTER TABLE users DROP COLUMN IF EXISTS identifier_ciphertext;
ALTER TABLE users DROP COLUMN IF EXISTS identifier_index;
ALTER TABLE users ADD CONSTRAINT users_identifier_key UNIQUE (identifier);
ALTER TABLE users ALTER COLUMN identifier SET NOT NULL;
DROP TABLE IF EXISTS pii_subject_keys;
DROP FUNCTION IF EXISTS pii_subject_keys_guard();
