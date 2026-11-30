//go:build arm64 || amd64

package runtime

import "testing"

// Reads and writes through a computed string key answer as node does, the key interned or not: plain
// objects, a getter seeing a function receiver as a function, arrays' length and indices, typed
// arrays' numeric keys, a String box, proxies, an inherited getter, a frozen object in strict mode,
// and keys made at run time. An interned key that is neither "length" nor numeric reads and writes
// by its own ref, without its text.
func TestComputedStringKeys(t *testing.T) {
	p := compileProgram(t, `var out = [];
const K = s => [s].join("");
const o = { a: 1, get g() { return typeof this; }, set s(v) { this._s = v + 1; } };
out.push(o[K("a")], o[K("g")], o[K("missing")]);
o[K("s")] = 4; o[K("b")] = 2; out.push(o._s, o.b, o[K("b")]);
const f = function () {};
Object.defineProperty(Function.prototype, K("xy"), { get() { return typeof this; }, configurable: true });
out.push(f[K("xy")], f["x" + "y"], f.xy);
const arr = [5, 6, 7];
out.push(arr[K("length")], arr[K("1")], arr[K("x")]);
arr[K("length")] = 1; arr[K("3")] = 9; out.push(arr.length, arr.join());
const ta = new Uint8Array(2);
ta[K("1")] = 300; ta[K("-0")] = 7; ta[K("foo")] = 3; out.push(ta[1], ta[K("-0")], ta.foo, ta[K("foo")]);
const str = new String("ab");
out.push(str[K("length")], str[K("1")]);
str[K("0")] = "z"; out.push(str[0]);
const p = new Proxy({}, { get(t, k) { return "P:" + String(k); }, set(t, k, v) { t[k] = v * 2; return true; } });
out.push(p[K("q")]);
const target = {}; const p2 = new Proxy(target, { set(t, k, v) { t[k] = v * 2; return true; } });
p2[K("w")] = 5; out.push(target.w);
const proto = { get inh() { return this.tag; } };
const child = Object.create(proto); child.tag = "c"; out.push(child[K("inh")]);
const frozen = Object.freeze({ z: 1 });
try { (function () { "use strict"; frozen[K("z")] = 2; })(); } catch (e) { out.push(e.constructor.name); }
out.push(frozen.z);
const dyn = {}; for (let i = 0; i < 5; i++) dyn["k" + i] = i; out.push(Object.keys(dyn).join(), dyn["k" + 3]);
out = out.join("|");`)
	const want = "1|object||5|2|2|function|function|function|3|6||4|5,,,9|44||3|3|2|b|a|P:q|10|c|TypeError|1|k0,k1,k2,k3,k4|3"
	for _, native := range []bool{false, true} {
		if got := runGetPropProgram(t, p, native); got != want {
			t.Fatalf("native %v:\n got %q\nwant %q", native, got, want)
		}
	}
}

// hasOwnProperty, Object.hasOwn, Reflect.has, in, Reflect.get, a for-in that deletes ahead and
// Object.values/entries answer as node does for interned keys and keys made at run time, on a plain
// object, an array, a typed array, a String box, an inherited name and a proxy: a key found by its
// text answers from its interned ref.
func TestComputedKeysOwnAndHas(t *testing.T) {
	p := compileProgram(t, `var out = [];
const K = s => [s].join("");
const o = { a: 1, b: 2 }, arr = [1, 2], ta = new Uint8Array(2), sw = new String("ab");
const proto = { inh: 1 }, child = Object.create(proto); child.own = 1;
const px = new Proxy({ x: 1 }, { has(t, k) { return k === "x"; }, getOwnPropertyDescriptor(t, k) { return k === "x" ? { value: 1, configurable: true, enumerable: true } : undefined; }, get(t, k, r) { return "P" + String(k); } });
for (const k of ["a", K("a"), K("zz"), K("length"), K("0"), K("2"), K("own"), K("inh"), K("x"), K("-0")]) {
  out.push([o, arr, ta, sw, child, px].map(t => [
    Object.prototype.hasOwnProperty.call(t, k), Object.hasOwn(t, k), Reflect.has(t, k), k in t,
  ].map(Number).join("")).join(" ") + ":" + [o, arr, ta, sw, child].map(t => String(Reflect.get(t, k))).join(","));
}
out.push(String(Reflect.get(px, K("q"))));
const fi = { p: 1, q: 2, r: 3 }; const seen = [];
for (const k in fi) { seen.push(k); if (k === "p") delete fi[K("q")]; }
out.push(seen.join());
const vals = { [K("m")]: 1, n: 2, 3: "t" }; out.push(Object.values(vals).join(), JSON.stringify(Object.entries(vals)));
out = out.join("|");`)
	const want = `1111 0000 0000 0000 0000 0000:1,undefined,undefined,undefined,undefined|1111 0000 0000 0000 0000 0000:1,undefined,undefined,undefined,undefined|0000 0000 0000 0000 0000 0000:undefined,undefined,undefined,undefined,undefined|0000 1111 0011 1111 0000 0000:undefined,2,2,2,undefined|0000 1111 1111 1111 0000 0000:undefined,1,0,a,undefined|0000 0000 0000 0000 0000 0000:undefined,undefined,undefined,undefined,undefined|0000 0000 0000 0000 1111 0000:undefined,undefined,undefined,undefined,1|0000 0000 0000 0000 0011 0000:undefined,undefined,undefined,undefined,1|0000 0000 0000 0000 0000 1111:undefined,undefined,undefined,undefined,undefined|0000 0000 0000 0000 0000 0000:undefined,undefined,undefined,undefined,undefined|Pq|p,r|t,1,2|[["3","t"],["m",1],["n",2]]`
	for _, native := range []bool{false, true} {
		if got := runGetPropProgram(t, p, native); got != want {
			t.Fatalf("native %v:\n got %q\nwant %q", native, got, want)
		}
	}
}
