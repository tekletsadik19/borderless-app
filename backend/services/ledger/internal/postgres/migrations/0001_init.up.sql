-- One account per (owner, currency, purpose): a user's EUR wallet, a
-- partner's ETB settlement account, the platform's fee-revenue
-- account, etc. See docs/architecture/ARCHITECTURE.md "Ledger".
CREATE TABLE accounts (
    id UUID PRIMARY KEY,
    owner_type TEXT NOT NULL CHECK (owner_type IN ('user', 'partner', 'internal')),
    owner_id UUID,
    currency TEXT NOT NULL,
    account_type TEXT NOT NULL CHECK (account_type IN ('wallet', 'settlement', 'revenue', 'suspense')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One row per debit or credit leg of a transaction_id. Never updated
-- or deleted after insert — corrections are new offsetting entries.
-- amount_minor_units is always a positive magnitude; direction carries
-- the sign, so there is exactly one way to represent a given entry,
-- not two (a signed amount and a direction saying the same thing
-- twice would let the two disagree).
CREATE TABLE ledger_entries (
    id UUID PRIMARY KEY,
    transaction_id UUID NOT NULL,
    account_id UUID NOT NULL REFERENCES accounts (id),
    amount_minor_units BIGINT NOT NULL CHECK (amount_minor_units > 0),
    currency TEXT NOT NULL,
    direction TEXT NOT NULL CHECK (direction IN ('debit', 'credit')),
    idempotency_key TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    -- Posting the same idempotency key against the same account twice
    -- is a no-op (ON CONFLICT DO NOTHING at the application layer),
    -- not a duplicate entry.
    UNIQUE (idempotency_key, account_id)
);

CREATE INDEX idx_ledger_entries_transaction_id ON ledger_entries (transaction_id);
CREATE INDEX idx_ledger_entries_account_id ON ledger_entries (account_id);

-- Defense in depth: even if application code has a bug, Postgres
-- itself refuses to let a transaction_id's entries leave a non-zero
-- net balance in any currency. Deferred to end-of-transaction so a
-- multi-entry transaction can be inserted row by row before the
-- balance is checked as a whole.
CREATE OR REPLACE FUNCTION check_ledger_transaction_balanced() RETURNS TRIGGER AS $$
DECLARE
    imbalance RECORD;
BEGIN
    FOR imbalance IN
        SELECT
            transaction_id,
            currency,
            SUM(CASE WHEN direction = 'debit' THEN amount_minor_units ELSE -amount_minor_units END) AS net
        FROM ledger_entries
        WHERE transaction_id = NEW.transaction_id
        GROUP BY transaction_id, currency
        HAVING SUM(CASE WHEN direction = 'debit' THEN amount_minor_units ELSE -amount_minor_units END) != 0
    LOOP
        RAISE EXCEPTION 'ledger transaction % is not balanced for currency %: net %',
            imbalance.transaction_id, imbalance.currency, imbalance.net;
    END LOOP;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE CONSTRAINT TRIGGER ledger_entries_balanced
    AFTER INSERT ON ledger_entries
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW
    EXECUTE FUNCTION check_ledger_transaction_balanced();
