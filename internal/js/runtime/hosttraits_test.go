//go:build arm64 || amd64

package runtime

import "testing"

// TestHostTraits: the calls answered without running their builtin give what running it gives, as V8
// does: Function.prototype.call bound to a function (uncurryThis) forwards, its TypeError for a
// non-callable intact, an empty-argument bound function calls its target with the bound this, and a
// @@species getter or an iterator's @@iterator answers its receiver.
func TestHostTraits(t *testing.T) {
	src := `var r = [];
var push = Function.prototype.call.bind(Array.prototype.push), slice = Function.prototype.call.bind(Array.prototype.slice);
var a = [1]; r.push(push(a, 2, 3), a.join(""), slice([4, 5, 6], 1).join(""));
var callObj = Function.prototype.call.bind({}); try { callObj(); } catch (e) { r.push(e.constructor.name); }
var bound = function (x, y) { return [this.k, x, y].join(""); }.bind({k: "K"}, "x"); r.push(bound("y"));
var self = function () { return this === undefined ? "u" : typeof this; }; r.push(Function.prototype.call.bind(self)(5), Function.prototype.call.bind(self)());
class MyArr extends Array {} r.push(MyArr.from([1, 2]).map(x => x) instanceof MyArr, Array[Symbol.species] === Array, MyArr[Symbol.species] === MyArr);
class P2 extends Promise {} r.push(P2.resolve(1).then(x => x) instanceof P2, Promise[Symbol.species] === Promise);
var it = [7, 8][Symbol.iterator](); r.push(it[Symbol.iterator]() === it, Object.getOwnPropertyDescriptor(Map, Symbol.species).get.call(5));
var up = Function.prototype.call.bind(String.prototype.toUpperCase), bx = function (v, i) { return this.p + v + i; }.bind({p: "P"});
r.push(Array.prototype.map.call({length: 2, 0: "a", 1: "b"}, up).join(""), Array.prototype.map.call({length: 2, 0: "a", 1: "b"}, bx).join(""));
var callArr = Function.prototype.call.bind([].concat); try { Array.prototype.map.call({length: 1, 0: 1}, Function.prototype.call.bind({})); } catch (e) { r.push(e.constructor.name); }
var out; Promise.resolve("ab").then(up).then(v => { r.push(v); out = r.join(","); });`
	const want = "3,123,56,TypeError,Kxy,object,object,true,true,true,true,true,true,5,AB,Pa0Pb1,TypeError,AB"
	for _, native := range []bool{false, true} {
		if got := runToOut(t, src, native); got != want {
			t.Fatalf("native=%v: %q, want %q", native, got, want)
		}
	}
}
