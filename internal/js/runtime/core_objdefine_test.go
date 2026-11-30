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

// TestCoreObjectDefineProperty: Object.defineProperty and Reflect.defineProperty answer as node
// does whether the kernel or Go defines: absent attributes false, accessors of a getter or a setter
// or neither, ToBoolean of each kind of field, strings and BigInts each alone, fields inherited,
// read by a getter or on a proxy or an array, invalid descriptors, frozen and non-extensible
// targets, redefines of each kind, symbol, index and canonical numeric keys in order, keys coerced
// or not interned, arrays, functions, proxies, a field on Object.prototype as data and as an
// accessor, and objects past their cell.
func TestCoreObjectDefineProperty(t *testing.T) {
	runCoreCases(t, []coreCase{{`var out = [], J = JSON.stringify, D = Object.getOwnPropertyDescriptor;
function d(o, k) { var x = D(o, k); return x === undefined ? 'none' : Object.keys(x).map(function (n) { var v = x[n]; return n + '=' + (typeof v === 'function' ? 'fn' : String(v)); }).join(','); }
var o1 = {}; Object.defineProperty(o1, 'a', {value: 1}); out.push(d(o1, 'a'));
var o2 = {}; Object.defineProperty(o2, 'a', {value: 1, writable: true, enumerable: true, configurable: true}); out.push(d(o2, 'a'));
var o3 = {}; Object.defineProperty(o3, 'a', {}); out.push(d(o3, 'a'), 'a' in o3);
var o4 = {}; Object.defineProperty(o4, 'g', {get: function () { return 4; }, enumerable: true}); out.push(o4.g, d(o4, 'g'));
var o5 = {}, sv = []; Object.defineProperty(o5, 's', {set: function (v) { sv.push(v); }, configurable: 1}); o5.s = 5; out.push(sv.join(), o5.s, d(o5, 's'));
var o6 = {}; Object.defineProperty(o6, 'gs', {get: undefined, set: undefined}); out.push(d(o6, 'gs'));
var o7 = {}; Object.defineProperty(o7, 't', {value: 1, writable: 0, enumerable: NaN, configurable: -0}); out.push(d(o7, 't'));
var o8 = {}; Object.defineProperty(o8, 't', {value: 1, writable: 0.5, enumerable: {}, configurable: Symbol()}); out.push(d(o8, 't'));
var o9 = {}; Object.defineProperty(o9, 't', {value: 1, writable: 'x', enumerable: '', configurable: 1n}); out.push(d(o9, 't'));
var o10 = {}; Object.defineProperty(o10, 't', {value: 1, writable: null, enumerable: undefined, configurable: true}); out.push(d(o10, 't'));
var o10b = {}; Object.defineProperty(o10b, 't', {value: 1, writable: -1, enumerable: Infinity, configurable: 5e-324}); out.push(d(o10b, 't'));
var o11 = {}; Object.defineProperty(o11, 'i', Object.create({enumerable: true}, {value: {value: 11}})); out.push(d(o11, 'i'));
var o12 = {}; Object.defineProperty(o12, 'i', Object.create(Object.create({value: 12, writable: true}))); out.push(d(o12, 'i'));
var o13 = {}, reads = []; Object.defineProperty(o13, 'x', {get value() { reads.push('v'); return 13; }, get enumerable() { reads.push('e'); return true; }}); out.push(d(o13, 'x'), reads.join());
try { Object.defineProperty({}, 'x', {value: 1, get: function () {}}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Object.defineProperty({}, 'x', {writable: false, set: undefined}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Object.defineProperty({}, 'x', {get: 5}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Object.defineProperty({}, 'x', {set: {}}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Object.defineProperty({}, 'x', 5); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Object.defineProperty(5, 'x', {}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Object.defineProperty({}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Object.defineProperty(Object.freeze({}), 'x', {value: 1}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Object.defineProperty(Object.preventExtensions({}), 'x', {value: 1}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
var o20 = {a: 1}; Object.defineProperty(o20, 'a', {value: 2}); out.push(d(o20, 'a'));
var o21 = {a: 1}; Object.defineProperty(o21, 'a', {enumerable: false}); out.push(d(o21, 'a'), Object.keys(o21).join());
var o22 = {a: 1}; Object.defineProperty(o22, 'a', {get: function () { return 22; }}); out.push(o22.a, d(o22, 'a'));
var o23 = {}; Object.defineProperty(o23, 'a', {value: 1});
try { Object.defineProperty(o23, 'a', {value: 2}); out.push('no'); } catch (e) { out.push(e.constructor.name, o23.a); }
Object.defineProperty(o23, 'a', {value: 1}); out.push(d(o23, 'a'));
var o24 = {a: 1, b: 2}; Object.defineProperty(o24, 'a', {value: 3, writable: true, enumerable: true, configurable: true}); out.push(J(o24));
var o25 = {}; Object.defineProperty(o25, 'g', {get: function () { return 1; }, configurable: true}); Object.defineProperty(o25, 'g', {value: 25}); out.push(d(o25, 'g'));
var o25b = {}; Object.defineProperty(o25b, 'g', {get: function () { return 1; }, configurable: true}); Object.defineProperty(o25b, 'g', {set: function () {}}); out.push(d(o25b, 'g'));
var s = Symbol('s'), o26 = {z: 1}; Object.defineProperty(o26, s, {value: 26, enumerable: true}); Object.defineProperty(o26, 'y', {value: 1, enumerable: true}); out.push(Reflect.ownKeys(o26).map(String).join(), o26[s]);
var o27 = {b: 1}; Object.defineProperty(o27, '1', {value: 'x', enumerable: true}); Object.defineProperty(o27, '0', {value: 'y', enumerable: true}); out.push(Object.keys(o27).join(), J(o27));
var o28 = {}; Object.defineProperty(o28, 1.5, {value: 1, enumerable: true}); Object.defineProperty(o28, '-0', {value: 2, enumerable: true}); Object.defineProperty(o28, 'q', {value: 3, enumerable: true}); out.push(Object.keys(o28).join());
var o29 = {}; Object.defineProperty(o29, {toString: function () { return 'kk'; }}, {value: 29}); out.push(o29.kk);
var o30 = {}, nm = ['not', 'interned', String(Math.PI)].join(''); Object.defineProperty(o30, nm, {value: 30, enumerable: true}); out.push(Object.keys(o30)[0] === nm, o30[nm]);
var o31 = {}; out.push(Object.defineProperty(o31, 'x', {value: 1}) === o31);
out.push(Reflect.defineProperty({}, 'x', {value: 1}), Reflect.defineProperty(Object.freeze({}), 'x', {value: 1}));
var o32 = {}; Object.defineProperty(o32, 'x', {value: 1}); out.push(Reflect.defineProperty(o32, 'x', {value: 2}), Reflect.defineProperty(o32, 'x', {value: 1}));
try { Reflect.defineProperty(1, 'x', {}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
var a33 = [1, 2]; Object.defineProperty(a33, 'length', {value: 1}); Object.defineProperty(a33, '3', {value: 9, enumerable: true}); out.push(a33.length, J(a33));
function f34() {} Object.defineProperty(f34, 'name', {value: 'nn'}); Object.defineProperty(f34, 'extra', {value: 34}); out.push(f34.name, f34.extra);
Object.prototype.enumerable = true; var o35 = {}; Object.defineProperty(o35, 'p', {value: 35}); delete Object.prototype.enumerable; out.push(d(o35, 'p'));
Object.defineProperty(Object.prototype, 'get', {get: function () { out.push('pget'); return undefined; }, configurable: true});
var o36 = {}; try { Object.defineProperty(o36, 'p', {value: 36}); out.push('no'); } catch (e) { out.push(e.constructor.name); } delete Object.prototype.get; out.push(d(o36, 'p'));
var big = {}; for (var i = 0; i < 20; i++) Object.defineProperty(big, 'k' + i, {value: i, enumerable: true, writable: true, configurable: true}); out.push(Object.keys(big).length, big.k19);
var o37 = Object.create(null); Object.defineProperty(o37, 'x', Object.create(null, {value: {value: 37}})); out.push(o37.x, Object.getPrototypeOf(o37));
var o38 = {}; Object.defineProperty(o38, 'x', {value: 1, configurable: true}); Object.defineProperty(o38, 'x', {value: 2}); out.push(d(o38, 'x'));
var o39 = {a: 1}; Object.defineProperty(o39, 'a', {enumerable: true}); Object.defineProperty(o39, 'a', {configurable: true, writable: true}); out.push(d(o39, 'a'));
var o40 = {}, desc40 = {value: 40, enumerable: true}; Object.defineProperty(o40, 'x', desc40); Object.defineProperty(o40, 'y', desc40); out.push(J(o40));
var o41 = {}; Object.defineProperty(o41, 'x', new Proxy({value: 41}, {})); out.push(o41.x);
var o42 = {}; Object.defineProperty(o42, 'x', [7]); out.push(d(o42, 'x'));
var o43 = {}; Object.defineProperty(o43, 'x', {value: undefined, writable: true}); out.push(d(o43, 'x'), 'x' in o43);
var o44 = new Proxy({}, {}); Object.defineProperty(o44, 'x', {value: 44, enumerable: true}); out.push(J(o44));
var o45 = {}; Object.defineProperty(o45, Symbol.iterator, {value: function* () { yield 45; }}); out.push([...o45].join());
var o46 = {get a() { return 1; }}; Object.defineProperty(o46, 'a', {enumerable: false}); out.push(d(o46, 'a'));
var o47 = {}; Object.defineProperty(o47, 'x', {value: {deep: 47}, writable: true, enumerable: true, configurable: true}); o47.x.deep++; out.push(J(o47));
var o48 = {}; Object.defineProperty(o48, '4294967295', {value: 1, enumerable: true}); Object.defineProperty(o48, '7', {value: 2, enumerable: true}); out.push(Reflect.ownKeys(o48).join(), o48[7]);
var o49 = {}; Object.defineProperty(o49, 't', {value: 1, writable: 'x', enumerable: ''}); out.push(d(o49, 't'));
var o50 = {}; Object.defineProperty(o50, 't', {value: 1, writable: 0n, enumerable: 1n}); out.push(d(o50, 't'));
out.push(Reflect.ownKeys(o27).join(), Reflect.ownKeys(o28).join());
out.join('|')`,
		`value=1,writable=false,enumerable=false,configurable=false|value=1,writable=true,enumerable=true,configurable=true|value=undefined,writable=false,enumerable=false,configurable=false|true|4|get=fn,set=undefined,enumerable=true,configurable=false|5||get=undefined,set=fn,enumerable=false,configurable=true|get=undefined,set=undefined,enumerable=false,configurable=false|value=1,writable=false,enumerable=false,configurable=false|value=1,writable=true,enumerable=true,configurable=true|value=1,writable=true,enumerable=false,configurable=true|value=1,writable=false,enumerable=false,configurable=true|value=1,writable=true,enumerable=true,configurable=true|value=11,writable=false,enumerable=true,configurable=false|value=12,writable=true,enumerable=false,configurable=false|value=13,writable=false,enumerable=true,configurable=false|e,v|TypeError|TypeError|TypeError|TypeError|TypeError|TypeError|TypeError|TypeError|TypeError|value=2,writable=true,enumerable=true,configurable=true|value=1,writable=true,enumerable=false,configurable=true||22|get=fn,set=undefined,enumerable=true,configurable=true|TypeError|1|value=1,writable=false,enumerable=false,configurable=false|{"a":3,"b":2}|value=25,writable=false,enumerable=false,configurable=true|get=fn,set=fn,enumerable=false,configurable=true|z,y,Symbol(s)|26|0,1,b|{"0":"y","1":"x","b":1}|1.5,-0,q|29|true|30|true|true|false|false|true|TypeError|4|[1,null,null,9]|nn|34|value=35,writable=false,enumerable=true,configurable=false|pget|TypeError|none|20|19|37||value=2,writable=false,enumerable=false,configurable=true|value=1,writable=true,enumerable=true,configurable=true|{"x":40,"y":40}|41|value=undefined,writable=false,enumerable=false,configurable=false|value=undefined,writable=true,enumerable=false,configurable=false|true|{"x":44}|45|get=fn,set=undefined,enumerable=false,configurable=true|{"x":{"deep":48}}|7,4294967295|2|value=1,writable=true,enumerable=false,configurable=false|value=1,writable=false,enumerable=true,configurable=false|0,1,b|1.5,-0,q`, 0, false}})
}

