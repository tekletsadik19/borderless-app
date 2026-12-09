-- A report is immutable evidence. Narrative is encrypted by the compliance
-- piivault in the application; the database stores only opaque ciphertext.
CREATE TABLE str_reports (
    id                  UUID PRIMARY KEY,
    case_id             UUID NOT NULL UNIQUE REFERENCES aml_cases (id),
    user_id             TEXT NOT NULL,
    idempotency_key     TEXT NOT NULL UNIQUE,
    narrative_ciphertext BYTEA NOT NULL,
    filed_by            TEXT NOT NULL,
    filed_at            TIMESTAMPTZ NOT NULL
);

CREATE TRIGGER str_reports_no_update_delete BEFORE UPDATE OR DELETE ON str_reports
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER str_reports_no_truncate BEFORE TRUNCATE ON str_reports
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
