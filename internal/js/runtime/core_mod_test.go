//go:build amd64 || arm64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestCoreModulo: % of two integers below 2^62 in magnitude is the kernel's, the remainder taking the
// dividend's sign, -0 among them, and NaN for a zero divisor; a fraction, an infinity or NaN is Go's
// and answers the same way.
//
// Ablate: make handArith's mod hand off; every % is Go's.
func TestCoreModulo(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), WithNative(), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, `var cases = [[7, 3, 1], [-7, 3, -1], [7, -3, 1], [-7, -3, -1], [6, 3, 0],
  [-6, 3, -0], [0, 5, 0], [-0, 5, -0], [5, 0, NaN], [5, -0, NaN], [0, 0, NaN], [5.5, 2, 1.5], [-5.5, 2, -1.5],
  [Infinity, 3, NaN], [3, Infinity, 3], [NaN, 2, NaN], [2 ** 61, 7, 2], [2 ** 62, 7, 4], [-(2 ** 61), 1000, -952],
  [true, 2, 1], [null, 3, 0], [undefined, 3, NaN], [7, true, 0], [2 ** 53, 10, 2]];
function mod(a, b) { return a % b; }
var bad = cases.filter(function (c) { return !Object.is(mod(c[0], c[1]), c[2]); }).map(function (c) { return c.join('%'); });
var ok = 0;
for (var i = 0; i < 300; i++) {
  if (i % 7 === i - Math.trunc(i / 7) * 7 && -i % 5 === -(i - Math.trunc(i / 5) * 5) && (i - 150) % 13 === (i - 150) - Math.trunc((i - 150) / 13) * 13) ok++;
}
bad.join() + '|' + ok`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s, want := v.ToString(got), "|300"; s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
	mods := 0
	for k, c := range v.HandoffCensus() {
		if strings.HasPrefix(k, "MOD") {
			mods += c
		}
	}
	if mods > 30 {
		t.Errorf("%d of 924 %% left to Go", mods)
	}
}
