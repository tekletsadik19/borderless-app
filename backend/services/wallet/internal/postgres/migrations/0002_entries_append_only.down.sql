DROP TRIGGER IF EXISTS wallet_entries_no_truncate ON wallet_entries;
DROP TRIGGER IF EXISTS wallet_entries_no_update_delete ON wallet_entries;
DROP FUNCTION IF EXISTS reject_wallet_entries_mutation();
