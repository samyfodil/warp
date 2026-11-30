//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestCoreObjectAssign: Object.assign answers as node does whether its kernel or Go writes the
// target: string keys before symbols, non-enumerable and nullish or primitive sources skipped, a
// source getter read once, a setter or an inherited read-only property on the target's chain, a
// frozen or non-extensible target, overwrites, objects past their cell, other prototypes, index keys a
// source gained out of order, and a setter or read-only property two prototypes up.
func TestCoreObjectAssign(t *testing.T) {
	runCoreCases(t, []coreCase{{`var out = [], J = JSON.stringify;
function k(o) { return Reflect.ownKeys(o).map(String).join('.'); }
var t1 = Object.assign({}, {a: 1, b: 'x'}, {c: true}); out.push(J(t1) + k(t1));
var t2 = Object.assign({a: 0}, {a: 1}, {a: 2, b: 3}); out.push(J(t2) + k(t2));
var s = Symbol('s'), t3 = Object.assign({}, {[s]: 1, x: 2}, {y: 3}); out.push(k(t3) + t3[s]);
var src4 = {p: 1}; Object.defineProperty(src4, 'q', {value: 2, enumerable: false}); var t4 = Object.assign({}, src4); out.push(k(t4));
var t5 = Object.assign({}, {get g() { return 7; }}); out.push(J(Object.getOwnPropertyDescriptor(t5, 'g')));
var seen = []; class C { set v(x) { seen.push(x); } } var t6 = Object.assign(new C(), {v: 9, w: 1}); out.push(seen.join() + k(t6));
try { Object.assign(Object.create(Object.freeze({k: 1})), {k: 2}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Object.assign(Object.freeze({k: 1}), {k: 2}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
try { Object.assign(Object.preventExtensions({}), {n: 2}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
var t9 = Object.assign(1, {a: 1}); out.push(typeof t9 + t9.a);
var t10 = Object.assign({}, null, undefined, 1, true, {z: 1}); out.push(k(t10));
out.push(J(Object.assign({}, 'ab')), J(Object.assign({}, [5, 6])));
var t13 = {}; out.push(Object.assign(t13, {a: 1}) === t13);
var big = {}; for (var i = 0; i < 20; i++) big['k' + i] = i; var t14 = Object.assign({}, big); out.push(k(t14).length, t14.k19);
for (var r = 0; r < 3; r++) { var t15 = Object.assign({}, {m: r, n: r + 1}); out.push(t15.m + t15.n); }
var t16 = Object.assign(Object.create(null), {a: 1}); out.push(Object.getPrototypeOf(t16) === null, t16.a);
var src17 = JSON.parse('{"__proto__": 5, "a": 1}'), t17 = Object.assign({}, src17); out.push(Object.getPrototypeOf(t17) === Object.prototype, k(t17));
var t18 = Object.assign({}, {a: 1, b: 2}, {b: 3, c: 4}); out.push(J(t18));
var t19 = Object.assign({x: 1}, {y: 2}); t19.z = 3; out.push(J(t19));
var src20 = {a: 1, b: 2}; delete src20.a; out.push(J(Object.assign({}, src20)));
var t21 = {}; Object.defineProperty(t21, 'r', {value: 1, writable: false, enumerable: true, configurable: true});
try { Object.assign(t21, {r: 2}); out.push('no'); } catch (e) { out.push(e.constructor.name + t21.r); }
var t22 = Object.assign({}, {a: undefined, b: null, c: 1.5, d: -0}); out.push(k(t22) + (1 / t22.d));
var o23 = {a: 1}; out.push(J(Object.assign(o23, o23)));
var p24 = {}; Object.defineProperty(p24, 'h', {value: 1, writable: true}); var t24 = Object.assign(Object.create(p24), {h: 5}); out.push(t24.h, p24.h, k(t24));
var t25 = Object.assign({}, new Proxy({pp: 1}, {})); out.push(J(t25));
var t26 = Object.assign({}, function () {}); out.push(k(t26));
out.join('|')`,
		`{"a":1,"b":"x","c":true}a.b.c|{"a":2,"b":3}a.b|x.y.Symbol(s)1|p|{"value":7,"writable":true,"enumerable":true,"configurable":true}|9w|TypeError|TypeError|TypeError|object1|z|{"0":"a","1":"b"}|{"0":5,"1":6}|true|69|19|1|3|5|true|1|true|a|{"a":1,"b":3,"c":4}|{"x":1,"y":2,"z":3}|{"b":2}|TypeError1|a.b.c.d-Infinity|{"a":1}|5|1|h|{"pp":1}|`, 0, false}, {`var out = [];
var o1 = Object.assign({}, {b: 1, 0: 'a', 2: 'c'}); out.push(JSON.stringify(o1), Object.keys(o1).join(), o1[0], 0 in o1, o1.hasOwnProperty(2));
var log = [], tp = Object.create(new Proxy({}, {set: function (t, k, v, r) { log.push(k); return true; }})); Object.assign(tp, {q: 1}); out.push(log.join(), Object.keys(tp).join());
var s3 = {b: 1}; s3[2] = 'c'; s3[0] = 'a'; var o3 = Object.assign({}, s3); out.push(Object.keys(o3).join(), o3[0], JSON.stringify(o3));
var log4 = [], gp = {set z(v) { log4.push(v); }}, t4 = Object.assign(Object.create(Object.create(gp)), {z: 4}); out.push(log4.join(), Object.keys(t4).join());
try { Object.assign(Object.create(Object.create(Object.freeze({w: 1}))), {w: 2}); out.push('no'); } catch (e) { out.push(e.constructor.name); }
var o5 = Object.assign({x: 1}, {1: 'b', 0: 'a'}); out.push(Object.keys(o5).join(), o5[0], o5[1], JSON.stringify(o5), Reflect.ownKeys(o5).join());
out.join('|')`, `{"0":"a","2":"c","b":1}|0,2,b|a|true|true|q||0,2,b|a|{"0":"a","2":"c","b":1}|4||TypeError|0,1,x|a|b|{"0":"a","1":"b","x":1}|0,1,x`, 0, false}})
}

