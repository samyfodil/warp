//go:build amd64 || arm64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// runCensus runs src with machine code and the handoff census: its result as a string, and how many
// handoffs and in-place Go calls have a key containing any of keys.
func runCensus(t *testing.T, src string, keys ...string) (string, int) {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), WithNative(), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for k, c := range v.HandoffCensus() {
		for _, key := range keys {
			if strings.Contains(k, key) {
				n += c
				break
			}
		}
	}
	return v.ToString(got), n
}

// TestCoreArraySpecies: slice and splice of a plain array make their answer in machine code while the
// realm's Array species protector stands (arrSpeciesProven), and a subclass, an own constructor and a
// replaced @@species still make theirs.
//
// Ablate: make arrSpeciesProven answer false; every slice asks Go for its species (GOCALL).
func TestCoreArraySpecies(t *testing.T) {
	got, n := runCensus(t, `var a = [1, 2, 3, 4, 5, 6], s = 0;
for (var i = 0; i < 2000; i++) { var b = a.slice(1, 4); s += b.length + b[0]; var c = [7, 8, 9, 10]; s += c.splice(1, 2).length + c.length; }
class Sub extends Array {}
var x = Sub.from([1, 2, 3]), y = [1, 2, 3];
y.constructor = Sub;
var r = [s, x.slice(1) instanceof Sub, x.splice(0, 1) instanceof Sub, y.slice(1) instanceof Sub, y.splice(0, 1) instanceof Sub];
Object.defineProperty(Array, Symbol.species, { get: function () { return Sub; } });
r.push([1, 2].slice(1) instanceof Sub, [1, 2].splice(0, 1) instanceof Sub);
r.join()`, "slice", "splice", "BUILTINFOLD")
	if want := "18000,true,true,true,true,true,true"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if n > 20 {
		t.Errorf("%d of 4000 slices and splices left to Go", n)
	}
}

// TestCoreSplice: splice removing, inserting and both, at either end, with numbers, strings and
// objects, matches the spec, in machine code (arraySplice) for a dense array.
//
// The 400 inserts of a string into an array of doubles are Go's: the cell changes format.
//
// Ablate: drop ArraySplice's registration; every splice is Go's.
func TestCoreSplice(t *testing.T) {
	got, n := runCensus(t, `var out = [];
for (var i = 0; i < 400; i++) {
  var a = [1, 2, 3, 4, 5];
  var d = [a.splice(1, 2), a.splice(-1), a.splice(0, 0, 'x', {}), a.splice(1, 1, 9, 8, 7), a.splice(2), a.splice(), a.splice(0, Infinity, 1.5)];
  if (i == 0) out.push(JSON.stringify(d), JSON.stringify(a));
}
var b = []; for (var j = 0; j < 300; j++) b.splice(b.length >> 1, 0, j);
out.push(b.length, b[0], b[150], b[299]);
out.join('|')`, "splice")
	if want := `[[2,3],[5],[],[{}],[8,7,1,4],[],["x",9]]|[1.5]|300|1|298|0`; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if n > 420 {
		t.Errorf("%d of 3100 splices left to Go", n)
	}
}

// TestCoreCallSpread: f(...a) and f(x, ...a) past the fixed-arity arms run in machine code
// (HandCallSpread) for JavaScript and host callees, with packed, double, integer and mixed arrays;
// holes and more arguments than the frame keeps room for are Go's, and agree.
//
// Ablate: make OpCallSpread's template hand off; every spread call is Go's.
func TestCoreCallSpread(t *testing.T) {
	got, n := runCensus(t, `function rest(...r) { return r.length + r.join('|'); }
function g(a, b, c, d, e, f) { return a + b + c + d + e + f; }
var arrs = [[1, 2, 3, 4, 5, 6], [1.5, 2, 3, 4, 5, 6], ['a', 'b', null, {}, 5, 6]], r = [];
var t = 0;
for (var i = 0; i < 1000; i++) for (var j = 0; j < arrs.length; j++) { t += rest(...arrs[j]).length + rest(0, ...arrs[j]).length + Math.max(...arrs[0]); if (j < 2) t += g(...arrs[j]); }
var p = []; p.push(...arrs[2]);
r.push(t, p.length, rest(...[, 1, 2, 3, 4, 5]), rest(...new Array(20).fill(2)).length, g(1, ...arrs[1]));
r.join()`, "CALLSPREAD")
	if want := "168500,6,6|1|2|3|4|5,41,16.5"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if n > 20 {
		t.Errorf("%d of 11000 spread calls left to Go", n)
	}
}
