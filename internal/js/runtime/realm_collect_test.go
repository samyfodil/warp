package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// realmModes are the collectors the realm tests run under: the plain one, the generational one with
// its minor collections, incremental marking, and a collection at every safe point.
var realmModes = []struct {
	name string
	opts []Option
	set  func(*VM)
}{
	{"plain", nil, nil},
	{"generational", []Option{WithGenerational()}, nil},
	{"incremental", []Option{WithIncrementalMarking()}, nil},
	{"stress", nil, func(v *VM) { v.mem.SetGCStress(true) }},
	{"native", []Option{WithNative()}, nil},
}

// stressed reports whether v collects at every safe point, where a test makes fewer realms.
func stressed(v *VM) bool { return v.mem.GCStress() }

func newRealmTestVM(t *testing.T, opts []Option, set func(*VM)) *VM {
	t.Helper()
	v := New(mem.New(1<<26, 1<<18), opts...)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if set != nil {
		set(v)
	}
	return v
}

// eachRealmMode runs f under every collector.
func eachRealmMode(t *testing.T, f func(t *testing.T, v *VM)) {
	for _, m := range realmModes {
		t.Run(m.name, func(t *testing.T) { f(t, newRealmTestVM(t, m.opts, m.set)) })
	}
}

// fullCollection collects until the heap stops shrinking, as an idle program's memory reducer does.
func fullCollection(v *VM) {
	for range 3 {
		v.ReduceMemory()
	}
}

