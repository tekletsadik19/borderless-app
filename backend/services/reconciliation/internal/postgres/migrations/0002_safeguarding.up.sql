-- Safeguarding evidence: the bank's end-of-day statements exactly as
-- received, the closing balances read from them, and every daily check.
-- All write-once (the trigger function comes from 0001).

CREATE TABLE safeguarding_statements (
    id           uuid        PRIMARY KEY,
    -- Arrival order, so a corrected statement always wins over the one it replaces.
    seq          bigint      GENERATED ALWAYS AS IDENTITY UNIQUE,
    sha256       text        NOT NULL UNIQUE,
    content_type text        NOT NULL,
    raw          bytea       NOT NULL,
    received_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE safeguarding_balances (
    statement_id  uuid   NOT NULL REFERENCES safeguarding_statements (id),
    account_iban  text   NOT NULL,
    currency      text   NOT NULL,
    value_date    date   NOT NULL,
    closing_minor bigint NOT NULL,
    PRIMARY KEY (statement_id, account_iban, currency, value_date)
);
CREATE INDEX safeguarding_balances_day ON safeguarding_balances (value_date, currency);

CREATE TABLE safeguarding_checks (
    id               uuid        PRIMARY KEY,
    -- Insertion order: "latest" must not depend on timestamps that can tie.
    seq              bigint      GENERATED ALWAYS AS IDENTITY UNIQUE,
    value_date       date        NOT NULL,
    currency         text        NOT NULL,
    outcome          text        NOT NULL CHECK (outcome IN ('OK', 'SHORTFALL', 'EXCESS', 'NO_STATEMENT')),
    required_minor   bigint      NOT NULL,
    held_minor       bigint,
    statement_id     uuid        REFERENCES safeguarding_statements (id),
    checked_at       timestamptz NOT NULL
);
CREATE INDEX safeguarding_checks_latest ON safeguarding_checks (value_date, currency, seq DESC);

CREATE TRIGGER safeguarding_statements_write_once BEFORE UPDATE OR DELETE ON safeguarding_statements FOR EACH ROW EXECUTE FUNCTION reject_recon_mutation();
CREATE TRIGGER safeguarding_balances_write_once BEFORE UPDATE OR DELETE ON safeguarding_balances FOR EACH ROW EXECUTE FUNCTION reject_recon_mutation();
CREATE TRIGGER safeguarding_checks_write_once BEFORE UPDATE OR DELETE ON safeguarding_checks FOR EACH ROW EXECUTE FUNCTION reject_recon_mutation();
