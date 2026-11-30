//go:build amd64 || arm64

package runtime

import "testing"

// TestSloppyGetterUnlockCanaries: a sloppy object-literal getter inlines through the object-receiver
// region (regionForObjRecv), where the receiver is provably an object so OrdinaryCallBindThis is the
// identity. Each loop has a real OpCall so mid-loop OSR relowers it with the getter inlined; native
// (PGO on and off) must equal the bytecode oracle.
func TestSloppyGetterUnlockCanaries(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			// The proto_getter shape, getter redefined mid-loop after the OSR inline: the inline's exact-target
			// guard must bail to the real OpCall of the new getter.
			"sloppy_proto_getter_redefined_after_inline",
			`(function(){
				var proto = { get x(){ return this._x; } };
				var c = Object.create(proto); c._x = 5;
				function dummy(){ return 1; }
				var s = 0;
				for (var i = 0; i < 30000; i = i + 1) {
					s = s + c.x + dummy();
					if (i === 20000) {
						Object.defineProperty(proto, "x", { get: function(){ return 100; }, configurable: true });
					}
				}
				return s;
			})()`,
		},
		{
			"sloppy_proto_getter_steady",
			`(function(){
				var proto = { get x(){ return this._x + 1; } };
				var c = Object.create(proto); c._x = 4;
				function dummy(){ return 0; }
				var s = 0;
				for (var i = 0; i < 30000; i = i + 1) { s = s + c.x + dummy(); }
				return s;
			})()`,
		},
		{
			// No-admission-leak guard: `g` returns `this` raw, is a PROTO accessor (inlined via regionForObjRecv)
			// and is also called plainly as `g()`, which must keep the real-call semantics (sloppy this = globalThis).
			// The definitive proof is compile/inline_test.go's TestInlineThisStrictGate; this is a regression guard.
			"sloppy_this_no_leak_shared_fn",
			`(function(){
				var g = function(){ return this; };
				var proto = {};
				Object.defineProperty(proto, "p", { get: g });
				var holder = Object.create(proto);
				var s = 0;
				for (var i = 0; i < 30000; i = i + 1) {
					if (typeof holder.p === "object") { s = s + 1; }
					if (typeof g() !== "undefined") { s = s + 2; }
				}
				return s;
			})()`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			bc, _ := runAccessorTier(t, c.src, false)
			if !bc.IsNumber() {
				t.Fatalf("bytecode oracle not a number: %v", bc)
			}
			native, v := runAccessorTier(t, c.src, true)
			if !v.lastRanNative {
				t.Fatal("did not run native")
			}
			if native != bc {
				t.Fatalf("native %v != bytecode %v", native, bc)
			}
		})
	}
}
