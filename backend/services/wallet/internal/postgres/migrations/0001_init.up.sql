-- The wallet's own history: what the app shows (top-ups, conversions,
-- refunds) and the record that makes a retried move recognisable. The
-- ledger is the book of record for the money itself; a row here is
-- written after its ledger posting, so a crash in between is repaired by
-- the caller's retry (the posting is idempotent, this insert is too).
CREATE TABLE wallet_entries (
    user_id TEXT NOT NULL,
    -- The idempotency key the move was made under.
    reference TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('top_up', 'debit', 'refund', 'conversion')),
    method TEXT NOT NULL DEFAULT '',
    currency TEXT NOT NULL,
    minor_units BIGINT NOT NULL CHECK (minor_units > 0),
    counter_currency TEXT NOT NULL DEFAULT '',
    counter_minor_units BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, reference)
);

CREATE INDEX idx_wallet_entries_history ON wallet_entries (user_id, created_at DESC);
