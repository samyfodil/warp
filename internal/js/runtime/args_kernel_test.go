//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestArgumentsKernel: a strict callee's arguments object, and a sloppy callee's with no parameters,
// born in the call kernel give what the bytecode tier gives, and node: the length, the indexes, the
// brand, enumeration, spreading, the property descriptors, @@iterator, a strict callee's callee poison
// and a sloppy one's function, writes and deletes that leave the parameters alone, objects that outlive
// the call through collections, apply forwarding and class methods; a mapped callee and more arguments
// than the direct block holds take the bytecode tier's call. The `want` is what node v26.0.0 prints;
// calls lists the calls a case of JavaScript callees alone may hand off (-1: it calls builtins).
func TestArgumentsKernel(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		calls           int
	}{
		{"shape", `var out = ""; function f() { "use strict"; return [arguments.length, arguments[0], arguments[1], typeof arguments[2], Object.prototype.toString.call(arguments),
				JSON.stringify(arguments), Object.keys(arguments).join(), [...arguments].join(), Array.from(arguments).length, arguments[Symbol.iterator] === [].values].join("|"); }
			for (var i = 0; i < 3; i++) out = [f(), f(i), f(i, "b"), f(1, 2, 3, 4, 5), f(1, 2, 3, 4, 5, 6)].join(";");`,
			"0|||undefined|[object Arguments]|{}|||0|true;1|2||undefined|[object Arguments]|{\"0\":2}|0|2|1|true;2|2|b|undefined|[object Arguments]|{\"0\":2,\"1\":\"b\"}|0,1|2,b|2|true;5|1|2|number|[object Arguments]|{\"0\":1,\"1\":2,\"2\":3,\"3\":4,\"4\":5}|0,1,2,3,4|1,2,3,4,5|5|true;6|1|2|number|[object Arguments]|{\"0\":1,\"1\":2,\"2\":3,\"3\":4,\"4\":5,\"5\":6}|0,1,2,3,4,5|1,2,3,4,5,6|6|true", -1},
		{"descriptors", `var out = ""; function f(a) { "use strict"; const d = (k) => { const x = Object.getOwnPropertyDescriptor(arguments, k); return [x.writable, x.enumerable, x.configurable, typeof x.get, x.get === x.set].join(); };
				let e = ""; try { arguments.callee; } catch (err) { e = err.constructor.name; } arguments[0] = 9; const n = arguments.length; arguments.length = 7; delete arguments[1];
				return [d("length"), d(0), d("callee"), e, a, arguments[0], n, arguments.length, 1 in arguments, Object.getOwnPropertyNames(arguments).join()].join("|"); }
			for (var i = 0; i < 3; i++) out = f(1, 2);`,
			"true,false,true,undefined,true|true,true,true,undefined,true|,false,false,function,true|TypeError|1|9|2|7|false|0,length,callee", -1},
		{"sloppy", `var out = ""; function h() { return [arguments.callee === h, arguments.length, arguments[0], this === globalThis, Object.getOwnPropertyDescriptor(arguments, "callee").enumerable].join(); }
			function m(a) { arguments[0] = 5; return a; } for (var i = 0; i < 3; i++) out = h(i, 2) + ";" + h() + ";" + m(1);`,
			"true,2,2,true,false;true,0,,true,false;5", -1},
		{"outlives the call", `var out = 0; function keep() { "use strict"; return arguments; } function f() { const a = []; for (let i = 0; i < 2000; i++) a.push(keep(i, {i}, "s" + i));
				let s = 0; for (const x of a) s += x[0] + x[1].i + x.length + x[2].length; return s; } for (var i = 0; i < 20; i++) out += f();`,
			"80257800", 400},
		{"forwarding and methods", `var out = ""; function tgt(a, b) { return a * 10 + b; } function fw() { "use strict"; return tgt.apply(this, arguments); }
			class C { m() { return arguments.length + ":" + arguments[0]; } static s() { return [...arguments].reverse().join(); } } const c = new C();
			for (var i = 0; i < 3; i++) out = [fw(1, 2), fw(3), c.m("x", 1), c.m(), C.s(1, 2, 3)].join("|");`,
			"12|NaN|2:x|0:undefined|3,2,1", -1},
		{"apply lists", `var out = ""; function tgt() { return [this === globalThis ? "g" : this.n, arguments.length, ...arguments].join(); } var o = {n: "o"};
			function ra() { "use strict"; return Reflect.apply(tgt, o, arguments); } function fa() { "use strict"; return tgt.apply(this, arguments); }
			function mapped(a, b) { a = 7; return tgt.apply(o, arguments); } function edited() { "use strict"; delete arguments[0]; return tgt.apply(o, arguments); }
			function longer() { "use strict"; arguments.length = 4; return tgt.apply(o, arguments); } function getter() { "use strict"; Object.defineProperty(arguments, 1, {get() { return "G"; }}); return tgt.apply(o, arguments); }
			for (var i = 0; i < 3; i++) out = [ra(), ra(1, 2), ra(1, 2, 3, 4, 5), ra(1, 2, 3, 4, 5, 6), fa.call(o, "x"), mapped(1, 2), edited(1, 2), longer(1), getter(1, 2)].join("|");`,
			"o,0|o,2,1,2|o,5,1,2,3,4,5|o,6,1,2,3,4,5,6|o,1,x|o,2,7,2|o,2,,2|o,4,1,,,|o,2,1,G", -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runToOut(t, c.src, false); got != c.want {
				t.Fatalf("bytecode %q\nnode %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpCall {
					n++
				}
			}
			got := runToOut(t, c.src, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q\nnode %q", got, c.want)
			}
			if c.calls >= 0 && n > c.calls && boundsHold() {
				t.Fatalf("%d calls handed off, want at most %d", n, c.calls)
			}
		})
	}
}
