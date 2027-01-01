package runtime

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestInactiveRealmIntrinsicsAreRooted: a realm that is not running is kept alive only by its
// realmFields snapshot (markRealm), so every intrinsic the snapshot carries must be marked from it.
// %SegmentsPrototype% and %SegmentIteratorPrototype% are reachable by no property path, and
// markRoots covers only the active realm's copies (gc.go).
//
// Ablate: drop the segmenter fields from markRealm — the probes are unreached.
func TestInactiveRealmIntrinsicsAreRooted(t *testing.T) {
	v := New(mem.New(16<<20, 1<<17))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	g, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	v.SetHostRoot(0, g)
	rf := v.realmsByGlobal[g.Ref()]
	probes := map[string]uint32{
		"%SegmentsPrototype%":        rf.segmentsProto,
		"%SegmentIteratorPrototype%": rf.segmentIterProto,
		"%Intl.Segmenter.prototype%": rf.segmenterProto,
		"%Intl.Segmenter%":           rf.segmenterCtor.Ref(),
	}
	if v.mem.StackUsed() != 0 {
		t.Fatalf("stack not empty (%d bytes)", v.mem.StackUsed())
	}
	v.markRoots()
	for name, ref := range probes {
		if ref == 0 {
			t.Fatalf("%s was never installed in the new realm", name)
		}
		if !v.mem.IsMarked(mem.Ref(ref)) {
			t.Errorf("the inactive realm's %s is unreached", name)
		}
	}
	v.mem.Sweep()
	// And the realm still segments after collections taken while it was not running.
	v.mem.SetGCStress(true)
	if _, err := v.EvalScript(hostCapChurn); err != nil {
		t.Fatal(err)
	}
	got, err := v.EvalInRealm(g.Ref(), `var s = new Intl.Segmenter("en", { granularity: "word" }).segment("ab cd");
[...s].map(function (x) { return x.segment; }).join("|") + ":" + s.containing(3).segment`)
	v.mem.SetGCStress(false)
	if err != nil {
		t.Fatal(err)
	}
	if s := v.toString(got); s != "ab| |cd:cd" {
		t.Errorf("segments in the other realm = %q, want %q", s, "ab| |cd:cd")
	}
}

