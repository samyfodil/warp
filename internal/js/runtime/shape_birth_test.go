package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func (vm *VM) globalStr(t *testing.T, name string) string {
	t.Helper()
	v, err := vm.getMember(vm.GlobalThis().Ref(), name)
	if err != nil || !v.IsString() {
		t.Fatalf("global %s: %v %v", name, v, err)
	}
	return vm.mem.ReadString(v.Ref())
}

// TestShapeLiteralBirths: a template site's literal is born with the shape its keys' appends reach,
// on both tiers, under GC stress and the layout checker; the literal edge cases keep their values and
// key order: a range cut by a getter, a spread, a computed or __proto__ key, a repeated key, a throw
// midway and a nested literal.
func TestShapeLiteralBirths(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	const src = `
		function mk(i) { return {a: i, b: "s", c: 3, d: null, e: true}; }
		function byHand(i) { var o = new Object(); o.a = i; o.b = "s"; o.c = 3; o.d = null; o.e = true; return o; }
		function thrower() { throw new Error("midway"); }
		function midway() {
			try { return {a: 1, b: 2, c: thrower(), d: 4, e: 5}; } catch (e) { return e.message; }
		}
		var lit = mk(1), lit2 = mk(2), hand = byHand(3);
		var out = [];
		for (var i = 0; i < 40; i++) {
			var g = {a: i, get b() { return 7 }, c: 3, d: 4, e: 5};
			var sp = {a: 1, ...{x: 1}, c: 3, d: 4, e: 5};
			var k = "k" + (i % 3);
			var cp = {a: 1, [k]: 2, c: 3, d: 4, e: 5};
			var pr = {a: 1, __proto__: null, c: 3, d: 4, e: 5};
			var pk = {a: 1, ["__proto__"]: 2, c: 3, d: 4, e: 5};
			var dup = {a: 1, b: 2, a: 3, d: 4, e: 5};
			var nest = {a: {x: i, y: {z: i}}, b: [i], c: 3, d: 4, e: 5};
			var num = {0: 1, a: 2, 1: 3, b: 4, c: 5};
			var slack = {a: 1, b: 2, c: 3}; slack.d = 4; slack.e = 5;
			var big = {a:1,b:2,c:3,d:4,e:5,f:6,g:7,h:8,i:9,j:10,k:11,l:12,m:13,n:14,o:15,p:16,q:17,r:18};
			out.push(JSON.stringify([g, g.b, sp, cp, Object.getPrototypeOf(pr) === null, pr, pk,
				Object.getPrototypeOf(pk) === Object.prototype, dup, nest, num, slack, Object.keys(big).length, midway()]));
		}
		var last = out[out.length - 1];
	`
	const want = `[{"a":39,"b":7,"c":3,"d":4,"e":5},7,{"a":1,"x":1,"c":3,"d":4,"e":5},{"a":1,"k0":2,"c":3,"d":4,"e":5},true,{"a":1,"c":3,"d":4,"e":5},{"a":1,"__proto__":2,"c":3,"d":4,"e":5},true,{"a":3,"b":2,"d":4,"e":5},{"a":{"x":39,"y":{"z":39}},"b":[39],"c":3,"d":4,"e":5},{"0":1,"1":3,"a":2,"b":4,"c":5},{"a":1,"b":2,"c":3,"d":4,"e":5},18,"midway"]`
	for _, native := range []bool{false, true} {
		v := shapeVM(t, src, native)
		if got := v.globalStr(t, "last"); got != want {
			t.Fatalf("native %v:\n got %s\nwant %s", native, got, want)
		}
		lit, lit2, hand := v.globalShape(t, "lit"), v.globalShape(t, "lit2"), v.globalShape(t, "hand")
		if native {
			continue // a native NEWOBJECT is the arch tracks' birth
		}
		if lit == 0 || lit != lit2 || lit != hand {
			t.Fatalf("literal shapes %#x %#x, by hand %#x", lit, lit2, hand)
		}
		if n := v.readU32(lit, value.ShapeNPropsOff); n != 5 {
			t.Fatalf("literal shape nprops %d", n)
		}
	}
}

