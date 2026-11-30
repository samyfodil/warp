package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// scanOwnEntry is heap.OwnEntry's scan, the reference a shape's lookup must agree with.
func (vm *VM) scanOwnEntry(obj, key, skip uint32) (uint32, int, bool) {
	for i := uint32(0); i < vm.readU32(obj, value.ObjCountOff); i++ {
		cell, off := vm.heap.EntryAt(obj, i)
		f := vm.readU32(cell, off+value.PropFlagsOff)
		if vm.readU32(cell, off+value.PropNameOff) == key && f&(value.PropDeleted|skip) == 0 {
			return cell, off, true
		}
	}
	return 0, 0, false
}

func (vm *VM) keyForTest(t *testing.T, name string) uint32 {
	t.Helper()
	k, err := vm.internPropKey(name)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func (vm *VM) memberForTest(t *testing.T, objRef uint32, name string) value.Value {
	t.Helper()
	v, err := vm.getMember(objRef, name)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// shapeRun is shapeVM returning the program's completion value; metaLimit, when not 0, is the VM's
// shape metadata budget from the program's start (the realm's root is made before), and metaStart
// what the metadata held then.
func shapeRun(t *testing.T, src string, native bool, metaLimit uint32) (v *VM, res value.Value, metaStart uint32) {
	t.Helper()
	v = New(mem.New(1<<24, 1<<18), boolOpt(native)...)
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	v.heap.SetShapeMetaLimit(metaLimit)
	metaStart = v.heap.ShapeMetaUsed()
	v.mem.SetGCStress(true)
	res, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	v.mem.SetGCStress(false)
	v.checkLayouts()
	return v, res, metaStart
}

// scanLookups runs the own lookups of obj, of shape s, that come before its shape builds a lookup.
func (vm *VM) scanLookups(obj, s, key uint32) {
	for i := 0; i < heap.ShapeLookupBuildAfter && vm.readU32(s, value.ShapeLookupOff) == 0; i++ {
		vm.heap.OwnEntry(obj, key, value.PropPrivate)
	}
}

// TestShapeLookupAnswersOwnLookups: an object of a shape with heap.ShapeLookupMin entries or more
// is answered by its shape's lookup, found and absent alike, with exactly the entry the scan finds,
// past the direct entries too; a smaller one keeps the scan and builds nothing.
func TestShapeLookupAnswersOwnLookups(t *testing.T) {
	defer SetShapesForTest(true)()
	defer SetLayoutCheckForTest(true)()
	const src = `
		var keys = ["a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"];
		var objs = [];
		for (var n = 1; n <= keys.length; n++) {
			for (var r = 0; r < 3; r++) {
				var o = new Object();
				for (var i = 0; i < n; i++) o[keys[i]] = i * 10 + r;
				objs.push(o);
			}
		}
		var sym = Symbol("s"), s6 = new Object();
		s6.a = 1; s6[sym] = 2; s6.b = 3; s6.c = 4; s6.d = 5; s6[Symbol.iterator] = 6; s6.e = 7;
		objs.push(s6);
		var sum = 0;
		for (var j = 0; j < objs.length; j++) for (var key in objs[j]) sum += objs[j][key];
		sum`
	for _, native := range []bool{false, true} {
		v := shapeVM(t, src, native)
		arr := v.memberForTest(t, v.GlobalThis().Ref(), "objs")
		probe := []uint32{v.keyForTest(t, "zz"), v.keyForTest(t, "toString"), v.lengthKeyRef()}
		for _, k := range "abcdefghijkl" {
			probe = append(probe, v.keyForTest(t, string(k)))
		}
		n := uint32(v.memberForTest(t, arr.Ref(), "length").Number())
		built := 0
		for i := uint32(0); i < n; i++ {
			o := v.memberForTest(t, arr.Ref(), fmt.Sprint(i)).Ref()
			s := v.heap.Shape(o)
			if s == 0 {
				t.Fatalf("native %v: object %d is unshaped", native, i)
			}
			keys := append([]uint32(nil), probe...)
			for j := uint32(0); j < v.readU32(o, value.ObjCountOff); j++ {
				cell, off := v.heap.EntryAt(o, j)
				keys = append(keys, v.readU32(cell, off+value.PropNameOff))
			}
			for _, k := range keys {
				wc, wo, wf := v.scanOwnEntry(o, k, value.PropPrivate)
				gc, gof, _, gf := v.heap.OwnEntry(o, k, value.PropPrivate)
				if gc != wc || gof != wo || gf != wf {
					t.Fatalf("native %v: object %d key %#x: OwnEntry %#x+%d %v, scan %#x+%d %v", native, i, k, gc, gof, gf, wc, wo, wf)
				}
			}
			capn, _, _ := v.heap.ShapeLookupOf(s)
			count := v.readU32(o, value.ObjCountOff)
			if (capn != 0) != (count >= heap.ShapeLookupMin && count < heap.PropHashThreshold) {
				t.Fatalf("native %v: object %d of %d entries: lookup of %d ways", native, i, count, capn)
			}
			if capn != 0 {
				built++
			}
		}
		if built == 0 {
			t.Fatalf("native %v: no lookup was built", native)
		}
		v.checkLayouts()
	}
}

// TestShapeLookupCheckerCatches: S6 names a lookup that lost an entry, points one at the wrong
// entry, or says it holds another count.
func TestShapeLookupCheckerCatches(t *testing.T) {
	defer SetShapesForTest(true)()
	v := shapeVM(t, `var o = new Object(); o.a = 1; o.b = 2; o.c = 3; o.d = 4; o.e = 5; o.f = 6; o.g = 7; o.a`, false)
	o, err := v.getMember(v.GlobalThis().Ref(), "o")
	if err != nil {
		t.Fatal(err)
	}
	obj := o.Ref()
	s := v.heap.Shape(obj)
	v.scanLookups(obj, s, v.keyForTest(t, "c"))
	if _, _, _, found, known := v.heap.ShapeOwnEntry(obj, s, v.keyForTest(t, "c"), value.PropPrivate); !found || !known {
		t.Fatalf("lookup of c: found %v known %v", found, known)
	}
	tab := v.readU32(s, value.ShapeLookupOff)
	if tab == 0 {
		t.Fatal("no lookup")
	}
	capn := v.readU32(tab, 0)
	var used uint32
	for i := uint32(0); i < capn; i++ {
		if v.readU32(tab, 8+int(i)*8) != 0 {
			used = 8 + i*8
			break
		}
	}
	loc, key := v.readU32(tab, int(used)+4), v.readU32(tab, int(used))
	other := loc + value.PropEntrySize // the next entry's offset, or the one before for the last
	if (loc&^(1<<31)-value.ObjEntriesOff)/value.PropEntrySize == 6 {
		other = loc - value.PropEntrySize
	}
	for _, c := range []struct {
		name        string
		break_, fix func()
	}{
		{"count", func() { v.writeU32(tab, 4, 3) }, func() { v.writeU32(tab, 4, 7) }},
		{"index", func() { v.writeU32(tab, int(used)+4, other) }, func() { v.writeU32(tab, int(used)+4, loc) }},
		{"lost", func() { v.writeU32(tab, int(used), 0) }, func() { v.writeU32(tab, int(used), key) }},
	} {
		c.break_()
		func() {
			defer func() {
				f, ok := recover().(layoutFault)
				if !ok || f.Clause != "S6" {
					t.Errorf("%s: got %v", c.name, f)
				}
			}()
			v.checkLayouts()
		}()
		c.fix()
	}
	v.checkLayouts()
}

// TestShapeLookupArenaRefuses: a shape whose lookup the arena cannot hold answers nothing, and the
// lookup scans: the same answers, no lookup linked, and one is built once the arena has room again.
func TestShapeLookupArenaRefuses(t *testing.T) {
	defer SetShapesForTest(true)()
	v := New(mem.New(1<<24, 1<<18))
	if err := v.LoadProgram(compileProgram(t, `var o = new Object(); o.a = 1; o.b = 2; o.c = 3; o.d = 4; o.e = 5; o.f = 6; o.g = 7; 0`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	o, err := v.getMember(v.GlobalThis().Ref(), "o")
	if err != nil {
		t.Fatal(err)
	}
	obj, s := o.Ref(), v.heap.Shape(o.Ref())
	keyG, keyZ := v.keyForTest(t, "g"), v.keyForTest(t, "zz")
	room, err := v.mem.Alloc(value.TagString, 1024)
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := v.mem.Alloc(value.TagString, 64); err != nil {
			break
		}
	}
	for {
		if _, err := v.mem.Alloc(value.TagString, 0); err != nil {
			break
		}
	}
	v.scanLookups(obj, s, keyG)
	if _, _, _, _, known := v.heap.ShapeOwnEntry(obj, s, keyG, value.PropPrivate); known {
		t.Fatal("a full arena built a lookup")
	}
	wc, wo, _ := v.scanOwnEntry(obj, keyG, value.PropPrivate)
	if c, off, _, found := v.heap.OwnEntry(obj, keyG, value.PropPrivate); !found || c != wc || off != wo {
		t.Fatalf("g under a full arena: %#x+%d %v", c, off, found)
	}
	if _, _, _, found := v.heap.OwnEntry(obj, keyZ, value.PropPrivate); found {
		t.Fatal("zz found under a full arena")
	}
	if v.readU32(s, value.ShapeLookupOff) != 0 {
		t.Fatal("a refused lookup is linked")
	}
	v.mem.Free(room)
	v.scanLookups(obj, s, keyG)
	if _, _, _, found := v.heap.OwnEntry(obj, keyG, value.PropPrivate); !found || v.readU32(s, value.ShapeLookupOff) == 0 {
		t.Fatalf("g with room: found %v, lookup %#x", found, v.readU32(s, value.ShapeLookupOff))
	}
}

// shapeDiffSrc exercises every layout change a shaped object can meet, reading through the Go
// lookups (in, hasOwnProperty, keys, JSON, spread, assign, for-in) before and after each.
const shapeDiffSrc = `
	var out = [];
	function mk(n, base) { var o = new Object(); for (var i = 0; i < n; i++) o["p" + i] = base + i; return o; }
	function dump(tag, o) {
		var ks = []; for (var k in o) ks.push(k + "=" + String(o[k]));
		var own = ["p0", "p3", "p6", "p9", "zz", "toString"].map(function (k) { return (k in o) + "/" + Object.prototype.hasOwnProperty.call(o, k); });
		out.push(tag + ":" + ks.join(",") + "|" + own.join(",") + "|" + Object.keys(o).length + "|" + JSON.stringify(o));
	}
	for (var round = 0; round < 3; round++) {
		var a = mk(7, round), b = mk(7, 100 + round), c = mk(10, round);
		dump("born", a); dump("big", c);
		delete a.p3; dump("delmid", a); a.p3 = "back"; dump("reins", a);
		delete b.p6; dump("dellast", b); b.p6 = "again"; dump("readd", b);
		Object.defineProperty(c, "p4", {get: function () { return "got" + round; }, enumerable: true, configurable: true});
		dump("accessor", c);
		var f = mk(8, 7); Object.freeze(f); try { "use strict"; f.p1 = 9; } catch (e) { out.push("frozen-throw"); } dump("frozen", f);
		var s = mk(8, 3); Object.seal(s); s.p2 = "w"; delete s.p2; dump("sealed", s);
		var sym = Symbol("k"), y = mk(6, 1); y[sym] = "sym"; y.p6 = 6; out.push(String(y[sym]) + (sym in y)); dump("sym", y);
		var proto = {p0: "proto0", inherited: "i"}, r = mk(6, 5); Object.setPrototypeOf(r, proto); out.push(r.inherited + r.p0); dump("reparent", r);
		var m = mk(6, 0); m.go = function () { return "one"; }; out.push(m.go()); m.go = function () { return "two"; }; out.push(m.go()); dump("method", m);
		class Base { constructor(o) { return o; } }
		class Stamp extends Base { #tag = "t" + round; static tag(o) { return #tag in o ? o.#tag : "none"; } }
		var pv = mk(7, 2); new Stamp(pv); out.push(Stamp.tag(pv) + Stamp.tag(mk(7, 0))); dump("private", pv);
		var sp = {...a}, as = Object.assign(new Object(), c); dump("spread", sp); dump("assign", as);
		var js = JSON.parse(JSON.stringify(mk(9, round))); dump("json", js);
		var lit = {p0: 1, p1: 2, p2: 3, p3: 4, p4: 5, p5: 6, p6: 7}; dump("lit", lit);
	}
	out.join("\n")`

// TestShapeLookupDifferential: the same program prints the same with shapes off and on, on the
// bytecode tier and native code, with a collection at every allocation exit and the layout checker.
func TestShapeLookupDifferential(t *testing.T) {
	defer SetLayoutCheckForTest(true)()
	var want string
	for _, shapes := range []bool{false, true} {
		for _, native := range []bool{false, true} {
			restore := SetShapesForTest(shapes)
			v, res, _ := shapeRun(t, shapeDiffSrc, native, 0)
			restore()
			got := v.toString(res)
			if want == "" {
				want = got
				continue
			}
			if got != want {
				t.Fatalf("shapes %v native %v differs:\n%s\nwant:\n%s", shapes, native, firstDiff(got, want), want)
			}
		}
	}
}

func firstDiff(a, b string) string {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			lo := max(0, i-80)
			return fmt.Sprintf("at %d: %q vs %q", i, a[lo:min(len(a), i+80)], b[lo:min(len(b), i+80)])
		}
	}
	return fmt.Sprintf("lengths %d vs %d", len(a), len(b))
}

// TestShapeLookupSharedKey: an internal slot and an ordinary property under one key on a shaped
// object; a lookup that steps over private entries finds the ordinary one, one that does not finds
// the slot, the first by entry order, as the scan does.
func TestShapeLookupSharedKey(t *testing.T) {
	defer SetShapesForTest(true)()
	v := shapeVM(t, `var o = new Object(); o.a = 1; o.b = 2; o.c = 3; o.d = 4; o.e = 5; 0`, false)
	obj := v.memberForTest(t, v.GlobalThis().Ref(), "o").Ref()
	k := v.keyForTest(t, "\x00slot")
	if err := v.heap.AppendProp(obj, k, value.Number(1), value.PropPrivate); err != nil {
		t.Fatal(err)
	}
	if err := v.heap.AppendProp(obj, k, value.Number(2), value.PropWritable|value.PropEnumerable|value.PropConfigurable); err != nil {
		t.Fatal(err)
	}
	s := v.heap.Shape(obj)
	if s == 0 {
		t.Fatal("o is unshaped")
	}
	v.scanLookups(obj, s, k)
	for _, skip := range []uint32{0, value.PropPrivate} {
		wc, wo, wf := v.scanOwnEntry(obj, k, skip)
		c, off, _, found, known := v.heap.ShapeOwnEntry(obj, s, k, skip)
		if !known || found != wf || c != wc || off != wo {
			t.Fatalf("skip %#x: lookup %#x+%d %v (known %v), scan %#x+%d %v", skip, c, off, found, known, wc, wo, wf)
		}
	}
	v.checkLayouts()
}

// TestShapeMetaBudgetSweep: with the shape metadata budget spent at every stage in turn (transitions,
// transition tables, lookups), objects stay unshaped or demote and lookups scan: the
// program prints what it prints with shapes off, the layout checker holds, and the budget is kept.
func TestShapeMetaBudgetSweep(t *testing.T) {
	defer SetLayoutCheckForTest(true)()
	restore := SetShapesForTest(false)
	v, res, _ := shapeRun(t, shapeDiffSrc, false, 0)
	restore()
	want := v.toString(res)
	defer SetShapesForTest(true)()
	for i, limit := range []uint32{1, 100, 300, 700, 1500, 3000, 6000, 12000, 25000, 50000} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			v, res, start := shapeRun(t, shapeDiffSrc, i%2 == 1, limit)
			if got := v.toString(res); got != want {
				t.Fatalf("budget %d: %s", limit, firstDiff(got, want))
			}
			if used := v.heap.ShapeMetaUsed(); used > max(limit, start) {
				t.Fatalf("budget %d: %d bytes used, %d at the start", limit, used, start)
			}
		})
	}
}

// TestShapesOffMakesNoMetadata: with shapes off a VM makes no shape metadata, which OwnEntry's
// shaped path is gated on, so default mode never reads a shape word.
func TestShapesOffMakesNoMetadata(t *testing.T) {
	defer SetShapesForTest(false)()
	for _, native := range []bool{false, true} {
		v, _, _ := shapeRun(t, shapeDiffSrc, native, 0)
		if used := v.heap.ShapeMetaUsed(); used != 0 {
			t.Fatalf("native %v: %d bytes of shape metadata with shapes off", native, used)
		}
	}
}
