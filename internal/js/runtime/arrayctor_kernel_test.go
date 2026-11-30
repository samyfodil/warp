//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestArrayCtorKernel: Array called or constructed runs its native kernel: a Number length is an
// array of holes, any other argument list an array of the items, and a length that is not a uint32
// (a RangeError), one past the kernel's elements, a subclass and another newTarget hand off; a hot
// new Array(n) needs no handoff. The want is what node v26.0.0 prints.
func TestArrayCtorKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"arrayctor", `(function () {
var out = [], i, a;
function d(x) { return x.length + ":" + Object.keys(x).join(",") + ":" + (Object.getPrototypeOf(x) === Array.prototype) + ":" + JSON.stringify(x); }
for (i = 0; i < 3; i++) out.push(d(new Array(i)), d(Array(i + 1)));
out.push(d(new Array()), d(Array()), d(new Array(-0)), d(new Array("3")), d(new Array(1, 2, 3)), d(Array(1, "a", null)), d(new Array(1.5, 2)), d(new Array({})), d(new Array(undefined)));
for (var bad of [2.5, -1, NaN, Infinity, 4294967296]) { try { new Array(bad); out.push("no"); } catch (e) { out.push(e.constructor.name); } }
a = new Array(3); a.push(7); out.push(d(a), 1 in a, a[3]);
a = new Array(4).fill(0); a[1] = "x"; out.push(d(a));
out.push(new Array(100000).length, Array(4294967295).length);
class A extends Array {}
var s = new A(3); out.push(s.length, s instanceof A, Object.getPrototypeOf(s) === A.prototype);
var r = Reflect.construct(Array, [2], Object); out.push(Array.isArray(r), Object.getPrototypeOf(r) === Object.prototype, r.length);
out.push(d(Array.call(null, 2)), d(Array.apply(null, [1, 2])), [1, 2].map(Array).length);
return JSON.stringify(out);
})()`,
		`["0::true:[]","1::true:[null]","1::true:[null]","2::true:[null,null]","2::true:[null,null]","3::true:[null,null,null]","0::true:[]","0::true:[]","0::true:[]","1:0:true:[\"3\"]","3:0,1,2:true:[1,2,3]","3:0,1,2:true:[1,\"a\",null]","2:0,1:true:[1.5,2]","1:0:true:[{}]","1:0:true:[null]","RangeError","RangeError","RangeError","RangeError","RangeError","4:3:true:[null,null,null,7]",false,7,"4:0,1,2,3:true:[0,\"x\",0,0]",100000,4294967295,3,true,true,true,true,2,"2::true:[null,null]","2:0,1:true:[1,2]",2]`}})
	p := compileProgram(t, `function run() { var n = 0; for (var i = 0; i < 200; i++) { n += new Array(i & 7).length + Array(1, 2).length; } return n; } run()`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpConstruct || op == bytecode.OpCall {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want || n > 4 {
		t.Fatalf("native %q, bytecode %q, %d constructs or calls handed off", got, want, n)
	}
}
