//go:build arm64 || amd64

package runtime

import "testing"

// TestGetPrivateKernel: reads of private fields answer in machine code (handGetPrivate) as node
// does: instance fields of a class and of its subclass, a static one on the class itself, one stamped
// on a plain object and on a function through a return override, one past 80 public properties (the
// scan's bound, handed off), and the TypeErrors of an object or null without the field. The want is
// what node v26.0.0 prints.
func TestGetPrivateKernel(t *testing.T) {
	src := `var out = ""; class A { #x = 1; #y; static #s = 5; constructor(y) { this.#y = y; } x() { return this.#x; } y() { return this.#y; } static s() { return A.#s; } static peek(o) { return o.#x; } }
class B extends A { #z = 7; z() { return this.#z + this.x(); } }
class R { constructor(o) { return o; } } class S extends R { #t = 9; constructor(o) { super(o); } static t(o) { return o.#t; } }
let n = 0; const as = [];
for (let i = 0; i < 3000; i++) { const a = new A(i); as.push(a); n += a.x() + a.y() + new B(2).z() + A.s(); }
const big = new A(3); for (let i = 0; i < 80; i++) big["p" + i] = i;
const host = {q: 1}; new S(host); const fn = function () {}; new S(fn);
const r = [n, big.y(), big.x(), as[2999].y(), S.t(host), S.t(fn)];
try { A.peek({}); } catch (e) { r.push(e.constructor.name); }
try { A.peek(null); } catch (e) { r.push(e.constructor.name); }
try { A.peek(new B(1)); r.push("ok"); } catch (e) { r.push(e.constructor.name); }
out = r.join();`
	const want = "4540500,3,1,2999,9,9,TypeError,TypeError,ok"
	if got := runToOut(t, src, false); got != want {
		t.Fatalf("bytecode %q\nnode %q", got, want)
	}
	got, census := runCensused(t, src)
	if got != want {
		t.Fatalf("baseline %q\nnode %q", got, want)
	}
	if n := census["GETPRIVATE"]; n > 20 {
		t.Fatalf("%d GETPRIVATE handed off, want at most 20", n)
	}
}
