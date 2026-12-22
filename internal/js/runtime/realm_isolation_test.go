package runtime

import (
	"reflect"
	"sort"
	"testing"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// realmSharedVMFields are the VM fields CreateRealm may change because they are NOT a realm's: state
// every realm shares by design, or scratch no realm owns. Every other field must come out of
// CreateRealm exactly as it went in — the caller's realm is still the running one, and any
// intrinsic the new realm's InstallBuiltins leaves behind in a VM field is the CALLER now using the
// NEW realm's object. A field that holds a per-realm intrinsic belongs in realmFields (realm.go),
// saved, loaded and marked with the rest.
//
// Adding a field here is a claim that it is shared across realms. Say why.
var realmSharedVMFields = map[string]string{
	"hostFuncs":        "the host-function table: every realm's builtins append their entries to it",
	"hostTraits":       "hostFuncs' per-entry traits, appended with it",
	"hostOwner":        "hostFuncs' per-entry function cells, appended with it",
	"hostFnObj":        "hostFuncs' per-entry function objects, appended with it",
	"hostBody":         "hostFuncs' per-entry embedder bodies (SetHostBody), appended with it",
	"hostCallback":     "hostFuncs' per-entry marks of the embedder's callbacks (DefineCallback), appended with it",
	"hostFast":         "hostFuncs' per-entry fast variants, appended with it",
	"hostYoung":        "the hostFuncs entries the collector checks, appended with it",
	"hostOld":          "the hostFuncs entries a collection kept, which a full one checks again",
	"hostFree":         "the hostFuncs entries the collector freed, reused by every realm's builtins",
	"hostStackNames":   "hostFuncs' per-entry stack-trace names: every realm's builtins add theirs, a freed entry drops its own",
	"promiseWatches":   "every realm's promise protector: CreateRealm's installPromise appends its own",
	"reWatches":        "every realm's regexp protector: CreateRealm's installRegExpGuardTable appends its own",
	"speciesWatches":   "every realm's Uint8Array species protector: CreateRealm's installNativeBuiltins appends its own",
	"realmsByGlobal":   "the registry of realms CreateRealm builds",
	"realmRecs":        "the same realms by number, for the call kernel's realm switch",
	"realmTab":         "the realm table the call kernel switches realms with, made with the first realm CreateRealm builds",
	"realmByFuncProto": "GetFunctionRealm's index over every realm's function prototypes",
	"reExecHosts":      "the host ids of EVERY realm's %RegExp.prototype.exec%",
	"objToStringHosts": "the host ids of EVERY realm's %Object.prototype.toString%",
	"errToStringHosts": "the host ids of EVERY realm's %Error.prototype.toString%",
	"lazyGetters":      "the host ids of EVERY realm's lazy data getter and setter targets",
	"legacyAccs":       "EVERY realm's legacy caller and arguments cells: a function of any realm reads as V8's",
	"privateSyms":      "the embedder's private symbols, keys in every realm",
	"privateSymLo":     "the embedder's private symbols, keys in every realm",
	"privateSymHi":     "the embedder's private symbols, keys in every realm",
	"forOfAnchors":     "every realm's for-of latch anchors: a latch must see writes to any realm's protos",
	"entryWatchBits":   "the filter over every realm's watched entry addresses (for-of, promise and species probes)",
	"forOfEpoch":       "the for-of epoch: one counter per VM, never reset, so a value cannot repeat across realms",
	"chainEpoch":       "the chain epoch: one counter per VM, never reset, which every realm's chain arms hold under",
	"chainCache":       "readMember's chain cache: keyed by object refs, which name one object whatever realm runs",
	"realms":           "the last realm number CreateRealm gave: one counter per VM, so a number names one realm",
	"tracer":           "the shared tracer: a pointer at heap and a hook, scratch otherwise",
	"shapeBirths":      "the first realm's Object.prototype, set once, and shapeRootFor's cache, keyed by the prototype it was filled for (scratch)",
	"heap":             "the shared arena code's view: the property-name intern table every realm uses, and appendSlot's append-tail memo (scratch)",
}

// snapshotVMFields copies every field of v (maps and slices by content, so a later in-place
// mutation cannot make the copy agree with itself), skipping the shared ones.
func snapshotVMFields(v *VM) map[string]any {
	rv := reflect.ValueOf(v).Elem()
	out := map[string]any{}
	for i := 0; i < rv.NumField(); i++ {
		name := rv.Type().Field(i).Name
		if _, shared := realmSharedVMFields[name]; shared {
			continue
		}
		f := rv.Field(i)
		live := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
		cp := reflect.New(f.Type()).Elem()
		switch f.Kind() {
		case reflect.Map:
			if !live.IsNil() {
				cp.Set(reflect.MakeMapWithSize(f.Type(), live.Len()))
				for it := live.MapRange(); it.Next(); {
					cp.SetMapIndex(it.Key(), it.Value())
				}
			}
		case reflect.Slice:
			if !live.IsNil() {
				cp.Set(reflect.MakeSlice(f.Type(), live.Len(), live.Len()))
				reflect.Copy(cp, live)
			}
		default:
			cp.Set(live)
		}
		out[name] = cp.Interface()
	}
	return out
}

// TestCreateRealmLeavesTheCallerRealmIntact is the census for realm isolation: it compares EVERY VM
// field before and after CreateRealm (by reflection, so a new field is covered automatically), and
// every field not declared shared above must be unchanged.
//
// Ablate: drop any field from saveRealm/loadRealm; it is reported here by name.
func TestCreateRealmLeavesTheCallerRealmIntact(t *testing.T) {
	p := compileProgram(t, `function f(a) { return a; } f(1)`)
	v := New(mem.New(16<<20, 1<<17))
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.EvalScript(`(function sloppy() {})`); err != nil {
		t.Fatal(err)
	}
	before := snapshotVMFields(v)
	g, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	after := snapshotVMFields(v)
	var changed []string
	for name, b := range before {
		if !reflect.DeepEqual(b, after[name]) {
			changed = append(changed, name)
		}
	}
	sort.Strings(changed)
	for _, name := range changed {
		t.Errorf("CreateRealm changed vm.%s: the caller's realm now sees the new realm's value (move it into realmFields, or declare it shared in realmSharedVMFields with a reason)", name)
	}

	// And a round trip through the new realm restores the caller's snapshot exactly.
	saved := v.saveRealm()
	if _, err := v.EvalInRealm(g.Ref(), `var probe = [1, 2].map(function (x) { return x; }); probe.length`); err != nil {
		t.Fatal(err)
	}
	back := v.saveRealm()
	rs, rb := reflect.ValueOf(&saved).Elem(), reflect.ValueOf(&back).Elem()
	for i := 0; i < rs.NumField(); i++ {
		a := reflect.NewAt(rs.Field(i).Type(), unsafe.Pointer(rs.Field(i).UnsafeAddr())).Elem().Interface()
		b := reflect.NewAt(rb.Field(i).Type(), unsafe.Pointer(rb.Field(i).UnsafeAddr())).Elem().Interface()
		if !reflect.DeepEqual(a, b) {
			t.Errorf("realmFields.%s differs after a round trip through the other realm", rs.Type().Field(i).Name)
		}
	}
}

// TestCallerRealmIntrinsicsAfterCreateRealm: identities the main realm answers about its own
// intrinsics (%Iterator%, %Array.prototype.values%, %WrapForValidIteratorPrototype%, %Object%,
// Temporal constructors/prototypes) must hold once a second realm is built, and each realm's sloppy
// functions own a caller that reads as V8's data property, over that realm's accessor cell.
func TestCallerRealmIntrinsicsAfterCreateRealm(t *testing.T) {
	cases := []struct{ name, src string }{
		{"Iterator.prototype.constructor", `Iterator.prototype.constructor === Iterator`},
		{"Arguments @@iterator", `(function () { return arguments[Symbol.iterator] === Array.prototype.values; })()`},
		{"Iterator.from wrapper", `Object.getPrototypeOf(Object.getPrototypeOf(Iterator.from({ next: function () { return { done: true }; } }))) === Iterator.prototype`},
		{"new Object(primitive)", `new Object(5) instanceof Number`},
		{"Temporal.Duration.from", `Object.getPrototypeOf(Temporal.Duration.from("PT1S")) === Temporal.Duration.prototype`},
		{"Temporal.PlainDate.from", `Temporal.PlainDate.from("2020-01-02") instanceof Temporal.PlainDate`},
		{"sloppy caller data property", `JSON.stringify(Object.getOwnPropertyDescriptor(function () {}, "caller")) === '{"value":null,"writable":false,"enumerable":false,"configurable":false}'`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, other := newRealmVM(t)
			if got := evalHere(t, v, c.src); got != value.True {
				t.Errorf("main realm: %s = %v, want true", c.src, got)
			}
			// The new realm answers the same about ITS intrinsics.
			if got := evalThere(t, v, other.Ref(), c.src); got != value.True {
				t.Errorf("new realm: %s = %v, want true", c.src, got)
			}
		})
	}
}
