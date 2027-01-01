//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// tier2EscapeCases are programs whose hot function f makes objects nothing else sees, which a
// deoptimization then has to make: each changes a kind f was compiled for after it is hot, or
// returns from inside a try, which baseline code does.
var tier2EscapeCases = []struct{ name, src string }{
	{"root", `(function(){ function P(x, y){ this.x = x; this.y = y; }
		function f(a, k){ var p = new P(a, a * 2); var r = p.x + k; var y = p.y; return r + "," + y; }
		let t = []; for (let i = 0; i < 3000; i++) { const s = f(i, i >= 2000 && i < 2012 ? "s" : 1); if (i % 250 === 0 || i >= 1998 && i < 2014) t.push(s); }
		return t.join(";"); })()`},
	{"inlined", `(function(){ function P(x, y){ this.x = x; this.y = y; }
		function g(o, k){ return o.x + k + o.y; }
		function f(a, k){ var p = new P(a, a + 1); var t = g(p, k); var x = p.x; return t + ":" + x; }
		let t = []; for (let i = 0; i < 3000; i++) { const s = f(i, i >= 2000 && i < 2012 ? "s" : 1); if (i % 250 === 0 || i >= 1998 && i < 2014) t.push(s); }
		return t.join(";"); })()`},
	{"method", `(function(){ class P { constructor(x, y){ this.x = x; this.y = y; } m(k){ return this.x + k + this.y; } }
		function f(a, k){ var p = new P(a, a); var t = p.m(k); var y = p.y; return t + ":" + y; }
		let t = []; for (let i = 0; i < 3000; i++) { const s = f(i, i >= 2000 && i < 2012 ? "s" : 1); if (i % 250 === 0 || i >= 1998 && i < 2014) t.push(s); }
		return t.join(";"); })()`},
	{"literal", `(function(){ const H = { mk(a){ return {u: a, v: a + 1}; } };
		function f(a, k){ var o = H.mk(a); var r = o.u + k; var v = o.v; return r + "," + v; }
		let t = []; for (let i = 0; i < 3000; i++) { const s = f(i, i >= 2000 && i < 2012 ? "s" : 1); if (i % 250 === 0 || i >= 1998 && i < 2014) t.push(s); }
		return t.join(";"); })()`},
	// Two slots hold one object: after the deopt a store through one is what the other reads.
	{"twoSlots", `(function(){ function P(x, y){ this.x = x; this.y = y; }
		function f(a, k){ var p = new P(a, a), q = p, o = new P(a, a); var r = p.x + k; if (p !== q || o === p || !p || p == null) return "bad"; var same = p === q; var other = p !== o; p.x = r; var u = q.x; var y = o.y; return u + "|" + y + same + other; }
		let t = []; for (let i = 0; i < 3000; i++) { const s = f(i, i >= 2000 && i < 2012 ? "s" : 1); if (i % 250 === 0 || i >= 1998 && i < 2014) t.push(s); }
		return t.join(";"); })()`},
	// The object an inlined body's frame and the caller's both hold is one.
	{"twoFrames", `(function(){ function P(x, y){ this.x = x; this.y = y; }
		function g(o, k){ var r = o.x + k; o.x = r; return r; }
		function f(a, k){ var p = new P(a, a); var t = g(p, k); var x = p.x; var y = p.y; return t + "|" + x + "|" + y; }
		let t = []; for (let i = 0; i < 3000; i++) { const s = f(i, i >= 2000 && i < 2012 ? "s" : 1); if (i % 250 === 0 || i >= 1998 && i < 2014) t.push(s); }
		return t.join(";"); })()`},
	{"changed", `(function(){ function P(x, y){ this.x = x; this.y = y; }
		function f(a, k){ var p = new P(a, a); p.x = p.x + 1; p.y = p.x * 3; var r = p.y + k; var x = p.x; var y = p.y; return r + "," + x + "," + y; }
		let t = []; for (let i = 0; i < 3000; i++) { const s = f(i, i >= 2000 && i < 2012 ? "s" : 1); if (i % 250 === 0 || i >= 1998 && i < 2014) t.push(s); }
		return t.join(";"); })()`},
	// Names out of sorted order, one stored again: TestTier2EscapeKeys reads what the deopt made.
	{"keys", `(function(){ function Q(a){ this.zeta = a; this.alpha = a; this.mid = a; }
		function f(a, k){ var p = new Q(a); p.alpha = a + 1; var r = p.zeta + k; var x = p.alpha; var y = p.mid; return r + "," + x + "," + y; }
		let t = []; for (let i = 0; i < 3000; i++) { const s = f(i, i >= 2000 && i < 2012 ? "s" : 1); if (i % 250 === 0 || i >= 1998 && i < 2014) t.push(s); }
		return t.join(";"); })()`},
	// The fields of the virtual objects are the only holders of a string and an object.
	{"held", `(function(){ function P(x, y){ this.x = x; this.y = y; }
		function f(a, k){ var s = "s" + a; var o = {n: a}; var p = new P(s, o); s = null; o = null; var q = new P(p.y, a); var r = q.y + k; var u = p.x, v = p.y, w = q.x; return r + u + v.n + w.n + (v === w); }
		let t = []; for (let i = 0; i < 3000; i++) { const s = f(i, i >= 2000 && i < 2012 ? "s" : 1); if (i % 250 === 0 || i >= 1998 && i < 2014) t.push(s); }
		return t.join(";"); })()`},
	{"loop", `(function(){ function P(x, y){ this.x = x; this.y = y; }
		function f(n, k){ var s = 0; for (var i = 0; i < n; i++) { var p = new P(i, i); var x = p.x + (i > 5 ? k : 0); s = s + x + p.y; } return s; }
		let t = []; for (let j = 0; j < 600; j++) { const s = f(20, j >= 400 && j < 412 ? "s" : 1); if (j % 100 === 0 || j >= 398 && j < 414) t.push(s); }
		return t.join(";"); })()`},
	// A setter added where a virtual constructor stores: the birth's check fails, and the store calls
	// it.
	{"setter", `(function(){ function P(i){ this.v = i; this.w = i; } let set = 0;
		function f(a, k){ var p = new P(a); var r = p.v + k; var w = p.w; return r + "," + w; }
		let t = []; for (let i = 0; i < 3000; i++) { if (i === 2500) Object.defineProperty(P.prototype, "w", {set(x){ set += x; }, get(){ return 7; }, configurable: true});
			const s = f(i, i >= 2000 && i < 2012 ? "s" : 1); if (i % 250 === 0 || i >= 2498 && i < 2503) t.push(s); }
		return [t.join(";"), set].join(); })()`},
	{"methodChanged", `(function(){ class P { constructor(x){ this.x = x; } m(){ return this.x + 1; } }
		function f(a){ var p = new P(a); return p.m(); }
		let t = 0; for (let i = 0; i < 3000; i++) { if (i === 2000) P.prototype.m = function(){ return this.x - 1; }; t += f(i); }
		return String(t); })()`},
}