// TestShapeLiteralTemplateWord: a built template's image carries its sites' shapes in the object's
// shape word and the realm they were made for in its prototype word; a birth under another realm
// takes that realm's prototype and no shape.
func TestShapeLiteralTemplateWord(t *testing.T) {
	defer SetShapesForTest(true)()
	v := shapeVM(t, `function mk() { return {a: 1, b: 2, c: 3, d: 4, e: 5}; } var lit = mk();`, false)
	s := v.globalShape(t, "lit")
	if s == 0 {
		t.Fatal("literal unshaped")
	}
	m := v.modules[v.curMid]
	dir := v.litConst(m, m.art.LitTemplateConst()).Ref()
	fi, site := uint32(0), -1
	for f, plans := range m.litPlans {
		cell := v.readU32(dir, int(f)*4)
		for i, p := range plans {
			if cell != 0 && v.readU32(cell, p.Off+litShapeDisp) == s {
				fi, site = f, i
				if pw := v.readU32(cell, p.Off+litProtoDisp); pw != v.objectProto {
					t.Fatalf("template prototype word %#x, realm's %#x", pw, v.objectProto)
				}
			}
		}
	}
	if site < 0 {
		t.Fatal("no template word holds the literal's shape")
	}
	g, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	saved := v.saveRealm()
	v.loadRealm(v.realmsByGlobal[g.Ref()])
	obj, err := v.newObjectLit(fi, uint32(site))
	other := v.objectProto
	v.loadRealm(&saved)
	if err != nil {
		t.Fatal(err)
	}
	if v.readU32(obj, value.ObjProtoOff) != other || v.heap.Shape(obj) != 0 || other == v.objectProto {
		t.Fatalf("another realm's birth: proto %#x (want %#x), shape %#x", v.readU32(obj, value.ObjProtoOff), other, v.heap.Shape(obj))
	}
	obj, err = v.newObjectLit(fi, uint32(site))
	if err != nil || v.heap.Shape(obj) != s || v.readU32(obj, value.ObjProtoOff) != v.objectProto {
		t.Fatalf("back in the first realm: shape %#x want %#x, %v", v.heap.Shape(obj), s, err)
	}
}

// TestShapeCtorAndCreateRoots: a construct's instance takes the root of new.target's prototype at
// birth and each this.x transitions from it; Object.create gives its object the root of its prototype,
// null included; the checker holds under GC stress, and the registry's roots outlive collections.
func TestShapeCtorAndCreateRoots(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	const src = `
		function P(i) { this.a = i; this.b = i; this.c = i; this.d = i; this.e = i; }
		class A { constructor(i) { this.x = i; } }
		class B extends A { constructor(i) { super(i); this.y = i; } }
		var keep = [];
		for (var i = 0; i < 30; i++) keep.push(new P(i), new B(i), Reflect.construct(A, [i], B), Object.create(P.prototype), Object.create(null));
		var p1 = new P(1), p2 = new P(2);
		var e0 = Object.create(P.prototype);
		var n0 = Object.create(null), n1 = Object.create(null); n1.k = 1;
		var n2 = Object.create(null); n2.k = 2;
		var d = Object.create(null, {v: {value: 1, enumerable: true}});
		var b1 = new B(1), r1 = Reflect.construct(A, [1], B);
		var pempty = new P(0); delete pempty.e;
	`
	v := shapeVM(t, src, false)
	p1, p2 := v.globalShape(t, "p1"), v.globalShape(t, "p2")
	pproto, err := v.getMember(v.GlobalThis().Ref(), "P")
	if err != nil {
		t.Fatal(err)
	}
	protoV, _ := v.getMember(pproto.Ref(), "prototype")
	if p1 == 0 || p1 != p2 || v.readU32(p1, value.ShapeProtoOff) != protoV.Ref() {
		t.Fatalf("P instances %#x %#x, proto %#x want %#x", p1, p2, v.readU32(p1, value.ShapeProtoOff), protoV.Ref())
	}
	e0 := v.globalShape(t, "e0")
	root := p1
	for v.readU32(root, value.ShapeParentOff) != 0 {
		root = v.readU32(root, value.ShapeParentOff)
	}
	if e0 == 0 || v.readU32(e0, value.ShapeNPropsOff) != 0 || root != e0 {
		t.Fatalf("Object.create(P.prototype) %#x, P's root %#x", e0, root)
	}
	if b1, r1 := v.globalShape(t, "b1"), v.globalShape(t, "r1"); r1 == 0 || v.readU32(b1, value.ShapeParentOff) != r1 {
		t.Fatalf("new B %#x, Reflect.construct(A, [], B) %#x", b1, r1)
	}
	n0, n1, n2 := v.globalShape(t, "n0"), v.globalShape(t, "n1"), v.globalShape(t, "n2")
	if n0 == 0 || v.readU32(n0, value.ShapeProtoOff) != 0 || n1 == 0 || n1 != n2 || v.readU32(n1, value.ShapeParentOff) != n0 {
		t.Fatalf("null-prototype roots %#x %#x %#x", n0, n1, n2)
	}
	if s := v.globalShape(t, "d"); s == 0 || v.readU32(s, value.ShapeAttrsOff) != value.PropEnumerable {
		t.Fatalf("Object.create(null, props) %#x", s)
	}
	if pe := v.globalShape(t, "pempty"); pe == 0 || v.readU32(pe, value.ShapeNPropsOff) != 4 {
		t.Fatalf("a rolled-back instance %#x", pe)
	}
	v.collect()
	v.checkLayouts()
	if r := v.shapeRootFor(protoV.Ref(), value.DirectProps); r != e0 {
		t.Fatalf("P.prototype's root %#x after a collection, want %#x", r, e0)
	}
}

