package url_test

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// The URL getters pathname, search, hash and searchParams across the changes that move them.
func TestGettersHot(t *testing.T) { nodetest.Check(t, "testdata/getters_hot.js", nil) }

// TestGettersKernel: the URL getters answer in machine code from the fields a first read cached
// (js.FastFieldRead), and the reads the fields do not answer (the first after each change, the
// warm-up's) call the getter in place: of the 120,000 reads of testdata/getters_hot.js, a handful
// at most hand off.
func TestGettersKernel(t *testing.T) {
	var vm *js.Runtime
	res := nodetest.Exec(t, "testdata/getters_hot.js", func(r *js.Runtime) error { vm = r; return nil }, js.WithHandoffCensus())
	if res.Err != nil || res.Code != 0 {
		t.Fatalf("exit %d: %v\n%s", res.Code, res.Err, res.Stderr)
	}
	n := 0
	for op, c := range vm.HandoffCensus() {
		if strings.HasPrefix(op, "GETPROP") && (strings.HasSuffix(op, ".pathname") || strings.HasSuffix(op, ".search") ||
			strings.HasSuffix(op, ".hash") || strings.HasSuffix(op, ".searchParams")) {
			n += c
		}
	}
	if n > 5 {
		t.Fatalf("%d URL getter reads handed off, want at most 5", n)
	}
}
