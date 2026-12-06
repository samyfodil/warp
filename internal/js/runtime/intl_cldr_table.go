package runtime

import "sync"

// cldrTable is a CLDR table of per-locale data built one locale at a time, as ICU loads a locale's
// resource bundle when it is first asked for: build makes a locale's entry, nil for a tag the table
// does not hold, and each entry built is kept. Building every locale's entry when any was asked for
// held 18 MB for the one or two locales a page formats in.
type cldrTable[T any] struct {
	build func(tag string) *T
	mu    sync.Mutex
	got   map[string]*T
}

// get is the entry for tag.
func (c *cldrTable[T]) get(tag string) (*T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d, ok := c.got[tag]; ok {
		return d, true
	}
	d := c.build(tag)
	if d == nil {
		return nil, false
	}
	if c.got == nil {
		c.got = map[string]*T{}
	}
	c.got[tag] = d
	return d, true
}
