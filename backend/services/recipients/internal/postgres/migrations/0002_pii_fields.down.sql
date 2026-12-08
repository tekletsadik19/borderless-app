DROP TRIGGER IF EXISTS recipients_guard_v2 ON recipients;
DROP FUNCTION IF EXISTS recipients_guard_v2();
DROP INDEX IF EXISTS recipients_active_account_secure;
CREATE UNIQUE INDEX recipients_active_account
    ON recipients (user_id, rail, account_reference, bank_code)
    WHERE removed_at IS NULL;
ALTER TABLE recipients
    DROP COLUMN IF EXISTS account_reference_ciphertext,
    DROP COLUMN IF EXISTS bank_code_ciphertext,
    DROP COLUMN IF EXISTS display_name_ciphertext,
    DROP COLUMN IF EXISTS resolved_name_ciphertext,
    DROP COLUMN IF EXISTS account_index,
    DROP COLUMN IF EXISTS bank_index;
ALTER TABLE recipients
    ALTER COLUMN account_reference SET NOT NULL,
    ALTER COLUMN bank_code SET NOT NULL,
    ALTER COLUMN display_name SET NOT NULL,
    ALTER COLUMN resolved_name SET NOT NULL;
DROP TABLE IF EXISTS pii_subject_keys;
DROP FUNCTION IF EXISTS pii_subject_keys_guard();
