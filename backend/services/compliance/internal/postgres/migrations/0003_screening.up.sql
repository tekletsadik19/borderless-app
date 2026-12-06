-- Sanctions and PEP screening (#68). Every table is an audit record:
-- inserted and read, never changed (the reject_compliance_mutation
-- triggers from 0002 apply to each). State that "changes" — a subject's
-- details, a case's status, whether a screening is audited — is a new
-- row, never an edit.

-- Who must be screened, as last known. A changed name (or birth date or
-- nationality) is a new row; the newest row per (kind, subject_id) is
-- current and is what the daily re-screen uses. Holds the personal data
-- matching needs: the legal name as given (any script), birth date,
-- nationality.
CREATE TABLE screening_subjects (
    id            UUID PRIMARY KEY,
    kind          TEXT NOT NULL CHECK (kind IN ('CUSTOMER', 'BENEFICIARY')),
    subject_id    TEXT NOT NULL,
    owner_user_id TEXT NOT NULL,
    full_name     TEXT NOT NULL,
    birth_date    DATE,
    nationality   TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL
);

CREATE INDEX screening_subjects_latest ON screening_subjects (kind, subject_id, created_at DESC);

-- A review case: a HIT or POTENTIAL_MATCH holding a party until a person
-- decides. Open while it has no row in screening_case_decisions.
CREATE TABLE screening_cases (
    id                     UUID PRIMARY KEY,
    kind                   TEXT NOT NULL CHECK (kind IN ('CUSTOMER', 'BENEFICIARY')),
    subject_id             TEXT NOT NULL,
    owner_user_id          TEXT NOT NULL,
    severity               TEXT NOT NULL CHECK (severity IN ('HIT', 'POTENTIAL_MATCH')),
    opened_by_screening_id UUID NOT NULL,
    opened_at              TIMESTAMPTZ NOT NULL
);

CREATE INDEX screening_cases_subject ON screening_cases (kind, subject_id);
CREATE INDEX screening_cases_opened ON screening_cases (opened_at, id);

-- The one decision on a case; the primary key makes a second impossible.
CREATE TABLE screening_case_decisions (
    case_id    UUID PRIMARY KEY REFERENCES screening_cases (id),
    decision   TEXT NOT NULL CHECK (decision IN ('FALSE_POSITIVE', 'TRUE_MATCH')),
    decided_by TEXT NOT NULL,
    note       TEXT NOT NULL,
    decided_at TIMESTAMPTZ NOT NULL
);

-- Every screening decision: who was screened (with which details and
-- name forms), against which list version, the top matches and scores,
-- the thresholds applied, and the outcome.
CREATE TABLE screenings (
    id               UUID PRIMARY KEY,
    subject_row_id   UUID NOT NULL REFERENCES screening_subjects (id),
    kind             TEXT NOT NULL CHECK (kind IN ('CUSTOMER', 'BENEFICIARY')),
    subject_id       TEXT NOT NULL,
    owner_user_id    TEXT NOT NULL,
    trigger          TEXT NOT NULL CHECK (trigger IN ('ONBOARDING', 'BENEFICIARY_ADDED', 'TRANSFER', 'DAILY')),
    run_date         DATE CHECK ((trigger = 'DAILY') = (run_date IS NOT NULL)),
    provider         TEXT NOT NULL,
    dataset          TEXT NOT NULL,
    list_version     TEXT NOT NULL,
    list_updated_at  TIMESTAMPTZ NOT NULL,
    screened_names   TEXT[] NOT NULL,
    outcome          TEXT NOT NULL CHECK (outcome IN ('CLEAR', 'POTENTIAL_MATCH', 'HIT')),
    top_score        DOUBLE PRECISION NOT NULL,
    hit_threshold    DOUBLE PRECISION NOT NULL,
    review_threshold DOUBLE PRECISION NOT NULL,
    matches          JSONB NOT NULL,
    case_id          UUID REFERENCES screening_cases (id),
    case_opened      BOOLEAN NOT NULL DEFAULT false,
    suppressed       BOOLEAN NOT NULL DEFAULT false,
    audit_record_id  UUID NOT NULL UNIQUE,
    screened_at      TIMESTAMPTZ NOT NULL
);

CREATE INDEX screenings_subject ON screenings (kind, subject_id, screened_at);
-- The daily re-screen runs once per subject per day, whatever happens.
CREATE UNIQUE INDEX screenings_daily_once ON screenings (kind, subject_id, run_date) WHERE trigger = 'DAILY';

-- Confirmation that a screening's audit record is in the audit log.
-- Screenings without one are re-appended (same record ID) until it is.
CREATE TABLE screening_audits (
    screening_id UUID PRIMARY KEY REFERENCES screenings (id),
    audited_at   TIMESTAMPTZ NOT NULL
);

-- List versions as the provider reported them, first sighting only. The
-- most recently first-seen version is current; its updated_at is what
-- list freshness is measured from.
CREATE TABLE sanctions_list_versions (
    dataset     TEXT NOT NULL,
    version     TEXT NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL,
    provider    TEXT NOT NULL,
    observed_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (dataset, version)
);

CREATE INDEX sanctions_list_versions_current ON sanctions_list_versions (dataset, observed_at DESC);

-- Which screening cases caused a transfer hold. A linked hold cannot be
-- cleared until every linked case is decided FALSE_POSITIVE.
CREATE TABLE hold_screening_cases (
    hold_id UUID NOT NULL REFERENCES holds (id),
    case_id UUID NOT NULL REFERENCES screening_cases (id),
    PRIMARY KEY (hold_id, case_id)
);

CREATE TRIGGER screening_subjects_no_update_delete BEFORE UPDATE OR DELETE ON screening_subjects
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER screening_subjects_no_truncate BEFORE TRUNCATE ON screening_subjects
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER screening_cases_no_update_delete BEFORE UPDATE OR DELETE ON screening_cases
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER screening_cases_no_truncate BEFORE TRUNCATE ON screening_cases
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER screening_case_decisions_no_update_delete BEFORE UPDATE OR DELETE ON screening_case_decisions
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER screening_case_decisions_no_truncate BEFORE TRUNCATE ON screening_case_decisions
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER screenings_no_update_delete BEFORE UPDATE OR DELETE ON screenings
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER screenings_no_truncate BEFORE TRUNCATE ON screenings
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER screening_audits_no_update_delete BEFORE UPDATE OR DELETE ON screening_audits
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER screening_audits_no_truncate BEFORE TRUNCATE ON screening_audits
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER sanctions_list_versions_no_update_delete BEFORE UPDATE OR DELETE ON sanctions_list_versions
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER sanctions_list_versions_no_truncate BEFORE TRUNCATE ON sanctions_list_versions
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER hold_screening_cases_no_update_delete BEFORE UPDATE OR DELETE ON hold_screening_cases
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER hold_screening_cases_no_truncate BEFORE TRUNCATE ON hold_screening_cases
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
