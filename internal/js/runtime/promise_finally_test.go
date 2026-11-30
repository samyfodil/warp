//go:build amd64 || arm64

package runtime

import "testing"

// TestPromiseFinallyResolvesAbstractly runs finally's thunks with Promise.resolve and a subclass's
// resolve replaced: thenFinally and catchFinally take PromiseResolve(C, result), the abstract
// operation, which reads no resolve property (node's order and results), on both tiers and under GC
// stress.
func TestPromiseFinallyResolvesAbstractly(t *testing.T) {
	const src = `var log = [];
var orig = Promise.resolve;
Promise.resolve = function (x) { log.push("resolve " + typeof x); return orig.call(this, x); };
Promise.resolve(1).finally(() => 2).then(x => log.push("v " + x));
Promise.reject(3).finally(() => 4).catch(x => log.push("r " + x));
class Sub extends Promise { static resolve(x) { log.push("Sub.resolve"); return super.resolve(x); } }
Sub.resolve(5).finally(() => 6).then(x => log.push("s " + x));
Promise.resolve(7).finally(() => ({then(f) { log.push("thenable"); f(8); }})).then(x => log.push("t " + x));
Promise.resolve(9).finally(() => { throw 10; }).catch(x => log.push("thrown " + x));
Promise.resolve(11).finally(() => orig.call(Promise, 13)).then(x => log.push("rp " + x));
Promise.resolve = orig;
`
	const want = "resolve number|Sub.resolve|resolve number|resolve number|resolve number|resolve number|thenable|thrown 10|v 1|r 3|s 5|rp 11|t 7"
	for _, native := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
			v := drainVM(t, src, native, stress)
			got, err := v.EvalScript(`log.join("|")`)
			if err != nil {
				t.Fatal(err)
			}
			if s := v.ToString(got); s != want {
				t.Errorf("native=%v stress=%v:\n got %s\nwant %s", native, stress, s, want)
			}
		}
	}
}
