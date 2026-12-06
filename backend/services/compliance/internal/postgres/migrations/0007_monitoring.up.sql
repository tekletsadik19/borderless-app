-- Transaction monitoring, issue #70. Three append-only tables: what the
-- rules look at (one row per transfer), the cases a hit opens (one per
-- transfer, with the rules that fired and their evidence), and everything
-- that happens to a case afterwards. A case's status is its latest event.
CREATE TABLE monitoring_events (
    transfer_id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    amount_minor_units BIGINT NOT NULL CHECK (amount_minor_units > 0),
    currency TEXT NOT NULL,
    payee TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX monitoring_events_user ON monitoring_events (user_id, created_at);
CREATE INDEX monitoring_events_payee ON monitoring_events (payee, created_at) WHERE payee <> '';

CREATE TABLE aml_cases (
    id UUID PRIMARY KEY,
    transfer_id TEXT NOT NULL UNIQUE,
    user_id TEXT NOT NULL,
    score INT NOT NULL,
    hits JSONB NOT NULL,
    opened_at TIMESTAMPTZ NOT NULL,
    due_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX aml_cases_user ON aml_cases (user_id, opened_at);

CREATE TABLE aml_case_events (
    id BIGSERIAL PRIMARY KEY,
    case_id UUID NOT NULL REFERENCES aml_cases (id),
    kind TEXT NOT NULL CHECK (kind IN ('OPENED', 'ASSIGNED', 'NOTE', 'CLOSED')),
    actor TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    disposition TEXT NOT NULL DEFAULT '' CHECK (disposition IN ('', 'FALSE_POSITIVE', 'ESCALATED', 'REPORT_FILED', 'CUSTOMER_EXITED')),
    created_at TIMESTAMPTZ NOT NULL,
    CHECK ((kind = 'CLOSED') = (disposition <> ''))
);
-- A case closes once.
CREATE UNIQUE INDEX aml_case_events_closed_once ON aml_case_events (case_id) WHERE kind = 'CLOSED';

CREATE TRIGGER monitoring_events_no_update_delete BEFORE UPDATE OR DELETE ON monitoring_events
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER monitoring_events_no_truncate BEFORE TRUNCATE ON monitoring_events
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER aml_cases_no_update_delete BEFORE UPDATE OR DELETE ON aml_cases
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER aml_cases_no_truncate BEFORE TRUNCATE ON aml_cases
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER aml_case_events_no_update_delete BEFORE UPDATE OR DELETE ON aml_case_events
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER aml_case_events_no_truncate BEFORE TRUNCATE ON aml_case_events
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
