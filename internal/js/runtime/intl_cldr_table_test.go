package runtime

import (
	"fmt"
	"slices"
	"sync"
	"testing"
)

// TestCLDRTableKeys checks each table's keys are sorted, as get's search needs, and are what it
// builds: every key builds an entry, kept for the next get, and a tag outside them misses with no
// build, the first time and the next.
func TestCLDRTableKeys(t *testing.T) {
	checkCLDRTable(t, "nfCLDRLocales", &nfCLDRLocales)
	checkCLDRTable(t, "nfCLDRRegional", &nfCLDRRegional)
	checkCLDRTable(t, "lfCLDRLocales", &lfCLDRLocales)
	checkCLDRTable(t, "nfCLDRCurrencyNames", &nfCLDRCurrencyNames)
}

func checkCLDRTable[T any](t *testing.T, name string, c *cldrTable[T]) {
	if !slices.IsSorted(c.keys) || len(slices.Compact(slices.Clone(c.keys))) != len(c.keys) {
		t.Fatalf("%s: keys not sorted and distinct", name)
	}
	for _, k := range c.keys {
		d, ok := c.get(k)
		if !ok || d == nil {
			t.Fatalf("%s: no entry for its key %q", name, k)
		}
		if again, _ := c.get(k); again != d {
			t.Fatalf("%s: %q built again", name, k)
		}
	}
	build := c.build
	defer func() { c.build = build }()
	c.build = func(tag string) *T {
		t.Fatalf("%s: built %q", name, tag)
		return nil
	}
	for range 2 {
		for _, tag := range []string{"en-US", "zz", "", "de-AT-u-nu-latn"} {
			if _, ok := c.get(tag); ok && !slices.Contains(c.keys, tag) {
				t.Fatalf("%s: an entry for %q, not one of its keys", name, tag)
			}
		}
	}
}

// TestCLDRTableMissesBounded checks a table remembers at most cldrMisses tags outside its keys, and
// still answers each miss past them.
func TestCLDRTableMissesBounded(t *testing.T) {
	c := cldrTable[string]{keys: []string{"a"}, build: func(tag string) *string { return &tag }}
	for i := range 3 * cldrMisses {
		if _, ok := c.get(fmt.Sprint("x", i)); ok {
			t.Fatalf("an entry for x%d", i)
		}
	}
	if n := len(*c.got.Load()); n != cldrMisses {
		t.Fatalf("%d tags remembered, want %d", n, cldrMisses)
	}
	if d, ok := c.get("a"); !ok || *d != "a" {
		t.Fatal("no entry for its key after the misses")
	}
}

// TestCLDRTableConcurrent gets every tag of a fresh table from several goroutines at once: each is
// built once, and every goroutine sees the one entry.
func TestCLDRTableConcurrent(t *testing.T) {
	keys := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	var mu sync.Mutex
	builds := map[string]int{}
	c := cldrTable[string]{keys: keys, build: func(tag string) *string {
		mu.Lock()
		builds[tag]++
		mu.Unlock()
		s := tag
		return &s
	}}
	var wg sync.WaitGroup
	seen := make([][]*string, 8)
	for g := range seen {
		wg.Go(func() {
			for _, k := range append(slices.Clone(keys), "x", "a-b") {
				if d, ok := c.get(k); ok {
					seen[g] = append(seen[g], d)
				}
			}
		})
	}
	wg.Wait()
	for k, n := range builds {
		if n != 1 {
			t.Errorf("%q built %d times", k, n)
		}
	}
	for g := range seen {
		if !slices.Equal(seen[g], seen[0]) || len(seen[g]) != len(keys) {
			t.Fatalf("goroutine %d saw %v, goroutine 0 %v", g, seen[g], seen[0])
		}
	}
}
