-- Clearing a hold used to overwrite the hold row (outcome, cleared_at,
-- cleared_by), so the audit trail of a compliance decision lived in
-- columns anyone could rewrite. A hold is now two immutable facts: the
-- hold itself, and at most one decision that released it. A hold with
-- no decision row is still HELD.
--
-- hold_id as the primary key is what makes clearing atomic: the first
-- decision wins, a second insert conflicts.
CREATE TABLE hold_decisions (
    hold_id UUID PRIMARY KEY REFERENCES holds (id),
    outcome TEXT NOT NULL CHECK (outcome = 'APPROVED'),
    decided_by TEXT NOT NULL,
    decided_at TIMESTAMPTZ NOT NULL
);

INSERT INTO hold_decisions (hold_id, outcome, decided_by, decided_at)
    SELECT id, 'APPROVED', cleared_by, COALESCE(cleared_at, created_at)
    FROM holds WHERE outcome = 'APPROVED';

ALTER TABLE holds
    DROP COLUMN outcome,
    DROP COLUMN cleared_at,
    DROP COLUMN cleared_by;

-- Every table in this service is now an audit record: inserted and
-- read, never changed. Postgres enforces it for every role, superusers
-- included.
CREATE FUNCTION reject_compliance_mutation() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION '% is append-only: % is not allowed', TG_TABLE_NAME, TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER transfer_checks_no_update_delete BEFORE UPDATE OR DELETE ON transfer_checks
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER transfer_checks_no_truncate BEFORE TRUNCATE ON transfer_checks
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();

CREATE TRIGGER holds_no_update_delete BEFORE UPDATE OR DELETE ON holds
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER holds_no_truncate BEFORE TRUNCATE ON holds
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();

CREATE TRIGGER hold_decisions_no_update_delete BEFORE UPDATE OR DELETE ON hold_decisions
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER hold_decisions_no_truncate BEFORE TRUNCATE ON hold_decisions
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
