package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestLowerTryCatch pins that functions containing try/catch/finally lower, the happy path runs
// native, and every abrupt path deopts that one activation to bytecode with the identical value.
func TestLowerTryCatch(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"happy path", `(function(){ var t = 0; try { t = 5; } catch (e) { t = 9; } return t })()`, value.Number(5)},
		{"catch", `(function(){ var t = 0; try { t = 1; null.x; t = 2; } catch (e) { t = t + 10; } return t })()`, value.Number(11)},
		{"finally normal", `(function(){ var t = 0; try { t = 1; } finally { t = t + 5; } return t })()`, value.Number(6)},
		{"finally throw", `(function(){ var t = 0; try { try { null.x; } finally { t = t + 5; } } catch (e) { t = t + 100; } return t })()`, value.Number(105)},
		{"return through finally", `(function(){ var t = 0; try { return 7; } finally { t = 1; } })()`, value.Number(7)},
		{"loop in try", `(function(){ var s = 0; try { for (var i = 0; i < 10; i = i + 1) { s = s + i; } } catch (e) { s = -1; } return s })()`, value.Number(45)},
		{"callee throw caught", `(function(){ var f = function(){ throw 42; }; var t = 0; try { f(); } catch (e) { t = e; } return t })()`, value.Number(42)},
		{"rethrow to outer fn", `(function(){ var g = function(){ try { null.x; } catch (e) { throw 5; } }; var t = 0; try { g(); } catch (e) { t = e; } return t })()`, value.Number(5)},
	}
	// Regression: a boolean flag written in a covered region and read after the loop through a CALL
	// operand. The live spill must not convert the flag's f64 home in place (the slot payload word IS
	// the register: a converted int-1 reads back as a denormal and ToInt32 flushes it to 0).
	t.Run("forof/covered bool flag survives", func(t *testing.T) {
		// Needs a handler-bearing (slow iterator-protocol) for-of: iterating a generator keeps the fast
		// guard false, so the loop takes the close-handler desugar in a PushHandler-covered region.
		src := `(function(){ function* g(){ yield 1; yield 2; yield 3; } var f = function(b){ return b ? 40 : 4; }; var hit = false; var n = 0; for (var x of g()) { n = n + x; if (n >= 3) { hit = true; } } return f(hit) + (hit ? 2 : 0) + n })()`
		p := compileProgram(t, src)
		for _, opts := range [][]Option{nil, {WithNative()}} {
			v := New(mem.New(1<<24, 1<<18), opts...)
			if err := v.LoadProgram(p); err != nil {
				t.Fatalf("LoadProgram: %v", err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got != value.Number(48) {
				t.Fatalf("got %v, want 48", got)
			}
		}
	})
	forOf := []struct {
		name, src string
		want      value.Value
	}{
		{"sum", `(function(){ var a = [1,2,3,4]; var s = 0; for (var x of a) { s = s + x; } return s })()`, value.Number(10)},
		{"break", `(function(){ var a = [1,2,3,4]; var s = 0; for (var x of a) { if (x === 3) { break; } s = s + x; } return s })()`, value.Number(3)},
		{"throw in body", `(function(){ var a = [1,2,3]; var s = 0; try { for (var x of a) { s = s + x; if (x === 2) { throw 99; } } } catch (e) { s = s + e; } return s })()`, value.Number(102)},
		{"return in body", `(function(){ var a = [5,6,7]; for (var x of a) { if (x === 6) { return x * 10; } } return -1 })()`, value.Number(60)},
		// break over a generator: the forced close runs the generator body's finally. (A custom-object
		// iterator can't pin this: its [Symbol.iterator] literal needs symbol-keyed defineindex.)
		{"generator close", `(function(){ var log = 0; function g2(){} function* g(){ try { yield 1; yield 2; yield 3; } finally { log = 1; } } var s = 0; for (var x of g()) { if (x === 2) { break; } s = s + x; } return s * 10 + log })()`, value.Number(11)},
		{"nested", `(function(){ var s = 0; for (var x of [1,2]) { for (var y of [10,20]) { s = s + x * y; } } return s })()`, value.Number(90)},
	}
	for _, tc := range forOf {
		t.Run("forof/"+tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			for _, opts := range [][]Option{nil, {WithNative()}} {
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				if got != tc.want {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
	tol := []struct {
		name, src string
		want      value.Value
	}{
		// Both accessor halves DEFINE on the lowered tier. (Writing o.v here would hit the parked
		// rtVal-receiver setprop bucket: o is boxed by box-all in a closure-bearing function.)
		{"object accessor", `(function(){ var w = 22; var o = { get v(){ return w; }, set v(x){ w = x; } }; return o.v - 1 })()`, value.Number(21)},
		{"class accessor non-enum", `(function(){ class C { get g(){ return 7; } m(){ return 1; } } var c = new C(); return Object.keys(c).length * 100 + c.g * 10 + new C().m() })()`, value.Number(71)},
	}
	for _, tc := range tol {
		t.Run("tolerant/"+tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			for _, opts := range [][]Option{nil, {WithNative()}} {
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				if got != tc.want {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			for _, opts := range [][]Option{nil, {WithNative()}} {
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				if got != tc.want {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}
