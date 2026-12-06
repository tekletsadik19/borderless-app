-- Recurring transfers. One row per plan; each occurrence is recorded once in
-- occurrences (the primary key is the exactly-once guarantee).
CREATE TABLE plans (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           text        NOT NULL,
    recipient_id      text        NOT NULL,
    amount_minor      bigint      NOT NULL CHECK (amount_minor > 0),
    currency          text        NOT NULL DEFAULT 'EUR',
    frequency         text        NOT NULL CHECK (frequency IN ('WEEKLY','BIWEEKLY','MONTHLY')),
    anchor_day        int         NOT NULL CHECK (anchor_day BETWEEN 1 AND 31),
    purpose           text        NOT NULL DEFAULT '',
    status            text        NOT NULL CHECK (status IN ('ACTIVE','PAUSED','CANCELLED')),
    next_run_at       timestamptz NOT NULL,
    attempts          int         NOT NULL DEFAULT 0,
    claimed_until     timestamptz,
    consecutive_skips int         NOT NULL DEFAULT 0,
    paused_reason     text        NOT NULL DEFAULT '',
    idempotency_key   text        NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, idempotency_key)
);
CREATE INDEX plans_due ON plans (next_run_at) WHERE status = 'ACTIVE';

CREATE TABLE occurrences (
    plan_id       uuid        NOT NULL REFERENCES plans (id),
    scheduled_for timestamptz NOT NULL,
    outcome       text        NOT NULL CHECK (outcome IN ('DONE','SKIPPED')),
    transfer_id   text        NOT NULL DEFAULT '',
    reason        text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (plan_id, scheduled_for)
);

CREATE TABLE rate_alerts (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           text             NOT NULL,
    target_rate       double precision NOT NULL CHECK (target_rate > 0),
    notify_when_above boolean          NOT NULL,
    status            text             NOT NULL CHECK (status IN ('ACTIVE','FIRED','DELETED')),
    fired_at          timestamptz,
    created_at        timestamptz      NOT NULL DEFAULT now()
);
CREATE INDEX rate_alerts_active ON rate_alerts (status) WHERE status = 'ACTIVE';
CREATE INDEX rate_alerts_user ON rate_alerts (user_id);
