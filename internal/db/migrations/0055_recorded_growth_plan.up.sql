CREATE TABLE child_growth_plan (
    child_id text PRIMARY KEY REFERENCES child_profile(child_id) ON DELETE CASCADE,
    target text NOT NULL DEFAULT '' CHECK (char_length(target) <= 600),
    target_date date,
    plan text NOT NULL DEFAULT '' CHECK (char_length(plan) <= 2000),
    recorded_by text NOT NULL CHECK (length(btrim(recorded_by)) > 0 AND char_length(recorded_by) <= 200),
    source text NOT NULL CHECK (length(btrim(source)) > 0 AND char_length(source) <= 500),
    updated_by text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (length(btrim(target)) > 0 OR target_date IS NOT NULL OR length(btrim(plan)) > 0)
);

ALTER TABLE child_growth_plan ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON child_growth_plan FROM PUBLIC;

DO $$
DECLARE browser_role text;
BEGIN
    FOREACH browser_role IN ARRAY ARRAY['anon', 'authenticated'] LOOP
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = browser_role) THEN
            EXECUTE format('REVOKE ALL ON child_growth_plan FROM %I', browser_role);
        END IF;
    END LOOP;
END $$;

COMMENT ON TABLE child_growth_plan IS
    'Recorded growth target, date and plan with supplied attribution; no predictions or computed treatment targets. Access through authorized profile routes only.';
