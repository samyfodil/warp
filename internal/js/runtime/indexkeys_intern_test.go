package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The keys of indexes past the interned cache are fresh strings, as V8's number-string cache answers:
// Object.keys, Object.getOwnPropertyNames, a proxy's own keys and JSON.stringify's replacer over a
// big array grow the intern table, whose keys are never freed, by the cache's keys alone.
func TestBigIndexKeysAreNotInterned(t *testing.T) {
	for _, native := range []bool{false, true} {
		v := New(mem.New(1<<26, 1<<18), boolOpt(native)...)
		if err := v.LoadProgram(compileProgram(t, `globalThis.run = size => {
			const a = new Array(size).fill(0);
			let n = Object.keys(a).length + Object.getOwnPropertyNames(a).length + Reflect.ownKeys(new Proxy(a, {})).length;
			JSON.stringify(a, (k, v) => (n += k.length, v));
			return n;
		};`)); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		if _, err := v.Run(); err != nil {
			t.Fatal(err)
		}
		run, err := v.getMember(v.GlobalThis().Ref(), "run")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := v.Call(run, value.Undefined, []value.Value{value.Number(10)}); err != nil {
			t.Fatal(err)
		}
		before := v.heap.InternedKeys()
		got, err := v.Call(run, value.Undefined, []value.Value{value.Number(20000)})
		if err != nil {
			t.Fatal(err)
		}
		if want := 20000 + 20001 + 20001 + 88890; got.Number() != float64(want) { // keys, names with length, ownKeys, the digits
			t.Errorf("native=%v: run() = %v, want %d", native, got.Number(), want)
		}
		if n := v.heap.InternedKeys() - before; n > indexKeyCache+16 { // the cache's own, at most

			t.Errorf("native=%v: 20,000 indexes interned %d keys", native, n)
		}
	}
}
