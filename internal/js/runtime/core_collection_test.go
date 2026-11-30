//go:build amd64 || arm64

package runtime

import (
	"slices"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func collEval(t *testing.T, vm *VM, src string) string {
	t.Helper()
	v, err := vm.EvalScript(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return vm.toString(v)
}

// TestCoreCollectionBarrier: a table tenured with the builtins and stored into afterwards holds young
// keys and values only the remembered set keeps: the kernel asks for the barrier on its first store,
// and a collection at every allocation keeps what the table holds.
func TestCoreCollectionBarrier(t *testing.T) {
	m := mem.New(1<<24, 1<<18)
	vm := loadVM(t, m, "0")
	cases := []struct {
		name, holder string
		tag          uint8
		stride       uint32
	}{{"m", "Map", value.TagMapTable, mapStride}, {"s", "Set", value.TagSetTable, setStride}, {"w", "WeakMap", value.TagWeakMapTable, mapStride}}
	var objs [3]value.Value
	var tables [3]uint32
	for i, c := range cases {
		o, err := vm.newObject()
		if err != nil {
			t.Fatal(err)
		}
		if tables[i], err = vm.newHashTable(c.tag, htInitCap, htInitCap, c.stride); err != nil {
			t.Fatal(err)
		}
		vm.setObjInternal(o.Ref(), tables[i])
		vm.PushHostLocal(o)
		objs[i] = o
	}
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		if !m.IsTenured(mem.Ref(tables[i])) || !m.IsTenured(mem.Ref(objs[i].Ref())) {
			t.Fatal("a collection was not tenured with the builtins")
		}
		proto, err := vm.globalProtoRef(c.holder + ".prototype")
		if err != nil {
			t.Fatal(err)
		}
		vm.writeU32(objs[i].Ref(), value.ObjProtoOff, proto)
		if err := vm.DefineGlobal(c.name, objs[i]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := vm.EvalScript("var k = {}"); err != nil {
		t.Fatal(err)
	}
	if got := collEval(t, vm, "try { m.set('a', {x: 1}) === m } catch (e) { String(e) }"); got != "true" {
		t.Fatal(got)
	}
	collEval(t, vm, "s.add({y: 2}); w.set(k, {z: 3}); m.set('a', {x: 4})")
	for _, tbl := range tables {
		if !slices.Contains(m.Remembered(), mem.Ref(tbl)) {
			t.Errorf("table %d is not in the remembered set", tbl)
		}
	}
	m.SetGCStress(true)
	vm.collect()
	m.SetGCStress(false)
	if got := collEval(t, vm, "[m.get('a').x, [...s][0].y, w.get(k).z].join()"); got != "4,2,3" {
		t.Fatalf("after the collection: %s", got)
	}
}

// TestCoreCollectionGrow: a store into a full table grows it in Go and the kernel runs again; a walk
// over the table moves with the entries the grow packs.
func TestCoreCollectionGrow(t *testing.T) {
	vm := New(mem.New(1<<24, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got := collEval(t, vm, `var m = new Map([[1, 1], [2, 2], [3, 3], [4, 4]]);
		m.delete(1); m.delete(2);
		var it = m.entries(), seen = [it.next().value[0]];
		m.set(5, 5);
		for (var e = it.next(); !e.done; e = it.next()) seen.push(e.value[0]);
		seen.join() + '|' + [...m.keys()].join() + '|' + m.size`)
	if got != "3,4,5|3,4,5|3" {
		t.Fatal(got)
	}
	got = collEval(t, vm, `var big = new Map(), n = 0;
		for (var i = 0; i < 1000; i++) { big.set('k' + i, i); if (i % 3 == 0) big.delete('k' + (i - 1)); }
		for (var i = 0; i < 1000; i++) if (big.get('k' + i) === i) n++;
		n + ',' + big.size`)
	if got != "667,667" {
		t.Fatal(got)
	}
}

// TestCoreCollectionRopeKeys: a rope stored as a key by Go, flattened when it was hashed, is found by
// its content, and a rope key finds its flat twin.
func TestCoreCollectionRopeKeys(t *testing.T) {
	vm := New(mem.New(1<<24, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.EvalScript("var a = 'x'.repeat(30), b = 'y'.repeat(30), rope = a + b, s = new Set(), m = new Map()"); err != nil {
		t.Fatal(err)
	}
	global := func(name string) value.Value {
		v, err := vm.getMember(vm.globalObj, name)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	rope, s, m := global("rope"), global("s"), global("m")
	if !rope.IsString() || vm.mem.Cell(mem.Ref(rope.Ref())).Tag != value.TagConsString || vm.readU32(rope.Ref(), value.ConsRightOff) == value.ConsFlattened {
		t.Fatal("the key is not a rope")
	}
	if err := vm.htInsert(s.Ref(), rope, value.Undefined); err != nil { // hashing the key flattens it
		t.Fatal(err)
	}
	if err := vm.htInsert(m.Ref(), rope, value.Number(7)); err != nil {
		t.Fatal(err)
	}
	if vm.readU32(rope.Ref(), value.ConsRightOff) != value.ConsFlattened {
		t.Fatal("the stored key is not flattened")
	}
	got := collEval(t, vm, `[s.has('x'.repeat(30) + 'y'.repeat(30)), s.has(a + b), s.has(a), m.get(a + b), m.get('x'.repeat(30) + 'y'.repeat(30)), s.delete(a + b), s.size].join()`)
	if got != "true,true,false,7,7,true,0" {
		t.Fatal(got)
	}
}

// TestCoreCollectionBigIntKeys: BigInts are keys by value and by sign, found in tables Go built.
func TestCoreCollectionBigIntKeys(t *testing.T) {
	vm := New(mem.New(1<<24, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got := collEval(t, vm, `var m = new Map([[-5n, 'neg'], [5n, 'pos'], [0n, 'zero'], [2n ** 70n, 'big'], [-(2n ** 70n), 'nbig']]), s = new Set([-5n, 2n ** 70n]);
		[m.get(-5n), m.get(5n), m.get(0n), m.get(2n ** 70n), m.get(-(2n ** 70n)), m.get(6n), m.get(5), s.has(-5n), s.has(5n), s.has(2n ** 70n), s.has(2n ** 70n + 1n)].join()`)
	if got != "neg,pos,zero,big,nbig,,,true,false,true,false" {
		t.Fatal(got)
	}
}
