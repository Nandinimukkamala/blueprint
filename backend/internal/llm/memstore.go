package llm

import (
	"context"
	"sync"
)

// MemStore is an in-memory Store for tests and local tools.
type MemStore struct {
	mu    sync.Mutex
	cache map[string][]byte
	used  map[string]int64
	Gets  int
	Puts  int
}

func NewMemStore() *MemStore { return &MemStore{cache: map[string][]byte{}, used: map[string]int64{}} }

func (m *MemStore) LLMCacheGet(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Gets++
	b, ok := m.cache[key]
	return b, ok, nil
}

func (m *MemStore) LLMCachePut(_ context.Context, key string, b []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Puts++
	m.cache[key] = b
	return nil
}

func (m *MemStore) LLMAddUsage(_ context.Context, pid string, in, out int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.used[pid] += in + out
	return nil
}

func (m *MemStore) LLMTokensToday(_ context.Context, pid string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.used[pid], nil
}
