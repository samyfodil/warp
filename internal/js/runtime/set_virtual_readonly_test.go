package runtime

import "testing"

// virtualReadonlyProtos gives prototypes whose "length" or elements are own properties held outside
// the entry chain (arrays, String wrappers). Each site of the helpers below is warmed on plain
// receivers first, so a cached append has to be refused when such a prototype turns up.
const virtualReadonlyProtos = `
const sparse = () => { const a = []; a[100000] = 1; return a };
const protos = {
	str: () => new String("ab"),
	sproto: () => String.prototype,
	deepstr: () => Object.create(Object.create(new String("ab"))),
	frozen: () => Object.freeze([1, 2]),
	rolen: () => Object.defineProperty([1, 2], "length", {writable: false}),
	roel: () => Object.defineProperty([1, 2], 0, {writable: false}),
	sparse: () => Object.freeze(sparse()),
	plain: () => [1, 2],
	aproto: () => Array.prototype,
};
function seen(make, f) {
	const r = new Set();
	for (let i = 0; i < 30; i++) {
		const o = make();
		try { const x = f(o); r.add((x === undefined ? "" : x + " ") + (Object.getOwnPropertyNames(o).join() || "-")) }
		catch (e) { r.add(e.constructor.name) }
	}
	return [...r].join("/");
}
function table(f, recv) {
	for (let i = 0; i < 30; i++) f({});
	return Object.keys(protos).map(n => {
		const p = protos[n]();
		return n + "=" + seen(() => recv(p), f);
	}).join(";");
}
const child = p => Object.create(p);
const arr = p => Object.setPrototypeOf([], p);
`

