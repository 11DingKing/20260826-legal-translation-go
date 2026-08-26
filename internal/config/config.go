package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr              string
	DatabasePath      string
	SessionTTL        time.Duration
	WorkerPoll        time.Duration
	WorkerLease       time.Duration
	WorkerConcurrency int
	BootstrapEmail    string
	BootstrapPassword string
}

func Load() (Config, error) {
	cfg := Config{
		Addr:              env("LEGAL_ADDR", ":8080"),
		DatabasePath:      env("LEGAL_DATABASE_PATH", "./data/legal_translation.db"),
		BootstrapEmail:    strings.ToLower(strings.TrimSpace(env("LEGAL_BOOTSTRAP_EMAIL", "admin@example.invalid"))),
		BootstrapPassword: env("LEGAL_BOOTSTRAP_PASSWORD", ""),
		WorkerConcurrency: 2,
	}
	var err error
	if cfg.SessionTTL, err = duration("LEGAL_SESSION_TTL", 8*time.Hour); err != nil {
		return Config{}, err
	}
	if cfg.WorkerPoll, err = duration("LEGAL_WORKER_POLL", 250*time.Millisecond); err != nil {
		return Config{}, err
	}
	if cfg.WorkerLease, err = duration("LEGAL_WORKER_LEASE", 30*time.Second); err != nil {
		return Config{}, err
	}
	if raw := os.Getenv("LEGAL_WORKER_CONCURRENCY"); raw != "" {
		cfg.WorkerConcurrency, err = strconv.Atoi(raw)
		if err != nil || cfg.WorkerConcurrency < 1 || cfg.WorkerConcurrency > 32 {
			return Config{}, fmt.Errorf("LEGAL_WORKER_CONCURRENCY: expected integer between 1 and 32")
		}
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.Addr) == "" {
		return errors.New("listen address is required")
	}
	if strings.TrimSpace(c.DatabasePath) == "" {
		return errors.New("database path is required")
	}
	if c.SessionTTL < time.Minute {
		return errors.New("session TTL must be at least one minute")
	}
	if c.WorkerPoll <= 0 || c.WorkerLease <= c.WorkerPoll {
		return errors.New("worker lease must be greater than poll interval")
	}
	if !strings.Contains(c.BootstrapEmail, "@") {
		return errors.New("bootstrap email is invalid")
	}
	if len(c.BootstrapPassword) < 12 {
		return errors.New("bootstrap password must contain at least 12 characters")
	}
	return nil
}

func env(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

func duration(key string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s: expected positive duration", key)
	}
	return d, nil
}
