-- Admin-settable EUR->ETB rate. One row (currency_pair primary key)
-- updated in place — this is the "manually-updated rate" starting
-- point named in the architecture doc; a real market-data feed
-- integration replaces UpdateRate's caller later without changing
-- this schema.
CREATE TABLE rates (
    currency_pair TEXT PRIMARY KEY,
    rate DOUBLE PRECISION NOT NULL CHECK (rate > 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Seed a starting EUR/ETB rate so the service is usable immediately
-- after a fresh migration, without requiring a manual UpdateRate call
-- first. Approximate mid-2026 official rate per the investor
-- briefing's market section — update via UpdateRate as needed.
INSERT INTO rates (currency_pair, rate) VALUES ('EUR/ETB', 165.0);

-- A quote is immutable once inserted except for the locked/expires_at
-- transition LockRate performs — see internal/quotes.Store.Lock's doc
-- comment for why that update must be a single conditional statement.
CREATE TABLE quotes (
    id UUID PRIMARY KEY,
    send_amount_minor_units BIGINT NOT NULL CHECK (send_amount_minor_units > 0),
    send_currency TEXT NOT NULL,
    fee_minor_units BIGINT NOT NULL,
    fee_currency TEXT NOT NULL,
    exchange_rate DOUBLE PRECISION NOT NULL,
    receive_amount_minor_units BIGINT NOT NULL,
    receive_currency TEXT NOT NULL,
    locked BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_quotes_expires_at ON quotes (expires_at);
