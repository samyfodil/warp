package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestSweepOracleAgreesUnderVM runs real programs with every collection checked against the
// header-walking oracle (mem.SetSweepOracleForTest): each Sweep also sweeps a clone of the arena the
// old way and panics unless the two heaps come out byte-identical. The programs cover what the VM
// pins (builtins install their intrinsic tables, interned strings, the char table and enum cache),
// tenure (InstallBuiltins seals the builtin prefix), interior allocation buffers refilled by the
// lowered tiers' inline allocators, and collections under parked lowered activations.
func TestSweepOracleAgreesUnderVM(t *testing.T) {
	defer mem.SetSweepOracleForTest(true)()
	run := func(t *testing.T, src string, arena int, stress, builtins bool, opts ...Option) value.Value {
		t.Helper()
		p := compileProgram(t, src)
		m := mem.New(arena, 1<<16)
		m.SetGCStress(stress)
		v := New(m, opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if builtins {
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
		}
		sweep0 := m.SweepGen()
		var got value.Value
		for range 3 {
			var err error
			if got, err = v.Run(); err != nil {
				t.Fatalf("run: %v", err)
			}
		}
		if m.SweepGen() == sweep0 {
			t.Fatalf("no collection ran: the oracle checked nothing")
		}
		return got
	}
	tiers := map[string][]Option{"bytecode": nil, "native": {WithNative()}}
	t.Run("alloc_shapes", func(t *testing.T) {
		// The shapes are here for their GARBAGE: a scalar-replaced `new Array(n)` allocates none, so
		// the oracle would have nothing to sweep (compiler.enableSRANewArray).
		defer compiler.SetSRANewArrayForTest(false)()
		for _, sh := range allocCensusShapes {
			// 64 trips of each shape, three runs, in a 2 MiB arena: enough garbage to collect.
			src := `(function(){ var t = 0; for (var k = 0; k < 400; k = k + 1) { t = t + ` + sh.src + `; } return t })()`
			for tier, opts := range tiers {
				t.Run(sh.name+"/"+tier, func(t *testing.T) { run(t, src, 2<<20, false, true, opts...) })
			}
		}
	})
	t.Run("strings_and_intern", func(t *testing.T) {
		src := `(function(){ var o = {}; var n = 0; for (var i = 0; i < 40000; i = i + 1) { var k = "k" + (i % 97); o[k] = i; n = n + ("abcdef"[i % 6]).length + String.fromCharCode(65 + i % 26).length; } return n + Object.keys(o).length })()`
		for tier, opts := range tiers {
			t.Run(tier, func(t *testing.T) { run(t, src, 2<<20, false, true, opts...) })
		}
	})
	t.Run("stress_lowered", func(t *testing.T) {
		src := `(function(){ var f = function(a){ return a + arguments.length; }; var s = ""; var t = 0; for (var i = 0; i < 30; i = i + 1) { s = s + "ab"; t = t + f(i) + {x: i}.x; } return t + s.length })()`
		var want value.Value
		for i, opts := range [][]Option{nil, {WithNative()}} {
			got := run(t, src, 1<<21, true, false, opts...)
			if i == 0 {
				want = got
			} else if got != want {
				t.Fatalf("tier %d: %v, want %v", i, got, want)
			}
		}
	})
}
