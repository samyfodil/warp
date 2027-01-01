package runtime

import "testing"

// A loop's OSR entry copies into the slots what the header's code expects of them, and one of them
// may be the slot of a register live at the jump: x's here, which nothing before the loop wrote
// back, so the header still expects x's first value there, now u's. The entry's checks read the
// slots as the jump left them, before the copies.
//
// Ablate: in osrEntries, write the copies back before the checks; x continues from u's value.
func TestHotTierOSRSlotCopies(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"object", `(function f(x, n){ var u = x; x = 0; var s = 0;
			for (var i = 0; i < n; i++) { x = x + 1; s = s + u.k } return x + ":" + s })({k: 1}, 100000)`},
		{"int", `(function f(x, n){ var u = x; x = 0; var s = 0;
			for (var i = 0; i < n; i++) { x = x + 1; s = (s + u) & 0xffff } return x + ":" + s })(7, 100000)`},
		{"truthy", `(function f(x, n){ var u = x; x = 0; var s = 0;
			for (var i = 0; i < n; i++) { x = x + 1; if (u) s = s + 1 } return x + ":" + s })({k: 1}, 100000)`},
		{"identity", `(function f(x, n, y){ var u = x; x = 0; var s = 0;
			for (var i = 0; i < n; i++) { x = x + 1; if (u === y) s = s + 1 } return x + ":" + s })({k: 1}, 100000, 2)`},
		// x holds another value inside the loop, which tests it: the test may be hoisted above the
		// loop and made again at the entry.
		{"element", `(function f(x, y, n){ var a = x; x = y.v; var s = 0;
			for (var i = 0; i < n; i++) { s = (s + x[i & 1] + a) & 0xffff }
			return (x == null) + ":" + x.length + ":" + s })(7, {v: [1, 2]}, 100000)`},
		{"condition", `(function f(x, y, n){ var a = x; x = y.v; var s = 0;
			for (var i = 0; i < n; i++) { if (x) s = (s + 1) & 0xffff; s = (s + a) & 0xffff }
			return x + ":" + s })(0, {v: 5}, 100000)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			for _, hot := range []uint32{100, 30000} {
				got, st := runHotRecorded(t, tc.src, false, 0, 2, hot)
				if got != want {
					t.Errorf("hot at %d: tier 2 %.60q, want %q", hot, got, want)
				}
				if st.OSR == 0 {
					t.Errorf("hot at %d: %+v: want an OSR entry", hot, st)
				}
			}
		})
	}
}
