-- session_version: incremented on every password change. Access tokens and
-- refresh records carry the version they were issued for; a mismatch with
-- this column rejects them, so a password change ends every other session.
ALTER TABLE staff ADD COLUMN session_version BIGINT NOT NULL DEFAULT 0;
