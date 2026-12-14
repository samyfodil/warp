//go:build arm64 || amd64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// envIC is an intercepted object's named handler for TestProxyGetInPlace: E_ keys read as strings,
// CB calls the global function cb with the key, BOOM throws; any other key declines.
type envIC struct {
	declineAll
	vm *VM
	n  int
}

func (e *envIC) Get(_, key value.Value) (value.Value, bool, error) {
	if !key.IsString() {
		return value.Undefined, false, nil
	}
	switch k := e.vm.ToString(key); {
	case strings.HasPrefix(k, "E_"):
		e.n++
		v, err := e.vm.AllocString(k[2:] + "=" + strings.Repeat("v", e.n%5))
		return v, true, err
	case k == "CB":
		cb, err := e.vm.getMember(e.vm.GlobalThis().Ref(), "cb")
		if err != nil {
			return value.Undefined, true, err
		}
		v, err := e.vm.Call(cb, value.Undefined, []value.Value{key})
		return v, true, err
	case k == "BOOM":
		return value.Undefined, true, e.vm.throwType("boom")
	}
	return value.Undefined, false, nil
}

// runProxyProgram runs src on a VM with an intercepted object env (envIC), GC stress on when stress,
// and returns its completion value and, with census, the VM's handoff census.
func runProxyProgram(t *testing.T, src string, native, stress, census bool) (string, map[string]int) {
	t.Helper()
	opts := boolOpt(native)
	if census {
		opts = append(opts, WithHandoffCensus())
	}
	v := New(mem.New(1<<24, 1<<18), opts...)
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	env, err := v.NewInterceptedObject(&envIC{vm: v}, nil, value.Null)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.setGlobal("env", env); err != nil {
		t.Fatal(err)
	}
	if stress {
		v.mem.SetGCStress(true)
		v.mem.SetSweepPoison(true)
		defer v.mem.SetGCStress(false)
	}
	r, err := v.Run()
	if err != nil {
		return "THROW: " + err.Error(), nil
	}
	return v.ToString(r), v.HandoffCensus()
}

// TestProxyGetInPlace: a read whose walk reaches a Proxy or an intercepted object makes its [[Get]] in
// place (jitcore.GoCallProxy; the census counts it after "GOCALL "), as readMember does at that level:
// a get trap and none, a proxy down the receiver's prototype chain (the receiver the trap sees), symbol
// and computed keys, a trap that throws (the stack shows the trap under its reader, no frame of its own),
// a revoked proxy, a broken invariant, a builtin called under a trap, and an interceptor's Get that
// answers, declines, calls back into JS and throws. Each agrees with the bytecode tier, under GC stress
// too; an in operator's walk still hands off.
func TestProxyGetInPlace(t *testing.T) {
	for _, c := range []struct{ name, src, key string }{
		{"trap", `var p = new Proxy({}, { get(t, k, r) { return k === "$$typeof" ? r === p : k.length } }), r = 0;
			for (var i = 0; i < 300; i++) r += p.$$typeof + p.abc; r`, "GETPROP proxy"},
		{"no trap", `var p = new Proxy({ a: 1 }, {}), r = 0; for (var i = 0; i < 300; i++) r += p.a + (p.b === undefined); r`, "GETPROP proxy"},
		{"down the chain", `var p = new Proxy({}, { get(t, k, r) { return r.tag + String(k) } }), r = [];
			for (var i = 0; i < 300; i++) { var o = Object.create(p); o.tag = "o" + i; r.push(o.x) } r.slice(-3).join()`, "GETPROP obj .x"},
		{"symbol and computed keys", `var p = new Proxy({}, { get(t, k) { return typeof k === "symbol" ? 7 : k } }), r = "";
			for (var i = 0; i < 300; i++) r = p[Symbol.iterator] + p["k" + (i & 3)] + r.length; r`, "GETINDEX proxy"},
		{"trap throws", `var n = 0, p = new Proxy({}, { get(t, k) { if (n++ % 3 == 0) throw new RangeError("g" + n); return k } }), r = [];
			function read(o) { return o.x }
			for (var i = 0; i < 300; i++) { try { r.push(read(p)) } catch (e) { r.push(e.name + e.message + e.stack.split("\n").slice(1, 3).join("|")) } }
			r.slice(0, 4).join(";")`, "GETPROP proxy"},
		{"revoked", `var rv = Proxy.revocable({}, {}), r = []; rv.revoke();
			for (var i = 0; i < 300; i++) { try { r.push(rv.proxy.x) } catch (e) { r.push(e.name + e.message) } } r.slice(-2).join()`, "GETPROP proxy"},
		{"invariant", `var t = {}; Object.defineProperty(t, "c", { value: 1, writable: false, configurable: false });
			var p = new Proxy(t, { get(t, k) { return k === "c" ? 2 : 3 } }), r = [];
			for (var i = 0; i < 300; i++) { try { r.push(p.d, p.c) } catch (e) { r.push(e.name) } } r.slice(-3).join()`, "GETPROP proxy"},
		{"builtin under a trap", `var p = new Proxy({}, { get(t, k) { return [k].map(function (x) { return x + new Error("m").stack.split("\n").slice(1, 4).join("|") })[0] } });
			function read(o) { return o.y } var r = [];
			for (var i = 0; i < 300; i++) r.push(read(p)); r[299]`, "GETPROP proxy"},
		{"interceptor", `var r = 0; for (var i = 0; i < 300; i++) r += env.E_ONE.length + env.E_TWO.length + (env.NOPE === undefined); r`, "GETPROP proxy"},
		{"interceptor calls back", `function cb(k) { return k + new Error("c").stack.split("\n").slice(1, 3).join("|") }
			function read(o) { return o.CB } var r = [];
			for (var i = 0; i < 300; i++) r.push(read(env)); r[299]`, "GETPROP proxy"},
		{"interceptor throws", `var r = []; for (var i = 0; i < 300; i++) { try { r.push(env.BOOM) } catch (e) { r.push(e.name + e.message) } } r.slice(-2).join()`, "GETPROP proxy"},
		{"in operator", `var p = new Proxy({}, { has(t, k) { return k.length > 1 } }), r = 0;
			for (var i = 0; i < 300; i++) r += ("ab" in p) + ("a" in p); r`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			want, _ := runProxyProgram(t, c.src, false, false, false)
			for _, stress := range []bool{false, true} {
				if got, _ := runProxyProgram(t, c.src, true, stress, false); got != want {
					t.Fatalf("native (stress %v) %q, bytecode %q", stress, got, want)
				}
			}
			if c.key == "" {
				return
			}
			got, census := runProxyProgram(t, c.src, true, false, true)
			if got != want {
				t.Fatalf("native with the census %q, bytecode %q", got, want)
			}
			in := 0
			for k, n := range census {
				if strings.HasPrefix(k, "GOCALL "+c.key) {
					in += n
				}
			}
			if in < 250 {
				t.Fatalf("%d of 300 %s made in place, census %v", in, c.key, census)
			}
		})
	}
}
