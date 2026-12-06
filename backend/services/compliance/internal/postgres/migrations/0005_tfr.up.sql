-- Transfer of Funds Regulation (EU 2023/1113), issue #69.
--
-- Two things are kept here. The payer's identity as they declared it when
-- they started verification, sealed per user with piivault so erasing the
-- user (crypto-shredding) makes it unreadable. And, for every transfer
-- that pays a third party, the payer and payee information that travels
-- with it, fixed when the transfer was checked: the band, amount and IDs
-- in the clear, the personal data sealed. Both are append-only like every
-- other compliance record; erasure is the key, not the row. The 5-year
-- retention period (Art. 26) is the DPO's to confirm: see docs/compliance/tfr.md.

-- Per-user data keys (piivault). The one allowed change is shredding.
CREATE TABLE pii_subject_keys (
    subject_id   text        PRIMARY KEY,
    wrapped_dek  bytea,
    kek_name     text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    shredded_at  timestamptz,
    shred_reason text,
    CHECK ((wrapped_dek IS NULL) = (shredded_at IS NOT NULL))
);

CREATE FUNCTION pii_subject_keys_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'pii_subject_keys rows are never deleted; shred instead';
    END IF;
    IF OLD.shredded_at IS NOT NULL
       OR NEW.wrapped_dek IS NOT NULL
       OR NEW.shredded_at IS NULL
       OR (NEW.subject_id, NEW.kek_name, NEW.created_at) IS DISTINCT FROM (OLD.subject_id, OLD.kek_name, OLD.created_at) THEN
        RAISE EXCEPTION 'pii_subject_keys: the only allowed change is shredding a live key, once';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER pii_subject_keys_guard BEFORE UPDATE OR DELETE ON pii_subject_keys
    FOR EACH ROW EXECUTE FUNCTION pii_subject_keys_guard();

-- The identity a user declared for one verification attempt (name, date of
-- birth, country), sealed. Whether it is verified is the user's KYC state.
CREATE TABLE kyc_identities (
    session_id UUID PRIMARY KEY REFERENCES kyc_sessions (id),
    user_id TEXT NOT NULL REFERENCES kyc_applicants (user_id),
    sealed BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX kyc_identities_user ON kyc_identities (user_id, created_at DESC);

CREATE TABLE transfer_information (
    transfer_id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    band TEXT NOT NULL CHECK (band IN ('BELOW_THRESHOLD', 'AT_OR_ABOVE_THRESHOLD')),
    amount_minor_units BIGINT NOT NULL CHECK (amount_minor_units > 0),
    currency TEXT NOT NULL,
    payer_customer_id TEXT NOT NULL CHECK (payer_customer_id <> ''),
    payer_account TEXT NOT NULL CHECK (payer_account <> ''),
    payer_identity_verified BOOLEAN NOT NULL CHECK (payer_identity_verified),
    -- Payer name, date of birth, country; payee name and account. Sealed
    -- under the payer's key.
    sealed BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX transfer_information_user ON transfer_information (user_id, created_at DESC);

CREATE TRIGGER kyc_identities_no_update_delete BEFORE UPDATE OR DELETE ON kyc_identities
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER kyc_identities_no_truncate BEFORE TRUNCATE ON kyc_identities
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();

CREATE TRIGGER transfer_information_no_update_delete BEFORE UPDATE OR DELETE ON transfer_information
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER transfer_information_no_truncate BEFORE TRUNCATE ON transfer_information
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
