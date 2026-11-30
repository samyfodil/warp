package eventloop_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// traceSync and tracePromise make no host function per call: the table of the Runtime's host
// functions does not grow with the calls (Bind makes the bound function from a shared one).
func TestDiagnosticsChannelNoHostFunctionPerCall(t *testing.T) {
	setup := func(r *js.Runtime) error {
		count, err := r.NewFunction("hostFunctionCount", func(js.FunctionCall) (js.Value, error) {
			return r.ToValue(r.HostFunctionCount())
		})
		if err != nil {
			return err
		}
		return r.Set("hostFunctionCount", count)
	}
	const want = "traceSync 200 199 0\ntracePromise 19900 0\ntracePromise rejected 0\n"
	for _, tier := range nodetest.Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			if got := nodetest.Run(t, "testdata/diagch_funcs.js", setup, tier.Opts...); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}
