//go:build amd64 || arm64

package runtime

import "testing"

// TestPromiseResolveFnNative calls promise resolving functions from JavaScript: resolve and reject of
// pending promises with and without reactions, already resolved ones, an unhandled rejection, an
// object and a promise (left to Go), no argument, through Function.prototype.call, the answer, many
// in a loop: results and job order are node's, on both tiers and under GC stress.
func TestPromiseResolveFnNative(t *testing.T) {
	const src = `var log = [];
function defer() { var d = {}; d.p = new Promise((res, rej) => { d.res = res; d.rej = rej; }); return d; }
var a = defer(); a.p.then(x => log.push("a " + x)); a.res(1); a.res(2); a.rej(3);
var b = defer(); b.p.catch(x => log.push("b " + x)); b.rej("e");
var c = defer(); c.rej("u"); c.p.catch(x => log.push("c " + x));
var d = defer(); d.p.then(x => log.push("d " + x.v)); d.res({v: 4});
var e = defer(); e.p.then(x => log.push("e " + x)); e.res(Promise.resolve(5));
var f = defer(); f.res(); f.p.then(x => log.push("f " + x));
var g = defer(); g.p.then(x => log.push("g1 " + x)); g.p.then(x => log.push("g2 " + x)); g.res("s");
Promise.resolve().then(() => log.push("t1")).then(() => log.push("t2")).then(() => log.push("t3"));
var h = defer(); var r = h.res; r.call(null, 6); h.p.then(x => log.push("h " + x));
var k = defer(); log.push("k-ret " + k.res(7)); k.p.then(x => log.push("k " + x));
var many = []; for (var i = 0; i < 20; i++) { var m = defer(); m.p.then(x => log.push("m" + x)); many.push(m); } many.forEach((m, i) => m.res(i));
for (var j = 0; j < 3; j++) { var q = defer(); q.p.then(x => log.push("q" + x)); q.res(j); q.rej(j); }
`
	const want = "k-ret undefined|a 1|b e|c u|d 4|f undefined|g1 s|g2 s|t1|h 6|k 7|m0|m1|m2|m3|m4|m5|m6|m7|m8|m9|m10|m11|m12|m13|m14|m15|m16|m17|m18|m19|q0|q1|q2|t2|e 5|t3"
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
