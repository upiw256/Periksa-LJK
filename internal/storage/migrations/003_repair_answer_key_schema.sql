-- The storage migrator conditionally adds expected_item_count for databases
-- whose earlier answer_keys table predates migration 002's current schema.
SELECT 1;
