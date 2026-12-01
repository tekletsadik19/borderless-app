-- The Savings balance used to be a number on savings_accounts, edited
-- in place by every deposit, withdrawal and yield credit, next to a
-- savings_moves row whose status was also edited in place. Two mutable
-- copies of the same money can disagree, and neither says how it got
-- its value.
--
-- Now the money is only ever recorded as immutable facts:
--   savings_moves          a deposit or withdrawal was requested
--   savings_move_outcomes  that move settled or failed (at most once)
--   yield_credits          a day's yield was credited
-- and the balance is derived from them (savings_account_balances), so
-- it cannot drift from its own history.

-- A move's outcome, appended once. A move with no row here is pending.
-- move_id as the primary key makes finishing atomic: the first outcome
-- wins, a second insert conflicts.
CREATE TABLE savings_move_outcomes (
    move_id UUID PRIMARY KEY REFERENCES savings_moves (id),
    status TEXT NOT NULL CHECK (status IN ('settled', 'failed')),
    failure_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO savings_move_outcomes (move_id, status, failure_reason, created_at)
    SELECT id, status, failure_reason, updated_at FROM savings_moves WHERE status <> 'pending';

DROP INDEX idx_savings_moves_pending;
ALTER TABLE savings_moves
    DROP COLUMN status,
    DROP COLUMN failure_reason,
    DROP COLUMN updated_at;

-- The reconciler looks for old moves with no outcome.
CREATE INDEX idx_savings_moves_created_at ON savings_moves (created_at);

ALTER TABLE savings_accounts DROP COLUMN balance_minor_units;

-- Balance = yield credited
--         + deposits that settled
--         - withdrawals that have not failed (a pending withdrawal
--           reserves its amount; a failed one gives it back).
CREATE VIEW savings_account_balances AS
SELECT
    a.id AS account_id,
    (
        COALESCE((SELECT SUM(c.amount_minor_units) FROM yield_credits c WHERE c.account_id = a.id), 0)
        + COALESCE((
            SELECT SUM(CASE
                WHEN m.kind = 'deposit' AND o.status = 'settled' THEN m.amount_minor_units
                WHEN m.kind = 'withdraw' AND o.status IS DISTINCT FROM 'failed' THEN -m.amount_minor_units
                ELSE 0
            END)
            FROM savings_moves m
            LEFT JOIN savings_move_outcomes o ON o.move_id = m.id
            WHERE m.account_id = a.id
        ), 0)
    )::BIGINT AS balance_minor_units
FROM savings_accounts a;

-- The column's CHECK (balance >= 0) went with the column. Its
-- replacement: a withdrawal that the balance cannot cover is refused at
-- insert, whatever the application does. The account row lock
-- serializes concurrent withdrawals so each sees the previous one's
-- reservation. (A withdrawal is the only fact that lowers a balance.)
CREATE FUNCTION check_savings_withdrawal_covered() RETURNS TRIGGER AS $$
DECLARE
    available BIGINT;
BEGIN
    IF NEW.kind <> 'withdraw' THEN
        RETURN NEW;
    END IF;
    PERFORM 1 FROM savings_accounts WHERE id = NEW.account_id FOR UPDATE;
    SELECT balance_minor_units INTO available FROM savings_account_balances WHERE account_id = NEW.account_id;
    IF available < NEW.amount_minor_units THEN
        RAISE EXCEPTION 'savings withdrawal of % exceeds balance % on account %',
            NEW.amount_minor_units, available, NEW.account_id
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER savings_moves_withdrawal_covered
    BEFORE INSERT ON savings_moves
    FOR EACH ROW EXECUTE FUNCTION check_savings_withdrawal_covered();

-- The three fact tables are append-only for every role, superusers
-- included. savings_accounts stays editable: yield_enabled is a
-- setting, not money.
CREATE FUNCTION reject_savings_mutation() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION '% is append-only: % is not allowed', TG_TABLE_NAME, TG_OP;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER savings_moves_no_update_delete BEFORE UPDATE OR DELETE ON savings_moves
    FOR EACH ROW EXECUTE FUNCTION reject_savings_mutation();
CREATE TRIGGER savings_moves_no_truncate BEFORE TRUNCATE ON savings_moves
    FOR EACH STATEMENT EXECUTE FUNCTION reject_savings_mutation();

CREATE TRIGGER savings_move_outcomes_no_update_delete BEFORE UPDATE OR DELETE ON savings_move_outcomes
    FOR EACH ROW EXECUTE FUNCTION reject_savings_mutation();
CREATE TRIGGER savings_move_outcomes_no_truncate BEFORE TRUNCATE ON savings_move_outcomes
    FOR EACH STATEMENT EXECUTE FUNCTION reject_savings_mutation();

CREATE TRIGGER yield_credits_no_update_delete BEFORE UPDATE OR DELETE ON yield_credits
    FOR EACH ROW EXECUTE FUNCTION reject_savings_mutation();
CREATE TRIGGER yield_credits_no_truncate BEFORE TRUNCATE ON yield_credits
    FOR EACH STATEMENT EXECUTE FUNCTION reject_savings_mutation();
