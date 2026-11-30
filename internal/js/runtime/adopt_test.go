//go:build arm64 || amd64

package runtime

import "testing"

// TestPromiseAdoption: a promise resolved with a thenable settles on the microtask V8 settles it on,
// whether the adoption takes the shortcut (a plain promise of the realm, %Promise.prototype.then%) or
// calls then (a custom thenable, a subclass, an own constructor getter, a replaced then), and with its
// value or reason.
func TestPromiseAdoption(t *testing.T) {
	src := `var log = [];
Promise.resolve().then(() => log.push(1)).then(() => log.push(2)).then(() => log.push(3)).then(() => log.push(4)).then(() => log.push(5)).then(() => log.push(6));
new Promise(r => r(Promise.resolve("A"))).then(v => log.push("adopt" + v));
async function f() { return Promise.resolve("R"); } f().then(v => log.push("async" + v));
new Promise(r => r(Promise.reject("E"))).catch(v => log.push("rej" + v));
new Promise(r => r({ then(res) { log.push("thenable-called"); res("T"); } })).then(v => log.push("custom" + v));
class Sub extends Promise {} new Promise(r => r(Sub.resolve("S"))).then(v => log.push("sub" + v));
var own = Promise.resolve("O"); var seen = 0; Object.defineProperty(own, "constructor", { get() { seen++; return Promise; } });
new Promise(r => r(own)).then(v => log.push("own" + v + seen));
var bad = Promise.resolve("B"); bad.then = function (a, b) { log.push("then-replaced"); return Promise.prototype.then.call(this, a, b); };
new Promise(r => r(bad)).then(v => log.push("bad" + v));
var nested = new Promise(r => r(new Promise(r2 => r2(Promise.resolve("N"))))); nested.then(v => log.push("nested" + v));
var out; Promise.resolve().then(() => 0).then(() => 0).then(() => 0).then(() => 0).then(() => 0).then(() => 0).then(() => 0).then(() => { out = log.join(","); });`
	const want = "1,thenable-called,then-replaced,2,customT,3,adoptA,asyncR,rejE,subS,ownO1,badB,4,nestedN,5,6"
	for _, native := range []bool{false, true} {
		if got := runToOut(t, src, native); got != want {
			t.Fatalf("native=%v: %q, want %q", native, got, want)
		}
	}
}
