-- Optimistic locking of a firm's balance: every balance change increments version, and a debit
-- only succeeds if the version is still the one the service read (UPDATE ... WHERE version = $v).
-- Additive change: ADD COLUMN with a constant DEFAULT is metadata-only in Postgres 11+ (no table
-- rewrite); old app versions that don't know the column keep working.
ALTER TABLE firms ADD COLUMN version BIGINT NOT NULL DEFAULT 0;
