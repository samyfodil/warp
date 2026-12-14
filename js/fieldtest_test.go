package js

import "testing"

// TestFastFieldTest: getters with FastFieldTest answer as their Go functions do, on machine code (the
// Go functions running for few of the hot reads) and on the bytecode tier: states of several bit
// values, one changed after reads, an inherited state, an accessor one, one with no fields, one
// holding a non-Number, a receiver with no state and primitives. Go's reads (GetProp) answer with no
// call of the Go functions.
//
// Ablate: callGetter calls every getter (vm.Call); Go's reads run the Go functions.
func TestFastFieldTest(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			calls := 0
			bits := func(c FunctionCall, prop string) (int64, bool) {
				st, err := c.This.Get(prop)
				if err != nil {
					return 0, false
				}
				f := st.Fields()
				if f.Len() != 2 {
					return 0, false
				}
				n, ok := f.Number(1)
				return int64(n), ok
			}
			getter := func(name string, m1, w1, m2, w2 int64, props ...string) Value {
				fn, err := r.NewLentMethod("get "+name, 0, func(c FunctionCall) (Value, error) {
					calls++
					for _, prop := range props {
						b, ok := bits(c, prop)
						if !ok || b&m1 != w1 || b&m2 == w2 {
							return r.Bool(false), nil
						}
					}
					return r.Bool(true), nil
				})
				if err != nil {
					t.Fatal(err)
				}
				n := func(x int64) Value { return r.Number(float64(x)) }
				data := FastPathData{Keys: props, Values: []Value{r.Number(1), n(m1), n(w1), n(m2), n(w2), n(2)}}
				if len(props) == 2 {
					data.Values = append(data.Values, n(2))
				}
				if err := r.SetFastPath(fn, FastFieldTest, data); err != nil {
					t.Fatal(err)
				}
				return fn
			}
			mk, err := r.NewMethod("mk", 2, func(c FunctionCall) (Value, error) {
				st, err := r.NewObject()
				if err != nil {
					return Value{}, err
				}
				count := 2
				if c.Argument(1).ToBoolean() {
					count = 3
				}
				if err := st.SetInternalFieldCount(count); err != nil {
					return Value{}, err
				}
				n, _ := c.Argument(0).ToNumber()
				st.Fields().SetNumber(1, n)
				return st, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			setBits, err := r.NewMethod("setBits", 2, func(c FunctionCall) (Value, error) {
				st, err := c.Argument(0).Get("_s")
				if err != nil {
					return Value{}, err
				}
				n, _ := c.Argument(1).ToNumber()
				st.Fields().SetNumber(1, n)
				return Value{}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Set("mk", mk); err != nil {
				t.Fatal(err)
			}
			if err := r.Set("setBits", setBits); err != nil {
				t.Fatal(err)
			}
			proto, err := r.RunString("(globalThis.P = {})")
			if err != nil {
				t.Fatal(err)
			}
			for _, g := range []struct {
				name           string
				m1, w1, m2, w2 int64
				props          []string
			}{{"has4", 4, 4, 0, 1, []string{"_s"}}, {"ok", 3, 0, 24, 8, []string{"_s"}}, {"both4", 4, 4, 0, 1, []string{"_s", "_t"}}} {
				if err := proto.DefineAccessorProperty(g.name, getter(g.name, g.m1, g.w1, g.m2, g.w2, g.props...), Value{}, false, false); err != nil {
					t.Fatal(err)
				}
			}
			got, err := r.RunScript("f.js", `(function () {
function W(b) { this.pad = 1; this._s = mk(b); this._t = mk(b % 3 ? b : b ^ 4); }
W.prototype = P;
const ws = globalThis.ws = []; for (let b = 0; b < 32; b++) ws.push(new W(b));
const want = b => [(b & 4) === 4, (b & 3) === 0 && (b & 24) !== 8, (b & 4) === 4 && ((b % 3 ? b : b ^ 4) & 4) === 4];
let bad = 0, n = 0;
for (let i = 0; i < 4000; i++) {
  const w = ws[i % 32], e = want(i % 32);
  if (w.has4 !== e[0] || w.ok !== e[1] || w.both4 !== e[2]) bad++;
  if (w.has4) n++;
}
const out = [bad, n];
setBits(ws[0], 4); out.push(ws[0].has4, ws[0].ok);
setBits(ws[0], 0); out.push(ws[0].has4, ws[0].ok);
const inh = Object.create(ws[5]); out.push(inh.has4, inh.ok);
const acc = {__proto__: P}; Object.defineProperty(acc, "_s", {get() { return ws[4]._s; }}); out.push(acc.has4);
const nofields = {__proto__: P, _s: {}}; out.push(nofields.has4, nofields.ok);
const text = {__proto__: P, _s: "x"}; out.push(text.has4, text.ok);
const none = {__proto__: P}; out.push(none.has4, none.ok);
const wide = {__proto__: P, _s: mk(4, true)}; out.push(wide.has4);
const half = {__proto__: P, _s: ws[4]._s}; out.push(half.both4, half.has4);
for (let i = 0; i < 2000; i++) ws[i % 32].has4;
const big = {__proto__: P, _s: ws[4]._s}; for (let i = 0; i < 100; i++) big["p" + i] = i;
const late = {__proto__: P}; for (let i = 0; i < 100; i++) late["p" + i] = i; late._s = ws[4]._s;
let kb = 0; for (let i = 0; i < 2000; i++) if (big.has4) kb++;
out.push(kb, big.has4, late.has4);
out.push(Object.getOwnPropertyDescriptor(P, "has4").get.call(ws[7]));
return out.join();
})()`)
			if err != nil {
				t.Fatal(err)
			}
			const want = "0,2000,true,true,false,true,true,false,true,false,false,false,false,false,false,false,false,true,2000,true,true,true"
			if s := got.String(); s != want {
				t.Fatalf("got  %s\nwant %s", s, want)
			}
			if tier.name == "native" && calls > 300 {
				t.Fatalf("the Go functions ran %d times: the fast path did not answer", calls)
			}
			// Go's reads answer as the kernel does, with no call of the Go functions.
			ws, err := r.Get("ws")
			if err != nil {
				t.Fatal(err)
			}
			before := calls
			for _, name := range []string{"has4", "ok", "both4"} {
				k, err := r.PropKey(name)
				if err != nil {
					t.Fatal(err)
				}
				for b := int64(0); b < 32; b++ {
					w, err := ws.GetIndex(b)
					if err != nil {
						t.Fatal(err)
					}
					v, err := w.GetProp(k)
					if err != nil {
						t.Fatal(err)
					}
					t2 := b
					if b%3 == 0 {
						t2 = b ^ 4
					}
					want := map[string]bool{"has4": b&4 == 4, "ok": b&3 == 0 && b&24 != 8, "both4": b&4 == 4 && t2&4 == 4}[name]
					if v.ToBoolean() != want {
						t.Fatalf("Go read of %s on state %d: %v, want %v", name, b, v.ToBoolean(), want)
					}
				}
			}
			if calls != before {
				t.Fatalf("Go's reads ran the Go functions %d times", calls-before)
			}
		})
	}
}
