package config

import (
	"strings"
	"testing"
	"time"
)

func validConfig() Config {
	return Config{Addr: ":8080", DatabasePath: "./data/test.db", SessionTTL: time.Hour,
		WorkerPoll: 100 * time.Millisecond, WorkerLease: time.Second, WorkerConcurrency: 2,
		BootstrapEmail: "admin@example.invalid", BootstrapPassword: "correct-horse-battery"}
}

func TestConfigValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{name: "valid", mutate: func(*Config) {}},
		{name: "empty address", mutate: func(c *Config) { c.Addr = " " }, want: "listen address"},
		{name: "empty database", mutate: func(c *Config) { c.DatabasePath = "" }, want: "database path"},
		{name: "short session", mutate: func(c *Config) { c.SessionTTL = 30 * time.Second }, want: "session TTL"},
		{name: "zero worker poll", mutate: func(c *Config) { c.WorkerPoll = 0 }, want: "worker lease"},
		{name: "lease equals poll", mutate: func(c *Config) { c.WorkerLease = c.WorkerPoll }, want: "worker lease"},
		{name: "invalid email", mutate: func(c *Config) { c.BootstrapEmail = "admin" }, want: "bootstrap email"},
		{name: "short password", mutate: func(c *Config) { c.BootstrapPassword = "short" }, want: "bootstrap password"},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			cfg := validConfig()
			test.mutate(&cfg)
			err := cfg.Validate()
			if test.want == "" && err != nil {
				t.Fatalf("Validate() unexpected error: %v", err)
			}
			if test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("Validate() error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestLoadUsesDefaults(t *testing.T) {
	keys := []string{"LEGAL_ADDR", "LEGAL_DATABASE_PATH", "LEGAL_SESSION_TTL", "LEGAL_WORKER_POLL",
		"LEGAL_WORKER_LEASE", "LEGAL_WORKER_CONCURRENCY", "LEGAL_BOOTSTRAP_EMAIL", "LEGAL_BOOTSTRAP_PASSWORD"}
	for _, key := range keys {
		t.Setenv(key, "")
	}
	// An explicitly empty value differs from an absent value, so restore fields whose defaults must be tested.
	t.Setenv("LEGAL_ADDR", ":8080")
	t.Setenv("LEGAL_DATABASE_PATH", "./data/legal_translation.db")
	t.Setenv("LEGAL_BOOTSTRAP_EMAIL", "admin@example.invalid")
	t.Setenv("LEGAL_BOOTSTRAP_PASSWORD", "change-me-now")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Addr != ":8080" || cfg.DatabasePath != "./data/legal_translation.db" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.SessionTTL != 8*time.Hour || cfg.WorkerPoll != 250*time.Millisecond || cfg.WorkerLease != 30*time.Second {
		t.Fatalf("unexpected duration defaults: %+v", cfg)
	}
	if cfg.WorkerConcurrency != 2 {
		t.Fatalf("WorkerConcurrency = %d, want 2", cfg.WorkerConcurrency)
	}
}

func TestLoadParsesEnvironment(t *testing.T) {
	t.Setenv("LEGAL_ADDR", "127.0.0.1:9090")
	t.Setenv("LEGAL_DATABASE_PATH", "/tmp/legal-test.db")
	t.Setenv("LEGAL_SESSION_TTL", "45m")
	t.Setenv("LEGAL_WORKER_POLL", "2s")
	t.Setenv("LEGAL_WORKER_LEASE", "20s")
	t.Setenv("LEGAL_WORKER_CONCURRENCY", "7")
	t.Setenv("LEGAL_BOOTSTRAP_EMAIL", "  ADMIN@EXAMPLE.INVALID ")
	t.Setenv("LEGAL_BOOTSTRAP_PASSWORD", "long-enough-password")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Addr != "127.0.0.1:9090" || cfg.DatabasePath != "/tmp/legal-test.db" {
		t.Fatalf("unexpected address or database: %+v", cfg)
	}
	if cfg.SessionTTL != 45*time.Minute || cfg.WorkerPoll != 2*time.Second || cfg.WorkerLease != 20*time.Second {
		t.Fatalf("unexpected parsed durations: %+v", cfg)
	}
	if cfg.WorkerConcurrency != 7 || cfg.BootstrapEmail != "admin@example.invalid" {
		t.Fatalf("unexpected concurrency or normalized email: %+v", cfg)
	}
}

func TestLoadRejectsMalformedEnvironment(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
		want  string
	}{
		{name: "session duration", key: "LEGAL_SESSION_TTL", value: "later", want: "LEGAL_SESSION_TTL"},
		{name: "negative poll", key: "LEGAL_WORKER_POLL", value: "-1s", want: "LEGAL_WORKER_POLL"},
		{name: "zero lease", key: "LEGAL_WORKER_LEASE", value: "0s", want: "LEGAL_WORKER_LEASE"},
		{name: "non numeric workers", key: "LEGAL_WORKER_CONCURRENCY", value: "many", want: "LEGAL_WORKER_CONCURRENCY"},
		{name: "too many workers", key: "LEGAL_WORKER_CONCURRENCY", value: "33", want: "LEGAL_WORKER_CONCURRENCY"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("LEGAL_ADDR", ":8080")
			t.Setenv("LEGAL_DATABASE_PATH", "./test.db")
			t.Setenv("LEGAL_SESSION_TTL", "8h")
			t.Setenv("LEGAL_WORKER_POLL", "250ms")
			t.Setenv("LEGAL_WORKER_LEASE", "30s")
			t.Setenv("LEGAL_WORKER_CONCURRENCY", "2")
			t.Setenv("LEGAL_BOOTSTRAP_EMAIL", "admin@example.invalid")
			t.Setenv("LEGAL_BOOTSTRAP_PASSWORD", "change-me-now")
			t.Setenv(test.key, test.value)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Load() error = %v, want substring %q", err, test.want)
			}
		})
	}
}
