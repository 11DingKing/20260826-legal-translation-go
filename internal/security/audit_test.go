package security

import (
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
)

func TestTokenGenerationAndHashing(t *testing.T) {
	t.Parallel()
	plain, hash, err := NewToken()
	if err != nil {
		t.Fatalf("NewToken() error: %v", err)
	}
	if len(plain) < 40 {
		t.Fatalf("token length = %d, want at least 40", len(plain))
	}
	if len(hash) != 64 {
		t.Fatalf("token hash length = %d, want 64", len(hash))
	}
	if got := HashToken(plain); got != hash {
		t.Fatalf("HashToken(plain) = %q, want %q", got, hash)
	}
	secondPlain, secondHash, err := NewToken()
	if err != nil {
		t.Fatalf("second NewToken() error: %v", err)
	}
	if secondPlain == plain || secondHash == hash {
		t.Fatal("independent token generation produced a duplicate")
	}
}

func TestContentDigestIsFramedAndDeterministic(t *testing.T) {
	t.Parallel()
	first := ContentDigest("ab", "c")
	second := ContentDigest("a", "bc")
	if first == second {
		t.Fatal("framed digest collided for differently partitioned values")
	}
	if got := ContentDigest("ab", "c"); got != first {
		t.Fatalf("digest is not deterministic: first=%s second=%s", first, got)
	}
	if len(first) != 64 {
		t.Fatalf("digest length = %d, want 64", len(first))
	}
}

func TestAuditChainSealingAndVerification(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	first, err := SealAudit(domain.AuditEvent{ID: "aud_1", Sequence: 1, ActorID: "usr_1", CaseID: "cas_1",
		ObjectType: "case", ObjectID: "cas_1", Action: "case_accept", Result: "success",
		RequestID: "req_1", Details: `{"documents":2}`, CreatedAt: now})
	if err != nil {
		t.Fatalf("SealAudit(first) error: %v", err)
	}
	second, err := SealAudit(domain.AuditEvent{ID: "aud_2", Sequence: 2, ActorID: "usr_2", CaseID: "cas_1",
		ObjectType: "version", ObjectID: "ver_1", Action: "translation_submit", Result: "success",
		RequestID: "req_2", PreviousDigest: first.Digest, Details: `{"source_kind":"human"}`, CreatedAt: now.Add(time.Minute)})
	if err != nil {
		t.Fatalf("SealAudit(second) error: %v", err)
	}
	events := []domain.AuditEvent{first, second}
	if err := VerifyAuditChain(events); err != nil {
		t.Fatalf("VerifyAuditChain() error: %v", err)
	}
	if first.Digest == second.Digest {
		t.Fatal("distinct chained events have identical digests")
	}
}

func TestAuditChainDetectsTampering(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	first, _ := SealAudit(domain.AuditEvent{ID: "aud_1", Sequence: 1, ObjectType: "case", ObjectID: "cas_1",
		Action: "created", Result: "success", RequestID: "req_1", Details: `{}`, CreatedAt: now})
	second, _ := SealAudit(domain.AuditEvent{ID: "aud_2", Sequence: 2, ObjectType: "case", ObjectID: "cas_1",
		Action: "assigned", Result: "success", RequestID: "req_2", PreviousDigest: first.Digest,
		Details: `{}`, CreatedAt: now.Add(time.Second)})
	tests := []struct {
		name   string
		mutate func([]domain.AuditEvent)
	}{
		{name: "details changed", mutate: func(events []domain.AuditEvent) { events[0].Details = `{"changed":true}` }},
		{name: "link changed", mutate: func(events []domain.AuditEvent) { events[1].PreviousDigest = "wrong" }},
		{name: "digest changed", mutate: func(events []domain.AuditEvent) { events[1].Digest = "0000" }},
		{name: "order changed", mutate: func(events []domain.AuditEvent) { events[0], events[1] = events[1], events[0] }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			events := []domain.AuditEvent{first, second}
			test.mutate(events)
			if err := VerifyAuditChain(events); err == nil {
				t.Fatal("VerifyAuditChain() accepted tampered events")
			}
		})
	}
}

func TestSealAuditRequiresIdentityFields(t *testing.T) {
	t.Parallel()
	base := domain.AuditEvent{ID: "aud", Sequence: 1, ObjectType: "case", ObjectID: "cas", Action: "action",
		Result: "success", RequestID: "req", Details: `{}`, CreatedAt: time.Now()}
	mutations := []func(*domain.AuditEvent){
		func(e *domain.AuditEvent) { e.ID = "" },
		func(e *domain.AuditEvent) { e.ObjectType = "" },
		func(e *domain.AuditEvent) { e.ObjectID = "" },
		func(e *domain.AuditEvent) { e.Action = "" },
		func(e *domain.AuditEvent) { e.Result = "" },
		func(e *domain.AuditEvent) { e.RequestID = "" },
	}
	for index, mutate := range mutations {
		event := base
		mutate(&event)
		if _, err := SealAudit(event); err == nil {
			t.Errorf("mutation %d unexpectedly sealed", index)
		}
	}
}

func TestNewIDUsesPrefixAndUniqueEntropy(t *testing.T) {
	t.Parallel()
	seen := make(map[string]struct{})
	for index := 0; index < 100; index++ {
		id, err := NewID("cas")
		if err != nil {
			t.Fatalf("NewID() error: %v", err)
		}
		if len(id) != len("cas_")+32 || id[:4] != "cas_" {
			t.Fatalf("unexpected ID format: %q", id)
		}
		if _, exists := seen[id]; exists {
			t.Fatalf("duplicate ID generated: %s", id)
		}
		seen[id] = struct{}{}
	}
}
