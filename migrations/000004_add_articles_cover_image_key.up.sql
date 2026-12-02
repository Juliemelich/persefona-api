-- cover_image_key: internal object-storage base key of the article cover.
-- NULL means the article has no cover image. The key is never accepted from
-- or returned to clients; public URLs are derived from it server-side.
ALTER TABLE articles ADD COLUMN cover_image_key TEXT;
