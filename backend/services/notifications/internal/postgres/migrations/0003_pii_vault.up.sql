CREATE TABLE pii_subject_keys (
    subject_id text PRIMARY KEY,
    wrapped_dek bytea,
    kek_name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    shredded_at timestamptz,
    shred_reason text,
    CHECK ((wrapped_dek IS NULL) = (shredded_at IS NOT NULL))
);

CREATE FUNCTION notifications_pii_subject_keys_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'pii_subject_keys rows are never deleted; shred instead';
    END IF;
    IF OLD.shredded_at IS NOT NULL
       OR NEW.wrapped_dek IS NOT NULL
       OR NEW.shredded_at IS NULL
       OR (NEW.subject_id, NEW.kek_name, NEW.created_at) IS DISTINCT FROM
          (OLD.subject_id, OLD.kek_name, OLD.created_at) THEN
        RAISE EXCEPTION 'pii_subject_keys: only one-way shredding is allowed';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER notifications_pii_subject_keys_guard
    BEFORE UPDATE OR DELETE ON pii_subject_keys
    FOR EACH ROW EXECUTE FUNCTION notifications_pii_subject_keys_guard();
