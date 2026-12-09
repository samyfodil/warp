package runtime

import (
	"strconv"
	"strings"
	"testing"
)

// The compiled-pattern cache, which outlives every VM, is bounded by its sources' bytes as well as
// by its entries: a pattern over a sixteenth of the bytes is not kept, and the cached sources never
// pass regexCacheBytes.
//
// Ablate: drop the two size checks from compileRegex — the long pattern stays cached, and the
// sources pass the bound.
func TestRegexCacheBoundedByBytes(t *testing.T) {
	long := strings.Repeat("a", regexCacheBytes/16+1)
	if _, err := compileRegex(long, 0); err != nil {
		t.Fatal(err)
	}
	regexCacheMu.Lock()
	_, kept := regexCache[regexCacheKey{long, reCompileOpts(0)}]
	regexCacheMu.Unlock()
	if kept {
		t.Fatalf("a pattern of %d bytes was cached", len(long))
	}
	for i := range 64 {
		if _, err := compileRegex(strconv.Itoa(i)+strings.Repeat("b", regexCacheBytes/32), 0); err != nil {
			t.Fatal(err)
		}
	}
	regexCacheMu.Lock()
	defer regexCacheMu.Unlock()
	sum := 0
	for k := range regexCache {
		sum += len(k.source)
	}
	if sum != regexCacheSize || sum > regexCacheBytes {
		t.Fatalf("the cached sources hold %d bytes, counted %d, bound %d", sum, regexCacheSize, regexCacheBytes)
	}
}
