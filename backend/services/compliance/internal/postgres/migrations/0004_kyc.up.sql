-- Identity verification (KYC) state, issue #67. compliance owns it: it is
-- a compliance decision about a user, it is what a transfer or limit
-- check will read, and this service already keeps its records as
-- append-only audit facts. The vendor's personal data (names, dates of
-- birth, images) is not stored here; the vendor holds it.
--
-- A user's state is the to_state of their latest kyc_transitions row (no
-- row: NOT_STARTED). History is never rewritten: every table refuses
-- UPDATE, DELETE and TRUNCATE for every role (reject_compliance_mutation,
-- from 0002).

-- One vendor applicant per user, for good.
CREATE TABLE kyc_applicants (
    user_id TEXT PRIMARY KEY,
    applicant_id TEXT NOT NULL UNIQUE,
    partner_id TEXT NOT NULL,
    simulated BOOLEAN NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One row per attempt: the document the user chose and its country. The
-- app's uploads and submission name the session.
CREATE TABLE kyc_sessions (
    id UUID PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES kyc_applicants (user_id),
    document_type TEXT NOT NULL CHECK (document_type IN ('PASSPORT', 'ID_CARD', 'RESIDENCE_PERMIT')),
    country_code TEXT NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE kyc_transitions (
    user_id TEXT NOT NULL REFERENCES kyc_applicants (user_id),
    -- 1, 2, 3… per user. The primary key makes concurrent writers race
    -- for the next number; the loser re-reads and tries again.
    seq INTEGER NOT NULL CHECK (seq > 0),
    from_state TEXT NOT NULL CHECK (from_state IN ('NOT_STARTED', 'PENDING', 'VERIFIED', 'RETRY_REQUIRED', 'REJECTED', 'MANUAL_REVIEW')),
    to_state TEXT NOT NULL CHECK (to_state IN ('PENDING', 'VERIFIED', 'RETRY_REQUIRED', 'REJECTED', 'MANUAL_REVIEW')),
    source TEXT NOT NULL CHECK (source IN ('start', 'submit', 'status_check', 'vendor_webhook')),
    -- The vendor's review that caused it ('' for a start).
    review_status TEXT NOT NULL DEFAULT '',
    reject_labels TEXT[] NOT NULL DEFAULT '{}',
    -- The vendor event (webhook digest) that caused it, if any: recorded
    -- once per user.
    event_key TEXT,
    simulated BOOLEAN NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, seq),
    UNIQUE (user_id, event_key),
    CHECK (from_state <> to_state),
    -- A final rejection is final: only an operator tool (not built) could
    -- reopen it, through its own migration.
    CHECK (from_state <> 'REJECTED')
);

-- The history is a chain: the first row starts from NOT_STARTED, and each
-- later row starts where the previous one ended. Enforced here so no
-- writer, however buggy, can splice or skip a state.
CREATE FUNCTION check_kyc_transition_chain() RETURNS TRIGGER AS $$
DECLARE
    previous TEXT;
BEGIN
    IF NEW.seq = 1 THEN
        IF NEW.from_state <> 'NOT_STARTED' THEN
            RAISE EXCEPTION 'kyc_transitions: the first transition must start from NOT_STARTED, not %', NEW.from_state;
        END IF;
        RETURN NEW;
    END IF;
    SELECT to_state INTO previous FROM kyc_transitions WHERE user_id = NEW.user_id AND seq = NEW.seq - 1;
    IF previous IS NULL THEN
        RAISE EXCEPTION 'kyc_transitions: seq % for % has no predecessor', NEW.seq, NEW.user_id;
    END IF;
    IF previous <> NEW.from_state THEN
        RAISE EXCEPTION 'kyc_transitions: % does not follow % for %', NEW.from_state, previous, NEW.user_id;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER kyc_transitions_chain BEFORE INSERT ON kyc_transitions
    FOR EACH ROW EXECUTE FUNCTION check_kyc_transition_chain();

CREATE TRIGGER kyc_applicants_no_update_delete BEFORE UPDATE OR DELETE ON kyc_applicants
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER kyc_applicants_no_truncate BEFORE TRUNCATE ON kyc_applicants
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();

CREATE TRIGGER kyc_sessions_no_update_delete BEFORE UPDATE OR DELETE ON kyc_sessions
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER kyc_sessions_no_truncate BEFORE TRUNCATE ON kyc_sessions
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();

CREATE TRIGGER kyc_transitions_no_update_delete BEFORE UPDATE OR DELETE ON kyc_transitions
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER kyc_transitions_no_truncate BEFORE TRUNCATE ON kyc_transitions
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
