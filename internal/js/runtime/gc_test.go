package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func runGC(t *testing.T, heapBytes int, stress bool, src string) (float64, error) {
	t.Helper()
	m := mem.New(heapBytes, 1<<16)
	m.SetGCStress(stress)
	v := loadVM(t, m, src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		return 0, err
	}
	if !got.IsNumber() {
		t.Fatalf("%q: non-number result %v", src, got)
	}
	return got.Number(), nil
}

// TestGCReclaimsGarbage: programs that allocate far more transient garbage than the arena holds must
// complete, proving pressure-triggered collection reclaims the dead cells.
func TestGCReclaimsGarbage(t *testing.T) {
	const heap = 1 << 20 // garbage these allocate far exceeds this; only GC keeps them under the cap
	cases := []struct {
		name, src string
		want      float64
	}{
		{"string concat O(n^2)", `var s = ""; for (var i = 0; i < 4000; i++) s += "x"; s.length`, 4000},
		{"throwaway objects", `var o = { v: 0 }; for (var i = 1; i <= 5000; i++) o = { v: i }; o.v`, 5000},
		{"array churn", `var n = 0; for (var i = 0; i < 5000; i++) { var a = [i, i + 1, i + 2]; n = a[2]; } n`, 5001},
		{"error objects", `var c = 0; for (var i = 0; i < 3000; i++) { try { throw new Error("x" + i); } catch (e) { c++; } } c`, 3000},
		{"property-escape buildString-ish", `var c = 0; for (var i = 0; i < 2000; i++) { if (/\p{L}/u.test("a" + i + "z")) c++; } c`, 2000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runGC(t, heap, false, tc.src)
			if err != nil {
				t.Fatalf("%q: %v (GC should have reclaimed garbage)", tc.src, err)
			}
			if got != tc.want {
				t.Errorf("%q = %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}

// TestGCStress collects at EVERY safe point (every instruction) across feature areas. A missed root
// would sweep a still-live cell and corrupt the result (or panic) — so a correct result here is strong
// evidence the root set is complete. Deep recursion exercises the stack walk; generators/promises the
// heap-frame and microtask roots.
func TestGCStress(t *testing.T) {
	const heap = 1 << 20
	cases := []struct {
		name, src string
		want      float64
	}{
		{"closure counter", `var f = (function () { var x = 0; return function () { return ++x; }; })(); f(); f(); f()`, 3},
		{"deep recursion (stack walk)", `function fib(n) { return n < 2 ? n : fib(n - 1) + fib(n - 2); } fib(18)`, 2584},
		{"generator for-of", `function* g() { for (var i = 0; i < 40; i++) yield i; } var s = 0; for (var v of g()) s += v; s`, 780},
		{"array reduce", `var a = []; for (var i = 0; i < 150; i++) a.push(i); a.reduce(function (s, x) { return s + x; }, 0)`, 11175},
		{"object identity survives churn", `var o = { x: 7 }; var p = o; for (var i = 0; i < 300; i++) { var j = { y: i }; } (p === o && o.x === 7) ? 1 : 0`, 1},
		{"map", `var m = new Map(); for (var i = 0; i < 120; i++) m.set(i, i * 2); m.get(60)`, 120},
		{"string methods", `var s = "abc".repeat(30); s.split("").filter(function (c) { return c === "b"; }).length`, 30},
		{"promise microtasks", `var x = { n: 0 }; for (var i = 0; i < 120; i++) Promise.resolve(i).then(function () { x.n++; }); x.n >= 0 ? 1 : 0`, 1},
		{"regex global match", `("a1b2c3d4".match(/\d/g) || []).length`, 4},
		{"try/finally churn", `var c = 0; for (var i = 0; i < 200; i++) { try { c++; } finally { var j = [i]; } } c`, 200},
		{"nested closures captured", `var fns = []; for (var i = 0; i < 50; i++) (function (k) { fns.push(function () { return k; }); })(i); fns[33]()`, 33},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runGC(t, heap, true, tc.src)
			if err != nil {
				t.Fatalf("%q under GC stress: %v", tc.src, err)
			}
			if got != tc.want {
				t.Errorf("%q under GC stress = %v, want %v (possible missed root)", tc.src, got, tc.want)
			}
		})
	}
}

// TestGCDeepChain: marking must survive a pathologically deep object graph; the trace uses an
// explicit work stack (markReachable/markBuf), so depth costs heap-slice growth, not Go stack.
func TestGCDeepChain(t *testing.T) {
	const depth = 200000
	src := `
		var head = { next: null, v: 0 };
		for (var i = 1; i <= 200000; i++) head = { next: head, v: i };
		var probe = { v: -1 }; probe = null; // some garbage so the collection has work
		var n = 0, p = head;
		while (p) { n++; p = p.next; }
		n`
	got, err := runGC(t, 1<<28, false, src)
	if err != nil {
		t.Fatalf("deep chain: %v", err)
	}
	if got != depth+1 {
		t.Errorf("chain length = %v, want %v", got, depth+1)
	}
}

// TestAppendMemo exercises appendSlot's append-tail memo arms: bulk appends (same-block +
// next-block hits), interleaved construction of two chained objects (memo thrash → walk
// fallback), appends after deletes (non-adjacent target), and a GC between appends (sweep-
// generation invalidation). Values must land in the right slots throughout.
func TestAppendMemo(t *testing.T) {
	src := `
		var a = {}, b = {};
		for (var i = 0; i < 40; i++) { a["ka" + i] = i; b["kb" + i] = 1000 + i; } // interleaved chains
		delete a.ka5; delete a.ka6;                                              // shrink, then re-append
		a.extra1 = 77; a.extra2 = 78;
		var big = {};
		for (var i = 0; i < 3000; i++) big["p" + i] = i * 2; // bulk: crosses many blocks + GC pressure mid-build
		var s = 0;
		for (var i = 0; i < 40; i++) s += b["kb" + i];
		s + a.extra1 + a.extra2 + big.p2999 + (a.ka5 === undefined ? 1 : 0)`
	want := float64(40*1000+(39*40)/2) + 77 + 78 + 2999*2 + 1
	got, err := runGC(t, 1<<22, false, src) // small heap: collections run mid-build, exercising the gen tag
	if err != nil {
		t.Fatalf("append memo: %v", err)
	}
	if got != want {
		t.Errorf("append memo result = %v, want %v", got, want)
	}
}

// TestTombstoneDeletes exercises deleteProp's tombstone mode on a hash-indexed object: deletes
// hide the property everywhere (reads, in, for-in order), a re-added key becomes live again with
// end-of-order enumeration position, and heavy delete churn triggers compaction without corrupting
// the survivors. Also runs mid-churn GC (tombstoned values must not be traced or retained).
func TestTombstoneDeletes(t *testing.T) {
	src := `
		var o = {};
		for (var i = 0; i < 60; i++) o["k" + i] = i;        // indexed (>= 32): tombstone mode
		delete o.k10; delete o.k20; delete o.k30;
		var miss = (o.k10 === undefined) && !("k10" in o) ? 1 : 0;
		o.k10 = 500;                                          // re-add: live again, moves to insertion end
		var keys = Object.keys(o);
		var order = keys[keys.length - 1] === "k10" ? 1 : 0;
		for (var i = 0; i < 40; i++) delete o["k" + i];       // churn past the compaction threshold
		var left = Object.keys(o).length;                     // 60 - 40 + (k10 back) - k20,k30 already gone... compute:
		var sum = 0;
		for (var k in o) sum += o[k];
		miss * 1000000 + order * 100000 + left * 1000 + (o.k45 === 45 ? 1 : 0)`
	// after: k0..k39 deleted (incl. re-added k10), k20/k30 already gone (in 0..39), so k40..k59 remain = 20 keys
	want := float64(1*1000000 + 1*100000 + 20*1000 + 1)
	got, err := runGC(t, 1<<22, false, src)
	if err != nil {
		t.Fatalf("tombstones: %v", err)
	}
	if got != want {
		t.Errorf("tombstones = %v, want %v", got, want)
	}
}

// TestTenuredBarrier: after InstallBuiltins, the builtin live set is sealed as the immortal tenured
// prefix — never traced, never swept. Every young value reachable ONLY through a mutated tenured
// cell (a patched prototype, a global-object entry, a pre-tenure declared-global box, a builtin
// method overwrite) survives solely via the write barrier + remembered set. gcStress collects at
// every safe point, so a missed barrier site or an untraced remembered tag sweeps the young value
// mid-run and corrupts the result (or panics).
func TestTenuredBarrier(t *testing.T) {
	const heap = 1 << 22
	cases := []struct {
		name, src string
		want      float64
	}{
		{"builtin prototype patch",
			`Array.prototype.zzz = { a: 42 }; for (var i = 0; i < 200; i++) { var j = { pad: i }; } [].zzz.a`, 42},
		{"global object churn (young blocks on a tenured chain)",
			`for (var i = 0; i < 40; i++) { globalThis["k" + i] = { v: i }; }
			 var s = 0; for (var i = 0; i < 40; i++) { s += globalThis["k" + i].v; } s`, 780},
		{"declared global box (pre-tenure box, young value)",
			`var boxed = { v: 7 }; for (var i = 0; i < 200; i++) { var j = { y: i }; } boxed.v`, 7},
		{"delete churn on the global",
			`for (var i = 0; i < 50; i++) { globalThis["d" + i] = { v: i }; }
			 for (var i = 0; i < 25; i++) { delete globalThis["d" + i]; } globalThis.d30.v`, 30},
		{"builtin method overwrite (tenured entry, young function)",
			`Math.floor = function (x) { return { r: x + 1 }; }; for (var i = 0; i < 100; i++) { var j = [i]; } Math.floor(4).r`, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runGC(t, heap, true, tc.src)
			if err != nil {
				t.Fatalf("%q: %v", tc.src, err)
			}
			if got != tc.want {
				t.Errorf("%q = %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}
