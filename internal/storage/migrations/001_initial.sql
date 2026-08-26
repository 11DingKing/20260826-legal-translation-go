CREATE TABLE users (
    id TEXT PRIMARY KEY,
    email TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('coordinator','translator','legal_reviewer','domain_expert','compliance_admin')),
    password_hash TEXT NOT NULL,
    active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0,1)),
    capacity INTEGER NOT NULL DEFAULT 4 CHECK (capacity >= 0),
    timezone TEXT NOT NULL DEFAULT 'UTC',
    version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TEXT NOT NULL,
    revoked_at TEXT,
    created_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL
);
CREATE INDEX idx_sessions_user_expiry ON sessions(user_id, expires_at);

CREATE TABLE cases (
    id TEXT PRIMARY KEY,
    client_reference TEXT NOT NULL,
    title TEXT NOT NULL,
    source_language TEXT NOT NULL,
    target_language TEXT NOT NULL,
    jurisdiction_timezone TEXT NOT NULL,
    confidentiality TEXT NOT NULL CHECK (confidentiality IN ('internal','confidential','restricted')),
    status TEXT NOT NULL,
    deadline_at TEXT NOT NULL,
    change_window_ends_at TEXT NOT NULL,
    retention_until TEXT,
    coordinator_id TEXT NOT NULL REFERENCES users(id),
    version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(coordinator_id, client_reference)
);
CREATE INDEX idx_cases_status_deadline ON cases(status, deadline_at);

CREATE TABLE case_members (
    case_id TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES users(id),
    role TEXT NOT NULL,
    granted_by TEXT NOT NULL REFERENCES users(id),
    granted_at TEXT NOT NULL,
    expires_at TEXT,
    PRIMARY KEY(case_id, user_id, role)
);

CREATE TABLE documents (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    classification TEXT NOT NULL CHECK (classification IN ('internal','confidential','restricted')),
    status TEXT NOT NULL,
    source_checksum TEXT NOT NULL,
    head_version_id TEXT,
    version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(case_id, name)
);
CREATE INDEX idx_documents_case_status ON documents(case_id, status);

CREATE TABLE assignments (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    assignee_id TEXT NOT NULL REFERENCES users(id),
    assignment_role TEXT NOT NULL CHECK (assignment_role IN ('translator','legal_reviewer','domain_expert')),
    starts_at TEXT NOT NULL,
    ends_at TEXT NOT NULL,
    urgent INTEGER NOT NULL DEFAULT 0 CHECK (urgent IN (0,1)),
    status TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(document_id, assignee_id, assignment_role, starts_at)
);
CREATE INDEX idx_assignments_assignee_window ON assignments(assignee_id, starts_at, ends_at, status);

CREATE TABLE translation_versions (
    id TEXT PRIMARY KEY,
    document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    parent_version_id TEXT REFERENCES translation_versions(id),
    sequence INTEGER NOT NULL,
    content TEXT NOT NULL,
    content_checksum TEXT NOT NULL,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('human','ai_assisted')),
    source_label TEXT NOT NULL,
    status TEXT NOT NULL,
    created_by TEXT NOT NULL REFERENCES users(id),
    created_at TEXT NOT NULL,
    UNIQUE(document_id, sequence),
    UNIQUE(document_id, content_checksum)
);

CREATE TABLE reviews (
    id TEXT PRIMARY KEY,
    version_id TEXT NOT NULL REFERENCES translation_versions(id) ON DELETE CASCADE,
    reviewer_id TEXT NOT NULL REFERENCES users(id),
    decision TEXT NOT NULL CHECK (decision IN ('approved','changes_requested')),
    notes TEXT NOT NULL,
    created_at TEXT NOT NULL,
    UNIQUE(version_id, reviewer_id)
);

CREATE TABLE client_receipts (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL UNIQUE REFERENCES cases(id) ON DELETE CASCADE,
    version_id TEXT NOT NULL REFERENCES translation_versions(id),
    accepted_by TEXT NOT NULL,
    receipt_digest TEXT NOT NULL UNIQUE,
    accepted_at TEXT NOT NULL,
    created_by TEXT NOT NULL REFERENCES users(id)
);

CREATE TABLE terminology_entries (
    id TEXT PRIMARY KEY,
    source_term TEXT NOT NULL,
    target_term TEXT NOT NULL,
    source_language TEXT NOT NULL,
    target_language TEXT NOT NULL,
    jurisdiction TEXT NOT NULL,
    approved_by TEXT REFERENCES users(id),
    version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    UNIQUE(source_term, source_language, target_language, jurisdiction)
);

CREATE TABLE case_terms (
    case_id TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    term_id TEXT NOT NULL REFERENCES terminology_entries(id),
    required INTEGER NOT NULL DEFAULT 1 CHECK (required IN (0,1)),
    added_by TEXT NOT NULL REFERENCES users(id),
    added_at TEXT NOT NULL,
    PRIMARY KEY(case_id, term_id)
);

CREATE TABLE idempotency_keys (
    scope TEXT NOT NULL,
    key TEXT NOT NULL,
    method TEXT NOT NULL,
    path TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    response_code INTEGER,
    response_body BLOB,
    resource_id TEXT,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY(scope, key, method, path)
);

CREATE TABLE worker_jobs (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    object_id TEXT NOT NULL,
    payload TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending','running','succeeded','retry','permanent_failure','cancelled')),
    attempts INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL,
    run_after TEXT NOT NULL,
    lease_owner TEXT,
    lease_until TEXT,
    last_error TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(kind, object_id, status)
);
CREATE INDEX idx_worker_jobs_claim ON worker_jobs(status, run_after, lease_until);

CREATE TABLE retry_attempts (
    id TEXT PRIMARY KEY,
    job_id TEXT NOT NULL REFERENCES worker_jobs(id) ON DELETE CASCADE,
    attempt INTEGER NOT NULL,
    error_message TEXT NOT NULL,
    retry_at TEXT,
    created_at TEXT NOT NULL,
    UNIQUE(job_id, attempt)
);

CREATE TABLE authorization_decisions (
    id TEXT PRIMARY KEY,
    actor_id TEXT REFERENCES users(id),
    case_id TEXT REFERENCES cases(id) ON DELETE CASCADE,
    action TEXT NOT NULL,
    allowed INTEGER NOT NULL CHECK (allowed IN (0,1)),
    reason TEXT NOT NULL,
    request_id TEXT NOT NULL,
    decided_at TEXT NOT NULL
);
CREATE INDEX idx_authz_case_time ON authorization_decisions(case_id, decided_at);

CREATE TABLE audit_events (
    id TEXT PRIMARY KEY,
    actor_id TEXT REFERENCES users(id),
    case_id TEXT REFERENCES cases(id) ON DELETE SET NULL,
    object_type TEXT NOT NULL,
    object_id TEXT NOT NULL,
    action TEXT NOT NULL,
    result TEXT NOT NULL,
    request_id TEXT NOT NULL,
    previous_digest TEXT NOT NULL,
    digest TEXT NOT NULL UNIQUE,
    details TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX idx_audit_case_created ON audit_events(case_id, created_at);

CREATE TABLE destruction_certificates (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL UNIQUE REFERENCES cases(id) ON DELETE CASCADE,
    approved_by TEXT NOT NULL REFERENCES users(id),
    certificate_digest TEXT NOT NULL UNIQUE,
    destroyed_at TEXT NOT NULL,
    details TEXT NOT NULL
);
