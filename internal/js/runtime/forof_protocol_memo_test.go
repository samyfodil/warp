//go:build amd64 || arm64

package runtime

// forOfArrayFastEligible checks a single sticky bool, vm.forOfProtoPatched
// (value.ObjForOfProtoPatched on the lowered tiers), set the moment any route below could have
// changed %Array.prototype%[@@iterator] or %ArrayIteratorPrototype%.next, and never cleared.
// A missed hook is a silent spec violation, not a crash, so every route that can invalidate the
// pristine-protocol conclusion must flip the bit before the guard runs again.
//
// Each row below WARMS the fast path first (200 loop entries, well past every hoist threshold),
// THEN patches the protocol through one route, then iterates again and reports both sums. A missed
// invalidation route would report the fast path's answer for the second half. The three tiers must
// also agree: the guard is a service, so an eligibility answer that drifted on the lowered tiers only
// would be invisible to the bytecode row.

import "testing"

func TestForOfProtocolMemoRevalidates(t *testing.T) {
	const warm = `var a=[1,2,3]; var s=0; for(var k=0;k<200;k++){ for(const x of a){ s+=x; } }`
	const again = `var s2=0; for(var k=0;k<200;k++){ for(const x of a){ s2+=x; } } return s+","+s2;`
	cases := []struct{ name, patch, want string }{
		// The pristine control: nothing is patched, so both halves take the fast path.
		{"unpatched", ``, `1200,1200`},
		// Route 1 — assignment into the existing entry. The slot does not move, so ONLY the re-read of
		// the entry's VALUE can catch this one.
		{"assign Array.prototype[@@iterator]",
			`Array.prototype[Symbol.iterator]=function(){var i=0,t=this;return{next:function(){return i<t.length?{value:t[i++]*10,done:false}:{value:0,done:true}}}};`,
			`1200,12000`},
		// Route 2 — redefinition to an ACCESSOR at the same slot: caught by the flags re-read.
		{"redefine @@iterator as an accessor",
			`Object.defineProperty(Array.prototype,Symbol.iterator,{configurable:true,get:function(){return function(){var i=0,t=this;return{next:function(){return i<t.length?{value:t[i++]*10,done:false}:{value:0,done:true}}}}}});`,
			`1200,12000`},
		// Route 3 — deletion: the entry is tombstoned or shifted away, and the array stops being
		// iterable at all.
		{"delete @@iterator", `delete Array.prototype[Symbol.iterator];`, `1200,TypeError`},
		// Route 4 — the OTHER probe: %ArrayIteratorPrototype%.next. The fast path bypasses next
		// entirely, so a patched next MUST send the loop back to the protocol.
		{"patch %ArrayIteratorPrototype%.next",
			`var ip=Object.getPrototypeOf([][Symbol.iterator]());var on=ip.next;ip.next=function(){var r=on.call(this);if(!r.done){r.value=r.value*10}return r};`,
			`1200,12000`},
		// Route 5 — a `return` method appearing on the iterator's chain. The fast path skips
		// IteratorClose, which is only sound while no `return` is reachable.
		{"return appears on %ArrayIteratorPrototype%",
			`var ip=Object.getPrototypeOf([][Symbol.iterator]());var n=0;ip.return=function(){n++;return{done:true}};`,
			`1200,1200`},
	}
	for _, c := range cases {
		src := `(function(){ ` + warm + `; ` + c.patch + ` var r; try { ` + again +
			` } catch(e) { return s+","+e.constructor.name } })()`
		bc := runTierPacked(t, src)
		nat := runTierPacked(t, src, WithNative())
		if bc != nat {
			t.Errorf("%s: tier divergence\n  bytecode %v\n  native   %v\n  src: %s",
				c.name, bc, nat, src)
		}
		if bc != c.want {
			t.Errorf("%s: got %v, want %v\n  src: %s", c.name, bc, c.want, src)
		}
	}
}
