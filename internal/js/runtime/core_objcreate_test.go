//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"slices"
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestCoreObjectCreate: Object.create answers as node does whether the kernel or Go makes the object:
// objects, functions, proxies and null as prototypes, each other kind of value a TypeError, a
// properties object (null a TypeError, undefined none, a primitive none), prototypes changed after,
// frozen and non-extensible results, objects past their cell, keys of each kind and order.
func TestCoreObjectCreate(t *testing.T) {
	runCoreCases(t, []coreCase{{`var out = [], J = JSON.stringify, D = Object.getOwnPropertyDescriptor;
function d(o, k) { var x = D(o, k); return x === undefined ? 'none' : Object.keys(x).map(function (n) { var v = x[n]; return n + '=' + (typeof v === 'function' ? 'fn' : String(v)); }).join(','); }
function t(f) { try { out.push(String(f())); } catch (e) { out.push(e.constructor.name); } }
var p = {x: 1, get g() { return 2; }};
var o1 = Object.create(p); out.push(o1.x, o1.g, Object.getPrototypeOf(o1) === p, Object.keys(o1).length, J(o1));
var o2 = Object.create(null); out.push(Object.getPrototypeOf(o2), 'toString' in o2); o2.a = 1; o2.b = 2; out.push(J(o2), Object.keys(o2).join());
var o3 = Object.create(Object.prototype); o3.a = 1; o3.b = 2; out.push(J(o3), o3.hasOwnProperty('a'), Object.getPrototypeOf(o3) === Object.prototype, o3 + '');
var o4 = Object.create(Array.prototype); out.push(Array.isArray(o4), o4 instanceof Array, o4.length);
var f = function () {}; var o5 = Object.create(f); out.push(o5.call === Function.prototype.call, typeof o5, Object.getPrototypeOf(o5) === f);
var o6 = Object.create(Object.create(null)); out.push(Object.getPrototypeOf(Object.getPrototypeOf(o6)));
t(function () { return Object.create(); });
t(function () { return Object.create(undefined); });
t(function () { return Object.create(1); });
t(function () { return Object.create('s'); });
t(function () { return Object.create(true); });
t(function () { return Object.create(Symbol()); });
t(function () { return Object.create(1n); });
t(function () { return Object.create(null, null); });
t(function () { return typeof Object.create(null, undefined); });
t(function () { return Object.keys(Object.create({}, 5)).length; });
t(function () { return J(Object.create(null, {a: {value: 1, enumerable: true}})); });
t(function () { return J(Object.create(p, {a: {value: 1, enumerable: true}, b: {get: function () { return 2; }, enumerable: true}})); });
t(function () { return Object.create({}, {a: 5}); });
var o7 = Object.create(new Proxy({}, {get: function (t, k) { return 'px' + String(k); }})); out.push(o7.foo);
var o8 = Object.create(Object.create(p)); out.push(o8.x, o8.g);
class A { m() { return 'm'; } } var o9 = Object.create(A.prototype); out.push(o9 instanceof A, o9.m(), o9.constructor === A);
var o10 = Object.create(Math); out.push(o10.PI, Object.keys(o10).length);
var o11 = Object.create(globalThis); out.push(typeof o11.Object);
var big = Object.create(p); for (var i = 0; i < 20; i++) big['k' + i] = i; out.push(Object.keys(big).length, big.k19, big.x);
var big2 = Object.create(null); for (var i = 0; i < 20; i++) big2['k' + i] = i; out.push(Object.keys(big2).length, big2.k19);
var fr = Object.freeze(Object.create(p)); fr.z = 1; out.push(fr.z, Object.isFrozen(fr));
var ne = Object.preventExtensions(Object.create(null)); t(function () { 'use strict'; ne.z = 1; });
var sp = Object.create(p); Object.setPrototypeOf(sp, null); out.push(Object.getPrototypeOf(sp), sp.x);
p.y = 'later'; out.push(o1.y, o8.y);
var s = Symbol('s'), o12 = Object.create(null); o12[s] = 1; o12.a = 2; o12[1] = 3; out.push(Reflect.ownKeys(o12).map(String).join());
var o13 = Object.create(null); o13.__proto__ = 5; out.push(Object.keys(o13).join(), o13.__proto__, Object.getPrototypeOf(o13));
var o14 = Object.create(Object.prototype); o14.__proto__ = null; out.push(Object.getPrototypeOf(o14));
var made = []; for (var i = 0; i < 50; i++) { var m = Object.create(i % 2 ? null : Object.prototype); m.a = i; m.b = i * 2; made.push(m); } out.push(made.map(function (m) { return m.a + m.b; }).join().length, J(made[3]), J(made[4]));
var made2 = []; for (var i = 0; i < 30; i++) { var m = Object.create(p); m.a = i; made2.push(m); } out.push(made2[29].x + made2[29].a);
var o15 = Object.create(null); out.push(Object.getOwnPropertyNames(o15).length, o15.hasOwnProperty, Object.hasOwn(o15, 'a'));
var o16 = Object.create(Object.create(null, {inherited: {value: 16}})); out.push(o16.inherited);
for (var k in Object.create({a: 1, b: 2})) out.push('in' + k);
var arr = Object.create([1, 2, 3]); out.push(arr.length, arr[1], Object.keys(arr).length);
out.push(Object.create(Object.prototype) instanceof Object, Object.create(null) instanceof Object);
out.push(J(Object.create(Object.prototype, {z: {value: 1, enumerable: true}})), Object.create(Object.prototype, undefined) + '');
t(function () { return J(Object.create(null, new Proxy({a: {value: 1, enumerable: true}}, {}))); });
t(function () { return Object.create(null, 'ab'); });
t(function () { return Object.create(null, [{value: 1}]) instanceof Object; });
var ap = []; ap.x = {value: 'ax', enumerable: true}; t(function () { return J(Object.create(null, ap)); });
t(function () { return J(Object.create(Object.prototype, {a: {value: 1, enumerable: true}, b: 5})); });
t(function () { return Object.keys(Object.create(Object.prototype, {a: {get: 5}})).length; });
var cg = {}; Object.defineProperty(cg, 'a', {get: function () { out.push('cg'); return {value: 1}; }, enumerable: true}); t(function () { return J(Object.create(null, cg)); });
t(function () { return J(Object.create({}, Object.create({a: {value: 1}}))); });
out.join('|')`,
		`1|2|true|0|{}||false|{"a":1,"b":2}|a,b|{"a":1,"b":2}|true|true|[object Object]|false|true|0|true|object|true||TypeError|TypeError|TypeError|TypeError|TypeError|TypeError|TypeError|TypeError|object|0|{"a":1}|{"a":1,"b":2}|TypeError|pxfoo|1|2|true|m|true|3.141592653589793|0|function|20|19|1|20|19||true|TypeError|||later|later|1,a,Symbol(s)|__proto__|5|||161|{"a":3,"b":6}|{"a":4,"b":8}|30|0||false|16|ina|inb|3|2|0|true|false|{"z":1}|[object Object]|{"a":1}|TypeError|false|{"x":"ax"}|TypeError|TypeError|cg|{}|{}`, 0, false}})
}

