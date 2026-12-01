-- A daily trial balance: per currency, owner type and account type, the
-- total debits and credits of every entry up to the end of `as_of` (UTC).
-- Written once per day by the invariant checker (internal/checks) and
-- never changed, so finance and regulatory reporting can rely on what a
-- past day's books said, and a later difference is itself evidence.
CREATE TABLE trial_balances (
    as_of              date        NOT NULL,
    currency           text        NOT NULL,
    owner_type         text        NOT NULL,
    account_type       text        NOT NULL,
    debits_minor_units  bigint     NOT NULL,
    credits_minor_units bigint     NOT NULL,
    entry_count        bigint      NOT NULL,
    taken_at           timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (as_of, currency, owner_type, account_type)
);

CREATE FUNCTION reject_trial_balances_mutation() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'trial_balances is write-once: % is not allowed', TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trial_balances_no_update_delete
    BEFORE UPDATE OR DELETE ON trial_balances
    FOR EACH ROW EXECUTE FUNCTION reject_trial_balances_mutation();

CREATE TRIGGER trial_balances_no_truncate
    BEFORE TRUNCATE ON trial_balances
    FOR EACH STATEMENT EXECUTE FUNCTION reject_trial_balances_mutation();

-- The stale-hold check scans user in-flight accounts by their latest entry.
CREATE INDEX idx_ledger_entries_account_created ON ledger_entries (account_id, created_at);
