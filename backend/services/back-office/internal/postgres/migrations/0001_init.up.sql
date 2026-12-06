-- Back office: maker-checker requests, their decisions and execution
-- attempts, and customer case notes. Every table is write-once: the staff
-- side of every action is evidence, so nothing here is ever updated or
-- deleted, for any role, superusers included. A request's status is
-- derived (decision row, or expiry), never stored and overwritten.

CREATE TABLE approval_requests (
    id          uuid        PRIMARY KEY,
    kind        text        NOT NULL CHECK (kind IN ('REFUND_TRANSFER', 'RELEASE_HOLD', 'UNFREEZE_ACCOUNT', 'LEDGER_ADJUSTMENT')),
    params      jsonb       NOT NULL,
    target_type text        NOT NULL,
    target_id   text        NOT NULL,
    reason      text        NOT NULL CHECK (reason <> ''),
    maker       text        NOT NULL CHECK (maker <> ''),
    created_at  timestamptz NOT NULL,
    expires_at  timestamptz NOT NULL CHECK (expires_at > created_at)
);
CREATE INDEX approval_requests_created ON approval_requests (created_at DESC);
CREATE INDEX approval_requests_target ON approval_requests (target_type, target_id);

-- At most one decision per request: the primary key makes the first
-- decision win and any concurrent second one conflict.
CREATE TABLE approval_decisions (
    request_id uuid        PRIMARY KEY REFERENCES approval_requests (id),
    outcome    text        NOT NULL CHECK (outcome IN ('APPROVED', 'REJECTED', 'WITHDRAWN')),
    checker    text        NOT NULL CHECK (checker <> ''),
    reason     text        NOT NULL DEFAULT '',
    decided_at timestamptz NOT NULL
);

-- The four-eyes rule, enforced by the database as well as the service: a
-- maker never approves or rejects their own request, only the maker
-- withdraws, and nobody decides an expired request.
CREATE FUNCTION check_approval_decision() RETURNS TRIGGER AS $$
DECLARE
    req approval_requests%ROWTYPE;
BEGIN
    SELECT * INTO req FROM approval_requests WHERE id = NEW.request_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'approval request % does not exist', NEW.request_id;
    END IF;
    IF NEW.outcome IN ('APPROVED', 'REJECTED') AND lower(NEW.checker) = lower(req.maker) THEN
        RAISE EXCEPTION 'four eyes: the maker cannot decide their own request' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.outcome = 'WITHDRAWN' AND lower(NEW.checker) <> lower(req.maker) THEN
        RAISE EXCEPTION 'only the maker can withdraw a request' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.decided_at >= req.expires_at OR now() >= req.expires_at THEN
        RAISE EXCEPTION 'approval request % has expired', NEW.request_id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER approval_decisions_four_eyes BEFORE INSERT ON approval_decisions
    FOR EACH ROW EXECUTE FUNCTION check_approval_decision();

-- Every attempt to carry out an approved request. Several attempts may
-- fail; at most one may succeed.
CREATE TABLE approval_executions (
    id          uuid        PRIMARY KEY,
    request_id  uuid        NOT NULL REFERENCES approval_decisions (request_id),
    outcome     text        NOT NULL CHECK (outcome IN ('SUCCEEDED', 'FAILED')),
    detail      text        NOT NULL DEFAULT '',
    executed_by text        NOT NULL,
    executed_at timestamptz NOT NULL
);
CREATE INDEX approval_executions_request ON approval_executions (request_id, executed_at DESC);
CREATE UNIQUE INDEX approval_executions_one_success ON approval_executions (request_id) WHERE outcome = 'SUCCEEDED';

-- Only approved requests are executed.
CREATE FUNCTION check_approval_execution() RETURNS TRIGGER AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM approval_decisions WHERE request_id = NEW.request_id AND outcome = 'APPROVED') THEN
        RAISE EXCEPTION 'approval request % is not approved', NEW.request_id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER approval_executions_only_approved BEFORE INSERT ON approval_executions
    FOR EACH ROW EXECUTE FUNCTION check_approval_execution();

CREATE TABLE customer_notes (
    id         uuid        PRIMARY KEY,
    user_id    text        NOT NULL,
    author     text        NOT NULL CHECK (author <> ''),
    body       text        NOT NULL CHECK (body <> ''),
    created_at timestamptz NOT NULL
);
CREATE INDEX customer_notes_user ON customer_notes (user_id, created_at DESC);

CREATE FUNCTION reject_backoffice_mutation() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION '% is write-once: % is not allowed', TG_TABLE_NAME, TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER approval_requests_write_once BEFORE UPDATE OR DELETE ON approval_requests
    FOR EACH ROW EXECUTE FUNCTION reject_backoffice_mutation();
CREATE TRIGGER approval_requests_no_truncate BEFORE TRUNCATE ON approval_requests
    FOR EACH STATEMENT EXECUTE FUNCTION reject_backoffice_mutation();
CREATE TRIGGER approval_decisions_write_once BEFORE UPDATE OR DELETE ON approval_decisions
    FOR EACH ROW EXECUTE FUNCTION reject_backoffice_mutation();
CREATE TRIGGER approval_decisions_no_truncate BEFORE TRUNCATE ON approval_decisions
    FOR EACH STATEMENT EXECUTE FUNCTION reject_backoffice_mutation();
CREATE TRIGGER approval_executions_write_once BEFORE UPDATE OR DELETE ON approval_executions
    FOR EACH ROW EXECUTE FUNCTION reject_backoffice_mutation();
CREATE TRIGGER approval_executions_no_truncate BEFORE TRUNCATE ON approval_executions
    FOR EACH STATEMENT EXECUTE FUNCTION reject_backoffice_mutation();
CREATE TRIGGER customer_notes_write_once BEFORE UPDATE OR DELETE ON customer_notes
    FOR EACH ROW EXECUTE FUNCTION reject_backoffice_mutation();
CREATE TRIGGER customer_notes_no_truncate BEFORE TRUNCATE ON customer_notes
    FOR EACH STATEMENT EXECUTE FUNCTION reject_backoffice_mutation();
