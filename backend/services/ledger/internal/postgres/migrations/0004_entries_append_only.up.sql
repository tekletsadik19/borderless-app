-- 0001 says ledger_entries is "never updated or deleted after insert",
-- but until now that was only a convention. Make Postgres refuse it,
-- whoever asks: a bug, a hand-run query, or a compromised service
-- credential. A correction is a new offsetting entry.
--
-- Triggers fire for the table owner and superusers too, which role
-- grants alone would not cover.
CREATE FUNCTION reject_ledger_entries_mutation() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'ledger_entries is append-only: % is not allowed', TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER ledger_entries_no_update_delete
    BEFORE UPDATE OR DELETE ON ledger_entries
    FOR EACH ROW
    EXECUTE FUNCTION reject_ledger_entries_mutation();

CREATE TRIGGER ledger_entries_no_truncate
    BEFORE TRUNCATE ON ledger_entries
    FOR EACH STATEMENT
    EXECUTE FUNCTION reject_ledger_entries_mutation();
