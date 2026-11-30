package runtime

// Tests for explicit resource management (`using` declarations), sync disposal semantics. `await using`
// is covered by test262. See compiler/using.go and vm/dispose.go.

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// TestRunModuleUsing checks that a top-level `using` in a module compiles via the Module goal and
// disposes at the end of module evaluation.
func TestRunModuleUsing(t *testing.T) {
	runModule := func(src string) error {
		prog, err := parser.ParseModule("test.js", src)
		if err != nil {
			t.Fatalf("parse module %q: %v", src, err)
		}
		art, err := compiler.CompileModule(prog)
		if err != nil {
			t.Fatalf("compile module %q: %v", src, err)
		}
		v := New(mem.New(1<<20, 1<<16))
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		if err := v.LoadByteCode(art); err != nil {
			t.Fatalf("load module %q: %v", src, err)
		}
		_, err = v.Run()
		return err
	}
	if err := runModule(`using x = null; using y = { [Symbol.dispose]() {} };`); err != nil {
		t.Fatalf("clean module-using should not throw: %v", err)
	}
	if err := runModule(`using x = { [Symbol.dispose]() { throw new Error("disposed"); } };`); err == nil {
		t.Fatal("a throwing dispose at module end should propagate, but module ran clean")
	}
}

func TestRunUsing(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"dispose called at block end",
			`var log = 0; { using x = { [Symbol.dispose]() { log = 1; } }; } log`, 1},
		{"body runs before disposal",
			`var log = 0; { using x = { [Symbol.dispose]() { log += 10; } }; log += 1; } log`, 11},
		{"reverse declaration order",
			`var s = 0; { using a = {[Symbol.dispose](){ s = s*10 + 1; }}; using b = {[Symbol.dispose](){ s = s*10 + 2; }}; } s`, 21},
		{"this is the resource value",
			`var d = 0; { using x = {v: 5, [Symbol.dispose](){ d = this.v; }}; } d`, 5},
		{"null resource skipped",
			`var ok = 7; { using x = null; using y = undefined; } ok`, 7},
		{"multiple bindings one decl, reverse",
			`var s = 0; { using a = {[Symbol.dispose](){ s = s*10 + 1; }}, b = {[Symbol.dispose](){ s = s*10 + 2; }}; } s`, 21},

		{"non-disposable object throws TypeError",
			`var r = 0; try { { using x = {}; } } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
		{"primitive resource throws TypeError",
			`var r = 0; try { { using x = 5; } } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
		{"earlier resource still disposed when a later capture throws",
			`var d = 0; try { { using a = {[Symbol.dispose](){ d = 1; }}; using b = {}; } } catch (e) {} d`, 1},

		{"disposed on throw, then caught",
			`var d = 0; try { { using x = {[Symbol.dispose](){ d = 1; }}; throw 5; } } catch (e) { d += e; } d`, 6},
		{"disposed at function return (value already produced)",
			`var d = 0; function f() { using x = {[Symbol.dispose](){ d = 1; }}; return 7; } var rv = f(); rv + d`, 8},
		{"function-body using disposed on fall-through",
			`var d = 0; function f() { using x = {[Symbol.dispose](){ d = 9; }}; } f(); d`, 9},
		{"disposed when break crosses the scope",
			`var d = 0; for (var i = 0; i < 3; i++) { using x = {[Symbol.dispose](){ d++; }}; if (i === 1) break; } d`, 2},
		{"disposed when continue crosses the scope",
			`var d = 0; for (var i = 0; i < 3; i++) { using x = {[Symbol.dispose](){ d++; }}; if (i === 0) continue; } d`, 3},

		{"dispose error with no body error propagates",
			`var r = 0; try { { using x = {[Symbol.dispose](){ throw 3; }}; } } catch (e) { r = e; } r`, 3},
		{"dispose error suppresses the body throw",
			`var r = 0; try { { using x = {[Symbol.dispose](){ throw 2; }}; throw 1; } } catch (e) { if (e instanceof SuppressedError && e.error === 2 && e.suppressed === 1) r = 1; } r`, 1},
		{"two dispose errors chain flat (b disposed first, a suppresses it)",
			`var r = 0; try { { using a = {[Symbol.dispose](){ throw 1; }}; using b = {[Symbol.dispose](){ throw 2; }}; } } catch (e) { if (e instanceof SuppressedError && e.error === 1 && e.suppressed === 2) r = 1; } r`, 1},
		{"body error + two dispose errors nest",
			`var r = 0; try { { using a = {[Symbol.dispose](){ throw 1; }}; using b = {[Symbol.dispose](){ throw 2; }}; throw 0; } } catch (e) { if (e.error === 1 && e.suppressed.error === 2 && e.suppressed.suppressed === 0) r = 1; } r`, 1},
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

func TestRunUsingForHead(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"C-style for-head: disposed once at loop exit",
			`var d = 0; for (using x = {[Symbol.dispose](){ d++; }}; false; ) {} d`, 1},
		{"C-style for-head: not disposed per-iteration",
			`var d = 0, n = 0; for (using x = {[Symbol.dispose](){ d++; }}; n < 3; n++) {} d*10 + n`, 13},
		{"C-style for-head: disposed once even with body",
			`var d = 0, s = 0; for (using x = {v:2,[Symbol.dispose](){ d = this.v; }}; s < 6; ) { s += 2; } d*10 + s`, 26},
		{"C-style for-head: two resources reverse",
			`var s = 0; for (using a = {[Symbol.dispose](){ s = s*10+1; }}, b = {[Symbol.dispose](){ s = s*10+2; }}; false; ) {} s`, 21},
		{"C-style for-head: disposed on break",
			`var d = 0; for (using x = {[Symbol.dispose](){ d = 5; }}; true; ) { break; } d`, 5},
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

func TestRunUsingForOfHead(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"for-of head: disposed each iteration",
			`var d = 0; for (using x of [{[Symbol.dispose](){d++;}}, {[Symbol.dispose](){d++;}}, {[Symbol.dispose](){d++;}}]) {} d`, 3},
		{"for-of head: binding visible in body, disposed after",
			`var seen = 0, d = 0; for (using x of [{v:5,[Symbol.dispose](){d=this.v;}}]) { seen = x.v; } seen*10 + d`, 55},
		{"for-of head: null elements skipped (no throw)",
			`var n = 0; for (using x of [null, undefined, null]) { n++; } n`, 3},
		{"for-of head: disposed on break (current iteration only)",
			`var d = 0; for (using x of [{[Symbol.dispose](){d++;}}, {[Symbol.dispose](){d++;}}]) { break; } d`, 1},
		{"for-of head: dispose order across iterations",
			`var s = ""; var seq = 0; for (using x of [{i:1,[Symbol.dispose](){seq=seq*10+this.i;}}, {i:2,[Symbol.dispose](){seq=seq*10+this.i;}}]) {} seq`, 12},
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
