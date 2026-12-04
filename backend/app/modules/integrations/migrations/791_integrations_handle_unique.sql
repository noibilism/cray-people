-- integrations module: one verified owner per handle.
-- A handle (github, gitlab ...) that an admin confirmed belongs to exactly one employee per app and tenant, compared
-- case insensitively. Deleted accounts release their handle. Rows the planner or the worker created ('provisioned') carry no
-- handle and are not part of the index.
--
-- Existing data: the first confirmed row of a duplicated handle keeps it (earliest linked_at, then created order); every later
-- duplicate goes back to 'pending, unverified' so an admin has to look at it again (the planner ignores unverified rows and
-- confirming it is refused while the first owner holds the handle). Nothing is deleted.
--
-- integration_accounts has FORCE ROW LEVEL SECURITY, so a migration without a tenant context sees no rows. The clean up
-- therefore lifts FORCE for its own statement and puts it back, inside this one transaction.
ALTER TABLE integration_accounts NO FORCE ROW LEVEL SECURITY;

UPDATE integration_accounts a
   SET verified = false, state = 'pending', updated_at = now()
  FROM (
    SELECT id, row_number() OVER (PARTITION BY tenant_id, provider, lower(handle) ORDER BY coalesce(linked_at, updated_at), id) AS rn
      FROM integration_accounts
     WHERE verified AND link_source = 'linked_handle' AND handle <> '' AND state <> 'deleted'
  ) d
 WHERE a.id = d.id AND d.rn > 1;

ALTER TABLE integration_accounts FORCE ROW LEVEL SECURITY;

CREATE UNIQUE INDEX integration_accounts_verified_handle_uq
  ON integration_accounts (tenant_id, provider, lower(handle))
  WHERE verified AND link_source = 'linked_handle' AND handle <> '' AND state <> 'deleted';
