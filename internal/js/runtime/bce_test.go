//go:build amd64 || arm64

package runtime

// Tri-diff regression tests for the check-folding pass (foldAll in internal/compile/intspine.go): each shape runs on all three tiers and must agree.
// The shapes pin the fold's boundary conditions: the roundtrip identity fold on array accesses (in-range, at-length, past-length, holes), the folds that must REFUSE (fractional indices, dynamic values, may-uninit conditions, mid-loop length mutation), and range-proven compares under a loop clamp.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestRunNativeBCE(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// The headline: dense in-range reads/writes (roundtrip check folds, bounds stay).
		{"array read loop", "(function(){ var a = [1,2,3,4,5,6,7,8]; var s = 0; for (var i = 0; i < 100; i = i + 1) { s = s + (a[i & 7] - 0); } return s })()", value.Number(442)},
		{"array write loop", "(function(){ var a = [0,0,0,0,0,0,0,0]; for (var i = 0; i < 100; i = i + 1) { a[i & 7] = i; } return a[7] })()", value.Number(95)},
		// Index exactly at len and past len: the (unfolded) len check must still route
		// to the miss arm — undefined-typed reads coerce to NaN through `- 0`… use
		// membership instead to keep the result exact.
		{"read at length", "(function(){ var a = [1,2,3]; var u = 0; for (var i = 0; i < 5; i = i + 1) { if (a[i] === undefined) { u = u + 1; } } return u })()", value.Number(2)},
		{"write past length extends", "(function(){ var a = [0]; for (var i = 0; i < 6; i = i + 1) { a[i] = i; } return a.length + a[5] })()", value.Number(11)},
		// len shrunk by a service mid-loop: reads beyond the new length must see undefined.
		{"length shrunk mid-loop", "(function(){ var a = [1,2,3,4,5,6,7,8]; var u = 0; for (var i = 0; i < 8; i = i + 1) { if (i == 2) { a.length = 4; } if (a[i & 7] === undefined) { u = u + 1; } } return u })()", value.Number(4)},
		// A hole forces the miss arm (proto-chain read) — the hole guard must survive.
		{"hole read", "(function(){ var a = [1,2,3,4]; delete a[2]; var s = 0; for (var i = 0; i < 4; i = i + 1) { if (a[i] === undefined) { s = s + 1; } } return s })()", value.Number(1)},
		// Sparse write forcing the miss arm each pass.
		{"sparse write", "(function(){ var a = []; a[1000] = 1; for (var i = 0; i < 5; i = i + 1) { a[i + 500] = i; } return a[504] + a[1000] })()", value.Number(5)},
		// Fractional index: the integer roundtrip check is LIVE (fails at runtime) and
		// must not fold — a[0.5] goes to the service and reads a non-element key.
		{"fractional index", "(function(){ var a = [7,8]; a[0.5] = 3; var s = 0; for (var i = 0; i < 2; i = i + 0.5) { s = s + (a[i] - 0 || 0); } return s })()", value.Number(18)},
		// Negative-to-positive band results: (i-5)&7 wraps through ToInt32 — the band
		// output is still a valid u32 index; the roundtrip fold must stay exact.
		{"negative band", "(function(){ var a = [0,1,2,3,4,5,6,7]; var s = 0; for (var i = 0; i < 10; i = i + 1) { s = s + a[(i - 5) & 7]; } return s })()", value.Number(35)},
		// Reflexive compares (the value-identity rule beyond the roundtrip shape).
		{"i less than i", "(function(){ var c = 0; for (var i = 0; i < 5; i = i + 1) { if (i < i) { c = c + 1; } } return c })()", value.Number(0)},
		{"i lesseq i", "(function(){ var c = 0; for (var i = 0; i < 5; i = i + 1) { if (i <= i) { c = c + 1; } } return c })()", value.Number(5)},
		// Range-proven const compares under the loop clamp: i<2000 always true under
		// i<1000; i<500 data-dependent; 1000<i always false.
		{"range fold true", "(function(){ var c = 0; for (var i = 0; i < 1000; i = i + 1) { if (i < 2000) { c = c + 1; } } return c })()", value.Number(1000)},
		{"range no fold", "(function(){ var c = 0; for (var i = 0; i < 1000; i = i + 1) { if (i < 500) { c = c + 1; } } return c })()", value.Number(500)},
		{"range fold false", "(function(){ var c = 0; for (var i = 0; i < 1000; i = i + 1) { if (1000 < i) { c = c + 1; } } return c })()", value.Number(0)},
		// The folded bool consumed as a VALUE (fconst must be bit-exact 0/1, not a raw int).
		{"folded compare as value", "(function(){ var s = 0; for (var i = 0; i < 5; i = i + 1) { s = s + (i <= i ? 2 : 1); } return s })()", value.Number(10)},
		// The folded bool stored and returned AS A BOOLEAN (kind staging must survive).
		{"folded compare boxed", "(function(){ var b = false; for (var i = 0; i < 3; i = i + 1) { b = (i <= i); } return b })()", value.Bool(true)},
		// Loop guard itself must never fold (would be an infinite/zero loop).
		{"guard survives", "(function(){ var i = 0; for (; i < 3; i = i + 1) {} return i })()", value.Number(3)},
		// ── no length check on the inline paths (INV-READ) ──
		// Shrink abandons the dense tail: stale values must be unreadable (the cap gate).
		{"shrink then read stale", "(function(){ var a = [1,2,3,4,5,6,7,8]; a.length = 3; var u = 0; for (var i = 0; i < 8; i = i + 1) { if (a[i] === undefined) { u = u + 1; } } return u })()", value.Number(5)},
		// Shrink then write past the new end: must extend through the service, never
		// resurrect abandoned slots (a[3]/a[4] stay undefined, length becomes 6).
		{"shrink then write", "(function(){ var a = [1,2,3,4,5,6,7,8]; a.length = 3; a[5] = 9; return a.length + (a[3] === undefined ? 10 : 0) + (a[4] === undefined ? 100 : 0) + a[5] })()", value.Number(125)},
		// Write at exactly length in a loop: every store extends (hole/cap miss → service).
		{"append loop", "(function(){ var a = []; for (var i = 0; i < 6; i = i + 1) { a[a.length] = i; } return a.length + a[5] })()", value.Number(11)},
		// new Array(n) is length-only (cap 0): every read misses via the cap gate.
		{"new array read", "(function(){ var a = new Array(5); var u = 0; for (var i = 0; i < 5; i = i + 1) { if (a[i] === undefined) { u = u + 1; } } return u + a.length })()", value.Number(10)},
		// A hole write routes to the SERVICE via the hole guard (not the length check),
		// and OrdinarySet consults the proto chain: the inherited setter runs (arraySetInherited).
		{"hole write proto setter", "(function(){ var a = [1,2,3]; delete a[1]; var hit = 0; Object.defineProperty(Array.prototype, '1', { set: function(v){ hit = v; }, configurable: true }); for (var i = 0; i < 3; i = i + 1) { a[1] = 7; } delete Array.prototype[1]; return hit })()", value.Number(7)},
		// The setter also intercepts EXTENDING writes — and the length must NOT change.
		{"extend write proto setter", "(function(){ var a = [1]; var hit = 0; Object.defineProperty(Array.prototype, '3', { set: function(v){ hit = v; }, configurable: true }); a[3] = 9; delete Array.prototype[3]; return hit * 10 + a.length })()", value.Number(91)},
		// An inherited WRITABLE data property (dense element on Array.prototype) shadows
		// onto the receiver — the proto's element is untouched.
		{"inherited data shadows", "(function(){ Array.prototype[1] = 5; var a = [1,,3]; a[1] = 7; var p = Array.prototype[1]; delete Array.prototype[1]; return a[1] * 10 + p })()", value.Number(75)},
		// An inherited NON-WRITABLE index data property blocks the write (sloppy no-op).
		{"inherited readonly blocks", "(function(){ Object.defineProperty(Array.prototype, '1', { value: 5, writable: false, configurable: true }); var a = [1,,3]; a[1] = 7; var got = a[1]; delete Array.prototype[1]; return got })()", value.Number(5)},
		// A non-writable attributed element rejects the inline overwrite (ElemDesc guard).
		{"readonly element write", "(function(){ var a = [1,2,3]; Object.defineProperty(a, '1', { value: 5, writable: false }); for (var i = 0; i < 3; i = i + 1) { a[1] = 9; } return a[1] })()", value.Number(5)},
		// [[DefineOwnProperty]] never consults the proto chain: defining an index that an ancestor holds NON-WRITABLE must still succeed (15.2.3.6-4-192).
		{"define ignores inherited readonly", "(function(){ Object.defineProperty(Array.prototype, '0', { value: 11, configurable: true }); var a = []; Object.defineProperty(a, '0', { value: 12, configurable: false }); var r = (a[0] === 12 && Array.prototype[0] === 11) ? 1 : 0; delete Array.prototype[0]; return r })()", value.Number(1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil { // new Array / defineProperty / Array.prototype shapes
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			bc := run()
			nat := run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}
