-- Irreversible data loss: drops every funder, project and support year,
-- including drafts and soft-deleted rows. Stored logo objects stay in the
-- bucket.
DROP TABLE IF EXISTS support_year_projects;
DROP TABLE IF EXISTS support_years;
DROP TABLE IF EXISTS projects;
DROP TABLE IF EXISTS funders;
