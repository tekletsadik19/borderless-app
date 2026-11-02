-- One Savings balance per user per currency. user_id is the external
-- identity (text), not the ledger's derived owner UUID.
CREATE TABLE savings_accounts (
    id UUID PRIMARY KEY,
    user_id TEXT NOT NULL,
    currency TEXT NOT NULL,
    balance_minor_units BIGINT NOT NULL DEFAULT 0 CHECK (balance_minor_units >= 0),
    yield_enabled BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, currency)
);

-- Every deposit and withdrawal. The (account, idempotency key) pair is
-- unique so a retried request finds its original row instead of moving
-- money twice. A withdrawal's amount is reserved from the balance when
-- the row is created and released if it fails.
CREATE TABLE savings_moves (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES savings_accounts (id),
    idempotency_key TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('deposit', 'withdraw')),
    amount_minor_units BIGINT NOT NULL CHECK (amount_minor_units > 0),
    currency TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'settled', 'failed')),
    failure_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (account_id, idempotency_key)
);

-- Lets a reconciler find moves that crashed mid-flight.
CREATE INDEX idx_savings_moves_pending ON savings_moves (created_at) WHERE status = 'pending';

-- One credit per account per day: the database-level guarantee that
-- yield is never credited twice for the same day.
CREATE TABLE yield_credits (
    id UUID PRIMARY KEY,
    account_id UUID NOT NULL REFERENCES savings_accounts (id),
    credit_date DATE NOT NULL,
    amount_minor_units BIGINT NOT NULL CHECK (amount_minor_units > 0),
    annual_basis_points INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (account_id, credit_date)
);