func realmEval(t *testing.T, v *VM, src string) string {
	t.Helper()
	res, err := v.EvalScript(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return v.ToString(res)
}

// newTestRealm makes a realm and runs src in it, returning its global and src's completion value.
// A named realm is a global of the main realm by that name, which holds it until the test drops it.
func newTestRealm(t *testing.T, v *VM, name, src string) (value.Value, value.Value) {
	t.Helper()
	g, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	if stressed(v) {
		setProp(t, v, g, "size", value.Smi(50))
	}
	if name != "" {
		if err := v.DefineGlobal(name, g); err != nil {
			t.Fatal(err)
		}
	}
	res, err := v.EvalInRealm(g.Ref(), src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return g, res
}

func setProp(t *testing.T, v *VM, obj value.Value, name string, val value.Value) {
	t.Helper()
	if err := v.SetProperty(obj, name, val); err != nil {
		t.Fatal(err)
	}
}

func mainGlobal(t *testing.T, v *VM) value.Value {
	t.Helper()
	g, err := v.EvalScript("globalThis")
	if err != nil {
		t.Fatal(err)
	}
	return g
}

const realmScript = `var big = []; for (let i = 0; i < (globalThis.size ?? 2000); i++) big.push({i, s: "x" + i});
class C { m() { return [1, 2].map(x => x * 2).join(); } }
function f() { return new C().m() + ":" + (Object.getPrototypeOf([]) === Array.prototype); }
globalThis.C = C;
f;`

// TestRealmCollected: a realm nothing holds is collected, its memory with it, and its number is
// given to a later realm.
func TestRealmCollected(t *testing.T) {
	eachRealmMode(t, func(t *testing.T, v *VM) {
		fullCollection(v)
		base := v.HeapUsed()
		rounds, per := 3, 20
		if stressed(v) {
			rounds, per = 2, 3
		}
		for range rounds {
			for range per {
				newTestRealm(t, v, "", realmScript)
			}
			fullCollection(v)
		}
		if n := v.Realms(); n != 1 {
			t.Errorf("%d realms after dropping %d, want 1", n, rounds*per)
		}
		if grew := v.HeapUsed() - base; grew > uintptr(rounds*per)*64<<10 {
			t.Errorf("the heap grew %d KB over %d dropped realms", grew>>10, rounds*per)
		}
		if int(v.realms) > per+1 {
			t.Errorf("%d realms in rounds of %d took %d numbers", rounds*per, per, v.realms)
		}
	})
}

// TestRealmKept: a realm stays whole while any of its functions, its global, or an object whose
// prototype it made is reachable, and is collected once none is.
func TestRealmKept(t *testing.T) {
	cases := []struct {
		name, hold, use string
	}{
		{"global", "k = g", "k.f()"},
		{"JS function", "k = g.f", "k()"},
		{"host function", "k = g.Array.prototype.map", "k.call([3], x => x + 1).join()"},
		{"object", "k = new g.C()", "k.m()"},
		{"array", "k = g.Array.of(5, 6)", "k.map(x => x - 1).join()"},
		{"generator", "k = g.eval('(function* () { for (;;) yield [1].map(x => x + 1)[0]; })()')", "k.next().value"},
		{"bound function", "k = g.f.bind(null)", "k()"},
		{"WeakMap value", "wk = {}; wm = new WeakMap([[wk, g.f]]); k = null", "wm.get(wk)()"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			eachRealmMode(t, func(t *testing.T, v *VM) {
				newTestRealm(t, v, "g", realmScript)
				want := realmEval(t, v, "var k; "+c.hold+"; "+c.use)
				realmEval(t, v, "g = undefined")
				fullCollection(v)
				if n := v.Realms(); n != 2 {
					t.Fatalf("%d realms while one is held, want 2", n)
				}
				if got := realmEval(t, v, c.use); got != want {
					t.Fatalf("after a collection %s = %q, want %q", c.use, got, want)
				}
				realmEval(t, v, "k = wm = wk = undefined")
				fullCollection(v)
				if n := v.Realms(); n != 1 {
					t.Fatalf("%d realms once nothing holds it, want 1", n)
				}
			})
		})
	}
}

// TestRealmKeptByJob: a promise job of a realm nothing else holds runs whole, and the realm goes
// once it has.
func TestRealmKeptByJob(t *testing.T) {
	eachRealmMode(t, func(t *testing.T, v *VM) {
		main := mainGlobal(t, v)
		if err := v.DefineGlobal("out", value.Undefined); err != nil {
			t.Fatal(err)
		}
		g, _ := newTestRealm(t, v, "g", realmScript)
		setProp(t, v, g, "mainGlobal", main)
		if _, err := v.EvalInRealm(g.Ref(), "Promise.resolve().then(() => { mainGlobal.out = f(); })"); err != nil {
			t.Fatal(err)
		}
		setProp(t, v, main, "g", value.Undefined)
		fullCollection(v)
		if n := v.Realms(); n != 2 {
			t.Fatalf("%d realms while a job is queued, want 2", n)
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		if got := realmEval(t, v, "out"); got != "2,4:true" {
			t.Fatalf("the job's result is %q", got)
		}
		fullCollection(v)
		if n := v.Realms(); n != 1 {
			t.Fatalf("%d realms after the job ran, want 1", n)
		}
	})
}

// TestRealmKeptWhileEntered: a realm Go has set aside to run another, and one whose frames wait on a
// call into another realm, stay whole however much the callee collects.
func TestRealmKeptWhileEntered(t *testing.T) {
	const churn = "function churn() { let s = 0; for (let i = 0; i < (globalThis.size ?? 20000); i++) s += [i].length; return s; } churn;"
	eachRealmMode(t, func(t *testing.T, v *VM) {
		main := mainGlobal(t, v)
		a, _ := newTestRealm(t, v, "a", realmScript)
		b, _ := newTestRealm(t, v, "b", churn)
		var got string
		ok, err := v.InRealm(a.Ref(), func() error {
			setProp(t, v, main, "a", value.Undefined)
			if _, err := v.EvalInRealm(b.Ref(), "churn()"); err != nil {
				return err
			}
			fullCollection(v)
			res, err := v.EvalScript("f()")
			got = v.ToString(res)
			return err
		})
		if !ok || err != nil {
			t.Fatalf("InRealm: %v %v", ok, err)
		}
		if got != "2,4:true" {
			t.Fatalf("the set-aside realm's f() = %q", got)
		}

		c, fn := newTestRealm(t, v, "c", realmScript+`
function waits() { const before = f(); b.churn(); return before + "|" + f(); } waits;`)
		setProp(t, v, c, "b", b)
		v.SetHostRoot(0, fn)
		setProp(t, v, main, "c", value.Undefined)
		res, err := v.Call(v.HostRoot(0), value.Undefined, nil)
		v.ClearHostRoot(0)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(res); s != "2,4:true|2,4:true" {
			t.Fatalf("waits() = %q", s)
		}
		fullCollection(v)
		if n := v.Realms(); n != 2 {
			t.Fatalf("%d realms once a and c are dropped, want 2 (main and b)", n)
		}
	})
}

// TestRealmNumbersReused: realms made and dropped many times over keep taking numbers, so a call
// into one switches realms directly rather than through the driver.
func TestRealmNumbersReused(t *testing.T) {
	v := newRealmTestVM(t, []Option{WithNative()}, nil)
	for range 30 {
		for range 10 {
			newTestRealm(t, v, "", realmScript)
		}
		fullCollection(v)
	}
	g, fn := newTestRealm(t, v, "g", realmScript)
	if r := v.realmsByGlobal[g.Ref()]; r == nil || r.realmID == realmNoDirect {
		t.Fatalf("realm 301 has no number of its own (%d given)", v.realms)
	}
	if err := v.DefineGlobal("f", fn); err != nil {
		t.Fatal(err)
	}
	if got := realmEval(t, v, "let s = ''; for (let i = 0; i < 200; i++) s = f(); s"); got != "2,4:true" {
		t.Fatalf("f() = %q", got)
	}
}

// TestRealmKeptByWeakMapChain: a WeakMap entry whose key only a collected-looking realm holds keeps
// the realm its value belongs to once the key's realm is found live.
func TestRealmKeptByWeakMapChain(t *testing.T) {
	eachRealmMode(t, func(t *testing.T, v *VM) {
		newTestRealm(t, v, "g1", realmScript+"var key = {}; function getKey() { return key; }")
		newTestRealm(t, v, "g2", realmScript)
		want := realmEval(t, v, "var k = g1.getKey, wm = new WeakMap([[g1.key, g2.f]]); g1 = g2 = undefined; wm.get(k())()")
		fullCollection(v)
		if n := v.Realms(); n != 3 {
			t.Fatalf("%d realms while both are held, want 3", n)
		}
		if got := realmEval(t, v, "wm.get(k())()"); got != want {
			t.Fatalf("after a collection wm.get(k())() = %q, want %q", got, want)
		}
		realmEval(t, v, "k = undefined")
		fullCollection(v)
		if n := v.Realms(); n != 1 {
			t.Fatalf("%d realms once the key's realm is dropped, want 1", n)
		}
	})
}

// TestShadowRealmKept: a ShadowRealm, and a function it wrapped, keep its realm; the realm goes once
// neither is held.
func TestShadowRealmKept(t *testing.T) {
	eachRealmMode(t, func(t *testing.T, v *VM) {
		realmEval(t, v, "var sr = new ShadowRealm(); sr.evaluate('globalThis.n = [1, 2].map(x => x * 2).length'); var w = sr.evaluate('() => n + 40')")
		fullCollection(v)
		if got := realmEval(t, v, "sr.evaluate('n')"); got != "2" {
			t.Fatalf("sr.evaluate('n') = %s after a collection", got)
		}
		realmEval(t, v, "sr = undefined")
		fullCollection(v)
		if n := v.Realms(); n != 2 {
			t.Fatalf("%d realms while a wrapped function is held, want 2", n)
		}
		if got := realmEval(t, v, "w()"); got != "42" {
			t.Fatalf("w() = %s", got)
		}
		realmEval(t, v, "w = undefined")
		fullCollection(v)
		if n := v.Realms(); n != 1 {
			t.Fatalf("%d realms once nothing holds the shadow realm, want 1", n)
		}
	})
}

// TestRealmModulesCollected: a realm imports its own instance of a module, on its own builtins, and
// a dropped realm that imported modules is collected with them, while the main realm's instance of
// the same modules stays.
func TestRealmModulesCollected(t *testing.T) {
	m := compileModuleArt(t, `import { ten } from "/n.js"; export const list = [1, 2]; export function sum() { return list.reduce((a, b) => a + b, ten()); }`)
	n := compileModuleArt(t, `export function ten() { return [10].map(x => x)[0]; }`)
	eachRealmMode(t, func(t *testing.T, v *VM) {
		v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) {
			if spec == "/n.js" {
				return n, spec, nil
			}
			return m, spec, nil
		})
		const use = `ns => outs.push(ns.sum() + ":" + (ns.list instanceof Array))`
		realmEval(t, v, `var outs = [], main; import("/m.js").then(ns => { main = ns; (`+use+`)(ns); })`)
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		fullCollection(v)
		base := v.HeapUsed()
		count := 20
		if stressed(v) {
			count = 3
		}
		mg := mainGlobal(t, v)
		for i := range count {
			name := fmt.Sprintf("g%d", i)
			g, _ := newTestRealm(t, v, name, "0")
			outs, err := v.GetProperty(mg, "outs")
			if err != nil {
				t.Fatal(err)
			}
			setProp(t, v, g, "outs", outs)
			if _, err := v.EvalInRealm(g.Ref(), `import("/m.js").then(`+use+`)`); err != nil {
				t.Fatal(err)
			}
			if err := v.RunJobs(); err != nil {
				t.Fatal(err)
			}
			setProp(t, v, mg, name, value.Undefined)
		}
		if got, want := realmEval(t, v, "outs.join()"), strings.Repeat("13:true,", count)+"13:true"; got != want {
			t.Fatalf("outs %s, want %s", got, want)
		}
		fullCollection(v)
		if r := v.Realms(); r != 1 {
			t.Errorf("%d realms after dropping %d that imported modules, want 1", r, count)
		}
		if grew := v.HeapUsed() - base; grew > uintptr(count)*64<<10 {
			t.Errorf("the heap grew %d KB over %d dropped realms", grew>>10, count)
		}
		if got := realmEval(t, v, `main.sum() + ":" + (main.list instanceof Array)`); got != "13:true" {
			t.Errorf("main's instance gives %s after the realms went", got)
		}
	})
}

