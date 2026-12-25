package runtime

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"
)

// cldrTable is a CLDR table of per-locale data built one locale at a time, as ICU loads a locale's
// resource bundle when it is first asked for: keys are the tags it holds, sorted, build makes a tag's
// entry, and each entry built is kept. Building every locale's entry when any was asked for held 18 MB
// for the one or two locales a page formats in.
type cldrTable[T any] struct {
	keys   []string
	build  func(tag string) *T
	mu     sync.Mutex
	got    atomic.Pointer[map[string]*T]
	misses atomic.Int32 // the tags outside keys got holds
}

// cldrMisses bounds the tags outside its keys a table remembers missing, of which a program's locale
// tags can make any number.
const cldrMisses = 256

// get is the entry for tag, false for a tag the table does not hold. A format call walks its locale's
// fallback chain through get, and most of the chain misses: the entries built and the misses found
// are read without the lock, which only a get that adds one takes, and a miss never builds.
func (c *cldrTable[T]) get(tag string) (*T, bool) {
	got := c.got.Load()
	if got != nil {
		if d, ok := (*got)[tag]; ok {
			return d, d != nil
		}
	}
	_, held := slices.BinarySearch(c.keys, tag)
	if !held && c.misses.Load() >= cldrMisses {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	got = c.got.Load()
	if got != nil {
		if d, ok := (*got)[tag]; ok {
			return d, d != nil
		}
	}
	var d *T
	switch {
	case held:
		d = c.build(tag)
	case c.misses.Load() >= cldrMisses:
		return nil, false
	default:
		c.misses.Add(1)
	}
	next := map[string]*T{}
	if got != nil {
		next = maps.Clone(*got)
	}
	next[tag] = d
	c.got.Store(&next)
	return d, held
}

// cldrCache memoizes a value derived from the CLDR tables per locale tag. A program's locale tags can
// be any number, so it keeps at most cldrMisses of them; a tag past that is derived on every call.
type cldrCache[V any] struct {
	m sync.Map
	n atomic.Int32
}

func (c *cldrCache[V]) get(key string, derive func() V) V {
	if v, ok := c.m.Load(key); ok {
		return v.(V)
	}
	v := derive()
	if c.n.Load() < cldrMisses {
		if _, loaded := c.m.LoadOrStore(key, v); !loaded {
			c.n.Add(1)
		}
	}
	return v
}
