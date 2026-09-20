-- EnsureAccount is get-or-create by (owner, currency, purpose), so that
-- tuple must be unique or two concurrent callers could each create
-- "the" sender wallet. owner_id is nullable in the original schema, but
-- every account created through EnsureAccount has one.
CREATE UNIQUE INDEX uq_accounts_owner_currency_type
    ON accounts (owner_type, owner_id, currency, account_type)
    WHERE owner_id IS NOT NULL;
