//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Hardening for the global-cache + fn-identity hoist: the free-global resolve box ref/value and the
// inline-call g2 identity loads hoist across the loop's exits, while the gen-guard loads stay in the
// clone so any invalidation deopts before the stale value is used. Every shape must agree across
// bytecode (oracle) / emulator / native / native+PGO and not sweep a live cell under GC stress.
var lever8Shapes = map[string]string{
	// baseline: stable global getter in a hot loop.
	"baseline": `function get(o){ return o.x } function run(){ var o = {x: 1, y: 2}; var s = 0; for (var i = 0; i < 1000; i = i + 1) { s = s + get(o) } return s } run()`,
	// get REDEFINED mid-loop (a global reassignment — a service/excluded block that deopts the
	// clone; the g2 identity guard then bails the new fn to the real call). 501*1 + 499*101 = 50900.
	"get_redefined_mid_loop": `function get(o){ return o.x } function run(){ var o = {x: 1}; var s = 0; for (var i = 0; i < 1000; i = i + 1) { s = s + get(o); if (i == 500) { get = function(o){ return o.x + 100 } } } return s } run()`,
	// receiver SHAPE changes mid-loop: o rebound to a differently-shaped object (the o.x IC goes
	// polymorphic; the global getter itself stays stable). 501*1 + 499*5 = 3496.
	"shape_change": `function get(o){ return o.x } function run(){ var o = {x: 1}; var s = 0; for (var i = 0; i < 1000; i = i + 1) { s = s + get(o); if (i == 500) { o = {a: 9, x: 5} } } return s } run()`,
	// POLYMORPHIC receiver every iteration: two distinct object shapes alternate through the getter.
	"polymorphic": `function get(o){ return o.x } function run(){ var o1 = {x: 1}; var o2 = {y: 9, x: 2}; var s = 0; for (var i = 0; i < 1000; i = i + 1) { s = s + get((i & 1) ? o1 : o2) } return s } run()`,
	// the getter resolves to a HEAP OBJECT value (not a scalar): if the hoisted box-value payload
	// were mis-marked nonRef, GC stress would sweep the live object and corrupt the read.
	"heap_object_value": `var box = {v: {tag: 7}}; function getbox(){ return box.v } function run(){ var s = 0; for (var i = 0; i < 400; i = i + 1) { var r = getbox(); s = s + r.tag } return s } run()`,
}

func TestLever8HoistDifferential(t *testing.T) {
	for _, relower := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
			for name, src := range lever8Shapes {
				runLever8Case(t, name, src, relower, stress)
			}
		}
	}
}

func runLever8Case(t *testing.T, name, src string, relower, stress bool) {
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
		var got value.Value
		for r := 0; r < 3; r++ { // several runs so PGO re-lowers and the re-lowered code executes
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
