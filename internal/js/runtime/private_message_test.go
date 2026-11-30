package runtime

import "testing"

// privateMessageClasses declares the classes the rows below reach into.
const privateMessageClasses = `class A { #x = 1; #m() {} get #g() { return 1 } set #s(v) {} static #sx = 1; static #sm() {}
  static rx(o) { return o.#x } static wx(o) { o.#x = 2 } static cm(o) { return o.#m() } static rm(o) { return o.#m }
  static wm(o) { o.#m = 1 } static rg(o) { return o.#g } static wg(o) { o.#g = 1 } static rs(o) { return o.#s }
  static ws(o) { o.#s = 1 } static has(o) { return #x in o } static rsx(o) { return o.#sx } static csm(o) { return o.#sm() }
  static inc(o) { o.#x++ } static cmp(o) { o.#x += 1 } static dstr(o) { ({ a: o.#x } = { a: 1 }) } }
const B = class { #p = 1; static rp(o) { return o.#p } #q() {} static cq(o) { return o.#q() } };
const C = class Named { #q() {} static cq(o) { return o.#q() } };
class Base { constructor(o) { return o } } class D extends Base { #f = 1; constructor(o) { super(o) } }
class E extends Base { #m() {} constructor(o) { super(o) } }
`

// A private member reached on an object without it throws V8's TypeError: the member's #name for a
// field, the class's own name for a method's brand check, a failed property access for a null or
// undefined object. Each row is node 23.11's message.
func TestPrivateMessage(t *testing.T) {
	cases := []struct{ src, want string }{
		{"A.rx({})", "TypeError: Cannot read private member #x from an object whose class did not declare it"},
		{"A.wx({})", "TypeError: Cannot write private member #x to an object whose class did not declare it"},
		{"A.cm({})", "TypeError: Receiver must be an instance of class A"},
		{"A.rm({})", "TypeError: Receiver must be an instance of class A"},
		{"A.wm(new A())", "TypeError: Private method '#m' is not writable"},
		{"A.rg({})", "TypeError: Receiver must be an instance of class A"},
		{"A.wg(new A())", "TypeError: '#g' was defined without a setter"},
		{"A.rs(new A())", "TypeError: '#s' was defined without a getter"},
		{"A.ws({})", "TypeError: Receiver must be an instance of class A"},
		{"A.has(1)", "TypeError: Cannot use 'in' operator to search for '#x' in 1"},
		{"A.has(null)", "TypeError: Cannot use 'in' operator to search for '#x' in null"},
		{"A.rsx({})", "TypeError: Cannot read private member #sx from an object whose class did not declare it"},
		{"A.csm({})", "TypeError: Receiver must be class A"},
		{"A.inc({})", "TypeError: Cannot read private member #x from an object whose class did not declare it"},
		{"A.cmp({})", "TypeError: Cannot read private member #x from an object whose class did not declare it"},
		{"A.dstr({})", "TypeError: Cannot write private member #x to an object whose class did not declare it"},
		{"B.rp({})", "TypeError: Cannot read private member #p from an object whose class did not declare it"},
		{"B.cq({})", "TypeError: Receiver must be an instance of class anonymous"},
		{"C.cq({})", "TypeError: Receiver must be an instance of class Named"},
		{"A.rx(null)", "TypeError: Cannot read properties of null (reading '#x')"},
		{"A.rx(undefined)", "TypeError: Cannot read properties of undefined (reading '#x')"},
		{"A.wx(null)", "TypeError: Cannot set properties of null (setting '#x')"},
		{"{ const o = {}; new D(o); new D(o); }", "TypeError: Cannot initialize #f twice on the same object"},
		{"{ const o = {}; new E(o); new E(o); }", "TypeError: Cannot initialize private methods of class E twice on the same object"},
	}
	for _, c := range cases {
		for _, tr := range stackTiers {
			src := privateMessageClasses + "\nvar r; try { (() => " + c.src + ")() } catch (e) { r = e.constructor.name + ': ' + e.message } r"
			if got, _ := runStackProg(t, src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.src, tr.name, got, c.want)
			}
		}
	}
}
