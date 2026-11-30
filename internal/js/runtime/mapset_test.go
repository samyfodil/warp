package runtime

// Map/Set conformance: key equality (SameValueZero), insertion-order iteration, the deterministic
// hash table's grow/delete/clear behavior, live iteration, and brand checks. runClass drives
// parse→compile→run with builtins installed and returns the program's completion value.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestMapSetBool(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"basic get", `var m=new Map(); m.set(1,'a'); m.get(1)==='a'`},
		{"has/delete", `var m=new Map(); m.set(1,1); var h=m.has(1); m.delete(1); h && !m.has(1) && m.size===0`},
		{"delete returns bool", `var m=new Map(); m.set(1,1); m.delete(1)===true && m.delete(1)===false`},
		{"overwrite keeps size", `var m=new Map(); m.set(1,'a'); m.set(1,'b'); m.get(1)==='b' && m.size===1`},
		{"set chains", `var m=new Map(); m.set(1,2)===m`},

		// SameValueZero key semantics.
		{"NaN key", `var m=new Map(); m.set(NaN,7); m.get(NaN)===7 && m.has(NaN)`},
		{"minus zero normalized", `var m=new Map(); m.set(-0,7); m.get(0)===7 && m.has(0)`},
		{"number vs string distinct", `var m=new Map(); m.set(1,'n'); m.set('1','s'); m.size===2 && m.get(1)==='n' && m.get('1')==='s'`},
		{"object identity keys", `var a={},b={}; var m=new Map(); m.set(a,1); m.set(b,2); m.get(a)===1 && m.get(b)===2 && m.size===2`},

		// Iteration order + shapes.
		{"insertion order", `var m=new Map(); m.set('c',3); m.set('a',1); m.set('b',2); var k=''; for(var e of m) k+=e[0]; k==='cab'`},
		{"entries shape", `var m=new Map([[1,2]]); var e=[...m.entries()][0]; e[0]===1 && e[1]===2`},
		{"keys/values", `var m=new Map([['a',1],['b',2]]); [...m.keys()].join('')==='ab' && [...m.values()].join('')==='12'`},
		{"map @@iterator is entries", `Map.prototype[Symbol.iterator]===Map.prototype.entries`},
		{"forEach args order", `var m=new Map([[1,10],[2,20]]); var s=0; m.forEach(function(v,k){s+=v*100+k}); s===3003`},
		{"forEach thisArg", `var o={n:5}; var ok=false; new Map([[1,1]]).forEach(function(){ok=this.n===5},o); ok`},

		// Construction from an iterable.
		{"ctor iterable", `new Map([[1,2],[3,4]]).get(3)===4`},
		{"ctor empty", `new Map().size===0 && new Map(null).size===0 && new Map(undefined).size===0`},

		// Live iteration semantics.
		{"add during iteration seen", `var m=new Map(); m.set(1,1); var it=m.entries(); var a=it.next().value[0]; m.set(2,2); var b=it.next().value[0]; a===1 && b===2 && it.next().done`},
		{"delete-ahead skipped", `var m=new Map([[1,1],[2,2],[3,3]]); var it=m.keys(); it.next(); m.delete(2); it.next().value===3`},
		{"clear during iteration ends it", `var m=new Map([[1,1],[2,2]]); var it=m[Symbol.iterator](); it.next(); m.clear(); it.next().done`},
		{"add after clear", `var m=new Map([[1,1]]); m.clear(); m.set(9,9); m.size===1 && m.get(9)===9`},

		// Brand + receiver checks.
		{"cross-brand throws", `var t=false; try{ Map.prototype.get.call(new Set()); }catch(e){t=e instanceof TypeError} t`},
		{"plain object receiver throws", `var t=false; try{ Map.prototype.has.call({}); }catch(e){t=e instanceof TypeError} t`},
		{"ctor requires new", `var t=false; try{ Map(); }catch(e){t=e instanceof TypeError} t`},
		{"size on proto not instance", `!new Map().hasOwnProperty('size')`},
		{"toStringTag", `new Map()[Symbol.toStringTag]==='Map' && new Set()[Symbol.toStringTag]==='Set'`},

		// Set.
		{"set dedups", `var s=new Set([1,2,2,3]); s.size===3 && s.has(2) && !s.has(5)`},
		{"set order", `var s=new Set([3,1,2]); [...s].join('')==='312'`},
		{"set add chains", `var s=new Set(); s.add(1)===s`},
		{"set keys is values", `Set.prototype.keys===Set.prototype.values`},
		{"set @@iterator is values", `Set.prototype[Symbol.iterator]===Set.prototype.values`},
		{"set entries shape", `var e=[...new Set([5]).entries()][0]; e[0]===5 && e[1]===5`},
		{"set forEach value is key", `var ok=false; new Set([7]).forEach(function(v,k){ok=v===7&&k===7}); ok`},
		{"set cross-brand throws", `var t=false; try{ Set.prototype.add.call(new Map()); }catch(e){t=e instanceof TypeError} t`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runClass(t, tc.src); got != value.Bool(true) {
				t.Errorf("run(%q) = %v, want true", tc.src, got)
			}
		})
	}
}

func TestMapSetNumeric(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Grow past the initial capacity (forces rehash with index/value preservation).
		{"map grow size", `var m=new Map(); for(var i=0;i<100;i++)m.set(i,i*2); m.size`, 100},
		{"map grow lookup", `var m=new Map(); for(var i=0;i<100;i++)m.set(i,i*2); m.get(37)+m.get(99)`, 74 + 198},
		{"set grow dedup", `var s=new Set(); for(var i=0;i<100;i++)s.add(i%10); s.size`, 10},
		{"delete then regrow", `var m=new Map(); for(var i=0;i<50;i++)m.set(i,i); for(var i=0;i<25;i++)m.delete(i); for(var i=100;i<150;i++)m.set(i,i); m.size`, 75},
		{"sum after churn", `var m=new Map(); for(var i=0;i<20;i++)m.set(i,i); m.delete(5); m.delete(10); var s=0; m.forEach(function(v){s+=v}); s`, 190 - 15},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runClass(t, tc.src); got.Number() != tc.want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}
