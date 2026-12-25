package worker

import (
	"strings"
	"sync"

	"github.com/samyfodil/warp/hostos"
)

// mapEnv is node's MapKVStore: a worker's own environment, a copy of its parent's or the one its
// env option gave. A worker sharing it (SHARE_ENV) reads and writes it from its own goroutine. Its
// keys keep their insertion order, where node's (a C++ hash map's) follow the platform's hashing.
type mapEnv struct {
	mu   sync.Mutex
	keys []string
	m    map[string]string
}

func newMapEnv() *mapEnv { return &mapEnv{m: map[string]string{}} }

// cloneEnv is KVStore::Clone: a map store holding e's variables now.
func cloneEnv(e hostos.Env) *mapEnv {
	c := newMapEnv()
	for _, kv := range e.Environ() {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" { // Windows' per-drive working directories ("=C:=C:\")
			continue
		}
		c.Setenv(k, v)
	}
	return c
}

func (e *mapEnv) Environ() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]string, len(e.keys))
	for i, k := range e.keys {
		out[i] = k + "=" + e.m[k]
	}
	return out
}

func (e *mapEnv) LookupEnv(key string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	v, ok := e.m[key]
	return v, ok
}

func (e *mapEnv) Setenv(key, value string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.m[key]; !ok {
		e.keys = append(e.keys, key)
	}
	e.m[key] = value
	return nil
}

func (e *mapEnv) Unsetenv(key string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.m[key]; !ok {
		return nil
	}
	delete(e.m, key)
	for i, k := range e.keys {
		if k == key {
			e.keys = append(e.keys[:i], e.keys[i+1:]...)
			break
		}
	}
	return nil
}