// TestShapeBirthMutations: every structural change of a born-shaped object, a construct's instance,
// Object.create's (null prototype too) and a literal, empty or not, keeps the layout checker's claims
// on both tiers under GC stress: appends, last and non-last deletes, accessor and attribute changes,
// freeze, seal, preventExtensions, setPrototypeOf, private and symbol keys, Object.assign and spreads.
func TestShapeBirthMutations(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	const src = `
		function P(i) { this.a = i; this.b = i; this.c = i; this.d = i; this.e = i; }
		class K { #p = 1; static s = 0; constructor(i) { this.f = i; this[Symbol.iterator] = null; } get p() { return this.#p; } }
		var keep = [], sum = 0;
		function mutate(o, i) {
			switch (i % 12) {
			case 0: delete o.a; break;
			case 1: o.z = i; delete o.z; break;
			case 2: Object.defineProperty(o, "g", {get() { return 1 }, configurable: true}); break;
			case 3: Object.freeze(o); break;
			case 4: Object.seal(o); break;
			case 5: Object.preventExtensions(o); break;
			case 6: Object.setPrototypeOf(o, i & 1 ? null : P.prototype); break;
			case 7: Object.defineProperty(o, "a", {enumerable: false}); break;
			case 8: o[Symbol.toStringTag] = "x"; o.after = 1; break;
			case 9: Object.assign(o, {m: 1, n: 2}); break;
			case 10: o.__proto__ = {}; break;
			case 11: for (var k in o) sum++; break;
			}
			return o;
		}
		for (var i = 0; i < 48; i++) {
			var objs = [new P(i), new K(i), Object.create(P.prototype), Object.create(null), {a: i, b: 2, c: 3, d: 4, e: 5},
				Reflect.construct(P, [i], K), Object.create(null, {a: {value: 1, writable: true, enumerable: true, configurable: true}})];
			for (var j = 0; j < objs.length; j++) {
				var o = mutate(objs[j], i + j);
				try { o.late = i; } catch (e) {}
				keep.push(o, {...o});
			}
			if (keep.length > 80) keep.splice(0, 30);
		}
		sum
	`
	for _, native := range []bool{false, true} {
		before := layoutChecks
		shapeVM(t, src, native)
		if layoutChecks == before {
			t.Fatalf("native %v: the checker never ran", native)
		}
	}
}

