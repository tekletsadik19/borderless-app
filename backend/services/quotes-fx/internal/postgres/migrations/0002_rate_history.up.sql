-- rates was one row per pair, overwritten in place, so the rate a past
-- quote was priced from could not be recovered. It becomes an
-- append-only history: setting a rate inserts a row, and the current
-- rate for a pair is its newest row (highest id). The existing row is
-- kept as the first entry in each pair's history.
ALTER TABLE rates DROP CONSTRAINT rates_pkey;
ALTER TABLE rates ADD COLUMN id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY;
ALTER TABLE rates RENAME COLUMN updated_at TO effective_at;

CREATE INDEX idx_rates_current ON rates (currency_pair, id DESC);

CREATE FUNCTION reject_rates_mutation() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'rates is append-only: % is not allowed', TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER rates_no_update_delete
    BEFORE UPDATE OR DELETE ON rates
    FOR EACH ROW
    EXECUTE FUNCTION reject_rates_mutation();

CREATE TRIGGER rates_no_truncate
    BEFORE TRUNCATE ON rates
    FOR EACH STATEMENT
    EXECUTE FUNCTION reject_rates_mutation();
