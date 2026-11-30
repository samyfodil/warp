package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Host functions that carry per-instance JS state (a finally thunk's onFinally, a revoke function's
// proxy, an Intl bound format's Intl object) must hold it where the collector can see it. A Go closure
// handed to DefineHostFunc is not such a place: the collector traces the arena, never Go memory, and
// a collection runs at any safe point once the host function has returned. The tests below drop every
// JS reference to the state except the one the host function holds, churn the heap under GC stress,
// and then make the host function use it.

// hostCapChurn allocates enough short-lived garbage to give GC stress plenty of safe points.
// Closures are in the mix so a swept function cell is handed out again (a freed cell that nothing
// reuses still reads as its old self, which hides the bug).
const hostCapChurn = `for (var qq = 0; qq < 400; qq++) { var junk = { a: qq, b: [qq, qq + 1], c: "s" + qq, f: function () { return qq; } }; }`

// runGlobalsGCStress runs src (after InstallBuiltins, so the job queue drains at the end of Run) with
// GC stress set as given, and returns the listed globals rendered as strings.
func runGlobalsGCStress(t *testing.T, src string, stress bool, names ...string) []string {
	t.Helper()
	v := loadVM(t, mem.New(8<<20, 1<<16), src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	v.mem.SetGCStress(stress)
	_, err := v.Run()
	v.mem.SetGCStress(false)
	if err != nil {
		t.Fatalf("stress=%v: run: %v", stress, err)
	}
	out := make([]string, len(names))
	for i, n := range names {
		g, err := v.GetProperty(value.NewObject(v.globalObj), n)
		if err != nil {
			t.Fatalf("read %s: %v", n, err)
		}
		out[i] = v.toString(g)
	}
	return out
}

// TestFinallyThunkStateSurvivesCollection: Promise.prototype.finally's thenFinally/catchFinally
// hold onFinally and the species constructor C, and the value thunk holds the settled value, where
// the collector can see them; otherwise a collection between finally() and the settlement sweeps
// them and the reaction calls a dead cell.
//
// Ablate: give makeFinallyThunk back its closure (or drop the bound args) — every case fails under
// stress and passes without it.
func TestFinallyThunkStateSurvivesCollection(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// onFinally is held only by the thunk.
		{"onFinally", `var out = "none", res;
(function () {
  var p = new Promise(function (r) { res = r; });
  p.finally(function () { out = "ran:" + [1, 2, 3].join("-"); });
})();
` + hostCapChurn + `
res(1); res = null;`, "ran:1-2-3"},
		// catchFinally: the same thunk on the rejection path, and the rethrown reason reaches the catch.
		{"catchFinally", `var out = "none", rej;
(function () {
  var p = new Promise(function (_, r) { rej = r; });
  p.finally(function () { out = "fin"; }).catch(function (e) { out += ":" + e.tag; });
})();
` + hostCapChurn + `
rej({ tag: "why" }); rej = null;`, "fin:why"},
		// The settled value is held only by the value thunk across the PromiseResolve(C, result) tick.
		{"captured", `var out = "none", res;
(function () {
  var p = new Promise(function (r) { res = r; });
  p.finally(function () {}).then(function (v) { out = "got:" + v.tag; });
})();
` + hostCapChurn + `
res({ tag: "kept" }); res = null;`, "got:kept"},
		// C: a species constructor nothing else references (the getter mints a fresh one per read),
		// which thenFinally's PromiseResolve(C, result) constructs (it reads no resolve property).
		{"speciesC", `var out = "none", res;
(function () {
  var p = new Promise(function (r) { res = r; });
  Object.defineProperty(p, "constructor", { get: function () {
    function C(ex) { out += ":C"; return new Promise(ex); }
    C.resolve = function (v) { out += ":R"; return Promise.resolve(v); };
    var k = {}; k[Symbol.species] = C; return k;
  } });
  p.finally(function () { out = "fin"; });
})();
` + hostCapChurn + `
res(1); res = null;`, "fin:C"},
	} {
		for _, stress := range []bool{false, true} {
			if got := runGlobalsGCStress(t, c.src, stress, "out")[0]; got != c.want {
				t.Errorf("%s stress=%v: out = %q, want %q", c.name, stress, got, c.want)
			}
		}
	}
	// The thunks keep the spec's shape: anonymous built-ins, length 1 (value thunk 0), [length, name],
	// %Function.prototype%, no [[Construct]].
	shape := runGlobalsGCStress(t, `var fns = [], out;
function desc(f) {
  var ctor; try { new f(); ctor = "ctor"; } catch (e) { ctor = e instanceof TypeError; }
  return [f.length, JSON.stringify(f.name), Object.getOwnPropertyNames(f).join("+"), ctor, Object.getPrototypeOf(f) === Function.prototype].join(" ");
}
var q = Promise.resolve(2); // PromiseResolve(%Promise%, q) is q itself, so q.then sees the value thunks
q.then = function (a) { fns.push(a); };
var p = Promise.resolve(1);
p.then = function (a, b) { fns.push(a, b); };
p.finally(function () { return q; });
fns[0](7); fns[1](8); // thenFinally → valueThunk, catchFinally → thrower
out = fns.map(desc).join(" | ");`, false, "out")[0]
	if want := `1 "" length+name true true | 1 "" length+name true true | 0 "" length+name true true | 0 "" length+name true true`; shape != want {
		t.Errorf("thunk shape:\n got %s\nwant %s", shape, want)
	}
	// Exact form: with the promise pending, onFinally and C are reached from the roots.
	got := rootedAfterRun(t, `var res;
(function () {
  var p = new Promise(function (r) { res = r; });
  function C(ex) { return new Promise(ex); }
  var k = {}; k[Symbol.species] = C;
  Object.defineProperty(p, "constructor", { get: function () { var c = k; k = undefined; return c; } }); // only finally() sees C
  var cb = function () {};
  p.finally(cb);
  $keep("p", p); $keep("cb", cb); $keep("C", C);
})();`)
	if !got["p"] {
		t.Fatalf("the pending promise itself is unreached: the test is not measuring anything")
	}
	for _, n := range []string{"cb", "C"} {
		if !got[n] {
			t.Errorf("%s is unreached while the pending promise's finally reaction holds it", n)
		}
	}
}

// rootedAfterRun runs src, which hands values to $keep(name, v) (recorded by cell ref, NOT rooted),
// and then — with the program finished and the stack empty, so only true roots remain — marks from
// the roots and reports which kept cells the mark reached. Exact, unlike watching a freed cell get
// reused: a cell nothing reaches is reported whether or not the allocator has handed it out again.
func rootedAfterRun(t *testing.T, src string) map[string]bool {
	t.Helper()
	v := loadVM(t, mem.New(8<<20, 1<<16), src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	kept := map[string]uint32{}
	keep, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		kept[vm.toString(arg(args, 0))] = arg(args, 1).Ref()
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("$keep", keep); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if v.mem.StackUsed() != 0 {
		t.Fatalf("stack not empty after Run (%d bytes): stale frames would make the mark conservative", v.mem.StackUsed())
	}
	v.markRoots()
	out := map[string]bool{}
	for name, ref := range kept {
		out[name] = v.mem.IsMarked(mem.Ref(ref))
	}
	v.mem.Sweep() // clears the marks
	return out
}

// TestRevocableProxyRootedByRevoke: Proxy.revocable's revoke function held its proxy only as a cell
// number in a Go closure (the spec's [[RevocableProxy]]), so once the program dropped the proxy itself
// nothing in the arena reached it while revoke was still live: a collection swept it, and a later
// revoke() wrote a zero into whatever cell had taken its place.
//
// Ablate: give hostProxyRevocable back its closure — the proxy is unreached.
func TestRevocableProxyRootedByRevoke(t *testing.T) {
	got := rootedAfterRun(t, `var revoke;
(function () { var r = Proxy.revocable({}, {}); revoke = r.revoke; $keep("proxy", r.proxy); $keep("revoke", r.revoke); })();`)
	if !got["revoke"] {
		t.Fatalf("the revoke function itself is unreached: the test is not measuring anything")
	}
	if !got["proxy"] {
		t.Errorf("the proxy is unreached while its revoke function is live")
	}
	// And revoke still revokes the proxy it was handed, across a collection.
	got2 := runGlobalsGCStress(t, `var out;
var r = Proxy.revocable({ x: 1 }, {}); var p = r.proxy; var f = r.revoke; r = null;
`+hostCapChurn+`
var before = p.x; f(); f();
try { p.x; out = "not revoked"; } catch (e) { out = before + ":" + (e instanceof TypeError); }`, true, "out")[0]
	if got2 != "1:true" {
		t.Errorf("revoke after a collection: out = %q, want 1:true", got2)
	}
}

// TestIntlBoundFunctionsSurviveCollection: Intl.Collator's bound compare and the NumberFormat /
// DateTimeFormat bound format functions keep their Intl object alive after the program drops it.
func TestIntlBoundFunctionsSurviveCollection(t *testing.T) {
	src := `var cmp = new Intl.Collator("en").compare;
var nf = new Intl.NumberFormat("en-US", { minimumFractionDigits: 2 }).format;
var dtf = new Intl.DateTimeFormat("en-US", { timeZone: "UTC", year: "numeric" }).format;
` + hostCapChurn + `
var out = [cmp("a", "b"), cmp("b", "a"), nf(1234.5), dtf(0)].join("|");`
	for _, stress := range []bool{false, true} {
		if got := runGlobalsGCStress(t, src, stress, "out")[0]; got != "-1|1|1,234.50|1970" {
			t.Errorf("stress=%v: out = %q", stress, got)
		}
	}
	got := rootedAfterRun(t, `var fs = [];
(function () {
  var c = new Intl.Collator(), n = new Intl.NumberFormat(), d = new Intl.DateTimeFormat();
  fs.push(c.compare, n.format, d.format);
  $keep("Collator", c); $keep("NumberFormat", n); $keep("DateTimeFormat", d);
})();`)
	for _, n := range []string{"Collator", "NumberFormat", "DateTimeFormat"} {
		if !got[n] {
			t.Errorf("the %s is unreached while its bound function is live", n)
		}
	}
}

// TestIntlBoundFunctionIsNotItsIntlObject: the bound compare / format functions must not carry
// their Intl object's BRAND slot, since every Intl method checks its receiver by that slot.
// ECMA-402 gives a bound function no [[InitializedCollator]] etc.; each call must throw.
//
// Ablate: put the brand slot back on the bound function — every row returns instead of throwing.
func TestIntlBoundFunctionIsNotItsIntlObject(t *testing.T) {
	src := `var out = [];
function probe(name, f) { try { f(); out.push(name + ":no-throw"); } catch (e) { out.push(name + ":" + (e instanceof TypeError)); } }
var col = new Intl.Collator().compare, nf = new Intl.NumberFormat().format, dtf = new Intl.DateTimeFormat().format;
probe("col", function () { Intl.Collator.prototype.resolvedOptions.call(col); });
probe("nf", function () { Intl.NumberFormat.prototype.formatToParts.call(nf, 1); });
probe("dtf", function () { Intl.DateTimeFormat.prototype.formatToParts.call(dtf, 0); });
out = out.join(",");`
	if got := runGlobalsGCStress(t, src, false, "out")[0]; got != "col:true,nf:true,dtf:true" {
		t.Errorf("out = %q", got)
	}
}

// TestBuiltinPerCallHostFunctionsDoNotGrowTheHostTable: a host function minted per call must not
// take a hostFuncs slot that is never released; the shared targets are installed once per realm.
func TestBuiltinPerCallHostFunctionsDoNotGrowTheHostTable(t *testing.T) {
	src := `for (var i = 0; i < 20; i++) {
  Promise.resolve(i).finally(function () {});
  Promise.reject(i).finally(function () {}).catch(function () {});
  Proxy.revocable({}, {}).revoke();
  new Intl.Collator().compare; new Intl.NumberFormat().format; new Intl.DateTimeFormat().format;
}`
	v := loadVM(t, mem.New(8<<20, 1<<16), src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	before := len(v.hostFuncs)
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	if grew := len(v.hostFuncs) - before; grew != 0 {
		t.Errorf("running the program added %d host functions (want 0)", grew)
	}
}
