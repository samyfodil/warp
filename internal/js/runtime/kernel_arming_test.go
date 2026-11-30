//go:build amd64 || arm64

package runtime

import "testing"

// TestKernelArmingRunsNoCode calls Array.prototype.splice, Promise.resolve and finally for the first
// time through saved references once the properties hold another function or an accessor, and
// constructs a promise once then is an accessor: arming their kernels reads no getter and puts no
// kernel on a replacement (node's results), on both tiers.
func TestKernelArmingRunsNoCode(t *testing.T) {
	const src = `var log = [];
var s = Array.prototype.splice;
Array.prototype.splice = Array.prototype.slice;
function f() { var a = [1, 2, 3, 4]; log.push(String(s.call(a, 0, 1)) + "/" + a); var b = [5, 6, 7]; log.push(String(b.splice(1)) + "/" + b); }
for (var i = 0; i < 3; i++) f();
Array.prototype.splice = s;
var res = Promise.resolve, gets = 0;
Object.defineProperty(Promise, "resolve", {configurable: true, get() { gets++; return res; }});
var bound = res.bind(Promise);
bound(1).then(x => log.push("v " + x + " gets " + gets));
var fin = Promise.prototype.finally, fgets = 0;
Object.defineProperty(Promise.prototype, "finally", {configurable: true, get() { fgets++; return fin; }});
fin.call(Promise.resolve(2), () => log.push("fin")).then(x => log.push("f " + x + " fgets " + fgets));
var then = Promise.prototype.then, tgets = 0;
Object.defineProperty(Promise.prototype, "then", {configurable: true, get() { tgets++; return then; }});
new Promise(r => r(3)); log.push("tgets " + tgets);
`
	const want = "1/2,3,4|6,7/5,6,7|1/2,3,4|6,7/5,6,7|1/2,3,4|6,7/5,6,7|tgets 0|v 1 gets 1|fin|f 2 fgets 0"
	for _, native := range []bool{false, true} {
		v := drainVM(t, src, native, false)
		got, err := v.EvalScript(`log.join("|")`)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != want {
			t.Errorf("native=%v:\n got %s\nwant %s", native, s, want)
		}
	}
}
