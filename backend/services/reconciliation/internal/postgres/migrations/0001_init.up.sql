-- Reconciliation evidence. Every table is write-once: a run's statement,
-- items and the people who resolved its breaks are the audit trail, so
-- nothing here is ever updated or deleted. A rerun is a new run; the
-- latest run for (partner, value date) is the current answer.

CREATE TABLE recon_runs (
    id               uuid        PRIMARY KEY,
    partner_id       text        NOT NULL,
    value_date       date        NOT NULL,
    started_at       timestamptz NOT NULL,
    matched          int         NOT NULL,
    pending          int         NOT NULL,
    breaks           int         NOT NULL,
    match_rate       double precision NOT NULL,
    simulated        boolean     NOT NULL,
    statement_sha256 text        NOT NULL
);
CREATE INDEX recon_runs_latest ON recon_runs (partner_id, value_date, started_at DESC);

-- The partner's statement exactly as received.
CREATE TABLE recon_statements (
    run_id       uuid  PRIMARY KEY REFERENCES recon_runs (id),
    content_type text  NOT NULL,
    raw          bytea NOT NULL,
    sha256       text  NOT NULL
);

CREATE TABLE recon_items (
    id                   uuid   PRIMARY KEY,
    run_id               uuid   NOT NULL REFERENCES recon_runs (id),
    transfer_id          text   NOT NULL,
    status               text   NOT NULL CHECK (status IN ('MATCHED', 'PENDING', 'BREAK')),
    break_reason         text   NOT NULL DEFAULT '',
    matched_by           text   NOT NULL DEFAULT '',
    statement_minor      bigint,
    statement_currency   text,
    instructed_minor     bigint,
    instructed_currency  text,
    booked_minor         bigint,
    booked_currency      text,
    detail               text   NOT NULL DEFAULT ''
);
CREATE INDEX recon_items_breaks ON recon_items (run_id) WHERE status = 'BREAK';

CREATE TABLE recon_resolutions (
    id          uuid        PRIMARY KEY,
    item_id     uuid        NOT NULL REFERENCES recon_items (id),
    actor       text        NOT NULL,
    note        text        NOT NULL,
    resolved_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX recon_resolutions_item ON recon_resolutions (item_id);

CREATE FUNCTION reject_recon_mutation() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION '% is write-once: % is not allowed', TG_TABLE_NAME, TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER recon_runs_write_once BEFORE UPDATE OR DELETE ON recon_runs FOR EACH ROW EXECUTE FUNCTION reject_recon_mutation();
CREATE TRIGGER recon_statements_write_once BEFORE UPDATE OR DELETE ON recon_statements FOR EACH ROW EXECUTE FUNCTION reject_recon_mutation();
CREATE TRIGGER recon_items_write_once BEFORE UPDATE OR DELETE ON recon_items FOR EACH ROW EXECUTE FUNCTION reject_recon_mutation();
CREATE TRIGGER recon_resolutions_write_once BEFORE UPDATE OR DELETE ON recon_resolutions FOR EACH ROW EXECUTE FUNCTION reject_recon_mutation();
