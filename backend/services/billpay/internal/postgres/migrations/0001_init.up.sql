-- One row per bill payment. stage only moves forward (PENDING -> HELD ->
-- BILLED -> PAID, or -> FAILED), and each step is idempotent, so a crash at
-- any point is finished by the sweeper without taking money twice.
CREATE TABLE bill_payments (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         text        NOT NULL,
    idempotency_key text        NOT NULL,
    biller_id       text        NOT NULL,
    reference       text        NOT NULL,
    confirmed_name  text        NOT NULL,
    amount_etb      bigint      NOT NULL CHECK (amount_etb > 0),
    pay_eur         bigint      NOT NULL CHECK (pay_eur > 0),
    fee_eur         bigint      NOT NULL CHECK (fee_eur >= 0),
    rate            double precision NOT NULL,
    stage           text        NOT NULL CHECK (stage IN ('PENDING','HELD','BILLED','PAID','FAILED')),
    failure_reason  text        NOT NULL DEFAULT '',
    biller_txn      text        NOT NULL DEFAULT '',
    voucher_code    text        NOT NULL DEFAULT '',
    claimed_until   timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, idempotency_key)
);
CREATE INDEX bill_payments_open ON bill_payments (created_at) WHERE stage IN ('PENDING','HELD','BILLED');
CREATE INDEX bill_payments_user ON bill_payments (user_id, created_at DESC);
