-- wallet_entries is the history the app shows and the record that makes
-- a retried move recognisable. Nothing ever needs to rewrite it, so
-- Postgres refuses to: rows are inserted and read, never changed.
CREATE FUNCTION reject_wallet_entries_mutation() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'wallet_entries is append-only: % is not allowed', TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER wallet_entries_no_update_delete
    BEFORE UPDATE OR DELETE ON wallet_entries
    FOR EACH ROW
    EXECUTE FUNCTION reject_wallet_entries_mutation();

CREATE TRIGGER wallet_entries_no_truncate
    BEFORE TRUNCATE ON wallet_entries
    FOR EACH STATEMENT
    EXECUTE FUNCTION reject_wallet_entries_mutation();