// TestCoreObjectDefineAccessorHalf: __defineGetter__ and __defineSetter__ answer as node does
// whether the kernel or Go defines: a getter, a setter, both halves in turn, over a data property,
// a function that is not one, a frozen target and a non-configurable property, symbol, number,
// index and canonical numeric keys in order, the undefined each answers, a primitive and a nullish
// this, arrays, functions, objects of no prototype, objects past their cell, a key coerced only
// after the function is checked, and a proxy.
func TestCoreObjectDefineAccessorHalf(t *testing.T) {
	runCoreCases(t, []coreCase{{`var out = [], D = Object.getOwnPropertyDescriptor;
function d(o, k) { var x = D(o, k); return x === undefined ? 'none' : Object.keys(x).map(function (n) { var v = x[n]; return n + '=' + (typeof v === 'function' ? 'fn' : String(v)); }).join(','); }
var o1 = {}; o1.__defineGetter__('g', function () { return 1; }); out.push(o1.g, d(o1, 'g'));
var o2 = {}, sv = []; o2.__defineSetter__('s', function (v) { sv.push(v); }); o2.s = 2; out.push(sv.join(), o2.s, d(o2, 's'));
var o3 = {}; o3.__defineGetter__('x', function () { return 3; }); o3.__defineSetter__('x', function () {}); out.push(o3.x, d(o3, 'x'));
var o4 = {x: 1}; o4.__defineGetter__('x', function () { return 4; }); out.push(o4.x, d(o4, 'x'));
try { ({}).__defineGetter__('x', 5); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { ({}).__defineSetter__('x'); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Object.freeze({}).__defineGetter__('x', function () {}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
var o5 = {}; Object.defineProperty(o5, 'x', {value: 1}); try { o5.__defineGetter__('x', function () {}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
var s = Symbol('s'), o6 = {}; o6.__defineGetter__(s, function () { return 6; }); out.push(o6[s], d(o6, s));
var o7 = {}; o7.__defineGetter__(7, function () { return 'seven'; }); out.push(o7[7], Object.keys(o7).join());
var o8 = {b: 1}; o8.__defineGetter__('1', function () { return 'i'; }); o8.__defineGetter__('0', function () { return 'j'; }); out.push(Object.keys(o8).join(), Reflect.ownKeys(o8).join());
out.push(String(({}).__defineGetter__('q', function () {})), String(({}).__defineSetter__('r', function () {})));
out.push(Object.prototype.__defineGetter__.call(1, 'x', function () {}));
try { Object.prototype.__defineGetter__.call(null, 'x', function () {}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
var a9 = []; a9.__defineGetter__('0', function () { return 9; }); out.push(a9[0], a9.length);
function F() {} F.__defineGetter__('z', function () { return 10; }); out.push(F.z);
var o11 = Object.create(null); Object.prototype.__defineGetter__.call(o11, 'n', function () { return 11; }); out.push(o11.n);
var big = {}; for (var i = 0; i < 20; i++) big.__defineGetter__('g' + i, function () { return 1; }); out.push(Object.keys(big).length, big.g19);
var key = {toString: function () { out.push('ts'); return 'kk'; }}; try { ({}).__defineGetter__(key, 1); out.push('no'); } catch (e) { out.push(e.constructor.name); }
var o12 = {}; o12.__defineGetter__(key, function () { return 12; }); out.push(o12.kk);
var o13 = {}; o13.__defineSetter__('w', function (v) { this.seen = v; }); o13.w = 13; out.push(o13.seen, o13.w, Object.keys(o13).join());
var o14 = new Proxy({}, {}); o14.__defineGetter__('p', function () { return 14; }); out.push(o14.p);
var o15 = {}; o15.__defineGetter__('4294967295', function () { return 1; }); o15.__defineSetter__('7', function () {}); out.push(Reflect.ownKeys(o15).join());
out.join('|')`,
		`1|get=fn,set=undefined,enumerable=true,configurable=true|2||get=undefined,set=fn,enumerable=true,configurable=true|3|get=fn,set=fn,enumerable=true,configurable=true|4|get=fn,set=undefined,enumerable=true,configurable=true|TypeError|TypeError|TypeError|TypeError|6|get=fn,set=undefined,enumerable=true,configurable=true|seven|7|0,1,b|0,1,b|undefined|undefined||TypeError|9|1|10|11|20|1|TypeError|ts|12|13||w,seen|14|7,4294967295`, 0, false}})
}

