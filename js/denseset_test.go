package js

import (
	"strings"
	"testing"
)

// Prototype is Object.getPrototypeOf: null for a null-prototype object, a function's own, a
// proxy's getPrototypeOf trap (run each time, a revoked proxy throwing), a boxed primitive's.
func TestPrototypeReads(t *testing.T) {
	r := newRT(t)
	env := must(t)(r.RunString(`({
		calls: 0, bare: Object.create(null), fn: class extends Array {}, px: null, revoked: null, p: { p: 1 },
		init() {
			this.px = new Proxy({}, { getPrototypeOf: () => { this.calls++; return this.p } });
			const rv = Proxy.revocable({}, {});
			rv.revoke();
			this.revoked = rv.proxy;
			return this;
		},
	}).init()`)).Keep()
	if p := must(t)(env.tGet(t, "bare").Prototype()); !p.IsNull() {
		t.Errorf("bare: %v, want null", p)
	}
	if p := must(t)(env.tGet(t, "fn").Prototype()); !p.SameAs(must(t)(r.RunString(`Array`))) {
		t.Errorf("fn: %v, want Array", p)
	}
	px := env.tGet(t, "px")
	for range 2 {
		if p := must(t)(px.Prototype()); !p.SameAs(env.tGet(t, "p")) {
			t.Errorf("px: %v, want the trap's", p)
		}
	}
	if n := env.tGet(t, "calls").tInt(t); n != 2 {
		t.Errorf("trap calls %d, want 2", n)
	}
	if _, err := env.tGet(t, "revoked").Prototype(); err == nil || !strings.Contains(err.Error(), "TypeError") {
		t.Errorf("revoked: %v, want a TypeError", err)
	}
	if p := must(t)(must(t)(r.ToValue("s")).Prototype()); !p.SameAs(must(t)(r.RunString(`String.prototype`))) {
		t.Errorf("'s': %v, want String.prototype", p)
	}
}

// A host's SetIndex and Push answer as strict [[Set]] and push do: a store in range, past the
// length and at it, a packed number array taking a string, a capacity running out partway through
// a Push; and the stores code or a rule decides: an inherited index setter, a frozen array, a
// read-only length or element, a proxy. The want is node's output for the same script.
func TestSetIndexPushDense(t *testing.T) {
	r := newRT(t)
	env := must(t)(r.RunString(`({
		log: [],
		plain: [1, 2, 3], packed: [1.5, 2.5], grow: [], frozen: Object.freeze([1, 2]),
		roLen: Object.defineProperty([1, 2], 'length', { writable: false }),
		roElem: Object.defineProperty([1, 2], 0, { value: 'ro', writable: false }),
		holey: new Array(8), px: null,
		init() {
			const log = this.log;
			this.px = new Proxy([0], { set(t, k, v) { log.push('trap ' + k + '=' + v); t[k] = v; return true } });
			return this;
		},
		show(a) { return JSON.stringify(a) + ':' + a.length + ':' + Object.keys(a).join('') },
		logText() { return this.log.join(',') },
		setter(on) {
			if (on) Object.defineProperty(Array.prototype, 5, { set: (v) => this.log.push('set5=' + v), configurable: true });
			else delete Array.prototype[5];
		},
	}).init()`)).Keep()
	str := func(s string) Value { return must(t)(r.ToValue(s)) }
	num := r.Number
	arr := func(name string) Value { return env.tGet(t, name) }
	var out []string
	step := func(name string, f func(a Value) error) {
		res := "ok"
		if err := f(arr(name)); err != nil {
			res = "error"
			if ex, ok := err.(*Exception); ok {
				res = strings.SplitN(ex.Error(), ":", 2)[0]
			}
		}
		out = append(out, res, must(t)(must(t)(env.Get("show")).Call(env, arr(name))).String())
	}
	step("plain", func(a Value) error {
		if err := a.SetIndex(1, str("b")); err != nil {
			return err
		}
		return a.SetIndex(5, str("f"))
	})
	step("packed", func(a Value) error { return a.SetIndex(1, str("s")) })
	step("grow", func(a Value) error {
		for i := range 10 {
			if err := a.Push(num(float64(i))); err != nil {
				return err
			}
		}
		if err := a.Push(str("a"), str("b"), str("c"), str("d"), str("e")); err != nil {
			return err
		}
		return a.SetIndex(17, str("m"))
	})
	step("frozen", func(a Value) error { return a.SetIndex(0, str("x")) })
	roLen := arr("roLen")
	if err := roLen.SetIndex(1, str("x")); err != nil {
		t.Errorf("roLen[1] = 'x': %v", err)
	}
	out = append(out, "ok")
	step("roLen", func(a Value) error { return a.Push(str("p")) })
	step("roElem", func(a Value) error { return a.SetIndex(0, str("x")) })
	setter := must(t)(env.Get("setter"))
	must(t)(setter.Call(env, r.Bool(true)))
	step("holey", func(a Value) error {
		if err := a.SetIndex(5, str("h")); err != nil {
			return err
		}
		return a.SetIndex(6, str("g"))
	})
	must(t)(setter.Call(env, r.Bool(false)))
	step("holey", func(a Value) error { return a.SetIndex(5, str("h2")) })
	step("px", func(a Value) error {
		if err := a.SetIndex(0, str("p")); err != nil {
			return err
		}
		return a.Push(str("q"))
	})
	out = append(out, must(t)(must(t)(env.Get("logText")).Call(env)).String())
	want := `ok | [1,"b",3,null,null,"f"]:6:0125 | ok | [1.5,"s"]:2:01 | ok | [0,1,2,3,4,5,6,7,8,9,"a","b","c","d","e",null,null,"m"]:18:0123456789101112131417 | ` +
		`TypeError | [1,2]:2:01 | ok | TypeError | [1,"x"]:2:01 | TypeError | ["ro",2]:2:01 | ok | [null,null,null,null,null,null,"g",null]:8:6 | ` +
		`ok | [null,null,null,null,null,"h2","g",null]:8:56 | ok | ["p","q"]:2:01 | set5=h,trap 0=p,trap 1=q,trap length=2`
	if got := strings.Join(out, " | "); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
