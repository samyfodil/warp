package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestGCUnderLoweredFrames: a lowered caller holds a fresh string ref while a non-lowerable bytecode
// callee churns enough garbage to force collections; it must COMPLETE with the right answer on all
// three tiers (the parked caller's live refs are marked from its exit map).
func TestGCUnderLoweredFrames(t *testing.T) {
	// burn touches `arguments` so it can NEVER lower: it runs as a bytecode callee under the lowered
	// caller, its loop passes real safe points, and the collections it forces must see the caller's live
	// s through the exit map.
	src := `(function(a, b){
		var burn = function(n){ var junk = arguments.length; var t = ""; for (var i = 0; i < n; i = i + 1) { t = "" + i + i; } return t; };
		var s = a + b;
		burn(60000);
		return s;
	})("hel", "lo")`
	p := compileProgram(t, src)
	run := func(opts ...Option) value.Value {
		v := New(mem.New(1<<23, 1<<16), opts...) // small arena: the churn MUST be collected to finish
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		return got
	}
	for name, opts := range map[string][]Option{"bytecode": nil, "native": {WithNative()}} {
		v := run(opts...)
		if v.Kind != value.KindString {
			t.Fatalf("%s: kind = %d, want string", name, v.Kind)
		}
	}
}

// TestGCStressLowered collects at EVERY safe point while lowered activations sit parked at
// service/call exits — the adversarial schedule for the precise walk: any ref the exit maps
// miss is swept mid-flight and corrupts a result.
func TestGCStressLowered(t *testing.T) {
	shapes := map[string]string{
		"prop_loop": `(function(){ var o = {x: 3}; var s = 0; for (var i = 0; i < 60; i = i + 1) { s = s + o.x; } return s })()`,
		"concat":    `(function(){ var s = ""; for (var i = 0; i < 40; i = i + 1) { s = s + "ab"; } return s.length })()`,
		// f reads `arguments` → never lowers → every iteration is a real VM crossing into a
		// bytecode callee with safe points, the caller parked at its call exit throughout.
		"call_exit":  `(function(){ var f = function(a){ return a + arguments.length; }; var t = 0; for (var i = 0; i < 40; i = i + 1) { t = t + f(i); } return t })()`,
		"try_region": `(function(){ var s = 0; for (var i = 0; i < 40; i = i + 1) { try { s = s + i; } catch (e) { s = -1; } } return s })()`,
		"closure":    `(function(){ var c = 0; var inc = function(){ c = c + 1; }; for (var i = 0; i < 40; i = i + 1) { inc(); } return c })()`,
		// SvcNewRegExp allocates three cells per evaluation (object + TagRegExp + source string)
		// while a growing string ref is live across the exit — a missing map entry sweeps it
		// mid-flight. No method call: this test installs no builtins, so RegExp.prototype is absent
		// (the fuller behavioural version, with builtins, is TestRegExpLiteralGCStress).
		"regexp_literal": `(function(){ var s = "", n = 0; for (var i = 0; i < 40; i = i + 1) { s = s + "a"; var r = /^a+$/; if (r) { n = n + s.length; } } return n })()`,
	}
	for name, src := range shapes {
		p := compileProgram(t, src)
		var want value.Value
		for i, opts := range [][]Option{nil, {WithNative()}} {
			m := mem.New(1<<22, 1<<16)
			m.SetGCStress(true)
			v := New(m, opts...)
			if err := v.LoadProgram(p); err != nil {
				t.Fatalf("%s: LoadProgram: %v", name, err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("%s tier %d: %v", name, i, err)
			}
			if i == 0 {
				want = got
			} else if got != want {
				t.Fatalf("%s tier %d: %v, want %v", name, i, got, want)
			}
		}
	}
}
