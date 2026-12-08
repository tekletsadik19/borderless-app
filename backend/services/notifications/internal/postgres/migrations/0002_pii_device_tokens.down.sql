DROP INDEX IF EXISTS devices_active_token_index;
ALTER TABLE devices DROP CONSTRAINT IF EXISTS device_token_storage_check;
ALTER TABLE devices DROP COLUMN IF EXISTS token_ciphertext, DROP COLUMN IF EXISTS token_index;
ALTER TABLE devices ALTER COLUMN token SET NOT NULL;
