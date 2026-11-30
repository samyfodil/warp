//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Hardening for the global-read memGlobalCache classification on a declared global (`var o`, read
// through the same gen-guarded cache probe as an undeclared name) and on lowerGetGlobalLex
// (`let`/`const o`). The cache box ref and the box {kind,payload} value reads hoist across the loop's
// exits. This mirrors the TestLever8HoistDifferential harness (bytecode oracle vs emulator/native/
// native+PGO, × relower off/on, × collect-every-safepoint GC stress). The soundness edges each shape pins:
//
//   - *_stable            the intended win: a stable declared/lex global receiver hoists; result
//     must still match the oracle on every tier.
//   - *_heap_object_value the global's VALUE is a heap object read straight out of the box. If the
//     hoisted, live-across-exit payload were mis-classed nonRef, GC stress
//     would sweep it → wrong sum / crash. Directly exercises markPairCls (and,
//     for lex, markRefCls on the hoisted boxR).
//   - *_scalar_reassigned the SAME global is reassigned to a scalar inline mid-loop: that write is
//     an OpStoreU32/U64 with NO memGlobalCache class (memOther → killsAll), so
//     the read must re-run every iteration and observe the new value — never a
//     stale hoist.
//   - *_ref_reassigned    the global is reassigned to a heap OBJECT mid-loop: a ref-value write
//     goes through the SvcSet* service (an excluded/deopt block), so the guard
//     chain re-validates against the new object.
//   - *_field_mutated     the global's OWN FIELD changes each iteration (the box itself is stable):
//     the inlined getter must observe the fresh field value every time.
var declaredGlobalHoistShapes = map[string]string{
	"declared_stable": `class C { constructor(x){ this.x = x } m(){ return this.x } }
		var o = new C(7);
		(function(){ var s = 0; for (var i=0;i<4000;i=i+1){ s = s + o.m() } return s })()`,
	"declared_heap_object_value": `var g = { tag: 7 };
		(function(){ var s = 0; for (var i=0;i<400;i=i+1){ var r = g; s = s + r.tag } return s })()`,
	"declared_scalar_reassigned": `var g = 1;
		(function(){ var s = 0; for (var i=0;i<4000;i=i+1){ if (i === 2000) { g = 2; } s = s + g } return s })()`,
	"declared_ref_reassigned": `var a = { m(){ return 3 } };
		var b = { m(){ return 5 } };
		var o = a;
		(function(){ var s = 0; for (var i=0;i<4000;i=i+1){ if (i === 2000) { o = b; } s = s + o.m() } return s })()`,
	"declared_field_mutated": `var o = { x: 0, m(){ return this.x } };
		(function(){ var s = 0; for (var i=0;i<4000;i=i+1){ o.x = i; s = s + o.m() } return s })()`,

	"lex_stable": `class C { constructor(x){ this.x = x } m(){ return this.x } }
		let o = new C(7);
		(function(){ var s = 0; for (var i=0;i<4000;i=i+1){ s = s + o.m() } return s })()`,
	"lex_heap_object_value": `let g = { tag: 7 };
		(function(){ var s = 0; for (var i=0;i<400;i=i+1){ var r = g; s = s + r.tag } return s })()`,
	"lex_scalar_reassigned": `let g = 1;
		(function(){ var s = 0; for (var i=0;i<4000;i=i+1){ if (i === 2000) { g = 2; } s = s + g } return s })()`,
	"lex_ref_reassigned": `let a = { m(){ return 3 } };
		let b = { m(){ return 5 } };
		let o = a;
		(function(){ var s = 0; for (var i=0;i<4000;i=i+1){ if (i === 2000) { o = b; } s = s + o.m() } return s })()`,
}

func TestDeclaredGlobalHoistDifferential(t *testing.T) {
	for _, relower := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
			for name, src := range declaredGlobalHoistShapes {
				runDeclaredGlobalHoistCase(t, name, src, relower, stress)
			}
		}
	}
}

func runDeclaredGlobalHoistCase(t *testing.T, name, src string, relower, stress bool) {
	t.Helper()
	p := compileProgram(t, src)
	var want value.Value
	tiers := []struct {
		name string
		opts []Option
	}{
		{"bytecode", nil},
		{"native", []Option{WithNative()}},
	}
	for i, tier := range tiers {
		m := mem.New(1<<26, 1<<20)
		if stress {
			m.SetGCStress(true)
		}
		v := New(m, tier.opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("%s/%s relower=%v stress=%v: LoadProgram: %v", name, tier.name, relower, stress, err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("%s/%s relower=%v stress=%v: InstallBuiltins: %v", name, tier.name, relower, stress, err)
		}
		var got value.Value
		for r := 0; r < 3; r++ { // several runs so PGO re-lowers and the re-lowered (hoisted) code executes
			g, err := v.Run()
			if err != nil {
				t.Fatalf("%s/%s relower=%v stress=%v run %d: %v", name, tier.name, relower, stress, r, err)
			}
			got = g
		}
		if i == 0 {
			want = got
		} else if got != want {
			t.Fatalf("%s/%s relower=%v stress=%v = %v, want %v (bytecode oracle)", name, tier.name, relower, stress, got, want)
		}
	}
}