// TestCoreObjectAssignInMachineCode: once an empty object's root and its transitions exist, assigns
// onto fresh targets of the same keys run in machine code, a shaped target taking its transitions,
// called from the bytecode tier and from baseline code (WithNative).
func TestCoreObjectAssignInMachineCode(t *testing.T) {
	for _, src := range []string{
		`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.assign({}, {a: i, b: 2}, {c: 3}); s += o.a + o.b + o.c; } s`,
		`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.assign({x: i}, {y: 1}); s += o.x + o.y; } s`,
		`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.assign({a: 0, b: 0}, {b: i}); s += o.b; } s`,
		`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.assign({}, i, 1, true, null, undefined, {a: i}); s += o.a; } s`,
		`var s = 0; for (var i = 0; i < 100; i++) { var o = Object.assign(Object.create(null), {a: i}); s += o.a; } s`,
	} {
		for _, native := range []bool{false, true} {
			opts := []Option{WithHandoffCensus()}
			if native {
				opts = append(opts, WithNative())
			}
			v := New(mem.New(1<<24, 1<<18), opts...)
			if err := v.LoadProgram(compileProgram(t, src)); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatal(err)
			}
			if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeObjectAssign)]; n > 2 {
				t.Errorf("%s = %s (native %v): %d calls left to Go", src, v.ToString(got), native, n)
			}
		}
	}
}

// TestCoreObjectAssignSmi: a source compiled code holds as a small integer (value.KindSmi) has no
// properties, as a Number has none, and the kernel skips it.
func TestCoreObjectAssignSmi(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, "0")); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	src, err := v.EvalScript("({a: 1})")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int32{0, 7, -1} {
		o, err := v.newObject()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := objectAssignFn(v, value.Undefined, []value.Value{o, value.Smi(n), src}); err != nil {
			t.Fatal(err)
		}
		if got, err := v.getMember(o.Ref(), "a"); err != nil || got != value.Number(1) {
			t.Fatalf("Object.assign({}, %d, {a: 1}).a = %v, %v", n, got, err)
		}
	}
	if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeObjectAssign)]; n != 0 {
		t.Errorf("%d calls left to Go", n)
	}
}

// TestCoreObjectAssignBarrier: a target tenured with the builtins and assigned young values only the
// remembered set keeps: the kernel asks for the barrier before its first store, and a collection at
// every allocation keeps what the target holds.
func TestCoreObjectAssignBarrier(t *testing.T) {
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
	if got := collEval(t, vm, "Object.assign(t, {a: {x: 1}}) === t"); got != "true" {
		t.Fatal(got)
	}
	if !slices.Contains(m.Remembered(), mem.Ref(o.Ref())) {
		t.Error("the target is not in the remembered set")
	}
	collEval(t, vm, "Object.assign(t, {a: {x: 4}, b: {y: 2}})")
	m.SetGCStress(true)
	vm.collect()
	m.SetGCStress(false)
	if got := collEval(t, vm, "[t.a.x, t.b.y].join()"); got != "4,2" {
		t.Fatalf("after the collection: %s", got)
	}
}

