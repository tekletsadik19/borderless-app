-- New accounts store the identifier only as piivault ciphertext plus an
-- equality-only blind index. The legacy column remains temporarily nullable
-- so an operator can migrate existing rows under an explicit backfill job.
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

ALTER TABLE users
    ALTER COLUMN identifier DROP NOT NULL;

ALTER TABLE users
    DROP CONSTRAINT users_identifier_key,
    ADD COLUMN identifier_ciphertext bytea,
    ADD COLUMN identifier_index text;

CREATE UNIQUE INDEX users_identifier_index_unique
    ON users (identifier_index)
    WHERE identifier_index IS NOT NULL;

ALTER TABLE users
    ADD CONSTRAINT users_identifier_storage_check CHECK (
        (identifier IS NOT NULL AND identifier_ciphertext IS NULL AND identifier_index IS NULL)
        OR
        (identifier IS NULL AND identifier_ciphertext IS NOT NULL AND identifier_index IS NOT NULL)
    );
