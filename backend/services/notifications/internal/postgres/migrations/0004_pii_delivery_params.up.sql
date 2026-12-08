ALTER TABLE deliveries
    ALTER COLUMN params DROP NOT NULL,
    ADD COLUMN params_ciphertext bytea;

ALTER TABLE deliveries
    ADD CONSTRAINT delivery_params_storage_check CHECK (
        (params IS NOT NULL AND params_ciphertext IS NULL)
        OR
        (params IS NULL AND params_ciphertext IS NOT NULL)
    );
