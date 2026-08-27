ALTER TABLE audit_events ADD COLUMN sequence INTEGER NOT NULL DEFAULT 0;
UPDATE audit_events SET sequence = rowid;
CREATE UNIQUE INDEX idx_audit_scope_sequence ON audit_events(COALESCE(case_id, ''), sequence);
