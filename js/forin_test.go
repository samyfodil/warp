package js

import (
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