// TestCoreObjectDefinePropertyInMachineCode: defines of new data and accessor properties, of an
// existing one's value, of attributes NaNs of any payload, Reflect's, and __defineGetter__'s and
// __defineSetter__'s, run in machine code from the bytecode tier and from baseline code (WithNative).
func TestCoreObjectDefinePropertyInMachineCode(t *testing.T) {
	for _, c := range []struct {
		src, want string
		which     uint64
	}{
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.defineProperty({}, 'a', {value: i, enumerable: true}); s += o.a; } s`, "4950", coreout.WholeObjectDefineProperty},
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.defineProperty({x: 1}, 'a', {value: i, writable: !0, enumerable: 1, configurable: true}); s += o.a + o.x; } s`, "5050", coreout.WholeObjectDefineProperty},
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.defineProperty({}, 'a', {get: function () { return i; }, enumerable: true}); s += o.a; } s`, "4950", coreout.WholeObjectDefineProperty},
		{`var s = 0, o = {a: 0}; for (var i = 0; i < 100; i++) { Object.defineProperty(o, 'a', {value: i}); s += o.a; } s`, "4950", coreout.WholeObjectDefineProperty},
		{`var f = new Float64Array(new Uint32Array([1, 0x7ff00000, 1, 0xfff00000]).buffer), s = 0; for (var i = 0; i < 100; i++) { var x = Object.getOwnPropertyDescriptor(Object.defineProperty({}, 'a', {value: i, writable: f[0], enumerable: f[1]}), 'a'); if (!x.writable && !x.enumerable) s += x.value; } s`, "4950", coreout.WholeObjectDefineProperty},
		{`var s = 0, k = Symbol(); for (var i = 0; i < 100; i++) { var o = {}; if (Reflect.defineProperty(o, k, {value: i})) s += o[k]; } s`, "4950", coreout.WholeReflectDefineProperty},
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = {}; o.__defineGetter__('a', function () { return i; }); s += o.a; } s`, "4950", coreout.WholeObjectPrototypeDefineGetter},
		{`var s = 0; for (var i = 0; i < 100; i++) { var o = {}; o.__defineSetter__('a', function (v) { s += v; }); o.a = i; } s`, "4950", coreout.WholeObjectPrototypeDefineSetter},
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
			if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", c.which)]; n != 0 {
				t.Errorf("%s (native %v): %d calls left to Go", c.src, native, n)
			}
		}
	}
}

