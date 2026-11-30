-- audit_logs: append-only activity log written in the same transaction as the
-- change it describes. Actor and subject IDs intentionally have no foreign
-- keys (as in the m2safe-api reference), so history survives account changes.
CREATE TABLE audit_logs (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_type TEXT NOT NULL,
    actor_id INT,
    subject_type TEXT NOT NULL,
    subject_id INT,
    action TEXT NOT NULL,
    entity TEXT NOT NULL,
    entity_id INT,
    metadata JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_audit_logs_actor_id ON audit_logs (actor_id);
CREATE INDEX idx_audit_logs_subject ON audit_logs (subject_type, subject_id);
CREATE INDEX idx_audit_logs_entity ON audit_logs (entity, entity_id);
CREATE INDEX idx_audit_logs_action ON audit_logs (action);
CREATE INDEX idx_audit_logs_created_at ON audit_logs (created_at DESC);