// TestCoreObjectDefineProperties: Object.defineProperties answers as node does whether the kernel
// or Go defines: data and accessor descriptors, symbol and index and canonical numeric keys in
// order, every descriptor read before any define, a define that fails after others were made,
// invalid descriptors, a properties object that is the target or inherits or has accessors or is a
// proxy, a descriptor that is the target or has it in its chain, redefines, arrays, proxies and
// objects of no prototype, and objects past their cell.
func TestCoreObjectDefineProperties(t *testing.T) {
	runCoreCases(t, []coreCase{{`var out = [], J = JSON.stringify, D = Object.getOwnPropertyDescriptor;
function d(o, k) { var x = D(o, k); return x === undefined ? 'none' : Object.keys(x).map(function (n) { var v = x[n]; return n + '=' + (typeof v === 'function' ? 'fn' : String(v)); }).join(','); }
function t(f) { try { out.push(String(f())); } catch (e) { out.push(e.constructor.name); } }
var o1 = {}; out.push(Object.defineProperties(o1, {a: {value: 1, enumerable: true}, b: {value: 2}, c: {get: function () { return 3; }, enumerable: true}}) === o1, J(o1), d(o1, 'a'), d(o1, 'b'), d(o1, 'c'), Object.keys(o1).join());
var o2 = {x: 0}; Object.defineProperties(o2, {y: {value: 1, writable: true, enumerable: true, configurable: true}, z: {set: function (v) {}, configurable: true}}); out.push(d(o2, 'y'), d(o2, 'z'), Reflect.ownKeys(o2).join());
var s = Symbol('s'), o3 = {}; var props3 = {}; props3[s] = {value: 's', enumerable: true}; props3.a = {value: 'a', enumerable: true}; Object.defineProperties(o3, props3); out.push(Reflect.ownKeys(o3).map(String).join(), o3[s], o3.a);
var o4 = {}; Object.defineProperties(o4, {a: {value: 1}, b: {value: 2}}); out.push(Object.getOwnPropertyNames(o4).join(), Object.keys(o4).length);
var o5 = {}; Object.defineProperties(o5, {}); out.push(J(o5));
var pn = {a: {value: 1}}; Object.defineProperty(pn, 'hidden', {value: {value: 'h'}, enumerable: false}); var o6 = {}; Object.defineProperties(o6, pn); out.push(Object.getOwnPropertyNames(o6).join());
var o7 = {}; Object.defineProperties(o7, Object.create({inherited: {value: 1}}, {own: {value: {value: 2}, enumerable: true}})); out.push(Object.getOwnPropertyNames(o7).join());
t(function () { return Object.defineProperties({}, {a: {value: 1}, b: {get: 5}}); });
var o8 = {}; t(function () { return Object.defineProperties(o8, {a: {value: 1}, b: {get: 5}}); }); out.push(Object.getOwnPropertyNames(o8).join() || 'none');
var o9 = {}; t(function () { return Object.defineProperties(o9, {a: {value: 1}, b: 5}); }); out.push(Object.getOwnPropertyNames(o9).join() || 'none');
var o10 = {}; t(function () { return Object.defineProperties(o10, {a: {value: 1}, b: {value: 1, get: function () {}}}); }); out.push(Object.getOwnPropertyNames(o10).join() || 'none');
var o11 = {}; Object.defineProperty(o11, 'k', {value: 1}); t(function () { return Object.defineProperties(o11, {a: {value: 1}, k: {value: 2}}); }); out.push(Object.getOwnPropertyNames(o11).join(), o11.a, o11.k);
var o12 = {}; Object.defineProperty(o12, 'k', {value: 1}); t(function () { return Object.defineProperties(o12, {a: {value: 1}, k: {value: 1}, b: {value: 2}}); }); out.push(Object.getOwnPropertyNames(o12).join());
t(function () { return Object.defineProperties(Object.freeze({}), {a: {value: 1}}); });
t(function () { return Object.defineProperties(Object.preventExtensions({}), {a: {value: 1}}); });
t(function () { return Object.defineProperties({}); });
t(function () { return Object.defineProperties({}, undefined); });
t(function () { return Object.defineProperties({}, null); });
t(function () { return Object.defineProperties(5, {}); });
t(function () { return J(Object.defineProperties({}, 5)); });
t(function () { return J(Object.defineProperties({}, 'ab')); });
t(function () { return J(Object.defineProperties({}, [{value: 1}])); });
var o13 = {a: 1}; Object.defineProperties(o13, {a: {value: 2}}); out.push(d(o13, 'a'));
var o14 = {a: 1}; Object.defineProperties(o14, {a: {enumerable: false}}); out.push(d(o14, 'a'));
var o15 = {a: 1}; Object.defineProperties(o15, {a: {get: function () { return 15; }}}); out.push(o15.a, d(o15, 'a'));
var o16 = {}; var self = {a: {value: 1, enumerable: true}}; self.self = self; t(function () { return Object.defineProperties(self, self); });
var o17 = {a: {value: 17}}; Object.defineProperties(o17, o17); out.push(J(Object.getOwnPropertyNames(o17)));
var o18 = {}; var dsc = {value: 18, enumerable: true}; Object.defineProperties(o18, {a: dsc, b: dsc}); out.push(J(o18));
var o19 = {}; var chain = Object.create(o19); t(function () { return Object.defineProperties(o19, {a: chain}); }); out.push(Object.getOwnPropertyNames(o19).join());
var o20 = {}; var viaTo = {a: Object.create(o20, {value: {value: 'x'}})}; Object.defineProperties(o20, viaTo); out.push(d(o20, 'a'));
var o21 = {}; Object.defineProperties(o21, {b: {value: 1, enumerable: true}, '1': {value: 'x', enumerable: true}, a: {value: 2, enumerable: true}}); out.push(Object.keys(o21).join(), J(o21)); out.push(Object.getOwnPropertyNames(o21).join(), Reflect.ownKeys(o21).join());
var o22 = {}; var gp = {}; Object.defineProperty(gp, 'a', {get: function () { out.push('getter-ran'); return {value: 22}; }, enumerable: true}); Object.defineProperties(o22, gp); out.push(o22.a);
var o23 = {}; Object.defineProperties(o23, new Proxy({a: {value: 23}}, {})); out.push(o23.a);
var o24 = new Proxy({}, {}); Object.defineProperties(o24, {a: {value: 24, enumerable: true}}); out.push(J(o24));
var o25 = []; Object.defineProperties(o25, {length: {value: 0}, x: {value: 25}}); out.push(o25.x, o25.length);
var o26 = {}; Object.defineProperties(o26, {'-0': {value: 1, enumerable: true}, '1.5': {value: 2, enumerable: true}}); out.push(Object.keys(o26).join());
var o27 = Object.create(null); Object.defineProperties(o27, {a: {value: 27, enumerable: true}}); out.push(o27.a, Object.getPrototypeOf(o27));
var big = {}; var bp = {}; for (var i = 0; i < 20; i++) bp['k' + i] = {value: i, enumerable: true}; Object.defineProperties(big, bp); out.push(Object.keys(big).length, big.k19);
var o28 = {}; Object.defineProperties(o28, {a: {value: {deep: 1}, writable: true}}); o28.a.deep++; out.push(J(o28.a));
var o29 = {}; Object.defineProperties(o29, {a: {value: 1, enumerable: true}}); Object.defineProperties(o29, {a: {value: 1, enumerable: true}}); out.push(d(o29, 'a'));
var made = []; for (var i = 0; i < 40; i++) { var m = {}; Object.defineProperties(m, {a: {value: i, enumerable: true}, b: {get: function () { return 1; }, enumerable: true}}); made.push(m); } out.push(made[39].a + made[39].b, Object.keys(made[3]).join());
var o30 = {}; Object.defineProperties(o30, {a: {value: 30, writable: 1, enumerable: 'x', configurable: 0}}); out.push(d(o30, 'a'));
var o31 = {}; Object.defineProperties(o31, {a: {get: undefined, set: undefined}}); out.push(d(o31, 'a'));
var o32 = {}; t(function () { return Object.defineProperties(o32, {a: {value: 1}, b: {writable: true, get: function () {}}}); }); out.push(Object.getOwnPropertyNames(o32).length);
var o33 = {}; Object.defineProperties(o33, {a: Object.create({value: 33, enumerable: true})}); out.push(d(o33, 'a'));
var o34 = {}; var ro = Object.create(null, {a: {value: {value: 34}, enumerable: true}}); Object.defineProperties(o34, ro); out.push(o34.a);
var oh = {}; Object.defineProperties(oh, {value: {value: 'v1'}, b: Object.create(oh)}); out.push(d(oh, 'b'), oh.value);
var op = {}; t(function () { return Object.defineProperties(op, {a: new Proxy({value: 1, enumerable: true}, {})}); }); out.push(d(op, 'a'));
var oq = {}; t(function () { return Object.defineProperties(oq, {a: [1], b: function () {}}); }); out.push(Object.getOwnPropertyNames(oq).join());
var or = {}; t(function () { return Object.defineProperties(or, {a: {value: 1}, b: new Proxy({get: 5}, {})}); }); out.push(Object.getOwnPropertyNames(or).join() || 'none');
out.join('|')`,
		`true|{"a":1,"c":3}|value=1,writable=false,enumerable=true,configurable=false|value=2,writable=false,enumerable=false,configurable=false|get=fn,set=undefined,enumerable=true,configurable=false|a,c|value=1,writable=true,enumerable=true,configurable=true|get=undefined,set=fn,enumerable=false,configurable=true|x,y,z|a,Symbol(s)|s|a|a,b|0|{}|a|own|TypeError|TypeError|none|TypeError|none|TypeError|none|TypeError|k,a|1|1|[object Object]|k,a,b|TypeError|TypeError|TypeError|TypeError|TypeError|TypeError|{}|TypeError|{}|value=2,writable=true,enumerable=true,configurable=true|value=1,writable=true,enumerable=false,configurable=true|15|get=fn,set=undefined,enumerable=true,configurable=true|[object Object]|["a"]|{"a":18,"b":18}|[object Object]|a|value=x,writable=false,enumerable=false,configurable=false|1,b,a|{"1":"x","b":1,"a":2}|1,b,a|1,b,a|getter-ran|22|23|{"a":24}|25|0|-0,1.5|27||20|19|{"deep":2}|value=1,writable=false,enumerable=true,configurable=false|40|a,b|value=30,writable=true,enumerable=true,configurable=false|get=undefined,set=undefined,enumerable=false,configurable=false|TypeError|0|value=33,writable=false,enumerable=true,configurable=false|34|value=undefined,writable=false,enumerable=false,configurable=false|v1|[object Object]|value=1,writable=false,enumerable=true,configurable=false|[object Object]|a,b|TypeError|none`, 0, false}})
}

