package runtime

import "testing"

// TestTypedArrayCallbackKernels: map, filter, forEach, some, every, find, findIndex, findLast,
// findLastIndex, reduce and reduceRight, whose kernels ask the caller for each callback, warmed so
// machine code calls them: every element type, results the callback makes a Number of (valueOf,
// BigInt TypeError), thrown errors, a buffer a callback resizes or detaches, a species constructor
// the callbacks change, a filter that keeps elements past the end, subclasses, BigInt arrays (all in
// Go), an empty array and one past the kernel's size. The want is what node v26.0.0 prints.
func TestTypedArrayCallbackKernels(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"typed array callbacks", `(function(){
var out = [];
function show(t) { return t.constructor.name + ":" + Array.prototype.join.call(t, ","); }
var a = new Uint8Array(32); for (var k = 0; k < 32; k++) a[k] = k * 9;
var s = 0;
for (var i = 0; i < 300; i++) {
  var m = a.map(function (x, j) { return x + j; }); s += m[3] + m.length;
  var f = a.filter(function (x) { return x % 2 === 0; }); s += f.length;
  a.forEach(function (x) { s += x; });
  s += a.some(function (x) { return x > 200; }) + a.every(function (x) { return x < 300; });
  s += a.find(function (x) { return x > 100; }) + a.findIndex(function (x) { return x > 100; });
  s += a.findLast(function (x) { return x < 100; }) + a.findLastIndex(function (x) { return x < 100; });
  s += a.reduce(function (p, c) { return p + c; }) + a.reduceRight(function (p, c, i) { return p + c * i; }, 1);
}
out.push(s);
var f64 = new Float64Array([1.5, -0, NaN, 3]);
out.push(show(f64.map(function (x) { return x * 2; })), show(f64.filter(function (x) { return x === x; })), Object.is(f64.map(function (x) { return x; })[1], -0));
var i8 = new Int8Array([100, 100, -100]); out.push(show(i8.map(function (x) { return x * 2; })), show(new Uint8ClampedArray([1, 2, 3]).map(function (x) { return x * 100; })), show(new Float32Array([1, 2]).map(function (x) { return x / 3; })));
out.push(show(new Uint8Array([1, 2, 3]).map(function (x, i) { return i % 2 ? "7" : { valueOf: function () { return 9; } }; })));
try { new Uint8Array(2).map(function () { return 1n; }); out.push("no"); } catch (e) { out.push(e.constructor.name); }
try { new Uint8Array(2).map(function () { throw new RangeError("r"); }); out.push("no"); } catch (e) { out.push(e.constructor.name); }
try { new Uint8Array(2).map(5); out.push("no"); } catch (e) { out.push(e.message); }
try { Uint8Array.prototype.map.call([1], function () {}); out.push("no"); } catch (e) { out.push(e.constructor.name); }
try { new Uint8Array(0).reduce(function () {}); out.push("no"); } catch (e) { out.push(e.message); }
out.push(new Uint8Array(0).reduce(function () {}, 5), new Uint8Array(0).find(function () { return 1; }), new Uint8Array(0).findLastIndex(function () { return 1; }), show(new Uint8Array(0).map(function () { return 1; })), show(new Uint8Array(0).filter(function () { return 1; })));
var b = new BigInt64Array([1n, 2n, 3n]); out.push(show(b.map(function (x) { return x * 2n; })), show(b.filter(function (x) { return x > 1n; })), b.reduce(function (p, c) { return p + c; }), b.find(function (x) { return x > 1n; }));
var log = [];
var rab = new ArrayBuffer(8, {maxByteLength: 16}), rt = new Uint8Array(rab); rt.set([1, 2, 3, 4, 5, 6, 7, 8]);
out.push(show(rt.map(function (x, i) { if (i == 1) rab.resize(3); log.push(x); return x + 1; })), log.join("|"));
rab.resize(8); rt.set([1, 2, 3, 4, 5, 6, 7, 8]); log = [];
out.push(show(rt.filter(function (x, i) { if (i == 1) rab.resize(3); log.push(x); return true; })), log.join("|"));
rab.resize(8); rt.set([1, 2, 3, 4, 5, 6, 7, 8]); log = [];
out.push(rt.reduce(function (p, c, i) { if (i == 2) rab.resize(4); log.push(c); return p + (c | 0); }, 0), log.join("|"));
rab.resize(8); log = [];
rt.forEach(function (x, i) { if (i == 0) rab.resize(16); log.push(x); }); out.push(log.join("|"));
var d = new Uint8Array([1, 2, 3]); log = [];
d.forEach(function (x, i, arr) { log.push(arr === d, this === d, i); }, d); out.push(log.join(","));
d.forEach(function () { "use strict"; log.push(this === undefined); }); out.push(log.slice(-3).join(","));
for (var w = 0; w < 2; w++) {
  var rb = new ArrayBuffer(4, {maxByteLength: 8}), ru = new Uint8Array(rb); ru.set([1, 2, 3, 4]);
  out.push(show(ru.filter(function (x, i) { if (i == 1) { rb.resize(2); ru.constructor = Float64Array; } return true; })));
  rb = new ArrayBuffer(4, {maxByteLength: 8}); ru = new Uint8Array(rb); ru.set([1, 2, 3, 4]); log = [];
  out.push(show(ru.filter(function (x, i) { if (i == 1) rb.resize(2); if (i == 2) rb.resize(4); log.push(x); return x !== 4; })), log.join("|"));
}
var c = new Uint8Array([1, 2, 3, 4]);
out.push(show(c.filter(function (x, i) { if (i == 1) c.constructor = Int16Array; return x > 1; })));
class U extends Uint8Array {} var u = new U([1, 2, 3]); out.push(u.map(function (x) { return x; }).constructor.name, u.filter(function (x) { return x > 1; }).constructor.name);
var sp = new Uint8Array([1, 2, 3]); sp.constructor = {[Symbol.species]: Int16Array}; out.push(show(sp.map(function (x) { return x * 1000; })), show(sp.filter(function (x) { return x > 1; })));
var TA = Object.getPrototypeOf(Uint8Array), tg = Object.getOwnPropertyDescriptor(TA, Symbol.species);
var k8 = new Uint8Array([1, 2, 3]); var kf = k8.filter(function (x, i) { if (i == 0) Object.defineProperty(TA, Symbol.species, {get: function () { return Int16Array; }, configurable: true}); return true; });
out.push(show(kf)); Object.defineProperty(TA, Symbol.species, tg); out.push(show(k8.map(function (x) { return x; })));
var big = new Uint8Array(2 << 20); big[5] = 9; out.push(big.map(function (x) { return x + 1; })[5], big.filter(function (x) { return x; }).length);
var t3 = new Float32Array([1.5, 2.5]); out.push(t3.reduceRight(function (p, c) { return p + "," + c; }), t3.reduce(function (p, c) { return p + "," + c; }, "s"), t3.findLast(function (x) { return x < 2; }));
out.push(new Uint8Array([5, 6]).find(function (x, i, arr) { arr[1] = 1; return x == 1; }));
return out.join("\n");
})()`,
		`23505300
Float64Array:3,0,NaN,6
Float64Array:1.5,0,3
true
Int8Array:-56,-56,56
Uint8ClampedArray:100,200,255
Float32Array:0.3333333432674408,0.6666666865348816
Uint8Array:9,7,9
TypeError
RangeError
5 is not a function
TypeError
Reduce of empty array with no initial value
5

-1
Uint8Array:
Uint8Array:
BigInt64Array:2,4,6
BigInt64Array:2,3
6
2
Uint8Array:2,3,4,0,0,0,0,0
1|2|3|||||
Uint8Array:1,2,3,0,0,0,0,0
1|2|3|||||
10
1|2|3|4||||
1|2|3|4|0|0|0|0
true,true,0,true,true,1,true,true,2
true,true,true
Float64Array:1,2,NaN,NaN
Uint8Array:1,2,0,0
1|2||0
Float64Array:1,2,NaN,NaN
Uint8Array:1,2,0,0
1|2||0
Int16Array:2,3,4
U
U
Int16Array:1000,2000,3000
Int16Array:2,3
Int16Array:1,2,3
Uint8Array:1,2,3
10
1
2.5,1.5
s,1.5,2.5
1.5
1`}})
}

func init() {
	for _, m := range []struct{ name, call string }{
		{"forEach", `t.forEach(x => x)`}, {"some", `t.some(x => false)`},
		{"every", `t.every(x => true)`}, {"find", `t.find(x => false)`}, {"findIndex", `t.findIndex(x => false)`},
		{"findLast", `t.findLast(x => false)`}, {"findLastIndex", `t.findLastIndex(x => false)`},
		{"reduce", `t.reduce((p, c) => p + c, 0)`}, {"reduceRight", `t.reduceRight((p, c) => p + c, 0)`},
	} {
		builtinPollOnRequestCases = append(builtinPollOnRequestCases, builtinPollCase{"typed array " + m.name, `var t = new Uint8Array(40000)`, m.call})
	}
}
