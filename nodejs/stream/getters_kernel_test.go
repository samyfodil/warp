package stream_test

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// TestStateGettersKernel: the stream flag getters answer in machine code (js.FastFieldTest): the
// hot reads of testdata/state_getters.js, about 120,000 of them, a Duplex's destroyed among them,, hand off for the few the Go getters
// answer while the code warms up.
func TestStateGettersKernel(t *testing.T) {
	var vm *js.Runtime
	res := nodetest.Exec(t, "testdata/state_getters.js", func(r *js.Runtime) error { vm = r; return nil }, js.WithHandoffCensus())
	if res.Err != nil || res.Code != 0 {
		t.Fatalf("exit %d: %v\n%s", res.Code, res.Err, res.Stderr)
	}
	n := 0
	for op, c := range vm.HandoffCensus() {
		if strings.HasPrefix(op, "GETPROP") && (strings.HasSuffix(op, ".destroyed") || strings.HasSuffix(op, ".writable") ||
			strings.HasSuffix(op, ".writableEnded") || strings.HasSuffix(op, ".closed") || strings.HasSuffix(op, ".readableEnded") ||
			strings.HasSuffix(op, ".writableFinished") || strings.HasSuffix(op, ".writableNeedDrain")) {
			n += c
		}
	}
	if n > 1500 {
		t.Fatalf("%d flag getter reads handed off, want at most 1500", n)
	}
}
