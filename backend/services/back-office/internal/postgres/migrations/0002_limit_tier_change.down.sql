ALTER TABLE approval_requests DROP CONSTRAINT approval_requests_kind_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_kind_check
    CHECK (kind IN ('REFUND_TRANSFER', 'RELEASE_HOLD', 'UNFREEZE_ACCOUNT', 'LEDGER_ADJUSTMENT'));