// TestCoreObjectGetOwnPropertyDescriptors: Object.getOwnPropertyDescriptors answers as node does
// whether the kernel or Go makes the result: data and accessor properties of each attributes,
// symbols after strings, index keys, past eight properties, a nullish value a TypeError, primitives,
// arrays, functions, proxies, frozen objects, a bound getter, inherited properties, and the result
// and its descriptors being new objects.
func TestCoreObjectGetOwnPropertyDescriptors(t *testing.T) {
	runCoreCases(t, []coreCase{{`var out = [], J = JSON.stringify;
function fmt(x) { return x === undefined ? 'none' : Object.keys(x).map(function (n) { var v = x[n]; return n + '=' + (typeof v === 'function' ? 'fn' : String(v)); }).join(','); }
function d(o, k) { return fmt(Object.getOwnPropertyDescriptor(o, k)); }
function all(o) { var r = Object.getOwnPropertyDescriptors(o); return Reflect.ownKeys(r).map(function (k) { return String(k) + ':' + fmt(r[k]) + '[' + Object.keys(r[k]).join('/') + ']'; }).join(';'); }
function t(f) { try { out.push(String(f())); } catch (e) { out.push(e.constructor.name); } }
out.push(all({a: 1, b: 2}));
out.push(all({}));
out.push(all({get g() { return 1; }, set s(v) {}, a: 1}));
var o3 = {z: 1}; Object.defineProperty(o3, 'h', {value: 2}); Object.defineProperty(o3, 'w', {value: 3, writable: true, configurable: true}); out.push(all(o3));
var s = Symbol('s'), o4 = {a: 1}; o4[s] = 2; o4.b = 3; out.push(all(o4), Reflect.ownKeys(Object.getOwnPropertyDescriptors(o4)).map(String).join());
out.push(all(Object.create(null, {a: {value: 1, enumerable: true}})));
var res = Object.getOwnPropertyDescriptors({a: 1}); out.push(Object.getPrototypeOf(res) === Object.prototype, Object.isExtensible(res), d(res, 'a'), res.a.value);
var o5 = {a: 1}; var r5 = Object.getOwnPropertyDescriptors(o5); r5.a.value = 99; out.push(o5.a);
var o6 = Object.defineProperties({}, Object.getOwnPropertyDescriptors({get x() { return 6; }, y: 1})); out.push(o6.x, o6.y, d(o6, 'x'));
var big = {}; for (var i = 0; i < 12; i++) big['k' + i] = i; out.push(Object.keys(Object.getOwnPropertyDescriptors(big)).length, Object.getOwnPropertyDescriptors(big).k11.value);
var o7 = {}; for (var i = 0; i < 8; i++) o7['k' + i] = i; out.push(Object.keys(Object.getOwnPropertyDescriptors(o7)).join());
var o8 = {b: 1}; o8[2] = 'two'; o8[1] = 'one'; out.push(all(o8));
t(function () { return Object.getOwnPropertyDescriptors(); });
t(function () { return Object.getOwnPropertyDescriptors(undefined); });
t(function () { return Object.getOwnPropertyDescriptors(null); });
t(function () { return Object.keys(Object.getOwnPropertyDescriptors(5)).length; });
t(function () { return J(Object.getOwnPropertyDescriptors('ab')); });
t(function () { return Object.keys(Object.getOwnPropertyDescriptors(true)).length; });
out.push(all([1, 2]), Object.getOwnPropertyDescriptors(function f(a, b) {}).name.value, Object.getOwnPropertyDescriptors(function f(a, b) {}).length.value);
out.push(all(new Proxy({a: 1}, {})));
out.push(all(Object.freeze({a: 1, get b() { return 1; }})));
var o9 = {a: 1}; var bnd = function () {}.bind(null); Object.defineProperty(o9, 'b', {get: bnd, configurable: true}); out.push(all(o9));
var made = []; for (var i = 0; i < 40; i++) { var m = {a: i, get b() { return i; }}; made.push(Object.getOwnPropertyDescriptors(m)); } out.push(made[39].a.value, typeof made[39].b.get, Object.keys(made[3]).join());
var made2 = []; for (var i = 0; i < 40; i++) { made2.push(Object.getOwnPropertyDescriptors({p: i, q: 'x'})); } out.push(made2[39].p.value, made2[7].q.value);
var o10 = {}; o10.a = 1; delete o10.a; o10.b = 2; out.push(all(o10));
var o11 = {a: 1}; Object.defineProperty(o11, 'a', {enumerable: false}); out.push(all(o11));
var o12 = {a: {n: 1}}; out.push(Object.getOwnPropertyDescriptors(o12).a.value === o12.a);
class C { constructor() { this.x = 1; } get y() { return 2; } } out.push(all(new C()), all(C.prototype));
out.push(J(Object.getOwnPropertyDescriptors({a: 1}).a));
out.push(Object.getOwnPropertyDescriptors({a: 1}).hasOwnProperty('a'), 'toString' in Object.getOwnPropertyDescriptors({}));
var o13 = {__proto__: {inh: 1}, own: 2}; out.push(all(o13));
out.join('|')`,
		`a:value=1,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable];b:value=2,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable]||g:get=fn,set=undefined,enumerable=true,configurable=true[get/set/enumerable/configurable];s:get=undefined,set=fn,enumerable=true,configurable=true[get/set/enumerable/configurable];a:value=1,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable]|z:value=1,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable];h:value=2,writable=false,enumerable=false,configurable=false[value/writable/enumerable/configurable];w:value=3,writable=true,enumerable=false,configurable=true[value/writable/enumerable/configurable]|a:value=1,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable];b:value=3,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable];Symbol(s):value=2,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable]|a,b,Symbol(s)|a:value=1,writable=false,enumerable=true,configurable=false[value/writable/enumerable/configurable]|true|true|value=[object Object],writable=true,enumerable=true,configurable=true|1|1|6|1|get=fn,set=undefined,enumerable=true,configurable=true|12|11|k0,k1,k2,k3,k4,k5,k6,k7|1:value=one,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable];2:value=two,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable];b:value=1,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable]|TypeError|TypeError|TypeError|0|{"0":{"value":"a","writable":false,"enumerable":true,"configurable":false},"1":{"value":"b","writable":false,"enumerable":true,"configurable":false},"length":{"value":2,"writable":false,"enumerable":false,"configurable":false}}|0|0:value=1,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable];1:value=2,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable];length:value=2,writable=true,enumerable=false,configurable=false[value/writable/enumerable/configurable]|f|2|a:value=1,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable]|a:value=1,writable=false,enumerable=true,configurable=false[value/writable/enumerable/configurable];b:get=fn,set=undefined,enumerable=true,configurable=false[get/set/enumerable/configurable]|a:value=1,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable];b:get=fn,set=undefined,enumerable=false,configurable=true[get/set/enumerable/configurable]|39|function|a,b|39|x|b:value=2,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable]|a:value=1,writable=true,enumerable=false,configurable=true[value/writable/enumerable/configurable]|true|x:value=1,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable]|constructor:value=fn,writable=true,enumerable=false,configurable=true[value/writable/enumerable/configurable];y:get=fn,set=undefined,enumerable=false,configurable=true[get/set/enumerable/configurable]|{"value":1,"writable":true,"enumerable":true,"configurable":true}|true|true|own:value=2,writable=true,enumerable=true,configurable=true[value/writable/enumerable/configurable]`, 0, false}})
}

