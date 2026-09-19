-- Which mode a (capability, partner) pair runs in. Absence of a row
-- means SIMULATED (the safe default) — a partner is only ever live
-- because someone explicitly inserted a row saying so, never by
-- omission. See docs/architecture/ARCHITECTURE.md "Adapter/simulator
-- pattern".
CREATE TABLE adapter_registry (
    capability TEXT NOT NULL,
    partner_id TEXT NOT NULL,
    mode TEXT NOT NULL DEFAULT 'SIMULATED' CHECK (mode IN ('SIMULATED', 'LIVE_SANDBOX', 'LIVE_PROD')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (capability, partner_id)
);

-- Scenario overrides let the ops control panel (see GitHub issue #10)
-- force a named failure/latency scenario for a specific partner, or a
-- specific account, for a bounded time — read by the simulated
-- adapters, not by the registry's mode resolution (a scenario applies
-- regardless of mode; forcing "telebirr down" should also work
-- against a sandbox, not just the simulator).
CREATE TABLE scenario_overrides (
    id UUID PRIMARY KEY,
    capability TEXT NOT NULL,
    partner_id TEXT NOT NULL,
    -- '*' applies to every account/recipient for this
    -- (capability, partner_id); otherwise a specific recipient_ref or
    -- test account identifier.
    target_ref TEXT NOT NULL DEFAULT '*',
    scenario TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_scenario_overrides_lookup
    ON scenario_overrides (capability, partner_id, target_ref, expires_at);

-- One row per pay-in attempt, real or simulated — the durable record
-- GetPayInStatus reads back, and (once InitiatePayIn is only ever
-- called with a fresh idempotency_key per attempt) the uniqueness
-- constraint that makes a retried InitiatePayIn call idempotent.
CREATE TABLE pay_in_transactions (
    id UUID PRIMARY KEY,
    idempotency_key TEXT NOT NULL,
    partner_id TEXT NOT NULL,
    transfer_id TEXT NOT NULL,
    amount_minor_units BIGINT NOT NULL CHECK (amount_minor_units > 0),
    currency TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('PENDING', 'SETTLED', 'FAILED')),
    simulated BOOLEAN NOT NULL,
    failure_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (idempotency_key, partner_id)
);

-- One row per payout attempt, mirroring pay_in_transactions.
CREATE TABLE payout_transactions (
    id UUID PRIMARY KEY,
    idempotency_key TEXT NOT NULL,
    partner_id TEXT NOT NULL,
    transfer_id TEXT NOT NULL,
    recipient_ref TEXT NOT NULL,
    amount_minor_units BIGINT NOT NULL CHECK (amount_minor_units > 0),
    currency TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('PENDING', 'PAID', 'FAILED')),
    simulated BOOLEAN NOT NULL,
    failure_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (idempotency_key, partner_id)
);
