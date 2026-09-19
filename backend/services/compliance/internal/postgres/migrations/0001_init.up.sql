-- Every CheckTransfer call, approved or held — the source of truth
-- for velocity checks (RecentStats sums over this table), and a full
-- audit trail of every compliance decision.
CREATE TABLE transfer_checks (
    id UUID PRIMARY KEY,
    transfer_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    amount_minor_units BIGINT NOT NULL CHECK (amount_minor_units > 0),
    currency TEXT NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('APPROVED', 'HELD')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_transfer_checks_user_created ON transfer_checks (user_id, created_at);

-- One row per held transfer, from creation through clearing.
CREATE TABLE holds (
    id UUID PRIMARY KEY,
    transfer_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('HELD', 'APPROVED')),
    reason TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    estimated_clear_by TIMESTAMPTZ NOT NULL,
    cleared_at TIMESTAMPTZ,
    cleared_by TEXT NOT NULL DEFAULT ''
);
