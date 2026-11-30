package runtime

import (
	"sort"
	"testing"
)

// TestTypeDictCoverage checks every callable entry of CPython's builtin types' dicts that warp has
// the type of runs on an implementation (docs/56 §7.60).
func TestTypeDictCoverage(t *testing.T) {
	missing := missingTypeEntries()
	names := make([]string, 0, len(missing))
	for n := range missing {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		t.Errorf("%s: %v", n, missing[n])
	}
}
