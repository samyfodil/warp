//go:build amd64 || arm64

package runtime

import "testing"

// TestPromiseCatchNative calls Promise.prototype.catch on plain promises (rejected, fulfilled,
// pending, with no argument), on a promise with an own then, a subclass instance and a thenable
// object, then again once Promise.prototype.then is replaced (which trips the protector the catch
// kernel needs: every catch calls the replacement) and restored: results and job order are node's,
// on both tiers and under GC stress.
func TestPromiseCatchNative(t *testing.T) {
	const src = `var log = [];
function run(tag) {
  var r = Promise.reject(new Error(tag));
  r.catch(e => log.push(tag + " c1 " + e.message)).then(x => log.push(tag + " t " + x));
  r.catch().then(null, e => log.push(tag + " c0 " + e.message));
  Promise.resolve(tag).catch(e => log.push("bad")).then(x => log.push(tag + " f " + x));
  var pend, pp = new Promise((_, rej) => { pend = rej; });
  pp.catch(e => { log.push(tag + " c2 " + e); return "back"; }).then(x => log.push(tag + " c3 " + x));
  pend("late");
  r.catch(e => { throw new Error("again"); }).catch(e => log.push(tag + " c4 " + e.message));
  var own = Promise.reject(1); own.then = function (f, g) { log.push(tag + " own-then"); return Promise.prototype.then.call(this, f, g); };
  own.catch(x => log.push(tag + " own " + x));
  class Sub extends Promise {}
  Sub.reject(2).catch(x => log.push(tag + " sub " + x));
  Promise.prototype.catch.call({then(f, g) { log.push(tag + " obj-then " + typeof f + " " + typeof g); }}, () => 0);
}
for (var i = 0; i < 3; i++) run("r" + i);
var orig = Promise.prototype.then;
Promise.prototype.then = function (f, g) { log.push("patched"); return orig.call(this, f, g); };
run("p");
Promise.prototype.then = orig;
run("q");
`
	const want = "r0 own-then|r0 obj-then undefined function|r1 own-then|r1 obj-then undefined function|r2 own-then|r2 obj-then undefined function|patched|patched|patched|patched|patched|patched|patched|patched|patched|patched|p own-then|patched|patched|p obj-then undefined function|q own-then|q obj-then undefined function|r0 c1 r0|r0 c2 late|r0 own 1|r0 sub 2|r1 c1 r1|r1 c2 late|r1 own 1|r1 sub 2|r2 c1 r2|r2 c2 late|r2 own 1|r2 sub 2|p c1 p|p c2 late|p own 1|p sub 2|q c1 q|q c2 late|q own 1|q sub 2|r0 t 23|r0 c0 r0|r0 f r0|r0 c3 back|r0 c4 again|r1 t 27|r1 c0 r1|r1 f r1|r1 c3 back|r1 c4 again|r2 t 31|r2 c0 r2|r2 f r2|r2 c3 back|r2 c4 again|p t 35|p c0 p|p f p|p c3 back|p c4 again|q t 39|q c0 q|q f q|q c3 back|q c4 again"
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