// TestCoreObjectFamilyInMachineCode: Object.create of null and of Object.prototype, defineProperties
// and getOwnPropertyDescriptors run in machine code from the bytecode tier and from baseline code
// (WithNative).
func TestCoreObjectFamilyInMachineCode(t *testing.T) {
	for _, c := range []struct {
		src, want string
		which     uint64
	}{
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.create(null); o.a = i; s += o.a; } s`, "4950", coreout.WholeObjectCreate},
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.create(Object.prototype); o.a = i; s += o.a + (o.hasOwnProperty('a') ? 1 : 0); } s`, "5050", coreout.WholeObjectCreate},
		{`var s = 0, p = {x: 1}; for (var i = 0; i < 100; i++) { var o = Object.create(p); s += o.x; } s`, "100", coreout.WholeObjectCreate},
		{`var s = 0, f = function () {}; for (var i = 0; i < 100; i++) { var o = Object.create(f); s += o.call === Function.prototype.call ? 1 : 0; } s`, "100", coreout.WholeObjectCreate},
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.create(null, undefined); o.a = i; s += o.a; } s`, "4950", coreout.WholeObjectCreate},
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.create(null, {a: {value: i, enumerable: true}, b: {get: function () { return 1; }}}); s += o.a + o.b; } s`, "5050", coreout.WholeObjectCreate},
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.create(Object.prototype, {a: {value: i, enumerable: true}}); s += o.a; } s`, "4950", coreout.WholeObjectCreate},
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.defineProperties({}, {a: {value: i, enumerable: true}, b: {value: 1}}); s += o.a + o.b; } s`, "5050", coreout.WholeObjectDefineProperties},
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.defineProperties({x: 1}, {a: {get: function () { return i; }, enumerable: true}}); s += o.a + o.x; } s`, "5050", coreout.WholeObjectDefineProperties},
		{`var s = 0, k = Symbol(), pr = {a: {value: 1}}; pr[k] = {value: 2}; for (var i = 0; i < 100; i++) { var o = Object.defineProperties({}, pr); s += o.a + o[k]; } s`, "300", coreout.WholeObjectDefineProperties},
		{`var s = 0, o = {a: 1}, k = Symbol(); o[k] = 3; for (var i = 0; i < 100; i++) { var r = Object.getOwnPropertyDescriptors(o); s += r.a.value + r[k].value; } s`, "400", coreout.WholeObjectGetOwnPropertyDescriptors},
		{`var s = 0, o = {get g() { return 2; }, a: 1}; for (var i = 0; i < 100; i++) { var r = Object.getOwnPropertyDescriptors(o); s += r.g.get() + r.a.value + (r.a.writable ? 1 : 0); } s`, "400", coreout.WholeObjectGetOwnPropertyDescriptors},
	} {
		for _, native := range []bool{false, true} {
			opts := []Option{WithHandoffCensus()}
			if native {
				opts = append(opts, WithNative())
			}
			v := New(mem.New(1<<24, 1<<18), opts...)
			if err := v.LoadProgram(compileProgram(t, c.src)); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatal(err)
			}
			if s := v.ToString(got); s != c.want {
				t.Errorf("%s = %s", c.src, s)
			}
			n := v.HandoffCensus()[fmt.Sprintf("Whole %d", c.which)]
			if n != 0 {
				t.Errorf("%s (native %v): %d calls left to Go", c.src, native, n)
			}
		}
	}
}

// shapeOfMade is the shape of each object the global array name holds.
func shapeOfMade(t *testing.T, v *VM, name string) []uint32 {
	t.Helper()
	arr, err := v.getMember(v.globalObj, name)
	if err != nil {
		t.Fatal(err)
	}
	n, err := v.getMember(arr.Ref(), "length")
	if err != nil {
		t.Fatal(err)
	}
	var count int
	fmt.Sscan(v.ToString(n), &count)
	var shapes []uint32
	for i := range count {
		e, err := v.getMember(arr.Ref(), fmt.Sprint(i))
		if err != nil {
			t.Fatal(err)
		}
		shapes = append(shapes, v.readU32(e.Ref(), value.ObjShapeOff))
	}
	return shapes
}

func runShapes(t *testing.T, src string, opts ...Option) *VM {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), append([]Option{WithHandoffCensus()}, opts...)...)
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestCoreObjectCreateShapes: with shapes on, the objects Object.create makes of null and of
// Object.prototype have exactly the root Go gives them (stampRoot), and those of any other prototype
// (the Go builtin's) too; with shapes off, none is shaped and the kernel makes them of any prototype.
func TestCoreObjectCreateShapes(t *testing.T) {
	src := `var made = [], p = {x: 1}, own = [];
