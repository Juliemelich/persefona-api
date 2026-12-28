-- Irreversible data loss: drops every page, the document library and their
-- placements. The stored PDF objects stay in object storage.
DROP TABLE IF EXISTS placement_items;
DROP TABLE IF EXISTS page_documents;
DROP TABLE IF EXISTS pages;
DROP TABLE IF EXISTS documents;
