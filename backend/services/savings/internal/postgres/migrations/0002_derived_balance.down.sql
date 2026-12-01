DROP TRIGGER IF EXISTS yield_credits_no_truncate ON yield_credits;
DROP TRIGGER IF EXISTS yield_credits_no_update_delete ON yield_credits;
DROP TRIGGER IF EXISTS savings_move_outcomes_no_truncate ON savings_move_outcomes;
DROP TRIGGER IF EXISTS savings_move_outcomes_no_update_delete ON savings_move_outcomes;
DROP TRIGGER IF EXISTS savings_moves_no_truncate ON savings_moves;
DROP TRIGGER IF EXISTS savings_moves_no_update_delete ON savings_moves;
DROP FUNCTION IF EXISTS reject_savings_mutation();
DROP TRIGGER IF EXISTS savings_moves_withdrawal_covered ON savings_moves;
DROP FUNCTION IF EXISTS check_savings_withdrawal_covered();

-- Materialise the derived balance back into the column before the view
-- and the outcomes it reads from go away.
ALTER TABLE savings_accounts
    ADD COLUMN balance_minor_units BIGINT NOT NULL DEFAULT 0 CHECK (balance_minor_units >= 0);
UPDATE savings_accounts a SET balance_minor_units = b.balance_minor_units
    FROM savings_account_balances b WHERE b.account_id = a.id;
DROP VIEW savings_account_balances;

DROP INDEX IF EXISTS idx_savings_moves_created_at;
ALTER TABLE savings_moves
    ADD COLUMN status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'settled', 'failed')),
    ADD COLUMN failure_reason TEXT NOT NULL DEFAULT '',
    ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT now();
ALTER TABLE savings_moves ALTER COLUMN status DROP DEFAULT;
UPDATE savings_moves m SET status = o.status, failure_reason = o.failure_reason, updated_at = o.created_at
    FROM savings_move_outcomes o WHERE o.move_id = m.id;
CREATE INDEX idx_savings_moves_pending ON savings_moves (created_at) WHERE status = 'pending';

DROP TABLE savings_move_outcomes;
