package runtime

import "testing"

// TestSpreadLowered covers object spread `{...src}` and array spread `[...src]` on the native tier. The
// algorithm is a runtime walk, so it lowers to a service rather than inline code; what these pin is that
// routing it through the service preserves the bytecode tier's semantics. The cases that would catch a wrong
// wiring are the ones where spread is not a shallow memcpy: getters run, only own enumerable keys are
// taken, a string source contributes indexed units, and null/undefined contribute nothing.
func TestSpreadLowered(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"object spread", `(function(){var o={a:1,b:2};var s={...o};return JSON.stringify(s)})()`, `{"a":1,"b":2}`},
		{"later source wins", `(function(){var a={x:1},b={x:2,y:3};return JSON.stringify({...a,...b})})()`, `{"x":2,"y":3}`},
		{"later literal wins", `(function(){var o={a:1};var s={...o,a:9};return JSON.stringify(s)})()`, `{"a":9}`},
		// a getter on the source RUNS, and its result lands as a data property.
		{"getter is invoked", `(function(){var p={get g(){return 7}};return JSON.stringify({...p})})()`, `{"g":7}`},
		// own enumerable only: no inherited keys, no non-enumerable keys.
		{"prototype keys skipped", `(function(){var proto={inherited:1};var o=Object.create(proto);o.own=2;return JSON.stringify({...o})})()`, `{"own":2}`},
		{"non-enumerable skipped", `(function(){var o={};Object.defineProperty(o,"h",{value:1,enumerable:false});o.v=2;return JSON.stringify({...o})})()`, `{"v":2}`},
		{"nullish sources contribute nothing", `(function(){return JSON.stringify({...null,...undefined,a:1})})()`, `{"a":1}`},
		{"string source spreads units", `(function(){return JSON.stringify({..."ab"})})()`, `{"0":"a","1":"b"}`},
		// array spread, including the empty case and that the copy is independent of the source.
		{"array spread", `(function(){var a=[1,2,3];return [...a].join(",")})()`, "1,2,3"},
		{"empty array spread", `(function(){var a=[];return "["+[...a].join(",")+"]"})()`, "[]"},
		{"copy is independent", `(function(){var a=[1,2];var b=[...a];b.push(3);return a.length+","+b.length})()`, "2,3"},
		// a non-array iterable goes through the iterator protocol.
		{"set spreads via iterator", `(function(){var s=new Set([1,2,2,3]);return [...s].join(",")})()`, "1,2,3"},
		{"object rest destructure", `(function(){var o={a:1,b:2,c:3};var {a,...r}=o;return a+"|"+JSON.stringify(r)})()`, `1|{"b":2,"c":3}`},
		// A literal that mixes elements with a spread falls back to the incremental builder (OpAppendElem per
		// element, OpAppendSpread per spread), so element order across the boundary is what would break.
		{"literal around a spread", `(function(){var p=[1,2];return [0,...p,9].join(",")})()`, "0,1,2,9"},
		{"empty spread between literals", `(function(){var p=[];return "["+[0,...p,9].join(",")+"]"})()`, "[0,9]"},
		{"mixed length", `(function(){var p=[1];return String([0,...p,9].length)})()`, "3"},
		{"two spreads interleaved", `(function(){var a=[1],b=[2];return [...a,0,...b,9].join(",")})()`, "1,0,2,9"},
		{"same source twice", `(function(){var p=[1,2];return [...p,...p].join(",")})()`, "1,2,1,2"},
		{"literal then set", `(function(){var s=new Set([3,4]);return [0,...s].join(",")})()`, "0,3,4"},
		{"kinds preserved", `(function(){var p=["a"];return [1,...p,{}].map(x=>typeof x).join(",")})()`, "number,string,object"},
		// A literal property after a spread. A fresh object literal carries a compile-time append cursor; the
		// spread adds entries at run time, so the cursor must be invalidated or the following property appends
		// over what the spread wrote.
		{"property after spread", `(function(){var o={a:1};var t={...o,c:4};return String(t.a)+","+String(t.c)+","+Object.keys(t).length})()`, "1,4,2"},
		{"spread between properties", `(function(){var o={a:1,b:2};var t={x:0,...o,c:4};return Object.keys(t).join("")})()`, "xabc"},
		{"property overrides spread", `(function(){var o={a:1};var t={...o,a:9};return String(t.a)+","+Object.keys(t).length})()`, "9,1"},
		{"two spreads then a property", `(function(){var o={a:1};var p={b:2};var t={...o,...p,c:3};return Object.keys(t).join("")})()`, "abc"},
		{"symbol survives a later property", `(function(){var s=Symbol("f");var o={};o[s]=1;var t={...o,c:4};return String(t[s])+","+Object.keys(t).length})()`, "1,1"},
		{"assignment after spread", `(function(){var o={a:1};var t={...o};t.c=4;return String(t.a)+","+String(t.c)})()`, "1,4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, tc.src)
			if bc != nat {
				t.Fatalf("tier divergence: bytecode=%q native=%q", bc, nat)
			}
			if bc != tc.want {
				t.Fatalf("got %q, want %q", bc, tc.want)
			}
		})
	}
}
