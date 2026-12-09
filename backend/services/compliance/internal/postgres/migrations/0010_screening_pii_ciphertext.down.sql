-- Ciphertext cannot be safely converted back to plaintext during rollback,
-- especially after a KMS key rotation. Restore by rolling forward instead.
DO $$
BEGIN
    RAISE EXCEPTION '0010_screening_pii_ciphertext is irreversible; restore the database snapshot or roll forward';
END;
$$;
