package runtime

// Tests for the statement-family additions: while, do-while, switch (with fall-through and default),
// labeled statements, and labeled break/continue.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestRunControlFlow(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// while.
		{"while sums", `var s = 0, i = 0; while (i < 5) { s += i; i++; } s`, 10},
		{"while never runs", `var n = 0; while (false) { n++; } n`, 0},
		{"while break", `var i = 0; while (true) { if (i === 3) break; i++; } i`, 3},
		{"while continue", `var s = 0, i = 0; while (i < 5) { i++; if (i === 3) continue; s += i; } s`, 12},

		// do-while.
		{"do-while runs once", `var n = 0; do { n++; } while (false); n`, 1},
		{"do-while loops", `var s = 0, i = 0; do { s += i; i++; } while (i < 4); s`, 6},
		{"do-while break", `var i = 0; do { i++; if (i === 2) break; } while (i < 10); i`, 2},
		{"do-while continue", `var s = 0, i = 0; do { i++; if (i === 2) continue; s += i; } while (i < 4); s`, 8},

		// switch.
		{"switch matches case", `var x = 2, r = 0; switch (x) { case 1: r = 10; break; case 2: r = 20; break; case 3: r = 30; break; } r`, 20},
		{"switch default", `var x = 9, r = 0; switch (x) { case 1: r = 1; break; default: r = 99; } r`, 99},
		{"switch fall-through", `var x = 1, r = 0; switch (x) { case 1: r += 1; case 2: r += 10; case 3: r += 100; break; case 4: r += 1000; } r`, 111},
		{"switch no match no default", `var x = 5, r = 7; switch (x) { case 1: r = 1; break; } r`, 7},
		{"switch strict compare", `var x = "2", r = 0; switch (x) { case 2: r = 1; break; default: r = 2; } r`, 2},
		{"switch default in middle", `var x = 8, r = 0; switch (x) { case 1: r = 1; break; default: r = 50; break; case 2: r = 2; break; } r`, 50},
		{"switch break in loop", `var s = 0; for (var i = 0; i < 4; i++) { switch (i) { case 1: continue; case 2: s += 100; break; default: s += i; } } s`, 103},

		// Labeled break/continue.
		{"labeled break outer", `var c = 0; outer: for (var i = 0; i < 3; i++) { for (var j = 0; j < 3; j++) { c++; if (j === 1) break outer; } } c`, 2},
		{"labeled continue outer", `var c = 0; outer: for (var i = 0; i < 3; i++) { for (var j = 0; j < 3; j++) { if (j === 1) continue outer; c++; } } c`, 3},
		{"labeled block break", `var r = 0; blk: { r = 1; break blk; r = 2; } r`, 1},
		{"unlabeled break inner only", `var c = 0; for (var i = 0; i < 2; i++) { for (var j = 0; j < 3; j++) { if (j === 1) break; c++; } } c`, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}
