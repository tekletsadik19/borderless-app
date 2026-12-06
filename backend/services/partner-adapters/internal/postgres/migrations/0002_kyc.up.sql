-- KYC vendor records (issue #67). partner-adapters keeps only what it
-- needs to talk to the vendor and to check its webhooks: which vendor
-- applicant belongs to which of our users, which images were sent (a
-- digest, never the image), when an applicant was submitted, and which
-- webhooks were processed. No names, dates of birth or images are stored
-- here; the vendor holds those. The user's verification state lives in the
-- compliance service.
--
-- All four tables are append-only facts: the database refuses UPDATE,
-- DELETE and TRUNCATE for every role.

-- One vendor applicant per (vendor, user). simulated rows were issued by
-- the simulated vendor and are always served by it, whatever mode the
-- registry says later.
CREATE TABLE kyc_applicants (
    applicant_id TEXT PRIMARY KEY,
    partner_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    simulated BOOLEAN NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (partner_id, user_id)
);

CREATE TABLE kyc_documents (
    id UUID PRIMARY KEY,
    applicant_id TEXT NOT NULL REFERENCES kyc_applicants (applicant_id),
    document_type TEXT NOT NULL CHECK (document_type IN ('PASSPORT', 'ID_CARD', 'RESIDENCE_PERMIT', 'SELFIE')),
    content_sha256 TEXT NOT NULL,
    size_bytes INTEGER NOT NULL CHECK (size_bytes > 0),
    uploaded_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_kyc_documents_applicant ON kyc_documents (applicant_id);

CREATE TABLE kyc_submissions (
    id UUID PRIMARY KEY,
    applicant_id TEXT NOT NULL REFERENCES kyc_applicants (applicant_id),
    submitted_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_kyc_submissions_applicant ON kyc_submissions (applicant_id);

-- One row per webhook processed, keyed by the SHA-256 of its raw body: a
-- redelivery of the same body is acknowledged without being processed
-- again.
CREATE TABLE kyc_webhook_receipts (
    event_key TEXT PRIMARY KEY,
    partner_id TEXT NOT NULL,
    applicant_id TEXT NOT NULL,
    event_type TEXT NOT NULL,
    review_status TEXT NOT NULL DEFAULT '',
    received_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE FUNCTION reject_kyc_mutation() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION '% is append-only: % is not allowed', TG_TABLE_NAME, TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER kyc_applicants_no_update_delete BEFORE UPDATE OR DELETE ON kyc_applicants
    FOR EACH ROW EXECUTE FUNCTION reject_kyc_mutation();
CREATE TRIGGER kyc_applicants_no_truncate BEFORE TRUNCATE ON kyc_applicants
    FOR EACH STATEMENT EXECUTE FUNCTION reject_kyc_mutation();

CREATE TRIGGER kyc_documents_no_update_delete BEFORE UPDATE OR DELETE ON kyc_documents
    FOR EACH ROW EXECUTE FUNCTION reject_kyc_mutation();
CREATE TRIGGER kyc_documents_no_truncate BEFORE TRUNCATE ON kyc_documents
    FOR EACH STATEMENT EXECUTE FUNCTION reject_kyc_mutation();

CREATE TRIGGER kyc_submissions_no_update_delete BEFORE UPDATE OR DELETE ON kyc_submissions
    FOR EACH ROW EXECUTE FUNCTION reject_kyc_mutation();
CREATE TRIGGER kyc_submissions_no_truncate BEFORE TRUNCATE ON kyc_submissions
    FOR EACH STATEMENT EXECUTE FUNCTION reject_kyc_mutation();

CREATE TRIGGER kyc_webhook_receipts_no_update_delete BEFORE UPDATE OR DELETE ON kyc_webhook_receipts
    FOR EACH ROW EXECUTE FUNCTION reject_kyc_mutation();
CREATE TRIGGER kyc_webhook_receipts_no_truncate BEFORE TRUNCATE ON kyc_webhook_receipts
    FOR EACH STATEMENT EXECUTE FUNCTION reject_kyc_mutation();
