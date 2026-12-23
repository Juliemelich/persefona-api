-- Irreversible data loss: drops every annual report row, including drafts
-- and soft-deleted reports. Stored PDF objects stay in the bucket.
DROP TABLE IF EXISTS annual_reports;