// TestCoreObjectDefinePropertyShapes: with shapes on, the objects defineProperty appends to take the
// shapes Go gives them, in machine code once Go made each transition: data properties of each
// attributes (all set, the shape assignment gives), accessors, a symbol key, and an object born
// unshaped taking its root by capacity. No object takes a shape of another prototype.
func TestCoreObjectDefinePropertyShapes(t *testing.T) {
	src := `var made = [], k = Symbol('k'), f = function () {};
for (var i = 0; i < 3; i++) {
  made.push(Object.defineProperty({}, 'a', {value: i, writable: true, enumerable: true, configurable: true}),
    Object.defineProperty({}, 'b', {value: i}), Object.defineProperty({x: 0}, 'c', {value: i, enumerable: true}),
    Object.defineProperty({}, 'd', {get: f, configurable: true}), Object.defineProperty({}, 'e', {set: f, enumerable: true}),
    Object.defineProperty({}, k, {value: i, writable: true}), Object.defineProperty(new Object(), 'a', {value: i, writable: true, enumerable: true, configurable: true}));
}
var g = {}; g.a = 0; var bare = Object.defineProperty(Object.create(null), 'a', {value: 1}); 0`
	v := New(mem.New(1<<24, 1<<18), WithShapes(), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	global := func(name string) uint32 {
		o, err := v.getMember(v.globalObj, name)
		if err != nil {
			t.Fatal(err)
		}
		return o.Ref()
	}
	made := func(i int) uint32 {
		e, err := v.getMember(global("made"), fmt.Sprint(i))
		if err != nil {
			t.Fatal(err)
		}
		return e.Ref()
	}
	shape := func(r uint32) uint32 {
		s := v.readU32(r, value.ObjShapeOff)
		if s != 0 && v.readU32(s, value.ShapeProtoOff) != v.readU32(r, value.ObjProtoOff) {
			t.Errorf("object %d took a shape of another prototype", r)
		}
		return s
	}
	const cases = 7
	for c := range cases {
		want := shape(made(c))
		if c == 0 && want != shape(global("g")) {
			t.Errorf("case 0 has shape %d, assignment gives %d", want, shape(global("g")))
		}
		if want == 0 {
			t.Fatalf("case %d is unshaped", c)
		}
		for i := range 3 {
			if got := shape(made(cases*i + c)); got != want {
				t.Errorf("case %d of round %d has shape %d, want %d", c, i, got, want)
			}
		}
	}
	shape(global("bare"))
	if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeObjectDefineProperty)]; n != cases+1 {
		t.Errorf("%d calls left to Go, want each case's first and the object of no prototype's", n)
	}
}

