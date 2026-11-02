-- Savings (see services/savings) keeps each user's Savings balance as
-- its own ledger account, so a move between Wallet and Savings is an
-- ordinary balanced double-entry posting.
ALTER TABLE accounts DROP CONSTRAINT accounts_account_type_check;
ALTER TABLE accounts ADD CONSTRAINT accounts_account_type_check
    CHECK (account_type IN ('wallet', 'settlement', 'revenue', 'suspense', 'savings'));
