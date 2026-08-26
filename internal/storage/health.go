package storage

import (
	"context"
	"fmt"
	"time"
)

type Health struct {
	Ready         bool          `json:"ready"`
	SchemaVersion int           `json:"schema_version"`
	Latency       time.Duration `json:"latency"`
	Error         string        `json:"error,omitempty"`
}

func (d *Database) Health(ctx context.Context) Health {
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	health := Health{}
	if err := d.Ping(ctx); err != nil {
		health.Error = err.Error()
		health.Latency = time.Since(started)
		return health
	}
	version, err := d.SchemaVersion(ctx)
	if err != nil {
		health.Error = fmt.Sprintf("schema: %v", err)
		health.Latency = time.Since(started)
		return health
	}
	health.Ready = version > 0
	health.SchemaVersion = version
	health.Latency = time.Since(started)
	return health
}