// TestCoreObjectDefinePropertyBarrier: a target tenured with the builtins and given a young value and
// a young accessor only the remembered set keeps: the kernel asks for the barrier before its first
// store, and a collection at every allocation keeps what the target holds.
func TestCoreObjectDefinePropertyBarrier(t *testing.T) {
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
	if got := collEval(t, vm, "Object.defineProperty(t, 'a', {value: {x: 1}, writable: true, configurable: true}) === t"); got != "true" {
		t.Fatal(got)
	}
	if !slices.Contains(m.Remembered(), mem.Ref(o.Ref())) {
		t.Error("the target is not in the remembered set")
	}
	collEval(t, vm, "Object.defineProperty(t, 'a', {value: {x: 4}}); Object.defineProperty(t, 'b', {get: function () { return 2; }})")
	m.SetGCStress(true)
	vm.collect()
	m.SetGCStress(false)
	if got := collEval(t, vm, "[t.a.x, t.b].join()"); got != "4,2" {
		t.Fatalf("after the collection: %s", got)
	}
}

// TestCoreObjectDefineAccessorHalfBarrier: targets tenured with the builtins given a young getter and
// a young setter by __defineGetter__ and __defineSetter__ only the remembered set keeps: the kernel
// asks for the barrier before its store, and a collection at every allocation keeps the accessors.
func TestCoreObjectDefineAccessorHalfBarrier(t *testing.T) {
	m := mem.New(1<<24, 1<<18)
	vm := loadVM(t, m, "0")
	var targets []value.Value
	for range 2 {
		o, err := vm.newObject()
		if err != nil {
			t.Fatal(err)
		}
		vm.PushHostLocal(o)
		targets = append(targets, o)
	}
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"g", "s"} {
		if !m.IsTenured(mem.Ref(targets[i].Ref())) {
			t.Fatal("the target was not tenured with the builtins")
		}
		if err := vm.DefineGlobal(name, targets[i]); err != nil {
			t.Fatal(err)
		}
	}
	collEval(t, vm, "var seen, P = Object.prototype; P.__defineGetter__.call(g, 'a', function () { return 3; }); P.__defineSetter__.call(s, 'b', function (v) { seen = v; })")
	for _, o := range targets {
		if !slices.Contains(m.Remembered(), mem.Ref(o.Ref())) {
			t.Error("the target is not in the remembered set")
		}
	}
	m.SetGCStress(true)
	vm.collect()
	m.SetGCStress(false)
	if got := collEval(t, vm, "s.b = 4; [g.a, seen].join()"); got != "3,4" {
		t.Fatalf("after the collection: %s", got)
	}
}
