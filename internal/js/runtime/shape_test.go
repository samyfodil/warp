package runtime

import (
	"os"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// ZZ_SHAPES=0 runs the package with hidden classes off (they are on by default); ZZ_SHAPECHECK=1 adds the heap-wide layout
// checker at every collection (slow).
func init() {
	if os.Getenv("ZZ_SHAPES") == "0" {
		enableShapes = false
	}
	if os.Getenv("ZZ_SHAPECHECK") == "1" {
		layoutCheckOn = true
	}
}

// shapeVM runs src on the bytecode tier (or native) with shapes and the layout checker on, a
// collection at every allocation exit, and returns the VM. Shapes take the eight-entry plain cell
// only, which {} is not born in (value.EmptyLitProps): the cases make their objects with new Object().
func shapeVM(t *testing.T, src string, native bool) *VM {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	v.mem.SetGCStress(true)
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	v.mem.SetGCStress(false)
	v.checkLayouts()
	return v
}

func (vm *VM) globalShape(t *testing.T, name string) uint32 {
	t.Helper()
	o, err := vm.getMember(vm.GlobalThis().Ref(), name)
	if err != nil || !o.IsObject() {
		t.Fatalf("global %s: %v %v", name, o, err)
	}
	return vm.heap.Shape(o.Ref())
}

// TestShapeTransitions: objects that gain the same keys in the same order with the same attributes
// share a shape, a different order or attribute is another shape, deleting the last-added key rolls
// back to the parent, and every other layout change demotes for good.
func TestShapeTransitions(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	v := shapeVM(t, `
		function mk(k1, k2) { var o = new Object(); o[k1] = 1; o[k2] = 2; return o; }
		var a = mk("x", "y"), b = mk("x", "y"), c = mk("y", "x");
		var r = mk("x", "y"); delete r.y;
		var one = new Object(); one.x = 0;
		var nl = mk("x", "y"); delete nl.x;
		var nl2 = mk("x", "y"); delete nl2.x; nl2.z = 3;
		var ne = mk("x", "y"); Object.defineProperty(ne, "y", {enumerable: false});
		var ne2 = mk("x", "y"); Object.defineProperty(ne2, "y", {enumerable: false});
		var nx = mk("x", "y"); Object.defineProperty(nx, "x", {enumerable: false});
		var acc = new Object(); acc.x = 1; Object.defineProperty(acc, "g", {get() { return 1 }, configurable: true, enumerable: true});
		var sp = mk("x", "y"); Object.setPrototypeOf(sp, null);
		var pe = mk("x", "y"); Object.preventExtensions(pe);
		var fz = mk("x", "y"); Object.freeze(fz);
		var cr = Object.create({}); cr.x = 1;
		var nul = Object.create(null); nul.x = 1;
		var arr = []; arr.x = 1;
		var sym = new Object(); sym[Symbol.iterator] = 1; sym.x = 2;
		var big = new Object(); for (var i = 0; i < 70; i++) big["k" + i] = i;
		var mid = new Object(); for (var i = 0; i < 40; i++) mid["k" + i] = i;
	`, false)
	s := func(n string) uint32 { return v.globalShape(t, n) }
	if s("a") == 0 || s("a") != s("b") {
		t.Fatalf("a %#x and b %#x: same keys, same order, want one shape", s("a"), s("b"))
	}
	if s("c") == 0 || s("c") == s("a") {
		t.Fatalf("c %#x: another order, want another shape than %#x", s("c"), s("a"))
	}
	parent := v.readU32(s("a"), value.ShapeParentOff)
	if s("r") != parent || s("one") != parent {
		t.Fatalf("r %#x, one %#x: want the parent %#x", s("r"), s("one"), parent)
	}
	if s("nl") != 0 || s("nl2") != 0 {
		t.Fatalf("a non-last delete must demote for good: %#x %#x", s("nl"), s("nl2"))
	}
	if s("ne") == 0 || s("ne") == s("a") || s("ne") != s("ne2") || v.readU32(s("ne"), value.ShapeParentOff) != parent {
		t.Fatalf("ne %#x ne2 %#x: the last entry's new attributes re-take its edge from %#x", s("ne"), s("ne2"), parent)
	}
	if s("nx") != 0 {
		t.Fatalf("nx %#x: a non-last attribute change must demote", s("nx"))
	}
	if s("acc") == 0 || v.readU32(s("acc"), value.ShapeAttrsOff)&value.PropAccessor == 0 {
		t.Fatalf("acc %#x: an accessor edge", s("acc"))
	}
	if s("mid") == 0 || v.readU32(s("mid"), value.ShapeNPropsOff) != 40 {
		t.Errorf("mid %#x: 40 keys, an index among them, want shaped", s("mid"))
	}
	for _, n := range []string{"sp", "pe", "fz", "arr", "big"} {
		if s(n) != 0 {
			t.Errorf("%s: shape %#x, want unshaped", n, s(n))
		}
	}
	cr, _ := v.getMember(v.GlobalThis().Ref(), "cr")
	if s("cr") == 0 || v.readU32(s("cr"), value.ShapeProtoOff) != v.readU32(cr.Ref(), value.ObjProtoOff) {
		t.Errorf("cr %#x: Object.create's root of its prototype", s("cr"))
	}
	if s("nul") == 0 || v.readU32(s("nul"), value.ShapeProtoOff) != 0 {
		t.Errorf("nul %#x: the null prototype's root", s("nul"))
	}
	if s("sym") == 0 || v.readU32(s("sym"), value.ShapeFlagsOff)&value.ShapeHasSymbol == 0 {
		t.Errorf("sym %#x: a symbol edge", s("sym"))
	}
	for n := s("a"); n != 0; n = v.readU32(n, value.ShapeParentOff) {
		if !v.mem.IsTenured(mem.Ref(n)) && v.mem.Cell(mem.Ref(n)).Tag != value.TagShape {
			t.Fatalf("shape %#x is not a shape cell after the collections", n)
		}
	}
}

// TestShapeCheckerHoldsUnderStress runs every layout change on both tiers with a collection at
// every allocation exit and the checker at each, and shows the checker catches each shape clause
// broken by hand.
func TestShapeCheckerHoldsUnderStress(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	const src = `
		var keep = [];
		function churn(n) {
			for (var i = 0; i < n; i++) {
				var o = new Object(); o.a = i; o.b = i; o["k" + (i % 7)] = i;
				if (i % 3 == 0) delete o.b;
				if (i % 5 == 0) delete o["k" + (i % 7)];
				if (i % 4 == 0) Object.defineProperty(o, "c", {value: 1, enumerable: false, configurable: true});
				if (i % 6 == 0) Object.defineProperty(o, "a", {get() { return 1 }});
				if (i % 9 == 0) Object.setPrototypeOf(o, null);
				if (i % 11 == 0) Object.seal(o);
				var p = JSON.parse('{"x":1,"y":{"z":2}}'); p.w = o;
				var q = Object.assign(new Object(), p, {v: 1});
				class K { #p = 1; constructor() { this.f = 1; } m() { return this.#p; } }
				var k = new K(); k.g = 2;
				keep.push(o, p, q, k, {...q});
				if (keep.length > 60) keep.splice(0, 20);
			}
		}
		churn(200);
		var s = 0; for (var i = 0; i < keep.length; i++) for (var key in keep[i]) s++;
		s`
	for _, native := range []bool{false, true} {
		before := layoutChecks
		shapeVM(t, src, native)
		if layoutChecks == before {
			t.Fatalf("native %v: the checker never ran", native)
		}
	}
	v := shapeVM(t, `var o = new Object(); o.x = 1; o.y = 2; var p = new Object();`, false)
	o, err := v.getMember(v.GlobalThis().Ref(), "o")
	if err != nil {
		t.Fatal(err)
	}
	obj := o.Ref()
	shape := v.heap.Shape(obj)
	if shape == 0 {
		t.Fatal("o is unshaped")
	}
	cell, off := v.heap.EntryAt(obj, 1)
	name := v.readU32(cell, off+value.PropNameOff)
	other, _ := v.getMember(v.GlobalThis().Ref(), "p")
	for _, c := range []struct {
		clause      string
		break_, fix func()
	}{
		{"S1", func() { v.writeU32(obj, value.ObjShapeOff, obj) }, func() { v.writeU32(obj, value.ObjShapeOff, shape) }},
		{"S2", func() { v.writeU32(obj, value.ObjShapeOff, v.readU32(shape, value.ShapeParentOff)) }, func() { v.writeU32(obj, value.ObjShapeOff, shape) }},
		{"S3", func() { v.writeU32(cell, off+value.PropNameOff, v.lengthKeyRef()) }, func() { v.writeU32(cell, off+value.PropNameOff, name) }},
		{"S4", func() { v.writeU32(obj, value.ObjProtoOff, other.Ref()) }, func() { v.writeU32(obj, value.ObjProtoOff, v.objectProto) }},
		{"S5", func() { v.writeU32(obj, value.ObjFlagsOff, value.ObjNonExtensible) }, func() { v.writeU32(obj, value.ObjFlagsOff, 0) }},
	} {
		c.break_()
		func() {
			defer func() {
				f, ok := recover().(layoutFault)
				if !ok || f.Clause != c.clause {
					t.Errorf("broken %s: got %v", c.clause, f)
				}
			}()
			v.checkLayouts()
		}()
		c.fix()
	}
	v.checkLayouts()
}

// TestShapeInternalDemotes: an internal cell makes an object exotic, so attaching one to a shaped
// object demotes it, by either writer.
func TestShapeInternalDemotes(t *testing.T) {
	defer SetShapesForTest(true)()
	v := shapeVM(t, `var o = new Object(); o.x = 1; var p = new Object(); p.x = 1; var cell = [];`, false)
	arr, err := v.getMember(v.GlobalThis().Ref(), "cell")
	if err != nil {
		t.Fatal(err)
	}
	for name, set := range map[string]func(obj, cell uint32){"o": v.heap.SetInternal, "p": v.setObjInternal} {
		o, err := v.getMember(v.GlobalThis().Ref(), name)
		if err != nil {
			t.Fatal(err)
		}
		if v.heap.Shape(o.Ref()) == 0 {
			t.Fatalf("%s is unshaped", name)
		}
		set(o.Ref(), v.objInternal(arr.Ref()))
		if s := v.heap.Shape(o.Ref()); s != 0 {
			t.Fatalf("%s: shape %#x after an internal cell, want 0", name, s)
		}
		set(o.Ref(), 0)
	}
}

// TestShapeKernelAppends: machine code's appends take the transitions the bytecode tier made (the
// first object of a shape hands each new edge off once), through the root's table and a one-child
// trans word, for a property write, a literal's define and a symbol key, and leave a demoted object
// unshaped. Shapes take the eight-entry plain cell only: the literal has five keys.
func TestShapeKernelAppends(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	v := shapeVM(t, `
		function mk(i) { var o = new Object(); o.x = i; o.y = i; return o; }
		function lit(i) { return {p: i, q: i, r: i, s: i, t: i}; }
		var sym = Symbol("s");
		function ms(i) { var o = new Object(); o[sym] = i; o.z = i; return o; }
		function dem(i) { var o = new Object(); o.u = i; o.v = i; delete o.u; o.w = i; return o; }
		function lit2(i) { return {p: i, q: i}; }
		function lit3(i) { return {p: i, q: i, r: i}; }
		function lit9(i) { return {a: i, b: i, c: i, d: i, e: i, f: i, g: i, h: i, k: i}; }
		var a = mk(1), b = mk(2), c = lit(1), d = lit(2), e = ms(1), f = ms(2), g = dem(1), h = dem(2);
		var l2 = lit2(1), m2 = lit2(2), l3 = lit3(1), m3 = lit3(2), l9 = lit9(1), m9 = lit9(2);
	`, true)
	s := func(n string) uint32 { return v.globalShape(t, n) }
	// Literals of capacity 2, 4 and 9 take their capacity's root with their first kernel append.
	for _, p := range [][2]string{{"a", "b"}, {"c", "d"}, {"e", "f"}, {"l2", "m2"}, {"l3", "m3"}, {"l9", "m9"}} {
		if s(p[0]) == 0 || s(p[0]) != s(p[1]) {
			t.Errorf("%s %#x, %s %#x: want one shape", p[0], s(p[0]), p[1], s(p[1]))
		}
	}
	if s("a") == s("c") || v.readU32(s("a"), value.ShapeNPropsOff) != 2 {
		t.Errorf("a %#x c %#x", s("a"), s("c"))
	}
	if s("g") != 0 || s("h") != 0 {
		t.Errorf("g %#x h %#x: a demoted object stays unshaped", s("g"), s("h"))
	}
}

// TestShapeKernelTransitions: machine code makes the transitions its appends take, as the bytecode
// tier makes them, for property writes, a symbol key, private fields, a derived class's instances
// (born shaped by the super call) and a parent's second and third children (a table of 4 ways born
// beside the second, the third in its next way), and makes none for a literal's define of a key the
// object holds: no append hands off, the trees match edge for edge, and the checker holds under a
// collection at every allocation exit, its budget clause (S8) through constructors whose trees die
// with their kernel-made shapes.
func TestShapeKernelTransitions(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	const src = `
		var sym = Symbol("s");
		function mk(i) { var o = new Object(); o.ka = i; o.kb = i; o.kc = i; o.kd = i; o.ke = i; o.kf = i; o.kg = i; o.kh = i; o.ki = i; o.kj = i; return o; }
		function ms(i) { var o = new Object(); o.sa = i; o[sym] = i; o.sb = i; o.sc = i; return o; }
		class K { #p = 1; #q = 2; #r = 3; constructor() { this.f = 1; this.g = 2; } m() { return this.#p + this.#q + this.#r; } }
		class L extends K { constructor() { super(); this.h = 3; } }
		function mkp(i) { function C(i) { this.x = i; this.y = i; this.z = i; } return new C(i); }
		function dup(i) { var o = {p: i, q: i, ["p"]: i + 1}; o.r = i; return o; }
		function D(i) { this.u = i; if (i % 3 == 0) this.v = i; else if (i % 3 == 1) this.w = i; else this.y = i; this.z = i; }
		var a = mk(1), b = mk(2), c = ms(1), d = ms(2), k = new K(), k2 = new K(), l = new L(), l2 = new L(), e = dup(1), f = dup(2), g = new D(0), g2 = new D(3), h = new D(1), h2 = new D(4), m = new D(2), m2 = new D(5);
		for (var j = 0; j < 30; j++) mkp(j);`
	type edge struct {
		key                                string
		attrs, nprops, flags, disp, layout uint32
	}
	chain := func(v *VM, name string) []edge {
		var es []edge
		for e := v.globalShape(t, name); e != 0; e = v.readU32(e, value.ShapeParentOff) {
			k := ""
			if kr := v.readU32(e, value.ShapeKeyOff); kr != 0 {
				k = v.keyName(kr)
			}
			es = append(es, edge{k, v.readU32(e, value.ShapeAttrsOff), v.readU32(e, value.ShapeNPropsOff),
				v.readU32(e, value.ShapeFlagsOff), v.readU32(e, value.ShapeValueDispOff), v.readU32(e, value.ShapeLayoutOff)})
		}
		return es
	}
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpSetProp || op == bytecode.OpSetIndex || op == bytecode.OpAddPrivate {
			n++
		}
	}
	runGetPropProgram(t, compileProgram(t, src), true)
	ZZBaselineStepHook = nil
	nv := shapeVM(t, src, true)
	bv := shapeVM(t, src, false)
	for _, p := range [][2]string{{"a", "b"}, {"c", "d"}, {"k", "k2"}, {"l", "l2"}, {"e", "f"}, {"g", "g2"}, {"h", "h2"}, {"m", "m2"}} {
		if s := nv.globalShape(t, p[0]); s == 0 || s != nv.globalShape(t, p[1]) {
			t.Errorf("%s %#x, %s %#x: want one shape", p[0], s, p[1], nv.globalShape(t, p[1]))
		}
		got, want := chain(nv, p[0]), chain(bv, p[0])
		if len(got) != len(want) {
			t.Fatalf("%s: %d edges, the bytecode tier's %d", p[0], len(got), len(want))
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s edge %d: %+v, the bytecode tier's %+v", p[0], i, got[i], want[i])
			}
		}
	}
	// No append hands off: machine code makes every edge, from the realm's old root and its table too.
	if n != 0 {
		t.Errorf("%d append handoffs, want none", n)
	}
}

