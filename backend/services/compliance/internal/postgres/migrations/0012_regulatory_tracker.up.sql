-- Versioned regulatory obligations and append-only review evidence. Legal
-- owners supply and approve content; this table is the engineering register.
CREATE TABLE regulatory_obligations (
    id TEXT NOT NULL,
    version INT NOT NULL CHECK (version > 0),
    jurisdiction TEXT NOT NULL,
    authority TEXT NOT NULL,
    title TEXT NOT NULL,
    summary TEXT NOT NULL,
    source_url TEXT NOT NULL CHECK (source_url LIKE 'https://%'),
    effective_at TIMESTAMPTZ NOT NULL,
    review_due_at TIMESTAMPTZ NOT NULL,
    owner TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('OPEN', 'AT_RISK', 'SATISFIED', 'RETIRED')),
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (id, version),
    CHECK (review_due_at >= effective_at)
);
CREATE INDEX regulatory_obligations_due ON regulatory_obligations (review_due_at, id) WHERE status <> 'RETIRED';

CREATE TABLE regulatory_obligation_events (
    id BIGSERIAL PRIMARY KEY,
    obligation_id TEXT NOT NULL,
    version INT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('OPEN', 'AT_RISK', 'SATISFIED', 'RETIRED')),
    note TEXT NOT NULL,
    actor TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    FOREIGN KEY (obligation_id, version) REFERENCES regulatory_obligations (id, version)
);
CREATE INDEX regulatory_obligation_events_lookup ON regulatory_obligation_events (obligation_id, version, created_at);

CREATE TRIGGER regulatory_obligations_no_update_delete BEFORE UPDATE OR DELETE ON regulatory_obligations
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER regulatory_obligations_no_truncate BEFORE TRUNCATE ON regulatory_obligations
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER regulatory_obligation_events_no_update_delete BEFORE UPDATE OR DELETE ON regulatory_obligation_events
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER regulatory_obligation_events_no_truncate BEFORE TRUNCATE ON regulatory_obligation_events
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
