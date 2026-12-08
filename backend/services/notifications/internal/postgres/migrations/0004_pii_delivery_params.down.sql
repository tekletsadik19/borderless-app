ALTER TABLE deliveries DROP CONSTRAINT IF EXISTS delivery_params_storage_check;
ALTER TABLE deliveries DROP COLUMN IF EXISTS params_ciphertext;
ALTER TABLE deliveries ALTER COLUMN params SET NOT NULL;