// TestShapeEmptyLiteralBirths: {} is a template site of no keys, born with the root of its cell's
// capacity, so the appends after it transition in a tree of that capacity on either tier.
func TestShapeEmptyLiteralBirths(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	const src = `
		function mk(i) { var o = {}; o.x = i; o.y = i; return o; }
		function copy(c) { var p = {}; for (var k in c) p[k] = c[k]; return p; }
		var a = mk(1), b = mk(2), e = {};
		var c = copy({u: 1, v: 2}), d = copy({u: 3, v: 4});
	`
	for _, native := range []bool{false, true} {
		v := shapeVM(t, src, native)
		if native {
			continue // a native NEWOBJECT is the arch tracks' birth
		}
		a, b, e := v.globalShape(t, "a"), v.globalShape(t, "b"), v.globalShape(t, "e")
		if e == 0 || v.readU32(e, value.ShapeNPropsOff) != 0 || a == 0 || a != b || v.readU32(v.readU32(a, value.ShapeParentOff), value.ShapeParentOff) == 0 {
			t.Fatalf("{} %#x, mk %#x %#x", e, a, b)
		}
		if c, d := v.globalShape(t, "c"), v.globalShape(t, "d"); c == 0 || c != d {
			t.Fatalf("for-in copies %#x %#x", c, d)
		}
		if lay := v.readU32(e, value.ShapeLayoutOff); value.ShapeLayoutCap(lay) != uint32(value.PlainCap(value.EmptyLitProps)) {
			t.Fatalf("{}'s root layout %#x", lay)
		}
	}
}

// TestShapeRootRefused: a realm whose root the metadata budget refuses installs, and its objects are
// unshaped.
func TestShapeRootRefused(t *testing.T) {
	defer SetShapesForTest(true)()
	v := New(mem.New(1<<24, 1<<18))
	v.heap.SetShapeMetaLimit(1)
	if err := v.LoadProgram(compileProgram(t, `var o = {a: 1, b: 2, c: 3, d: 4, e: 5}; var p = new Object(); p.x = 1;`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	if v.objectRoot != 0 || v.globalShape(t, "o") != 0 || v.globalShape(t, "p") != 0 {
		t.Fatalf("root %#x, shapes %#x %#x", v.objectRoot, v.globalShape(t, "o"), v.globalShape(t, "p"))
	}
}

// TestShapeCtorKernelBirths: on machine code, the construct kernel births a constructor's instances
// with the root its first construct kept (value.FuncCtorShapeOff), so they reach the shape Go's
// instances reach; after the constructor's prototype is replaced, no instance takes the old root.
func TestShapeCtorKernelBirths(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	const src = `
		function P(i) { this.a = i; this.b = i; this.c = i; }
		function run() { var o; for (var i = 0; i < 50; i++) o = new P(i); return o; }
		var p0 = new P(0), p1 = run(), p2 = run();
		var oldProto = P.prototype;
		P.prototype = {m: 1};
		var q1 = run(), q2 = run();
		var sum = p1.a + p2.b + q1.c + q2.a + q2.m;
	`
	v := shapeVM(t, src, true)
	p0, p1, p2 := v.globalShape(t, "p0"), v.globalShape(t, "p1"), v.globalShape(t, "p2")
	if p0 == 0 || p1 != p0 || p2 != p0 {
		t.Fatalf("P instances %#x %#x %#x", p0, p1, p2)
	}
	q1, q2 := v.globalShape(t, "q1"), v.globalShape(t, "q2")
	pproto, err := v.getMember(v.GlobalThis().Ref(), "P")
	if err != nil {
		t.Fatal(err)
	}
	protoV, _ := v.getMember(pproto.Ref(), "prototype")
	for _, s := range []uint32{q1, q2} {
		if s != 0 && v.readU32(s, value.ShapeProtoOff) != protoV.Ref() {
			t.Fatalf("an instance of the new prototype took shape %#x of prototype %#x", s, v.readU32(s, value.ShapeProtoOff))
		}
	}
	if q2 == 0 || q2 == p0 {
		t.Fatalf("instances after the prototype change: %#x %#x (old %#x)", q1, q2, p0)
	}
	v.collect()
	v.checkLayouts()
}
