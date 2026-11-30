//go:build amd64 || arm64

package runtime

import "testing"

// TestAwaitGetterKeepsFrame awaits, in an async function's first segment, a promise whose
// constructor getter allocates, under the stressed collector: the collection in the getter must keep
// the awaiting function's frame, which no reaction names yet.
func TestAwaitGetterKeepsFrame(t *testing.T) {
	const src = `var log = [];
async function prim() { var s = 0; for (var i = 0; i < 5; i++) s += await i; log.push("prim " + s); return s; }
var ctorGetter = Promise.resolve("G"); Object.defineProperty(ctorGetter, "constructor", {get() { log.push("ctor-get"); return Promise; }});
async function getterAwait() { var x = await ctorGetter; log.push("getter " + x); }
prim(); getterAwait();`
	for _, native := range []bool{false, true} {
		v := drainVM(t, src, native, true)
		got, err := v.EvalScript(`log.join("|")`)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != "ctor-get|getter G|prim 10" {
			t.Errorf("native=%v: got %s", native, s)
		}
	}
}
