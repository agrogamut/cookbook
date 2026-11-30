DROP TRIGGER IF EXISTS book_release_identity_immutable ON app_private.book_release;
DROP FUNCTION IF EXISTS app_private.protect_book_release_identity();
DROP INDEX IF EXISTS app_private.book_release_generation_book_idx;
ALTER TABLE app_private.book_release DROP CONSTRAINT IF EXISTS book_release_generation_identity_fk;
ALTER TABLE app_private.book_release DROP COLUMN IF EXISTS generation_id;
DROP TABLE IF EXISTS app_private.book_generation;