// TestRealmLazyStateKept: what a realm makes after CreateRealm registered it (finally's drain data
// here) lives, and stays the realm's, while another realm runs and collects.
func TestRealmLazyStateKept(t *testing.T) {
	v := newRealmTestVM(t, nil, nil)
	g, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	v.SetHostRoot(0, g)
	main := mainGlobal(t, v)
	in := func(realm value.Value, f func()) {
		if ok, err := v.InRealm(realm.Ref(), func() error { f(); return nil }); !ok || err != nil {
			t.Fatalf("InRealm: %v, %v", ok, err)
		}
	}
	for _, c := range []struct {
		name        string
		made, other value.Value
	}{{"main", main, g}, {"created", g, main}} {
		var data value.Value
		in(c.made, func() {
			realmEval(t, v, "Promise.resolve(1).finally(function () {}); 0")
			data = v.finallyDrain
		})
		if !data.IsObjectLike() {
			t.Fatalf("%s: finally made no drain data", c.name)
		}
		in(c.other, func() {
			v.markRoots()
			if !v.mem.IsMarked(mem.Ref(data.Ref())) {
				t.Errorf("%s: its finally data is unreached while another realm runs", c.name)
			}
			v.mem.Sweep()
		})
		in(c.made, func() {
			if v.finallyDrain != data {
				t.Errorf("%s: its finally data is %v after a switch, want %v", c.name, v.finallyDrain, data)
			}
		})
	}
}

// TestEvalInRealmCollected: a collected realm's global names no realm, rather than the running one.
func TestEvalInRealmCollected(t *testing.T) {
	v := newRealmTestVM(t, nil, nil)
	g, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	fullCollection(v)
	if res, err := v.EvalInRealm(g.Ref(), "1"); err == nil {
		t.Fatalf("EvalInRealm of a collected realm gave %s", v.ToString(res))
	}
}
