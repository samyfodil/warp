//go:build arm64 || amd64

package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// hostPanicPaths are calls of boom, whose Go panics, each made through a builtin that lifts its own
// hold on collection for the call and pops what it pushed only when the call returns
// (forwardCall, Reflect.construct, a generator's step, a JSON.stringify replacer, an async
// generator's step), the last from a try whose handler only the try's end pops.
var hostPanicPaths = []struct{ name, src, top string }{
	{"direct", `boom()`, ""},
	{"call", `boom.call(null)`, ""},
	{"apply", `boom.apply(null, [1])`, ""},
	{"reflect", `Reflect.apply(boom, null, [])`, ""},
	{"construct", `Reflect.construct(class { constructor() { boom(); } }, [])`, ""},
	{"generator", `(function* () { boom(); })().next()`, ""},
	{"json", `JSON.stringify({ a: 1 }, (k, v) => k ? boom() : v)`, ""},
	{"asyncgen", `(async function* () { boom(); })().next()`, ""},
	{"try", `(() => { try { return boom.call(null); } catch (e) { return 1; } finally { junk = 1; } })()`, ""},
	{"gentry", `(function* () { try { boom.call(null); } finally { junk = 1; } })().next()`, ""},
	{"module", `other()`, ""},
	{"async", `(async function () { try { boom.call(null); } finally { junk = 1; } })()`, ""},
	{"oldgen", `old.next()`, ""},
	{"warmgen", `warm.next()`, hostPanicWarm},
	{"fast", `fastOuter(() => JSON.stringify({ a: 1 }, (k, v) => k ? boom() : v))`, ""},
	{"top", `0`, `outer(() => JSON.stringify({ a: 1 }, (k, v) => k ? boom() : v));`},
	{"fasttop", `0`, `fastOuter(() => JSON.stringify({ a: 1 }, (k, v) => k ? boom() : v));`},
	{"grown", "(() => { " + strings.Repeat("try { ", 9) + "boom.call(null); " + strings.Repeat("} finally { junk = 1; } ", 9) + "})()", ""},
}

// hostPanicOld is old, a generator whose frame the churn after its first step makes old, and whose
// second step stores young objects in the frame before it calls boom.
const hostPanicOld = `var old = (function* () { let a = null; yield; for (let i = 0; i < 2000; i++) a = { i, a }; boom(); })();
old.next();
for (let r = 0; r < 64; r++) { let a = []; for (let k = 0; k < 10000; k++) a.push({ x: 'junk' + k }); }
`

// hostPanicWarm is warm, a generator parked at a yield whose next step machine code resumes, and
// which stores young objects in its frame before it calls boom.
const hostPanicWarm = `var warm = (function* () { let a = null; yield; for (let i = 0; i < 2000; i++) a = { i, a }; boom(); })(); warm.next();`

// TestHostPanicCompletesResumedGenerator: a panic that unwound a generator's resume completes the
// generator, as a throw out of it does.
func TestHostPanicCompletesResumedGenerator(t *testing.T) {
	const work = `JSON.stringify(warm.next()) === '{"done":true}' ? 'ok' : 'not completed'`
	for _, src := range []string{`warm.next()`, `fastOuter(() => warm.next())`} {
		for _, native := range []bool{false, true} {
			if _, panicked, _, _ := runHostPanic(t, native, hostPanicWarm, src, work); !panicked {
				t.Errorf("native=%v %s: no panic reached outer", native, src)
			}
		}
	}
}

// hostPanicWork churns past the arena from top-level code, which collects only at its usual points,
// then sorts objects whose array the comparator empties, so the sort's Go alone holds them while the
// comparator allocates: a collection there frees them, and the sweep poisons what it frees.
const hostPanicWork = `
for (let r = 0; r < 64; r++) { let a = []; for (let k = 0; k < 10000; k++) a.push({ x: 'junk' + k }); }
junk = [];
function work() {
	const arr = [];
	for (let i = 0; i < 200; i++) arr.push({ v: i, tag: 'item' });
	let first = true;
	arr.sort((a, b) => {
		if (first) { first = false; arr.length = 0; }
		for (let j = 0; j < 10; j++) junk.push({ j, s: 'x' + j, a: [j, j + 1] });
		if (junk.length > 20000) junk = [];
		return a.v - b.v;
	});
	for (let i = 0; i < 200; i++) {
		const o = arr[i];
		if (!o || o.v !== i || o.tag !== 'item') return 'arr[' + i + '] is ' + JSON.stringify(o);
	}
	return '';
}
var bad = '';
for (let i = 0; i < 20 && !bad; i++) bad = work();
bad || 'ok'`

