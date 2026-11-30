package runtime

// ES2024 Set composition methods: union/intersection/difference/symmetricDifference and the three
// predicates, plus GetSetRecord validation (the set-like argument contract) and the brand check.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestSetOps(t *testing.T) {
	// A set-like object yielding the given values from keys() via a manual iterator (so it does not
	// depend on Array.prototype.values), with a has() backed by those values.
	const setLike = `function setLike(vals){return{size:vals.length,
		has:function(x){for(var i=0;i<vals.length;i++)if(vals[i]===x)return true;return false},
		keys:function(){var i=0;return{next:function(){return i<vals.length?{value:vals[i++],done:false}:{done:true}}}}};}`

	cases := []struct{ name, src string }{
		{"union", `[...new Set([1,2]).union(new Set([2,3]))].join()==='1,2,3'`},
		{"union set-like", setLike + `[...new Set([1]).union(setLike([2,3]))].join()==='1,2,3'`},
		{"union normalizes -0", setLike + `var r=[...new Set([1]).union(setLike([-0]))]; r.length===2 && (1/r[1])===Infinity`},
		{"intersection this-smaller", `[...new Set([1,2,3]).intersection(new Set([2,3,4]))].join()==='2,3'`},
		{"intersection other-smaller order", setLike + `[...new Set([1,2,3,4]).intersection(setLike([3,2]))].join()==='3,2'`},
		{"difference", `[...new Set([1,2,3]).difference(new Set([2]))].join()==='1,3'`},
		{"difference other-smaller", setLike + `[...new Set([1,2,3]).difference(setLike([2]))].join()==='1,3'`},
		{"symmetricDifference", `[...new Set([1,2]).symmetricDifference(new Set([2,3]))].join()==='1,3'`},
		{"isSubsetOf true", `new Set([1,2]).isSubsetOf(new Set([1,2,3]))===true`},
		{"isSubsetOf false", `new Set([1,4]).isSubsetOf(new Set([1,2,3]))===false`},
		{"isSupersetOf true", `new Set([1,2,3]).isSupersetOf(new Set([1,2]))===true`},
		{"isSupersetOf false", `new Set([1,2]).isSupersetOf(new Set([1,2,3]))===false`},
		{"isDisjointFrom true", `new Set([1,2]).isDisjointFrom(new Set([3,4]))===true`},
		{"isDisjointFrom false", `new Set([1,2]).isDisjointFrom(new Set([2,3]))===false`},
		{"result is a Set", `new Set([1]).union(new Set([2])) instanceof Set`},
		{"originals unchanged", `var a=new Set([1,2]),b=new Set([2,3]); a.union(b); a.size===2 && b.size===2`},

		// GetSetRecord validation.
		{"non-object arg throws", `var t=false; try{new Set().union(5)}catch(e){t=e instanceof TypeError} t`},
		{"NaN size throws", `var t=false; try{new Set().union({size:NaN,has:function(){},keys:function(){}})}catch(e){t=e instanceof TypeError} t`},
		{"negative size throws RangeError", `var t=false; try{new Set().union({size:-1,has:function(){},keys:function(){}})}catch(e){t=e instanceof RangeError} t`},
		{"non-callable has throws", `var t=false; try{new Set().union({size:1,has:5,keys:function(){}})}catch(e){t=e instanceof TypeError} t`},
		{"non-callable keys throws", `var t=false; try{new Set().union({size:1,has:function(){},keys:5})}catch(e){t=e instanceof TypeError} t`},

		// Brand: a Set method on a Map receiver throws.
		{"brand check", `var t=false; try{Set.prototype.union.call(new Map(), new Set())}catch(e){t=e instanceof TypeError} t`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runClass(t, tc.src); got != value.Bool(true) {
				t.Errorf("run(%q) = %v, want true", tc.src, got)
			}
		})
	}
}
