package service

import (
	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/repository"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

type Repositories struct {
	Users       *repository.Users
	Sessions    *repository.Sessions
	Cases       *repository.Cases
	Documents   *repository.Documents
	Assignments *repository.Assignments
	Versions    *repository.Versions
	Reviews     *repository.Reviews
	Delivery    *repository.Delivery
	Audits      *repository.Audits
	Idempotency *repository.Idempotency
	Jobs        *repository.Jobs
	Terminology *repository.Terminology
}

func NewRepositories(db *storage.Database) Repositories {
	sqlDB := db.SQL()
	return Repositories{
		Users:       repository.NewUsers(sqlDB),
		Sessions:    repository.NewSessions(sqlDB),
		Cases:       repository.NewCases(sqlDB),
		Documents:   repository.NewDocuments(sqlDB),
		Assignments: repository.NewAssignments(sqlDB),
		Versions:    repository.NewVersions(sqlDB),
		Reviews:     repository.NewReviews(sqlDB),
		Delivery:    repository.NewDelivery(sqlDB),
		Audits:      repository.NewAudits(sqlDB),
		Idempotency: repository.NewIdempotency(sqlDB),
		Jobs:        repository.NewJobs(sqlDB),
		Terminology: repository.NewTerminology(sqlDB),
	}
}

type Services struct {
	Auth         *Auth
	Access       *Access
	Cases        *CaseManager
	Assignments  *AssignmentManager
	Translations *TranslationManager
	Reviews      *ReviewManager
	Delivery     *DeliveryManager
	Retention    *RetentionManager
	Queries      *Queries
	Terminology  *TerminologyManager
}

func New(db *storage.Database, clk clock.Clock, sessionTTLSeconds int64) Services {
	repos := NewRepositories(db)
	audit := &AuditWriter{}
	access := &Access{db: db, clock: clk, repos: repos, audit: audit}
	return Services{
		Auth:         &Auth{db: db, clock: clk, ttlSeconds: sessionTTLSeconds, repos: repos, audit: audit},
		Access:       access,
		Cases:        &CaseManager{db: db, clock: clk, repos: repos, audit: audit, access: access},
		Assignments:  &AssignmentManager{db: db, clock: clk, repos: repos, audit: audit, access: access},
		Translations: &TranslationManager{db: db, clock: clk, repos: repos, audit: audit, access: access},
		Reviews:      &ReviewManager{db: db, clock: clk, repos: repos, audit: audit, access: access},
		Delivery:     &DeliveryManager{db: db, clock: clk, repos: repos, audit: audit, access: access},
		Retention:    &RetentionManager{db: db, clock: clk, repos: repos, audit: audit, access: access},
		Queries:      &Queries{clock: clk, repos: repos, access: access},
		Terminology:  &TerminologyManager{db: db, clock: clk, repos: repos, audit: audit, access: access},
	}
}

type RequestMeta struct {
	RequestID      string
	IdempotencyKey string
	Method         string
	Path           string
}
