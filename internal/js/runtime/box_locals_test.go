package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// TestBoxLocalsRuns runs functions whose scope entry boxes a run of captured locals with one
// OpBoxLocals on both tiers: parameters and vars, mapped arguments already boxed by the caller, a run
// repeated enough to refill the allocation buffer, and a generator.
func TestBoxLocalsRuns(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"vars", `(function(){ var a = 1, b = 2, c = 3, d = 4; function f() { return a + b * c - d } a = 5; return String(f()) })()`, "7"},
		{"params", `(function(x, y, z){ return (() => x + y + z)() })(1, 2, 3) + ""`, "6"},
		{"mapped arguments", `(function(){ function f(a, b, c) { var g = () => a + b + c; arguments[0] = 10; b = 20; return g() + arguments[1] } return String(f(1, 2, 3)) })()`, "53"},
		{"refill", `(function(){ var s = 0; function f(i) { var a = i, b = i + 1, c = i + 2, d = 3, e = 4, h = 5; return () => a + b + c + d + e + h } for (var i = 0; i < 100000; i++) s += f(i)(); return String(s) })()`, "15001350000"},
		{"generator", `(function(){ function* g(p, q) { var r = p + q; var h = () => p + q + r; yield h(); p = 10; yield h() } return [...g(1, 2)].join() })()`, "6,15"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evalStrTier(t, tc.src); got != tc.want {
				t.Errorf("bytecode: %q, want %q", got, tc.want)
			}
			if got := evalStrTier(t, tc.src, WithNative()); got != tc.want {
				t.Errorf("native: %q, want %q", got, tc.want)
			}
		})
	}
}

// TestBoxStoreBarrier stores fresh objects into boxes through SETUPVAL and SETBOX, which machine code
// now does inline for a young box, with the collector stressed (a collection at every safe point), on
// both tiers: each object must survive in its box until read back.
func TestBoxStoreBarrier(t *testing.T) {
	const src = `(function(){
		var holder = null;
		function set(v) { holder = v } function get() { return holder }
		var junk = []; for (var i = 0; i < 200; i++) junk.push({i: i});
		var sum = 0;
		for (var k = 0; k < 300; k++) { set({v: k}); var g = []; for (var j = 0; j < 10; j++) g.push({j: j}); sum += get().v }
		var local = null; var f = function () { return local };
		for (var k2 = 0; k2 < 300; k2++) { local = {w: k2}; var g2 = [{a: 1}, {b: 2}]; sum += f().w }
		return String(sum);
	})()`
	for _, native := range []bool{false, true} {
		prog, err := parser.Parse("test.js", src)
		if err != nil {
			t.Fatal(err)
		}
		art, err := compiler.Compile(prog)
		if err != nil {
			t.Fatal(err)
		}
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		m := mem.New(8<<20, 1<<17)
		m.SetGCStress(true)
		v := New(m, opts...)
		if err := v.LoadProgram(art); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != "89700" {
			t.Errorf("native=%v: %s, want 89700", native, s)
		}
	}
}
