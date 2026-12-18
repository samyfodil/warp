package js

import (
	"errors"
	"strings"
	"testing"
)

// ForIn visits what a for-in statement visits, in its order, with the same traps: the prototype's
// keys after the own ones, a non-enumerable own key shadowing an enumerable inherited one, a key
// deleted by the body before it comes up skipped, and a proxy's traps as the statement runs them.
// BreakLoop stops it.
func TestForIn(t *testing.T) {
	r := newRT(t)
	want, err := r.RunString(`
		globalThis.mk = (log) => {
			const proto = { p: 1, hidden: 2, gone: 3 };
			const o = Object.create(proto);
			o.b = 1; o[2] = 0; o.a = 1; o.del = 1;
			Object.defineProperty(o, 'hidden', { value: 0, enumerable: false });
			const handler = {};
			for (const trap of ['ownKeys', 'getOwnPropertyDescriptor', 'getPrototypeOf', 'has', 'get']) {
				handler[trap] = (...a) => { log.push(trap + (typeof a[1] === 'string' ? ' ' + a[1] : '')); return Reflect[trap](...a); };
			}
			return [o, new Proxy(mk2(), handler)];
		};
		globalThis.mk2 = () => { const o = Object.create({ p: 1 }); o.b = 1; o.a = 1; return o; };
		const out = [], log = [];
		const [o, p] = mk(log);
		for (const k in o) { out.push(k); if (k === 'b') { delete o.del; delete Object.getPrototypeOf(o).gone; } }
		for (const k in p) out.push('proxy ' + k);
		out.concat(log).join(',');`)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := r.RunString(`globalThis.goLog = []; mk(goLog)`)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	o := mustGet(t, pair, "0")
	err = r.ForIn(o, func(k Value) error {
		out = append(out, k.String())
		if k.String() == "b" {
			if err := o.Delete("del"); err != nil {
				return err
			}
			proto, err := o.Prototype()
			if err != nil {
				return err
			}
			return proto.Delete("gone")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = r.ForIn(mustGet(t, pair, "1"), func(k Value) error {
		out = append(out, "proxy "+k.String())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	logged, err := r.RunString(`goLog.join(',')`)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(out, ",") + "," + logged.String(); got != want.String() {
		t.Fatalf("ForIn visited\n%s\nfor-in visits\n%s", got, want.String())
	}

	var n int
	if err := r.ForIn(o, func(Value) error { n++; return BreakLoop }); err != nil || n != 1 {
		t.Fatalf("ForIn with BreakLoop: %d visits, %v; want 1, nil", n, err)
	}
}

func mustGet(t *testing.T, o Value, key string) Value {
	t.Helper()
	v, err := o.Get(key)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// In a scoped host call, the keys and items ForIn, ForOf and ForOfAt give its callbacks, and the
// Values the callbacks make, are the call's locals: no Go allocation per key or item (a pinned one
// costs at least one), and one kept past the call is an escaped local.
func TestLoopCallbacksMakeLocals(t *testing.T) {
	r := newRT(t)
	site := r.FrameSite("walk", "loops.js", 1, 1)
	var leaked Value
	walk := must(t)(r.NewScopedFunction("walk", func(call FunctionCall) (Value, error) {
		o, arr := call.Argument(0), call.Argument(1)
		n := 0
		visit := func(v Value) error {
			x, err := v.Get("x")
			if err == nil && !x.IsUndefined() {
				n++
				leaked = x
			}
			return err
		}
		err := r.ForIn(o, func(k Value) error {
			v, err := o.GetKey(k)
			if err != nil {
				return err
			}
			return visit(v)
		})
		if err == nil {
			err = r.ForOf(arr, visit)
		}
		if err == nil {
			err = r.InFrame(site, Value{}, func() error {
				return r.ForOfAt(arr, ForOfSites{Iterator: site, Next: site}, visit)
			})
		}
		return r.ToValue(n)
	}))
	if err := r.Set("walk", walk); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`var o = {}, a = [];
		for (let i = 0; i < 20; i++) { o["k" + i] = { x: { i } }; a.push({ x: { i } }); }
		function run(n) { let t = 0; for (let i = 0; i < n; i++) t += walk(o, a); return t; }`); err != nil {
		t.Fatal(err)
	}
	if v, err := r.RunString(`run(1)`); err != nil || v.String() != "60" {
		t.Fatalf("walk visited %v, %v; want 60", v, err)
	}
	perCall := func() float64 {
		fewer, err := Compile("few.js", "run(10)")
		if err != nil {
			t.Fatal(err)
		}
		more, err := Compile("more.js", "run(110)")
		if err != nil {
			t.Fatal(err)
		}
		run := func(p *Program) func() {
			return func() {
				if _, err := r.RunProgram(p); err != nil {
					t.Fatal(err)
				}
			}
		}
		run(more)()
		return (testing.AllocsPerRun(10, run(more)) - testing.AllocsPerRun(10, run(fewer))) / 100
	}
	if n := perCall(); n > 10 {
		t.Fatalf("a call over 20 keys and twice 20 items allocates %.1f objects", n)
	}
	defer func() {
		if p := recover(); p == nil || !errors.Is(asError(p), errLocalEscaped) {
			t.Fatalf("a callback's Value used after the call: %v", p)
		}
	}()
	t.Log(leaked.String())
}