for (var i = 0; i < 3; i++) { made.push(Object.create(null), Object.create(Object.prototype), Object.create(p), Object.create(Array.prototype), Object.create(null)); }
var n = Object.create(null); n.a = 1; var q = Object.create(Object.prototype); q.a = 1; var q2 = new Object(); q2.a = 1; var n2 = Object.create(null); n2.a = 1; 0`
	v := runShapes(t, src, WithShapes())
	global := func(name string) uint32 {
		o, err := v.getMember(v.globalObj, name)
		if err != nil {
			t.Fatal(err)
		}
		return o.Ref()
	}
	proto := []uint32{0, v.objectProto, global("p"), 0, 0}
	arrayProto, err := v.getMember(v.globalObj, "Array")
	if err != nil {
		t.Fatal(err)
	}
	ap, err := v.getMember(arrayProto.Ref(), "prototype")
	if err != nil {
		t.Fatal(err)
	}
	proto[3] = ap.Ref()
	for i, s := range shapeOfMade(t, v, "made") {
		want := v.shapeRootFor(proto[i%5], value.DirectProps)
		if want == 0 || s != want {
			t.Errorf("object %d (prototype %d) has shape %d, want root %d", i, proto[i%5], s, want)
		}
	}
	if a, b := v.readU32(global("q"), value.ObjShapeOff), v.readU32(global("q2"), value.ObjShapeOff); a == 0 || a != b {
		t.Errorf("an appended Object.create(Object.prototype) has shape %d, an appended new Object() %d", a, b)
	}
	if a, b := v.readU32(global("n"), value.ObjShapeOff), v.readU32(global("n2"), value.ObjShapeOff); a == 0 || a != b || v.readU32(a, value.ShapeProtoOff) != 0 {
		t.Errorf("appended Object.create(null)s have shapes %d and %d", a, b)
	}
	if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeObjectCreate)]; n != 6 {
		t.Errorf("%d calls left to Go, want the 6 of the other prototypes", n)
	}

	v = runShapes(t, src, WithoutShapes())
	for i, s := range shapeOfMade(t, v, "made") {
		if s != 0 {
			t.Errorf("object %d has shape %d with shapes off", i, s)
		}
	}
	if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeObjectCreate)]; n != 0 {
		t.Errorf("%d calls left to Go with shapes off, want none", n)
	}
}

// TestCoreObjectDefinePropertiesShapes: with shapes on, the objects defineProperties appends to take
// the shapes the same defines made one by one take, in machine code once Go made each transition.
func TestCoreObjectDefinePropertiesShapes(t *testing.T) {
	src := `var made = [], one = [], k = Symbol('k'), f = function () {};