// TestHostPanicThroughLift: outer, a host function, recovers a panic that unwound a builtin's call
// into JS (hostPanicPaths), which skipped the builtin's own restores. outer's call ends putting back
// what it found: the program collects at its usual points and never inside a builtin whose Go holds
// values nothing else does, a throw past outer reaches the try around it, and the VM is left as a
// program with no panic leaves it.
func TestHostPanicThroughLift(t *testing.T) {
	for _, native := range []bool{false, true} {
		tier := "bytecode"
		if native {
			tier = "native"
		}
		for _, path := range hostPanicPaths {
			t.Run(tier+"/"+path.name, func(t *testing.T) {
				clean, _, _, cleanLeft := runHostPanic(t, native, "", "0", "'ok'")
				v, panicked, late, runLeft := runHostPanic(t, native, path.top, path.src, hostPanicWork)
				if !panicked || late != "late inner" || runLeft != cleanLeft {
					t.Fatalf("boom's panic reached outer: %v; run's call ended with %q, left%s, not%s", panicked, late, runLeft, cleanLeft)
				}
				if left := idleDiff(idleState(clean), idleState(v)); left != "" {
					t.Fatal("left" + left)
				}
			})
		}
	}
}

// runHostPanic runs, on a VM of its own, top, outer(() => path) from run, then work, which must answer
// ok.
// runLeft is how run's call left the VM unlike it found it.
func runHostPanic(t *testing.T, native bool, top, path, work string) (v *VM, panicked bool, late, runLeft string) {
	t.Helper()
	src := "var junk, other = (0, eval)('(function () { return boom.call(null); })');\n" + hostPanicOld + top + "\n" +
		"run(() => { try { outer(() => " + path + "); throw 'inner'; } catch (e) { throw 'late ' + e; } });\n" + work
	opts := []Option{WithGenerational()}
	if native {
		opts = append(opts, WithNative())
	}
	v = New(mem.New(1<<24, 1<<18), opts...)
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	fns := map[string]HostFunc{
		"boom": func(*VM, value.Value, []value.Value) (value.Value, error) {
			panic(errors.New("boom"))
		},
		"outer": func(vm *VM, _ value.Value, args []value.Value) (res value.Value, err error) {
			defer func() {
				if recover() != nil {
					panicked = true
					res, err = value.Undefined, nil
				}
			}()
			return vm.Call(args[0], value.Undefined, nil)
		},
		"run": func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
			before := idleState(vm)
			_, err := vm.Call(args[0], value.Undefined, nil)
			runLeft = idleDiff(before, idleState(vm))
			late = fmt.Sprint(err)
			if te := (*ThrownError)(nil); errors.As(err, &te) {
				late = vm.ToString(te.Value)
			}
			return value.Undefined, nil
		},
	}
	for name, fn := range fns {
		f, err := v.DefineHostFunc(fn)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal(name, f); err != nil {
			t.Fatal(err)
		}
	}
	// fastOuter is outer with a fast variant, which machine code calls in place.
	f, err := v.DefineFastHostFunc(fns["outer"], func(_ value.Value, args []value.Value) (res value.Value, ok bool) {
		defer func() {
			if recover() != nil {
				panicked = true
				res, ok = value.Undefined, true
			}
		}()
		v.Call(args[0], value.Undefined, nil)
		return value.Undefined, true
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("fastOuter", f); err != nil {
		t.Fatal(err)
	}
	v.mem.SetSweepPoison(true)
	r, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if got := v.ToString(r); got != "ok" {
		t.Fatal(got)
	}
	return v, panicked, late, runLeft
}

type idleField struct {
	name string
	n    int
}

// idleState is the bookkeeping of a VM between calls.
func idleState(v *VM) []idleField {
	return []idleField{
		{"depth", v.hostCallDepth}, {"lifted", v.hostLifted}, {"roots", len(v.closeRoots)}, {"steps", len(v.genSteps)},
		{"stringifiers", len(v.jsonActive)}, {"handlers", int(v.handlerSP())}, {"gen", int(v.curGen)},
		{"genRoots", len(v.genRoots)}, {"lowered", v.loweredDepth}, {"term", int(v.run.term)},
		{"fastOuter", len(v.fastOuter)}, {"catchAt", v.fastCatchAt}, {"drains", len(v.drains)}, {"hold", v.gcHold},
		{"acts", len(v.hostActs)}, {"saves", len(v.hostSaves)}, {"exits", int(v.exitDepth())},
		{"realmSaves", len(v.realmSaves)}, {"goArgs", len(v.goArgs)}, {"mid", v.curMid},
		{"entryArgs", len(v.entryArgs)}, {"builtinEntries", len(v.builtinEntries)}, {"sp", int(v.mem.ReadUint64(mem.HdrStackSP))},
		{"stackSegs", len(v.stackSegs)}, {"jsEntry", int(v.jsEntry)}, {"handlerStackSet", btoi(v.handlerStack() != 0)},
	}
}

func idleDiff(want, got []idleField) string {
	var b strings.Builder
	for i, f := range got {
		if f.n != want[i].n {
			fmt.Fprintf(&b, " %s %d (not %d)", f.name, f.n, want[i].n)
		}
	}
	return b.String()
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
