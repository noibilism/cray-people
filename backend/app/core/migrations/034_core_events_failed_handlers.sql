-- Names of the isolated event handlers that failed for this event (their writes were rolled back), so HR can see
-- the hire is incomplete and an admin can re-run exactly those handlers.
ALTER TABLE domain_events ADD COLUMN failed_handlers text[] NOT NULL DEFAULT '{}';
