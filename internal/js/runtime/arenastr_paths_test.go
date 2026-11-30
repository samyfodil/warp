//go:build arm64 || amd64

package runtime

import "testing"

// The paths that read strings in the arena answer as node does: object spread's keys, Map and Set over
// ropes and split surrogate pairs, string order by code unit, an error's message, a bound function's
// name, computed keys made of ropes and numbers, and the array, typed-array and proxy forwards that only
// need a key's text for an index or "length".
const arenaStrPathsSrc = `var out = [];
const K = s => [s].join("");
let big = ""; for (let i = 0; i < 100; i++) big += "abcdefgh";
const hs = "\uD83D", ls = "\uDE00";
const spread = { ...{ a: 1, 2: "x", length: 3, [Symbol.iterator]: 0 } };
out.push(Object.keys(spread).join(), spread.length, spread[2], Object.keys({ ...[7, 8] }).join());
const m = new Map([[big, 1], [hs + ls, 2]]);
out.push(m.get("abcdefgh".repeat(100)), m.get("\u{1F600}"), m.has(hs), new Set([big, "abcdefgh".repeat(100)]).size);
out.push("\uFFFF" < "\u{1F600}", "\u{1F600}" < "\uFFFF", "abc" < "abd", "\u00e9" > "e", big < big + "a", (hs + ls) <= "\u{1F600}");
const msg = "m" + big;
out.push(new Error(msg).message === msg, new Error(42).message, new TypeError(K("t")).message);
function foo() {}
const g = function () {}; Object.defineProperty(g, "name", { value: "n" + big.slice(0, 3) + "\u{1F600}" });
const h = function () {}; Object.defineProperty(h, "name", { value: 7 });
out.push(foo.bind().name, g.bind().name, h.bind().name === "bound ");
const o = {}; o[big] = "rope"; o[1.5] = "num"; o[-0] = "zero"; o[2 ** 40] = "wide";
out.push(o["abcdefgh".repeat(100)], o["1.5"], o["0"], o["1099511627776"], Object.keys(o).length);
const arr = [1, 2];
out.push(Object.prototype.hasOwnProperty.call(arr, K("length")), arr.hasOwnProperty(K("1")), arr.hasOwnProperty(K("5")), arr.hasOwnProperty(K("x")));
const pa = new Proxy([1, 2], {});
out.push(Object.getOwnPropertyDescriptor(pa, K("1")).value, Object.getOwnPropertyDescriptor(pa, K("length")).value, Object.getOwnPropertyDescriptor(pa, K("zz")));
const target = []; const ps = new Proxy(target, {});
ps[K("0")] = 5; ps[K("foo")] = 6; ps[K("length")] = 3;
out.push(target.length, target[0], target.foo);
const ta = new Uint8Array(2);
out.push(delete ta[K("x")], delete ta[K("5")], Reflect.deleteProperty(ta, K("0")));
out.push(Symbol.for(big) === Symbol.for("abcdefgh".repeat(100)), Symbol.for(K("1")) === Symbol.for(1), Symbol.keyFor(Symbol.for(K("k"))), Symbol(hs + ls).description, Symbol.for("__proto__").description);
const na = "h\u00e9" + hs + ls + "x";
out.push(na.charAt(1), na.charAt(2) === hs, na.at(-1), na.at(-2) === ls, na.charAt(9), na.at(9), na[1], na[3] === ls, na[7], "abc"[-0], "abc"[1.5]);
out.push("a\u00e9b\u00e9".replace("\u00e9", "E"), "xyz".replace("q", "Q"), (hs + ls + "z").replace(ls, "L") === hs + "Lz", ("a" + hs).replace("a", ls) === ls + hs, "aaa".replace("a", "$&$&"), "ab".replace("", "-"));
const E = (n, m) => { const e = new Error("x"); e.name = n; e.message = m; return String(e); };
out.push(String(new TypeError("t\u00e9")), E(undefined, "m"), E("", "m"), E("N", ""), E("N", undefined), E(7, 1.5), E(K("A"), K("b")), Error.prototype.toString.call({}));
out.push(` + "`${1.5}|${2 ** 60}|${-0}|${1e21}|${NaN}`" + `, Reflect.has({ q: 1 }, K("q")), Reflect.get({ 3: "t" }, 3), Reflect.getOwnPropertyDescriptor([9], 0).value, Reflect.defineProperty({}, 1.5, { value: 1 }));
out.push("a-b-c".replace(/-/g, "\u{1F600}"), "x".replace(/x/, hs + ls) === "\u{1F600}", "ab".replace(/b/, "[$&" + big.slice(0, 2) + "]"), "q".replace(/q/, ""));
out = out.join("|");`

func TestArenaStringPaths(t *testing.T) {
	p := compileProgram(t, arenaStrPathsSrc)
	const want = "2,a,length|3|x|0,1|1|2|false|1|false|true|true|true|true|true|true|42|t|bound foo|bound nabc\U0001F600|true|rope|num|zero|wide|4|true|true|false|false|2|2||3|5|6|true|true|false|true|true|k|\U0001F600|__proto__|é|true|x|true|||é|true||a||aEbé|xyz|true|true|aaaa|-ab|TypeError: té|Error: m|m|N|N|7: 1.5|A: b|Error|1.5|1152921504606847000|0|1e+21|NaN|true|t|9|true|a\U0001F600b\U0001F600c|true|a[bab]|"
	for _, native := range []bool{false, true} {
		if got := runGetPropProgram(t, p, native); got != want {
			t.Fatalf("native %v:\n got %q\nwant %q", native, got, want)
		}
	}
}