// TestSetHonoursVirtualReadonlyOnChain is OrdinarySet (ECMA-262 10.1.9.2) meeting a non-writable
// "length" or index up the prototype chain: no own property, a TypeError in strict code. Every want
// is node v23's.
func TestSetHonoursVirtualReadonlyOnChain(t *testing.T) {
	const lengthSloppy = "str=-;sproto=-;deepstr=-;frozen=-;rolen=-;roel=length;sparse=-;plain=length;aproto=length"
	const lengthStrict = "str=TypeError;sproto=TypeError;deepstr=TypeError;frozen=TypeError;rolen=TypeError;roel=length;sparse=TypeError;plain=length;aproto=length"
	const indexSloppy = "str=-;sproto=0;deepstr=-;frozen=-;rolen=0;roel=-;sparse=0;plain=0;aproto=0"
	const indexStrict = "str=TypeError;sproto=0;deepstr=TypeError;frozen=TypeError;rolen=0;roel=TypeError;sparse=0;plain=0;aproto=0"
	for _, c := range []struct{ name, src, want string }{
		{"named length", `table(o => { o.length = 5 }, child)`, lengthSloppy},
		{"named length strict", `table(o => { "use strict"; o.length = 5 }, child)`, lengthStrict},
		{"computed length", `const k = ["len", "gth"].join(""); table(o => { o[k] = 5 }, child)`, lengthSloppy},
		{"computed length strict", `const k = ["len", "gth"].join(""); table(o => { "use strict"; o[k] = 5 }, child)`, lengthStrict},
		{"reflect length", `table(o => Reflect.set(o, "length", 5), child)`,
			"str=false -;sproto=false -;deepstr=false -;frozen=false -;rolen=false -;roel=true length;sparse=false -;plain=true length;aproto=true length"},
		{"number index", `table(o => { o[0] = 5 }, child)`, indexSloppy},
		{"number index strict", `table(o => { "use strict"; o[0] = 5 }, child)`, indexStrict},
		{"string index strict", `const k = String(0); table(o => { "use strict"; o[k] = 5 }, child)`, indexStrict},
		{"reflect index", `table(o => Reflect.set(o, "0", 5), child)`,
			"str=false -;sproto=true 0;deepstr=false -;frozen=false -;rolen=true 0;roel=false -;sparse=true 0;plain=true 0;aproto=true 0"},
		{"index past length", `table(o => { "use strict"; o[5] = 5 }, child)`,
			"str=5;sproto=5;deepstr=5;frozen=5;rolen=5;roel=5;sparse=5;plain=5;aproto=5"},
		{"sparse index", `table(o => { "use strict"; o[100000] = 5 }, child)`,
			"str=100000;sproto=100000;deepstr=100000;frozen=100000;rolen=100000;roel=100000;sparse=TypeError;plain=100000;aproto=100000"},
		{"array receiver index strict", `table(o => { "use strict"; o[0] = 5 }, arr)`,
			"str=TypeError;sproto=0,length;deepstr=TypeError;frozen=TypeError;rolen=0,length;roel=TypeError;sparse=0,length;plain=0,length;aproto=0,length"},
		{"Object.assign length", `table(o => { Object.assign(o, {length: 9}) }, child)`,
			"str=TypeError;sproto=TypeError;deepstr=TypeError;frozen=TypeError;rolen=TypeError;roel=length;sparse=TypeError;plain=length;aproto=length"},
		{"Array.prototype.push", `table(o => { Array.prototype.push.call(o, 9) }, child)`,
			"str=TypeError;sproto=TypeError;deepstr=TypeError;frozen=TypeError;rolen=TypeError;roel=2,length;sparse=TypeError;plain=2,length;aproto=0,length"},
		{"constructor", `const r = [];
			for (const n of ["plain", "str", "frozen", "rolen"]) {
				function C() { this.length = 5; this.k = 1 }
				C.prototype = protos[n]();
				class D { constructor() { this.length = 5; this.k = 1 } }
				Object.setPrototypeOf(D.prototype, protos[n]());
				r.push(n + "=" + seen(() => new C(), o => o.length) + "," + seen(() => { try { return new D() } catch (e) { return {[e.constructor.name]: 1} } }, o => {}));
			}
			r.join(";")`,
			"plain=5 length,k,length,k;str=2 k,TypeError;frozen=2 k,TypeError;rolen=2 k,TypeError"},
		{"message", `const o = Object.create(Object.freeze([1])); let m;
			try { (() => { "use strict"; o.length = 5 })() } catch (e) { m = e.message } m`,
			"Cannot assign to read only property 'length' of object '[object Object]'"},

		// [[Set]] with the virtual property on the Receiver itself: only its value is redefined.
		{"receiver array length", `const a = [1, 2, 3]; Reflect.set({}, "length", 1, a) + " " + a`, "true 1"},
		{"receiver sealed element", `const a = Object.seal([1, 2]); Reflect.set({}, "1", 9, a) + " " + a`, "true 1,9"},
		{"super onto sealed element", `const a = Object.seal([1, 2]);
			const h = {m() { "use strict"; super[1] = 9 }}; h.m.call(a); String(a)`, "1,9"},
		{"Reflect.set of an array's own length", `const a = [1, 2, 3]; Reflect.set(a, "length", 1) + " " + a`, "true 1"},
		{"receiver frozen element", `const a = Object.freeze([1, 2]); Reflect.set({}, "1", 9, a) + " " + a`, "false 1,2"},
		{"receiver String length", `String(Reflect.set({}, "length", 1, new String("ab")))`, "false"},
		{"receiver sparse length", `const a = sparse(); Reflect.set({}, "length", 1, a) + " " + a.length`, "true 1"},
	} {
		for _, tier := range []string{"bytecode", "native", "tier2"} {
			var opts []Option
			restore := func() {}
			if tier != "bytecode" {
				opts = []Option{WithNative()}
			}
			if tier == "tier2" {
				restore = SetTier2ForTest("b", 2)
			}
			if got := evalStrTier(t, virtualReadonlyProtos+c.src, opts...); got != c.want {
				t.Errorf("%s [%s]:\n got %q\nwant %q", c.name, tier, got, c.want)
			}
			restore()
		}
	}
}
