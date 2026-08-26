package service

import (
	"sync"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
)

type principalCache struct {
	mu      sync.RWMutex
	entries map[string]domain.Principal
}

func (c *principalCache) lookup(tokenHash string) (domain.Principal, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	principal, ok := c.entries[tokenHash]
	return principal, ok
}

func (c *principalCache) remember(tokenHash string, principal domain.Principal) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]domain.Principal)
	}
	c.entries[tokenHash] = principal
}
