//go:build amd64 || arm64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestCoreNegate: -x of a Number is machine code's, -0 and the infinities among them; NaN, and a
// string, Boolean, null, undefined, object or BigInt operand, are Go's and answer the same way.
//
// Ablate: make OpNeg's template hand off; every negation is Go's.
func TestCoreNegate(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), WithNative(), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, `var cases = [[5, -5], [-5, 5], [0, -0], [-0, 0], [1.5, -1.5], [NaN, NaN],
  [Infinity, -Infinity], [-Infinity, Infinity], ['3', -3], [true, -1], [null, -0], [undefined, NaN],
  [{ valueOf: function () { return 2; } }, -2], [10n, -10n], [2 ** 53, -(2 ** 53)], [5e-324, -5e-324]];
function neg(x) { return -x; }
var bad = cases.filter(function (c) { return !Object.is(neg(c[0]), c[1]); }).map(function (c) { return String(c[0]); });
var s = 0;
for (var i = 0; i < 300; i++) s += -i;
bad.join() + '|' + s`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s, want := v.ToString(got), "|-44850"; s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
	negs := 0
	for k, c := range v.HandoffCensus() {
		if strings.HasPrefix(k, "NEG") {
			negs += c
		}
	}
	if negs > 20 {
		t.Errorf("%d of 316 negations left to Go", negs)
	}
}