// TestEveryRealmFieldIsRooted is the structural form of the test above: it walks realmFields by
// reflection, so a field added to the snapshot without a matching line in markRealm fails here
// instead of sweeping a realm's intrinsic one day. Every non-zero u32 (an object or symbol ref), every
// object-valued value.Value, and every element of an array or map of either, must be marked.
func TestEveryRealmFieldIsRooted(t *testing.T) {
	v := New(mem.New(16<<20, 1<<17))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	g, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	rf := v.realmsByGlobal[g.Ref()]
	subject, err := v.AllocString("the parked realm's last regexp subject")
	if err != nil {
		t.Fatal(err)
	}
	rf.reLast.val = subject
	src, err := v.newObject()
	if err != nil {
		t.Fatal(err)
	}
	rf.moduleSources["/m.js"] = src
	rf.moduleByPath["/m.js"] = 0
	v.markRoots()
	defer v.mem.Sweep()
	unmarked := func(ref uint32) bool {
		return ref != 0 && !v.mem.IsMarked(mem.Ref(ref)) && !v.mem.IsTenured(mem.Ref(ref))
	}
	// The identity tables mix object refs with interned keys, symbols and entry ADDRESSES; their
	// object slots are the ones tableObjRefs names (and markRealm marks).
	tables := map[string]bool{
		"mathMethodRefs": true, "predMethodRefs": true, "pushMethodRefs": true, "forOfMethodRefs": true,
		"forOfMapProbes": true, "forOfSetProbes": true, "foldMethodRefs": true, "methodGuardRefs": true, "reGuardRefs": true,
	}
	tableRefs := 0
	rf.tableObjRefs(func(table string, slot int, ref uint32) {
		tableRefs++
		if unmarked(ref) {
			t.Errorf("realmFields.%s[%d] (ref %d) is not marked for a realm that is not running", table, slot, ref)
		}
	})
	if tableRefs == 0 {
		t.Fatal("the new realm's identity tables are empty: the test is not measuring anything")
	}
	// The shared caller/arguments accessor cells are pinned TagAccessor cells, not objects, and the
	// realm's wrapper-prototype mirror a pinned TagRealmProtos cell.
	pinned := map[string]bool{"legacyCallerAcc": true, "legacyArgumentsAcc": true, "realmProtoMirrorRef": true}
	valType := reflect.TypeOf(value.Value{})
	var check func(name string, f reflect.Value)
	check = func(name string, f reflect.Value) {
		var ref uint32
		switch {
		case tables[name]:
			return
		case pinned[name]:
			if r := uint32(f.Uint()); r != 0 && !v.mem.IsPinned(mem.Ref(r)) {
				t.Errorf("realmFields.%s (ref %d) is neither pinned nor marked", name, r)
			}
			return
		case f.Type() == reflect.TypeOf(&reLastMatch{}):
			if !f.IsNil() {
				check(name+".val", f.Elem().FieldByName("val")) // the rest is Go memory
			}
			return
		case f.Type() == valType:
			if val := (value.Value{Kind: f.Field(0).Uint(), Payload: f.Field(1).Uint()}); val.IsObjectLike() || val.IsString() {
				ref = val.Ref()
			}
		case f.Kind() == reflect.Uint32:
			ref = uint32(f.Uint())
		case f.Kind() == reflect.Uint8:
			return // a number (the realm's id), no ref
		case f.Kind() == reflect.Bool:
			return // a flag (promiseResolveArmed), no ref
		case f.Kind() == reflect.Int:
			return // a module's id (moduleByPath), no ref
		case name == "hostSlot":
			return // the host's own Go state
		case f.Kind() == reflect.Array:
			for i := 0; i < f.Len(); i++ {
				check(name+"["+strconv.Itoa(i)+"]", f.Index(i))
			}
			return
		case f.Kind() == reflect.Map:
			for it := f.MapRange(); it.Next(); {
				check(name+"["+it.Key().String()+"]", it.Value())
			}
			return
		default:
			t.Fatalf("realmFields.%s has kind %s: teach this test (and markRealm) about it", name, f.Kind())
		}
		if unmarked(ref) {
			t.Errorf("realmFields.%s (ref %d) is not marked for a realm that is not running", name, ref)
		}
	}
	rv := reflect.ValueOf(rf).Elem()
	for i := 0; i < rv.NumField(); i++ {
		check(rv.Type().Field(i).Name, rv.Field(i))
	}
}

// TestVMHeldIntrinsicsAreRooted: intrinsics held in realm fields (Iterator.prototype.constructor, an
// Arguments object's @@iterator, Iterator.from's wrapper prototype, the Temporal constructors and
// prototypes, Object's subclass check) must survive a collection in a second realm, whose builtins
// are young. The probes are the new realm's, parked in its snapshot while the main realm runs.
//
// Ablate: drop them from markRealm — every probe is unreached.
func TestVMHeldIntrinsicsAreRooted(t *testing.T) {
	v := New(mem.New(16<<20, 1<<17))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	g, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	// The new realm drops every global path to them.
	if _, err := v.EvalInRealm(g.Ref(), `delete globalThis.Iterator; delete globalThis.Temporal; delete globalThis.Object;`); err != nil {
		t.Fatal(err)
	}
	rf := v.realmsByGlobal[g.Ref()]
	probes := map[string]uint32{
		"iteratorCtor":          rf.iteratorCtor,
		"objectCtor":            rf.objectCtor,
		"wrapForValidIterProto": rf.wrapForValidIterProto,
		"arrayValuesFn":         rf.arrayValuesFn.Ref(),
	}
	for i, r := range rf.temporalCtors {
		probes["temporalCtors["+strconv.Itoa(i)+"]"] = r
	}
	for i, r := range rf.temporalProtos {
		probes["temporalProtos["+strconv.Itoa(i)+"]"] = r
	}
	v.markRoots()
	defer v.mem.Sweep()
	for name, ref := range probes {
		if ref == 0 || v.mem.IsTenured(mem.Ref(ref)) {
			t.Fatalf("%s = %d is not a young cell: the test is not measuring anything", name, ref)
		}
		if !v.mem.IsMarked(mem.Ref(ref)) {
			t.Errorf("vm.%s is unreached", name)
		}
	}
}
