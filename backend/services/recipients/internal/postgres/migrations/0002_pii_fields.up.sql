-- New recipient rows keep personal fields only in piivault ciphertext. The
-- old columns remain nullable so a controlled backfill can migrate existing
-- rows without an unsafe destructive rewrite.
CREATE TABLE pii_subject_keys (
    subject_id text PRIMARY KEY,
    wrapped_dek bytea,
    kek_name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    shredded_at timestamptz,
    shred_reason text,
    CHECK ((wrapped_dek IS NULL) = (shredded_at IS NOT NULL))
);

CREATE FUNCTION pii_subject_keys_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR OLD.shredded_at IS NOT NULL OR NEW.wrapped_dek IS NOT NULL
       OR NEW.shredded_at IS NULL
       OR (NEW.subject_id, NEW.kek_name, NEW.created_at) IS DISTINCT FROM
          (OLD.subject_id, OLD.kek_name, OLD.created_at) THEN
        RAISE EXCEPTION 'pii_subject_keys: only one-way shredding is allowed';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER pii_subject_keys_guard BEFORE UPDATE OR DELETE ON pii_subject_keys
    FOR EACH ROW EXECUTE FUNCTION pii_subject_keys_guard();

ALTER TABLE recipients
    ALTER COLUMN account_reference DROP NOT NULL,
    ALTER COLUMN bank_code DROP NOT NULL,
    ALTER COLUMN display_name DROP NOT NULL,
    ALTER COLUMN resolved_name DROP NOT NULL;

ALTER TABLE recipients
    ADD COLUMN account_reference_ciphertext bytea,
    ADD COLUMN bank_code_ciphertext bytea,
    ADD COLUMN display_name_ciphertext bytea,
    ADD COLUMN resolved_name_ciphertext bytea,
    ADD COLUMN account_index text,
    ADD COLUMN bank_index text;

DROP INDEX recipients_active_account;
CREATE UNIQUE INDEX recipients_active_account_secure
    ON recipients (user_id, rail, account_index, bank_index)
    WHERE removed_at IS NULL AND account_index IS NOT NULL;

CREATE FUNCTION recipients_guard_v2() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'UPDATE' THEN
        RAISE EXCEPTION 'recipients rows are never deleted; set removed_at';
    END IF;
    IF OLD.removed_at IS NOT NULL THEN
        RAISE EXCEPTION 'a removed recipient cannot be changed';
    END IF;
    IF (NEW.id, NEW.user_id, NEW.rail, NEW.account_reference,
        NEW.bank_code, NEW.resolved_name, NEW.created_at,
        NEW.account_reference_ciphertext, NEW.bank_code_ciphertext,
        NEW.resolved_name_ciphertext, NEW.account_index, NEW.bank_index)
       IS DISTINCT FROM
       (OLD.id, OLD.user_id, OLD.rail, OLD.account_reference,
        OLD.bank_code, OLD.resolved_name, OLD.created_at,
        OLD.account_reference_ciphertext, OLD.bank_code_ciphertext,
        OLD.resolved_name_ciphertext, OLD.account_index, OLD.bank_index)
       AND NEW.removed_at IS NOT DISTINCT FROM OLD.removed_at THEN
        RAISE EXCEPTION 'only display name and removed_at may change';
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER recipients_guard ON recipients;
CREATE TRIGGER recipients_guard_v2 BEFORE UPDATE OR DELETE ON recipients
    FOR EACH ROW EXECUTE FUNCTION recipients_guard_v2();
