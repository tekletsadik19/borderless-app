-- A sender's saved recipients. Rows are never deleted: removing a
-- recipient stamps removed_at, so transfer history and audits can still
-- say who an old transfer went to. Only display_name (rename) and
-- removed_at (remove, once) may change; the account and the confirmed
-- name are fixed — a different account is a new recipient.
CREATE TABLE recipients (
    id                 uuid        PRIMARY KEY,
    user_id            text        NOT NULL,
    rail               text        NOT NULL,
    account_reference  text        NOT NULL,
    bank_code          text        NOT NULL DEFAULT '',
    display_name       text        NOT NULL,
    resolved_name      text        NOT NULL,
    created_at         timestamptz NOT NULL,
    removed_at         timestamptz
);

-- One active entry per account per sender; a removed one can be re-added.
CREATE UNIQUE INDEX recipients_active_account
    ON recipients (user_id, rail, account_reference, bank_code)
    WHERE removed_at IS NULL;

CREATE INDEX recipients_by_user ON recipients (user_id, created_at) WHERE removed_at IS NULL;

CREATE FUNCTION recipients_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'UPDATE' THEN
        RAISE EXCEPTION 'recipients rows are never deleted; set removed_at';
    END IF;
    IF OLD.removed_at IS NOT NULL THEN
        RAISE EXCEPTION 'a removed recipient cannot be changed';
    END IF;
    IF (NEW.id, NEW.user_id, NEW.rail, NEW.account_reference, NEW.bank_code, NEW.resolved_name, NEW.created_at)
       IS DISTINCT FROM
       (OLD.id, OLD.user_id, OLD.rail, OLD.account_reference, OLD.bank_code, OLD.resolved_name, OLD.created_at) THEN
        RAISE EXCEPTION 'only display_name and removed_at may change';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER recipients_guard BEFORE UPDATE OR DELETE ON recipients
    FOR EACH ROW EXECUTE FUNCTION recipients_guard();

CREATE TRIGGER recipients_no_truncate BEFORE TRUNCATE ON recipients
    FOR EACH STATEMENT EXECUTE FUNCTION recipients_guard();
