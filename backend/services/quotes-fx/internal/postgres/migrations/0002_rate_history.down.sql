-- Lossy: going back to one row per pair keeps only each pair's current
-- rate and discards the history.
DROP TRIGGER IF EXISTS rates_no_truncate ON rates;
DROP TRIGGER IF EXISTS rates_no_update_delete ON rates;
DROP FUNCTION IF EXISTS reject_rates_mutation();

DELETE FROM rates r
    WHERE r.id <> (SELECT max(id) FROM rates WHERE currency_pair = r.currency_pair);

DROP INDEX IF EXISTS idx_rates_current;
ALTER TABLE rates RENAME COLUMN effective_at TO updated_at;
ALTER TABLE rates DROP COLUMN id;
ALTER TABLE rates ADD PRIMARY KEY (currency_pair);
