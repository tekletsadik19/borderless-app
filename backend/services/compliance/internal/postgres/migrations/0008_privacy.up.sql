-- Erasure requests, issue #74. A request is recorded when a person asks to
-- be erased or closes their account; their key is destroyed only once
-- retain_until (last activity + the AML retention period) has passed. The
-- request and its completion are two facts, never updates.
CREATE TABLE erasure_requests (
    user_id TEXT PRIMARY KEY,
    reason TEXT NOT NULL,
    requested_at TIMESTAMPTZ NOT NULL,
    retain_until TIMESTAMPTZ NOT NULL
);
CREATE INDEX erasure_requests_due ON erasure_requests (retain_until);

CREATE TABLE erasure_completions (
    user_id TEXT PRIMARY KEY REFERENCES erasure_requests (user_id),
    shredded_at TIMESTAMPTZ NOT NULL
);

CREATE TRIGGER erasure_requests_no_update_delete BEFORE UPDATE OR DELETE ON erasure_requests
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER erasure_requests_no_truncate BEFORE TRUNCATE ON erasure_requests
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER erasure_completions_no_update_delete BEFORE UPDATE OR DELETE ON erasure_completions
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER erasure_completions_no_truncate BEFORE TRUNCATE ON erasure_completions
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