// TestCoreObjectAssignShapes: with shapes on, the objects Object.assign appends to take the shapes
// the same keys added by assignment give, in machine code once Go made each transition: from an empty
// object's root (a literal's, and the one an object born unshaped takes by its capacity), past a
// shape's one child of another key or of other attributes, through a transition table, string keys
// before symbols. No object takes a shape of another prototype: none of no prototype nor of another
// realm's.
func TestCoreObjectAssignShapes(t *testing.T) {
	src := `var made = [], k = Symbol('k');
var q = {u: 0}; q.v = 1;
var h = {m1: 0}; Object.defineProperty(h, 'm2', {value: 1, writable: true, configurable: true});
var ns = [{n1: 0}, {n1: 0}, {n1: 0}];
Object.defineProperty(ns[0], 'n2', {value: 1, writable: true, configurable: true});
Object.defineProperty(ns[1], 'n2', {value: 1, enumerable: true, configurable: true});
Object.defineProperty(ns[2], 'n2', {value: 1, writable: true, enumerable: true});
for (var i = 0; i < 3; i++) {
  made.push(Object.assign({}, {a: i, b: 2}), Object.assign({}, {c: i}), Object.assign({}, {d: i}), Object.assign({x: i}, {y: 1}),
    Object.assign({u: i}, {w: 1}), Object.assign({m1: 0}, {m2: i}), Object.assign({n1: 0}, {n2: i}), Object.assign({}, {s1: i, [k]: 2}),
    Object.assign(new Object(), {a: i, b: 2}));
}
var g = [{}, {}, {}, {x: 0}, {u: 0}, {m1: 0}, {n1: 0}, {}, new Object()];
g[0].a = 0; g[0].b = 2; g[1].c = 0; g[2].d = 0; g[3].y = 1; g[4].w = 1; g[5].m2 = 0; g[6].n2 = 0; g[7].s1 = 0; g[7][k] = 2; g[8].a = 0; g[8].b = 2;
var bare = Object.assign(Object.create(null), {a: 1}); 0`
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
	elem := func(arr uint32, i int) uint32 {
		e, err := v.getMember(arr, fmt.Sprint(i))
		if err != nil {
			t.Fatal(err)
		}
		return e.Ref()
	}
	global := func(name string) uint32 {
		o, err := v.getMember(v.globalObj, name)
		if err != nil {
			t.Fatal(err)
		}
		return o.Ref()
	}
	shape := func(r uint32) uint32 {
		s := v.readU32(r, value.ObjShapeOff)
		if s != 0 && v.readU32(s, value.ShapeProtoOff) != v.readU32(r, value.ObjProtoOff) {
			t.Errorf("object %d took a shape of another prototype", r)
		}
		return s
	}
	const cases = 9
	for c := range cases {
		want := shape(elem(global("g"), c))
		if want == 0 {
			t.Fatalf("g[%d] is unshaped", c)
		}
		for i := range 3 {
			if got := shape(elem(global("made"), cases*i+c)); got != want {
				t.Errorf("case %d of round %d has shape %d, want %d", c, i, got, want)
			}
		}
	}
	shape(global("bare"))
	if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", coreout.WholeObjectAssign)]; n != cases+1 {
		t.Errorf("%d calls left to Go, want each case's first and the object of no prototype's", n)
	}
	other, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	r, err := v.EvalInRealm(other.Ref(), "var r = []; for (var i = 0; i < 3; i++) r.push(Object.assign({}, {a: i})); r")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		shape(elem(r.Ref(), i))
	}
}

// TestCoreObjectAssignFullCell: an append to a target whose cell is full is the Go builtin's, which
// makes room, so every target's entries stay inside its cell: literals of each size to one past the
// largest exact one, and an object born at the default capacity and filled.
func TestCoreObjectAssignFullCell(t *testing.T) {
	var src, want strings.Builder
	src.WriteString("var ts = [], w; for (var r = 0; r < 3; r++) {\n")
	for n := range value.PlainExactMax + 2 {
		keys := make([]string, n)
		for j := range keys {
			keys[j] = fmt.Sprintf("k%d: %d", j, j)
		}
		fmt.Fprintf(&src, "ts.push(Object.assign({%s}, {z: r}, {zz: 1}));\n", strings.Join(keys, ", "))
	}
	src.WriteString("w = new Object(); for (var j = 0; j < 8; j++) w['p' + j] = j; ts.push(Object.assign(w, {z: r}, {zz: 1}));\n}\n")
	src.WriteString("ts.map(function (o) { return Object.keys(o).length + ':' + o.z + o.zz; }).join()")
	for r := range 3 {
		for n := range value.PlainExactMax + 3 {
			if n == value.PlainExactMax+2 {
				n = 8
			}
			if want.Len() > 0 {
				want.WriteByte(',')
			}
			fmt.Fprintf(&want, "%d:%d1", n+2, r)
		}
	}
	v := New(mem.New(1<<24, 1<<18))
	if err := v.LoadProgram(compileProgram(t, src.String())); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.ToString(got); s != want.String() {
		t.Fatalf("got %s, want %s", s, want.String())
	}
	ts, err := v.getMember(v.globalObj, "ts")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 * (value.PlainExactMax + 3) {
		e, err := v.getMember(ts.Ref(), fmt.Sprint(i))
		if err != nil {
			t.Fatal(err)
		}
		r := e.Ref()
		if v.readU32(r, value.ObjNextOff) != 0 {
			continue
		}
		need := mem.CellHeaderSize + value.ObjEntriesOff + int(v.readU32(r, value.ObjCountOff))*value.PropEntrySize
		if size := int(v.mem.Cell(mem.Ref(r)).Size); need > size {
			t.Errorf("target %d holds %d bytes of entries in a cell of %d", i, need, size)
		}
	}
}
