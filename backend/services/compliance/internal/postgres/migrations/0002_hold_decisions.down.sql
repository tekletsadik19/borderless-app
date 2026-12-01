DROP TRIGGER IF EXISTS hold_decisions_no_truncate ON hold_decisions;
DROP TRIGGER IF EXISTS hold_decisions_no_update_delete ON hold_decisions;
DROP TRIGGER IF EXISTS holds_no_truncate ON holds;
DROP TRIGGER IF EXISTS holds_no_update_delete ON holds;
DROP TRIGGER IF EXISTS transfer_checks_no_truncate ON transfer_checks;
DROP TRIGGER IF EXISTS transfer_checks_no_update_delete ON transfer_checks;
DROP FUNCTION IF EXISTS reject_compliance_mutation();

ALTER TABLE holds
    ADD COLUMN outcome TEXT NOT NULL DEFAULT 'HELD' CHECK (outcome IN ('HELD', 'APPROVED')),
    ADD COLUMN cleared_at TIMESTAMPTZ,
    ADD COLUMN cleared_by TEXT NOT NULL DEFAULT '';
ALTER TABLE holds ALTER COLUMN outcome DROP DEFAULT;

UPDATE holds h SET outcome = d.outcome, cleared_at = d.decided_at, cleared_by = d.decided_by
    FROM hold_decisions d WHERE d.hold_id = h.id;

DROP TABLE hold_decisions;