var da = {value: 1, enumerable: true}, db = {get: f, configurable: true}, dk = {value: 2, writable: true};
var props = new Object(); props.a = da; props.b = db; props[k] = dk;
for (var i = 0; i < 3; i++) {
  made.push(Object.defineProperties({}, props));
  one.push(Object.defineProperty(Object.defineProperty(Object.defineProperty({}, 'a', da), 'b', db), k, dk));
}
0`
	v := runShapes(t, src, WithShapes())
	made, one := shapeOfMade(t, v, "made"), shapeOfMade(t, v, "one")
	for i := range made {
		if made[i] == 0 || made[i] != one[i] {
			t.Errorf("round %d: defineProperties gave shape %d, the defines one by one %d", i, made[i], one[i])
		}
	}
	if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeObjectDefineProperties)]; n != 1 {
		t.Errorf("%d calls left to Go, want the first's", n)
	}
}

// TestCoreObjectGetOwnPropertyDescriptorsShapes: with shapes on, the result and its descriptor
// objects take the shapes Go gives them: the result's those of assignments, a descriptor's those
// getOwnPropertyDescriptor makes.
func TestCoreObjectGetOwnPropertyDescriptorsShapes(t *testing.T) {
	src := `var made = [], ref = [], k = Symbol('k'), f = function () {}, src = new Object(); src.a = 1; Object.defineProperty(src, 'g', {get: function () { return 1; }, enumerable: true, configurable: true}); src[k] = 3;
