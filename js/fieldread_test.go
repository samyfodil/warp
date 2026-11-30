package js

import "testing"

// TestFastFieldRead: a getter with FastFieldRead answers its receiver's internal field once the Go
// getter has filled it, on machine code (the Go getter running for the fills and the receivers with
// no fields only) and on the bytecode tier: fills of several kinds, a field cleared and refilled,
// a receiver with no fields, a plain object, a primitive and a subclass instance.
func TestFastFieldRead(t *testing.T) {
	for _, tier := range []struct {
		name string
		opts []Option
	}{{"native", nil}, {"bytecode", []Option{WithInterpreterOnly()}}} {
		t.Run(tier.name, func(t *testing.T) {
			r := newRT(t, tier.opts...)
			calls, serial := 0, 0
			brand, err := r.NewObject()
			if err != nil {
				t.Fatal(err)
			}
			branded := func(v Value) bool {
				return v.InternalFieldCount() == 2 && v.Fields().Get(0).StrictEquals(brand)
			}
			get, err := r.NewLentMethod("get val", 0, func(c FunctionCall) (Value, error) {
				calls++
				if branded(c.This) {
					if v := c.This.Fields().Get(1); !v.IsUndefined() {
						return v, nil
					}
				}
				serial++
				x, err := r.ToValue("v" + string(rune('a'+serial%26)))
				if err != nil {
					return Value{}, err
				}
				if branded(c.This) {
					if serial%7 == 0 {
						if x, err = r.NewObject(); err != nil {
							return Value{}, err
						}
					}
					return x, c.This.Fields().Set(1, x)
				}
				return x, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.SetFastPath(get, FastFieldRead, FastPathData{Values: []Value{r.Number(1), r.Number(2), r.Number(0), brand}}); err != nil {
				t.Fatal(err)
			}
			mk, err := r.NewMethod("mk", 1, func(c FunctionCall) (Value, error) {
				o, err := r.NewObject()
				if err != nil {
					return Value{}, err
				}
				if err := o.SetInternalFieldCount(2); err != nil {
					return Value{}, err
				}
				if len(c.Arguments) == 0 {
					return o, o.Fields().Set(0, brand)
				}
				return o, o.Fields().Set(1, c.Argument(0))
			})
			if err != nil {
				t.Fatal(err)
			}
			clear, err := r.NewMethod("clear", 1, func(c FunctionCall) (Value, error) {
				return Value{}, c.Argument(0).Fields().Set(1, Value{})
			})
			if err != nil {
				t.Fatal(err)
			}
			proto, err := r.RunString("(globalThis.P = {})")
			if err != nil {
				t.Fatal(err)
			}
			if err := proto.DefineAccessorProperty("val", get, Value{}, false, false); err != nil {
				t.Fatal(err)
			}
			for name, f := range map[string]Value{"mk": mk, "clear": clear} {
				if err := r.Set(name, f); err != nil {
					t.Fatal(err)
				}
			}
			got, err := r.RunScript("f.js", `(function () {
function W() { return mk(); }
const ws = []; for (let i = 0; i < 8; i++) { const w = W(); Object.setPrototypeOf(w, P); ws.push(w); }
const first = ws.map(w => w.val);
let same = 0;
for (let i = 0; i < 4000; i++) { const w = ws[i & 7]; if (w.val === first[i & 7]) same++; }
const out = [same];
clear(ws[3]);
const again = ws[3].val;
out.push(again !== first[3], ws[3].val === again);
const forged = mk("stolen"); Object.setPrototypeOf(forged, P);
out.push(forged.val !== "stolen");
const plain = {__proto__: P}, p2 = {__proto__: P};
out.push(plain.val === p2.val, typeof plain.val);
class Sub { constructor() { return ws[1]; } }
out.push(new Sub().val === first[1]);
out.push(Object.getOwnPropertyDescriptor(P, "val").get.call(ws[2]) === first[2]);
return out.join();
})()`)
			if err != nil {
				t.Fatal(err)
			}
			const want = "4000,true,true,true,false,string,true,true"
			if s := got.String(); s != want {
				t.Fatalf("got  %s\nwant %s", s, want)
			}
			if tier.name == "native" && calls > 60 {
				t.Fatalf("the Go getter ran %d times: the fast path did not answer", calls)
			}
		})
	}
}