// TestShapeMegaCache: sites whose receivers have more shapes than an entry has ways read through the
// megamorphic cache: own fields, depth-1 and deep prototype reads and absent names, as the bytecode
// tier reads them, also once a method is replaced, a name lands on a prototype a way passed, a method
// is deleted and another prototype gains one. A read past its ways takes the cache's slot: once the
// slots of a field are made to name another field, the reads the ways miss give the other field.
func TestShapeMegaCache(t *testing.T) {
	defer SetShapesForTest(true)()
	p := compileProgram(t, `
		function C() {}
		C.prototype.m = function () { return 1; };
		function D() {}
		D.prototype = Object.create(C.prototype);
		function mk(F, k) { var o = new F(); for (var j = 0; j < k; j++) o["a" + j] = j; o.v = k; return o; }
		var objs = [];
		for (var k = 0; k < 8; k++) { objs.push(mk(C, k)); objs.push(mk(D, k)); }
		function rd(o) { return o.v; }
		function rm(o) { return o.m; }
		function rz(o) { return o.zz; }
		function round() {
			var r = 0;
			for (var i = 0; i < objs.length; i++) {
				var o = objs[i], m = rm(o);
				r += rd(o) + (m ? m() : 100) + (rz(o) === undefined ? 0 : 1000);
			}
			return r;
		}
		var s = "";
		for (var t = 0; t < 30; t++) s += round() + ",";
		C.prototype.m = function () { return 2; };
		s += round() + ",";
		Object.prototype.zz = 5;
		s += round() + ",";
		delete C.prototype.m;
		s += round() + ",";
		D.prototype.m = function () { return 3; };
		s + round()`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q, bytecode %q", got, want)
	}

	v := New(mem.New(1<<24, 1<<18), boolOpt(true)...)
	if err := v.LoadProgram(compileProgram(t, `
		function mk(k) { var o = new Object(); for (var j = 0; j < k; j++) o["a" + j] = j + 100; o.v = k; return o; }
		var objs = [];
		for (var k = 1; k <= 8; k++) objs.push(mk(k));
		function rd(o) { return o.v; }
		function all() { var r = 0; for (var i = 0; i < objs.length; i++) r += rd(objs[i]); return r; }
		for (var t = 0; t < 20; t++) all();`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	key, ok, err := v.heap.LookupPropKey("v")
	if !ok || err != nil || v.megaICRef == 0 {
		t.Fatalf("key %#x %v %v, cache %#x", key, ok, err, v.megaICRef)
	}
	n := 0
	for s := 0; s < value.MegaSlots; s++ {
		off := s * value.MegaSlotSize
		if v.readU32(v.megaICRef, off+value.MegaKeyOff) == key && v.readU32(v.megaICRef, off+value.MegaHandlerOff)>>value.ICKindShift == value.ICLoadField {
			v.writeU32(v.megaICRef, off+value.MegaHandlerOff, value.ShapeDirectValueDisp(0))
			n++
		}
	}
	if n < 4 {
		t.Fatalf("the cache holds %d field ways of v, want at least the 4 past the ways", n)
	}
	all, err := v.getMember(v.GlobalThis().Ref(), "all")
	if err != nil {
		t.Fatal(err)
	}
	r, err := v.Call(all, value.Undefined, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.ToString(r); got == "36" {
		t.Fatalf("all() = %s: no read past the ways took the cache's slot", got)
	}
}

// TestShapeWaysRead: a property read in machine code of objects of two layouts at one name fills the
// name's two shape ways and reads through both, four layouts take turns in them, and an object whose layout changed under a way
// (a rollback, a demotion, a reattribute, a value write) reads what it holds; under a collection at
// every allocation exit with the checker on, the ways' shapes stay alive.
func TestShapeWaysRead(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	const src = `
		function mk(k, i) { var o = new Object(); for (var j = 0; j < k.length; j++) o[k[j]] = i * 10 + j; return o; }
		function rx(o) { return o.x; }
		var objs = [mk(["x", "y"], 1), mk(["y", "x"], 2), mk(["a", "b", "x"], 3), mk(["x"], 4)];
		var s = 0;
		for (var r = 0; r < 50; r++) { s += rx(objs[0]); s += rx(objs[1]); }
		for (var r = 0; r < 50; r++) for (var i = 0; i < objs.length; i++) s += rx(objs[i]);
		var o = objs[0]; o.x = 99; s += rx(o);
		var p = objs[1]; delete p.x; s += rx(p) === undefined ? 1000 : -1;
		var q = objs[2]; delete q.a; s += rx(q);
		Object.defineProperty(objs[3], "x", {get() { return 7 }}); s += rx(objs[3]);
		s`
	for _, native := range []bool{false, true} {
		v := shapeVM(t, src, native)
		got, err := v.getMember(v.GlobalThis().Ref(), "s")
		if err != nil {
			t.Fatal(err)
		}
		if want := 50.0*(10+21) + 50.0*(10+21+32+40) + 99 + 1000 + 32 + 7; got.Number() != want {
			t.Fatalf("native %v: s = %v, want %v", native, got.Number(), want)
		}
		if !native {
			continue
		}
		ways := 0
		siteWays(v, func(s, h, d uint32) {
			if h>>value.ICKindShift == value.ICLoadField {
				ways++
				if v.mem.Cell(mem.Ref(s)).Tag != value.TagShape {
					t.Fatalf("a way holds %#x, not a shape", s)
				}
			}
		})
		if ways == 0 {
			t.Fatal("no shape way was filled")
		}
	}
}

// siteWays calls f with each used way of v's baseline sites' entries (VM.siteTables: a function's
// GETPROPs and SETPROPs in order): its shape word, handler and data.
func siteWays(v *VM, f func(s, h, d uint32)) {
	for _, m := range v.modules {
		for fi, table := range m.siteCells {
			fn := &m.art.Funcs[fi]
			n := 0
			for at := fn.Entry; at < fn.Entry+fn.Length; at += bytecode.InstrSize {
				if op, _, _, _ := bytecode.DecodeAt(m.art.Code, int(at)); op == bytecode.OpGetProp || op == bytecode.OpSetProp {
					n++
				}
			}
			for e := 0; table != 0 && e < n*value.ICEntrySize; e += value.ICEntrySize {
				for w := range value.ICWays {
					off := e + value.ICWayShapeOff + w*value.ICWaySize
					if s := v.readU32(table, off); s != value.ICWayEmpty {
						f(s, v.readU32(table, off+4), v.readU32(table, off+8))
					}
				}
			}
		}
	}
}

// TestShapeProtoWay: a shaped receiver's read of its prototype's property takes a way keyed by its
// shape (value.ICLoadProto, the prototype its data), and every change the shape does not see still
// reads right: the method replaced, the property deleted, then found further up, an accessor, an own
// property.
func TestShapeProtoWay(t *testing.T) {
	defer SetShapesForTest(true)()
	src := `function P(x) { this.x = x; }
		P.prototype.m = function () { return this.x; };
		P.prototype.k = 5;
		function rm(o) { return o.m(); }
		function rk(o) { return o.k; }
		var s = 0, a = new P(1), b = new P(2);
		for (var r = 0; r < 100; r++) s += rm(a) + rk(b);
		P.prototype.m = function () { return 10 * this.x; }; s += rm(a);
		delete P.prototype.k; s += rk(b) === undefined ? 1000 : -1;
		Object.prototype.k = 7; s += rk(b);
		Object.defineProperty(P.prototype, "k", {get() { return 3 * this.x; }, configurable: true}); s += rk(b);
		Object.defineProperty(b, "k", {value: 40}); s += rk(b);
		delete Object.prototype.k;
		s`
	for _, native := range []bool{false, true} {
		v := shapeVM(t, src, native)
		got, err := v.getMember(v.GlobalThis().Ref(), "s")
		if err != nil {
			t.Fatal(err)
		}
		if want := 100.0*(1+5) + 10 + 1000 + 7 + 6 + 40; got.Number() != want {
			t.Fatalf("native %v: s = %v, want %v", native, got.Number(), want)
		}
		if !native {
			continue
		}
		ways := 0
		siteWays(v, func(s, h, d uint32) {
			if h>>value.ICKindShift == value.ICLoadProto {
				ways++
				if v.mem.Cell(mem.Ref(s)).Tag != value.TagShape || v.readU32(s, value.ShapeProtoOff) != d {
					t.Fatalf("a prototype way keyed %#x holds %#x", s, d)
				}
			}
		})
		if ways == 0 {
			t.Fatal("no prototype way keyed by a shape was filled")
		}
	}
}

// TestShapeRootPerRealm: every realm's snapshot holds its root from the install on, so entering a
// realm again finds the tree its objects and the shape ways already use, and the header publishes
// the running realm's.
func TestShapeRootPerRealm(t *testing.T) {
	defer SetShapesForTest(true)()
	v := shapeVM(t, `var o = new Object(); o.x = 1;`, false)
	main := v.objectRoot
	if main == 0 || uint32(v.mem.ReadUint64(mem.HdrObjectProto)>>32) != main {
		t.Fatalf("main root %#x, header %#x", main, v.mem.ReadUint64(mem.HdrObjectProto)>>32)
	}
	g, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	rf := v.realmsByGlobal[g.Ref()]
	if rf.objectRoot == 0 || rf.objectRoot == main || v.readU32(rf.objectRoot, value.ShapeProtoOff) != rf.objectProto {
		t.Fatalf("the new realm's snapshot root %#x (main %#x), proto %#x", rf.objectRoot, main, rf.objectProto)
	}
	if v.objectRoot != main || uint32(v.mem.ReadUint64(mem.HdrObjectProto)>>32) != main {
		t.Fatalf("back in the main realm: root %#x, header %#x, want %#x", v.objectRoot, v.mem.ReadUint64(mem.HdrObjectProto)>>32, main)
	}
}

// TestShapeReattrNonLast: redefining an entry that is not the last-added one, to exactly the last
// edge's attributes, demotes the object; the way filled while it was shaped must not read the raw slot.
func TestShapeReattrNonLast(t *testing.T) {
	own := `
	var o = new Object(); o.z = 0; o.a = 1;
	Object.defineProperty(o, "b", {get() { return 2 }, enumerable: true, configurable: true});
	function rd(x) { return x.a; }
	for (var i = 0; i < 100; i++) rd(o);
	Object.defineProperty(o, "a", {get() { return 3 }});
	var r1 = rd(o), r2 = 3, r3 = 3;
	`
	cross := `
	function mk() { var o = new Object(); o.z = 0; Object.defineProperty(o, "a", {get() { return 7 }, enumerable: true, configurable: true}); o.b = 1; return o; }
	var p = mk(), q = mk();
	Object.defineProperty(q, "a", {value: 5, writable: true});
	function rd(x) { return x.a; }
	var r1 = rd(q), r2 = rd(p), r3 = rd(p);
	`
	for _, c := range []struct {
		src  string
		want [3]float64
	}{{own, [3]float64{3, 3, 3}}, {cross, [3]float64{5, 7, 7}}} {
		for _, native := range []bool{false, true} {
			v := shapeVM(t, c.src, native)
			for i, name := range []string{"r1", "r2", "r3"} {
				g, err := v.getMember(v.GlobalThis().Ref(), name)
				if err != nil {
					t.Fatal(err)
				}
				if g.IsObject() || g.Number() != c.want[i] {
					t.Errorf("native %v: %s = %v, want %v", native, name, g, c.want[i])
				}
			}
		}
	}
}

// TestShapeKeysOutliveTheirObjects: an edge holds its key, so the private name of a class that died,
// a string its evaluation made, stays a string cell through collections, and a tree walk never reads
// a freed cell as a key. A return override stamps each class's #k on a plain object.
func TestShapeKeysOutliveTheirObjects(t *testing.T) {
	defer SetShapesForTest(true)()
	v := shapeVM(t, `function stamper() { class B { constructor(o) { return o; } } return class extends B { #k = 1; }; }
		for (var i = 0; i < 20; i++) { var S = stamper(); new S({}); } S = null;`, false)
	v.mem.SetSweepPoison(true)
	v.mem.SetGCStress(true)
	v.collect()
	v.collect()
	v.mem.SetGCStress(false)
	var keys []uint32
	switch tr := v.readU32(v.objectRoot, value.ShapeTransOff); {
	case tr == 0:
	case v.mem.Cell(mem.Ref(tr)).Tag == value.TagShape:
		keys = append(keys, v.readU32(tr, value.ShapeKeyOff))
	default:
		for i := uint32(0); i < v.readU32(tr, value.ShapeTransCapOff); i++ {
			if k := v.readU32(tr, value.ShapeTransEntriesOff+int(i)*value.ShapeTransEntrySize); k != 0 {
				keys = append(keys, k)
			}
		}
	}
	if len(keys) < 20 {
		t.Fatalf("%d edges from the root, want the 20 names at least", len(keys))
	}
	for _, k := range keys {
		if tag := v.mem.Cell(mem.Ref(k)).Tag; tag != value.TagString && tag != value.TagSymbol {
			t.Fatalf("edge key %#x is a cell of tag %d after the collections", k, tag)
		}
	}
}
