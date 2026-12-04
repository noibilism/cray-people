-- Department hierarchy (parent_id + composite FK come from 001). This migration adds the read helpers every module uses
-- for roll-ups and a write guard that keeps the tree a tree, whoever writes to it (API, seeds, imports, psql).
--
-- No new columns: a few hundred departments are walked with recursive CTEs, which is fast enough and cannot go stale.
-- Every function is SECURITY INVOKER, so row level security on departments still pins each call to the caller's tenant.

-- Deepest allowed nesting. A root department is depth 1.
CREATE OR REPLACE FUNCTION department_max_depth() RETURNS int
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$ SELECT 8 $$;

-- The department itself and every descendant, for the current tenant. Empty when p_root is NULL or unknown.
-- The depth cap is a belt and braces stop against a loop that should never exist.
CREATE OR REPLACE FUNCTION department_subtree(p_root uuid) RETURNS SETOF uuid
LANGUAGE sql STABLE AS $$
  WITH RECURSIVE s(id, lvl) AS (
    SELECT d.id, 1 FROM departments d WHERE d.tenant_id = app_tenant_id() AND d.id = p_root
    UNION ALL
    SELECT c.id, s.lvl + 1 FROM departments c JOIN s ON c.parent_id = s.id
    WHERE c.tenant_id = app_tenant_id() AND s.lvl < 64
  )
  SELECT id FROM s
$$;

-- The department itself and every ancestor up to the root, for the current tenant.
CREATE OR REPLACE FUNCTION department_ancestors(p_id uuid) RETURNS SETOF uuid
LANGUAGE sql STABLE AS $$
  WITH RECURSIVE a(id, parent_id, lvl) AS (
    SELECT d.id, d.parent_id, 1 FROM departments d WHERE d.tenant_id = app_tenant_id() AND d.id = p_id
    UNION ALL
    SELECT p.id, p.parent_id, a.lvl + 1 FROM departments p JOIN a ON p.id = a.parent_id
    WHERE p.tenant_id = app_tenant_id() AND a.lvl < 64
  )
  SELECT id FROM a
$$;

-- One row per department with its root-to-leaf path ("Finance / Settlements"), depth (root = 1), root id and the names
-- and ids from the root as arrays (reports slice them to roll a department up to a chosen level).
-- security_invoker makes RLS on departments apply to whoever queries the view.
CREATE OR REPLACE VIEW department_paths WITH (security_invoker = true) AS
WITH RECURSIVE t(tenant_id, id, root_id, path, names, ids, depth) AS (
  SELECT d.tenant_id, d.id, d.id, d.name, ARRAY[d.name], ARRAY[d.id], 1 FROM departments d WHERE d.parent_id IS NULL
  UNION ALL
  SELECT c.tenant_id, c.id, t.root_id, t.path || ' / ' || c.name, t.names || c.name, t.ids || c.id, t.depth + 1
  FROM departments c JOIN t ON c.tenant_id = t.tenant_id AND c.parent_id = t.id
  WHERE t.depth < 64
)
SELECT tenant_id, id, root_id, path, depth, names, ids FROM t;

-- Write guard. Serialises hierarchy writes per tenant with a transaction advisory lock (so two concurrent moves that are
-- each valid alone cannot together create a loop), then rejects self parenting, loops, cross tenant parents (the
-- composite FK also stops these) and nesting deeper than department_max_depth().
CREATE OR REPLACE FUNCTION departments_hierarchy_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
  parent_depth int;
  sub_height   int;
BEGIN
  IF NEW.parent_id IS NULL THEN
    RETURN NEW;
  END IF;
  IF TG_OP = 'UPDATE' AND NEW.parent_id IS NOT DISTINCT FROM OLD.parent_id THEN
    RETURN NEW;
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended('department_tree:' || NEW.tenant_id::text, 0));
  IF NEW.parent_id = NEW.id THEN
    RAISE EXCEPTION 'department_cycle: a department cannot be its own parent' USING ERRCODE = '23514';
  END IF;
  IF TG_OP = 'UPDATE' AND EXISTS (
    WITH RECURSIVE a(id, parent_id, lvl) AS (
      SELECT d.id, d.parent_id, 1 FROM departments d WHERE d.tenant_id = NEW.tenant_id AND d.id = NEW.parent_id
      UNION ALL
      SELECT p.id, p.parent_id, a.lvl + 1 FROM departments p JOIN a ON p.id = a.parent_id
      WHERE p.tenant_id = NEW.tenant_id AND a.lvl < 64
    ) SELECT 1 FROM a WHERE a.id = NEW.id
  ) THEN
    RAISE EXCEPTION 'department_cycle: the new parent is inside this department''s own subtree' USING ERRCODE = '23514';
  END IF;
  WITH RECURSIVE a(id, parent_id, lvl) AS (
    SELECT d.id, d.parent_id, 1 FROM departments d WHERE d.tenant_id = NEW.tenant_id AND d.id = NEW.parent_id
    UNION ALL
    SELECT p.id, p.parent_id, a.lvl + 1 FROM departments p JOIN a ON p.id = a.parent_id
    WHERE p.tenant_id = NEW.tenant_id AND a.lvl < 64
  ) SELECT coalesce(max(lvl), 0) INTO parent_depth FROM a;
  sub_height := 1;
  IF TG_OP = 'UPDATE' THEN
    WITH RECURSIVE s(id, lvl) AS (
      SELECT NEW.id, 1
      UNION ALL
      SELECT c.id, s.lvl + 1 FROM departments c JOIN s ON c.parent_id = s.id
      WHERE c.tenant_id = NEW.tenant_id AND s.lvl < 64
    ) SELECT coalesce(max(lvl), 1) INTO sub_height FROM s;
  END IF;
  IF parent_depth + sub_height > department_max_depth() THEN
    RAISE EXCEPTION 'department_depth: departments can be nested at most % levels deep', department_max_depth() USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS departments_hierarchy_guard ON departments;
CREATE TRIGGER departments_hierarchy_guard BEFORE INSERT OR UPDATE OF parent_id ON departments
  FOR EACH ROW EXECUTE FUNCTION departments_hierarchy_guard();
