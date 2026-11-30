package runtime

import "testing"

// TestObjectKeysKernel: Object.keys of a plain object with only its direct block and no index key
// answers in machine code (deleted, non-enumerable, symbol and accessor entries, a null prototype, an
// inherited key it must not list), and hands off index keys, a hash-indexed object, arrays, strings,
// functions, proxies, primitives and null. The want is what node v26 prints.
func TestObjectKeysKernel(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"keys", `(function () {
var out = [], i, t = 0;
var o1 = {a: 1, b: 2, c: 3}, o2 = {}, o3 = {x: 1, y: 2}; delete o3.x;
var o4 = Object.create({inherited: 1}); o4.own = 2;
var o5 = {}; Object.defineProperty(o5, "hidden", {value: 1, enumerable: false}); o5.shown = 1;
var o6 = {g: 1}; Object.defineProperty(o6, "acc", {get: function () { out.push("getter ran"); return 1; }, enumerable: true});
var o7 = {s: 1}; o7[Symbol("sym")] = 2; o7.t = 3;
var o8 = {b: 1, 2: "two", a: 2, 1: "one"};
var o9 = Object.create(null); o9.n = 1;
var big = {}; for (i = 0; i < 40; i++) big["k" + i] = i;
class C { constructor() { this.p = 1; this.q = 2; } m() {} }
var c = new C();
var objs = [o1, o2, o3, o4, o5, o6, o7, o8, o9, big, c];
for (i = 0; i < 300; i++) t += Object.keys(objs[i % objs.length]).length;
out.push(t);
for (i = 0; i < objs.length; i++) out.push(Object.keys(objs[i]).join("|"));
out.push(Object.keys([1, 2, 3]).join(), Object.keys("ab").join(), Object.keys(function f(a) {}).join(), Object.keys(42).join(), Object.keys(true).length);
out.push(Object.keys(new Proxy({pa: 1, pb: 2}, {})).join(), Object.keys(new Map([[1, 2]])).length, Object.keys(new Date(0)).length, Object.keys(/re/g).join());
try { Object.keys(null); } catch (e) { out.push(e.constructor.name); }
try { Object.keys(); } catch (e) { out.push(e.constructor.name); }
var k = Object.keys(o1); k.push("d"); out.push(k.join(), Object.keys(o1).join(), Array.isArray(k), k.length, k[0] === "a");
var frozen = Object.freeze({fa: 1, fb: 2}); out.push(Object.keys(frozen).join());
var args = (function () { return Object.keys(arguments).join(); })(5, 6); out.push(args);
var log = []; var pr = new Proxy({z: 1}, {ownKeys: function (t) { log.push("ownKeys"); return Reflect.ownKeys(t); }}); out.push(Object.keys(pr).join(), log.join());
o1.e = 5; delete o1.a; out.push(Object.keys(o1).join());
return JSON.stringify(out);
})()`,
		`[1543,"a|b|c","","y","own","shown","g|acc","s|t","1|2|b|a","n","k0|k1|k2|k3|k4|k5|k6|k7|k8|k9|k10|k11|k12|k13|k14|k15|k16|k17|k18|k19|k20|k21|k22|k23|k24|k25|k26|k27|k28|k29|k30|k31|k32|k33|k34|k35|k36|k37|k38|k39","p|q","0,1,2","0,1","","",0,"pa,pb",0,0,"","TypeError","TypeError","a,b,c,d","a,b,c",true,4,true,"fa,fb","0,1","z","ownKeys","b,c,e"]`}})
}
