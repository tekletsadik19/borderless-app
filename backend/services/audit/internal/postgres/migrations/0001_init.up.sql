-- The audit log: one hash chain of write-once records (see
-- internal/audit). seq is the record's position, assigned by the service
-- under an advisory lock as the previous head's seq + 1, so the chain is
-- linear and gapless; a missing seq means a deleted record.
--
-- details carries references only (IDs, statuses, counts), never personal
-- data; the service refuses keys that name it.

CREATE TABLE audit_records (
    seq          bigint      PRIMARY KEY CHECK (seq > 0),
    id           uuid        NOT NULL UNIQUE,
    occurred_at  timestamptz NOT NULL,
    recorded_at  timestamptz NOT NULL,
    actor_type   text        NOT NULL CHECK (actor_type IN ('user', 'staff', 'system', 'service')),
    actor_id     text        NOT NULL,
    action       text        NOT NULL,
    target_type  text        NOT NULL,
    target_id    text        NOT NULL,
    reason       text        NOT NULL DEFAULT '',
    request_id   text        NOT NULL DEFAULT '',
    trace_id     text        NOT NULL DEFAULT '',
    simulated    boolean     NOT NULL,
    outcome      text        NOT NULL CHECK (outcome IN ('succeeded', 'failed', 'denied')),
    details      jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(details) = 'object'),
    -- Two records can never claim the same predecessor (no fork), and
    -- hashes are 32-byte SHA-256 digests.
    prev_hash    bytea       NOT NULL UNIQUE CHECK (octet_length(prev_hash) = 32),
    hash         bytea       NOT NULL UNIQUE CHECK (octet_length(hash) = 32)
);

-- Back-office lookups, newest first.
CREATE INDEX audit_records_actor ON audit_records (actor_type, actor_id, seq DESC);
CREATE INDEX audit_records_target ON audit_records (target_type, target_id, seq DESC);
CREATE INDEX audit_records_action ON audit_records (action, seq DESC);
CREATE INDEX audit_records_occurred_at ON audit_records (occurred_at);

-- Write-once, whoever asks: a bug, a hand-run query or a stolen
-- credential. Triggers fire for the table owner and superusers too, which
-- role grants alone would not cover. Anything changed while they are
-- bypassed is still caught by the chain verifier.
CREATE FUNCTION reject_audit_mutation() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'audit_records is write-once: % is not allowed', TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER audit_records_no_update_delete
    BEFORE UPDATE OR DELETE ON audit_records
    FOR EACH ROW
    EXECUTE FUNCTION reject_audit_mutation();

CREATE TRIGGER audit_records_no_truncate
    BEFORE TRUNCATE ON audit_records
    FOR EACH STATEMENT
    EXECUTE FUNCTION reject_audit_mutation();