for (var i = 0; i < 3; i++) {
  var r = Object.getOwnPropertyDescriptors(src); made.push(r, r.a, r.g, r[k]);
  var m = new Object(); m.a = 1; m.g = 1; m[k] = 1; ref.push(m, Object.getOwnPropertyDescriptor(src, 'a'), Object.getOwnPropertyDescriptor(src, 'g'), Object.getOwnPropertyDescriptor(src, k));
}
0`
	v := runShapes(t, src, WithShapes())
	made, ref := shapeOfMade(t, v, "made"), shapeOfMade(t, v, "ref")
	for i := range made {
		if made[i] == 0 || made[i] != ref[i] {
			t.Errorf("object %d has shape %d, want %d", i, made[i], ref[i])
		}
	}
	if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeObjectGetOwnPropertyDescriptors)]; n > 3 {
		t.Errorf("%d calls left to Go, want the transitions' first runs", n)
	}
}

// TestCoreObjectDefinePropertiesBarrier: a target tenured with the builtins and given a young value
// and a young accessor only the remembered set keeps: the kernel asks for the barrier before its
// first store, and a collection at every allocation keeps what the target holds.
func TestCoreObjectDefinePropertiesBarrier(t *testing.T) {
	m := mem.New(1<<24, 1<<18)
	vm := loadVM(t, m, "0")
	o, err := vm.newObject()
	if err != nil {
		t.Fatal(err)
	}
	vm.PushHostLocal(o)
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if !m.IsTenured(mem.Ref(o.Ref())) {
		t.Fatal("the target was not tenured with the builtins")
	}
	if err := vm.DefineGlobal("t", o); err != nil {
		t.Fatal(err)
	}
	if got := collEval(t, vm, "Object.defineProperties(t, {a: {value: {x: 1}, writable: true, configurable: true}, b: {get: function () { return 2; }}}) === t"); got != "true" {
		t.Fatal(got)
	}
	if !slices.Contains(m.Remembered(), mem.Ref(o.Ref())) {
		t.Error("the target is not in the remembered set")
	}
	m.SetGCStress(true)
	vm.collect()
	m.SetGCStress(false)
	if got := collEval(t, vm, "[t.a.x, t.b].join()"); got != "1,2" {
		t.Fatalf("after the collection: %s", got)
	}
}

// TestCoreObjectFamilyRestarts: calls that run out of allocation room in the middle, and start again,
// answer as before: a run of defineProperties and getOwnPropertyDescriptors of accessors, kept alive.
func TestCoreObjectFamilyRestarts(t *testing.T) {
	runCoreCases(t, []coreCase{{`var f = function () { return 3; }, keep = [], s = 0, pr = {}, k = Symbol('k');
