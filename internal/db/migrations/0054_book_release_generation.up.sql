CREATE TABLE app_private.book_generation (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    registration_id uuid NOT NULL REFERENCES app_private.consultation_registration(id) ON DELETE CASCADE,
    child_id text NOT NULL REFERENCES public.child_profile(child_id),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (id, registration_id, child_id)
);

CREATE INDEX book_generation_registration_idx
    ON app_private.book_generation(registration_id, created_at DESC, id DESC);

ALTER TABLE app_private.book_release ADD COLUMN generation_id uuid;
ALTER TABLE app_private.book_release
    ADD CONSTRAINT book_release_generation_identity_fk
    FOREIGN KEY (generation_id, registration_id, child_id)
    REFERENCES app_private.book_generation(id, registration_id, child_id);

CREATE UNIQUE INDEX book_release_generation_book_idx
    ON app_private.book_release(generation_id, book)
    WHERE generation_id IS NOT NULL;

CREATE FUNCTION app_private.protect_book_release_identity() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.id IS DISTINCT FROM OLD.id
        OR NEW.registration_id IS DISTINCT FROM OLD.registration_id
        OR NEW.child_id IS DISTINCT FROM OLD.child_id
        OR NEW.book IS DISTINCT FROM OLD.book
        OR NEW.generation_id IS DISTINCT FROM OLD.generation_id THEN
        RAISE EXCEPTION 'book release identity cannot be changed';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER book_release_identity_immutable
    BEFORE UPDATE ON app_private.book_release
    FOR EACH ROW EXECUTE FUNCTION app_private.protect_book_release_identity();

ALTER TABLE app_private.book_generation ENABLE ROW LEVEL SECURITY;
DO $$
DECLARE browser_role text;
BEGIN
    FOREACH browser_role IN ARRAY ARRAY['anon', 'authenticated'] LOOP
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = browser_role) THEN
            EXECUTE format('REVOKE ALL ON app_private.book_generation FROM %I', browser_role);
        END IF;
    END LOOP;
END;
$$;
