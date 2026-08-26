package domain

import "time"

type JobStatus string

const (
	JobPending          JobStatus = "pending"
	JobRunning          JobStatus = "running"
	JobSucceeded        JobStatus = "succeeded"
	JobRetry            JobStatus = "retry"
	JobPermanentFailure JobStatus = "permanent_failure"
	JobCancelled        JobStatus = "cancelled"
)

type Job struct {
	ID          string
	Kind        string
	ObjectID    string
	Payload     string
	Status      JobStatus
	Attempts    int
	MaxAttempts int
	RunAfter    time.Time
	LeaseOwner  string
	LeaseUntil  *time.Time
	HeartbeatAt *time.Time
	LastError   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (j Job) CanClaim(now time.Time) bool {
	if j.Status != JobPending && j.Status != JobRetry && j.Status != JobRunning {
		return false
	}
	if j.Status == JobRunning && j.LeaseUntil != nil && j.LeaseUntil.After(now) {
		return false
	}
	return !j.RunAfter.After(now)
}

type RetryAttempt struct {
	ID           string
	JobID        string
	Attempt      int
	ErrorMessage string
	RetryAt      *time.Time
	CreatedAt    time.Time
}

type AuditEvent struct {
	ID             string
	Sequence       int64
	ActorID        string
	CaseID         string
	ObjectType     string
	ObjectID       string
	Action         string
	Result         string
	RequestID      string
	PreviousDigest string
	Digest         string
	Details        string
	CreatedAt      time.Time
}

type AuthorizationDecision struct {
	ID        string
	ActorID   string
	CaseID    string
	Action    string
	Allowed   bool
	Reason    string
	RequestID string
	DecidedAt time.Time
}

type DestructionCertificate struct {
	ID                string
	CaseID            string
	ApprovedBy        string
	CertificateDigest string
	DestroyedAt       time.Time
	Details           string
}