pr.a = {get: f, enumerable: true}; pr.b = {get: f, configurable: true}; pr[k] = {value: 1, enumerable: true};
for (var i = 0; i < 20000; i++) {
  var o = Object.defineProperties({}, pr), r = Object.getOwnPropertyDescriptors(o), c = Object.create(null);
  c.n = i; if (i % 50 == 0) keep.push(o, r, c);
  s += o.a + o.b + o[k] + r.a.get() + (r.b.configurable ? 1 : 0) + (r[k].value) + c.n;
}
s + ':' + keep.length + ':' + Object.keys(keep[1197]).join()`, "200230000:1200:a", 0, false}})
}

// TestCoreObjectCreatePropsShapes: with shapes on, an object Object.create makes with a properties
// object takes the shapes the same defines made one by one take.
func TestCoreObjectCreatePropsShapes(t *testing.T) {
	src := `var made = [], one = [], da = {value: 1, enumerable: true}, db = {get: function () {}, configurable: true}, props = new Object();
props.a = da; props.b = db;
for (var i = 0; i < 3; i++) {
  made.push(Object.create(Object.prototype, props), Object.create(null, props));
  one.push(Object.defineProperty(Object.defineProperty(Object.create(Object.prototype), 'a', da), 'b', db), Object.defineProperty(Object.defineProperty(Object.create(null), 'a', da), 'b', db));
}
0`
	v := runShapes(t, src, WithShapes())
	made, one := shapeOfMade(t, v, "made"), shapeOfMade(t, v, "one")
	for i := range made {
		if made[i] == 0 || made[i] != one[i] {
			t.Errorf("object %d has shape %d, the defines one by one %d", i, made[i], one[i])
		}
	}
	if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeObjectCreate)]; n != 2 {
		t.Errorf("%d calls left to Go, want each prototype's first", n)
	}
}

// TestCoreObjectFamilyNoArgument: Object.create, defineProperties and getOwnPropertyDescriptors called
// with fewer arguments than they read treat the rest as undefined in native code too, where the
// argument slot past the count still holds the last call's argument.
func TestCoreObjectFamilyNoArgument(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var f = Object.create, r; try { f(Object.prototype); f(); r = 'no' } catch (x) { r = x.constructor.name } r`, "TypeError"},
		{`var f = Object.create, r = '' + f(null, {a: {value: 1}}).a; r += Object.getOwnPropertyNames(f(null)).length; r`, "10"},
		{`var f = Object.defineProperties, o = {}, r; try { f(o, {a: {value: 1}}); f(o); r = 'no' } catch (x) { r = x.constructor.name } r`, "TypeError"},
		{`var f = Object.defineProperties, r; try { f({}, {}); f(); r = 'no' } catch (x) { r = x.constructor.name } r`, "TypeError"},
		{`var f = Object.getOwnPropertyDescriptors, r; try { f({a: 1}); f(); r = 'no' } catch (x) { r = x.constructor.name } r`, "TypeError"},
	} {
		for _, opts := range [][]Option{nil, {WithNative()}} {
			v := New(mem.New(1<<24, 1<<18), opts...)
			if err := v.LoadProgram(compileProgram(t, c.src)); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatal(err)
			}
			if s := v.ToString(got); s != c.want {
				t.Errorf("%s (native %v): got %q", c.src, opts != nil, s)
			}
		}
	}
}
