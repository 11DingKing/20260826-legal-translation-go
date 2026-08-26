ALTER TABLE worker_jobs ADD COLUMN heartbeat_at TEXT;
CREATE INDEX idx_worker_jobs_heartbeat ON worker_jobs(status, heartbeat_at);
