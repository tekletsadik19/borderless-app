-- A tier change made on a back-office approval carries the approval's ID, so
-- applying the same approval twice is one row, and a retry cannot undo a
-- later, different change.
ALTER TABLE account_tier_changes ADD COLUMN request_id TEXT;
CREATE UNIQUE INDEX account_tier_changes_request ON account_tier_changes (request_id) WHERE request_id IS NOT NULL;