// An object tier-2 code never made is made by the deoptimization that hands its frame to baseline
// code: once, in every slot that holds it, with the fields as last stored, in the order they were
// added.
//
// Ablate: drop escape from tier2.Optimize; no case makes an object in a deopt. Have materialize
// write each object into its first slot only: twoSlots and twoFrames differ. Have virtuals take a
// field's value from the birth's append instead of the last store (escape's StoreField): changed
// differs.
func TestTier2Escape(t *testing.T) {
	for _, tc := range tier2EscapeCases {
		t.Run(tc.name, func(t *testing.T) {
			want, _ := runStringTiers(t, tc.src)
			before := tier2.VirtualObjectsForTest()
			got, st := runBirth(t, tc.src, birthLeg{})
			if got != want {
				t.Fatalf("tier 2 = %q, bytecode = %q (%+v)", got, want, st)
			}
			n := tier2.VirtualObjectsForTest() - before
			t.Logf("%d virtual objects compiled, %d made by deopts, %d birth exits, %d deopts in inlined bodies, deopts %v",
				n, st.Materialized, st.Births, st.FrameExits, st.Deopts)
			// st.Virtual counts installed code: the back end may decline what the SSA form left.
			if n == 0 || st.Virtual == 0 {
				t.Errorf("no object was left unmade (%+v)", st)
			}
			if st.Materialized == 0 {
				t.Errorf("no deoptimization made an object (%+v)", st)
			}
			if (tc.name == "inlined" || tc.name == "method" || tc.name == "twoFrames") && st.FrameExits == 0 {
				t.Errorf("no deoptimization inside an inlined body (%+v)", st)
			}
		})
	}
}

// The object a deoptimization makes has its properties in the order they were added, of the
// prototype it was born with.
//
// Ablate: have materialize add the fields last first.
func TestTier2EscapeKeys(t *testing.T) {
	var src string
	for _, tc := range tier2EscapeCases {
		if tc.name == "keys" {
			src = tc.src
		}
	}
	made := map[string]int{}
	tier2Materialized = func(vm *VM, obj uint32) {
		keys, err := vm.ObjectKeys(value.NewObject(obj))
		if err != nil {
			t.Error(err)
		}
		proto := vm.mem.ReadUint32(mem.Ref(obj) + mem.CellHeaderSize + value.ObjProtoOff)
		ctor := proto != vm.objectProto && proto != 0
		made[fmt.Sprintf("%s %t", strings.Join(keys, ","), ctor)]++
	}
	defer func() { tier2Materialized = nil }()
	_, st := runBirth(t, src, birthLeg{})
	if len(made) != 1 || made["zeta,alpha,mid true"] == 0 {
		t.Errorf("made %v, want zeta,alpha,mid of Q.prototype (%+v)", made, st)
	}
}

// With guards deoptimizing under stress, a collection at every safe point and checked minor and
// incremental collections, what the deoptimizations make is what the bytecode tier makes.
//
// Ablate: have markBirthSpill mark nothing, or materialize not set the spill cell's length: held's
// gcstress legs differ.
func TestTier2EscapeGC(t *testing.T) {
	legs := []birthLeg{
		{name: "stress1", stress: 1},
		{name: "stress3", stress: 3},
		{name: "stress7", stress: 7},
		{name: "gcstress", gcStress: true},
		{name: "gcstress-stress", stress: 2, gcStress: true},
		{name: "gen", stress: 2, gen: true},
		{name: "gen-gcstress", stress: 3, gcStress: true, gen: true},
		{name: "inc", stress: 2, inc: true},
	}
	for _, tc := range tier2EscapeCases {
		want, _ := runStringTiers(t, tc.src)
		for _, leg := range legs {
			t.Run(tc.name+"/"+leg.name, func(t *testing.T) {
				got, st := runBirth(t, tc.src, leg)
				if got != want {
					t.Errorf("= %q, bytecode = %q (%+v)", got, want, st)
				}
				t.Logf("%d made by deopts, deopts %v", st.Materialized, st.Deopts)
			})
		}
	}
}
