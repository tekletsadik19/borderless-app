-- Account tiers for the limits engine, issue #73. A sender's tier is the
-- latest row here (none: STANDARD). A change is a new row, never an
-- update, so who moved a sender up and why stays on record.
CREATE TABLE account_tier_changes (
    id UUID PRIMARY KEY,
    user_id TEXT NOT NULL,
    tier TEXT NOT NULL CHECK (tier IN ('STANDARD', 'ENHANCED')),
    set_by TEXT NOT NULL,
    reason TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX account_tier_changes_user ON account_tier_changes (user_id, created_at DESC);

CREATE TRIGGER account_tier_changes_no_update_delete BEFORE UPDATE OR DELETE ON account_tier_changes
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_mutation();
CREATE TRIGGER account_tier_changes_no_truncate BEFORE TRUNCATE ON account_tier_changes
    FOR EACH STATEMENT EXECUTE FUNCTION reject_compliance_mutation();
