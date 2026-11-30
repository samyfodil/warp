//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

var fuzzValues = []string{
	`""`, `"a"`, `"abc"`, `"ABC"`, `"Hello World"`, `"héllo"`, `"😀x"`, `"aaaa"`, `"a".repeat(40)`, `("ab" + "cd").repeat(9)`,
	`"\ud800"`, `"\u0000"`, `"\"q\\\\\n\t"`, `"\u0130"`, `"\u00df"`, `"\u01c6"`, `"\u2028"`, `"\u03a3"`, `"\u0391\u03a3"`, `"a\u0301"`, `"[1,{\"a\":null}]"`,
	`0`, `1`, `-1`, `2`, `3`, `1.5`, `-0`, `NaN`, `Infinity`, `-Infinity`, `2147483648`, `4294967296`, `1e21`,
	`true`, `false`, `null`, `undefined`, `1n`, `Symbol.iterator`,
	`{}`, `[]`, `[1, 2, 3]`, `[1, "a", null, NaN]`, `new String("abc")`, `new Number(1)`, `new Map([[1, 2], ["a", 3]])`,
	`new Set([1, "a", NaN])`, `function () {}`, `{ valueOf() { return 1; } }`, `{ toString() { return "a"; } }`,
	`{ valueOf() { throw new Error("v"); } }`, `new Uint8Array(4)`, `new Proxy([], {})`, `Object.create(null)`,
}

var fuzzCalls = []struct{ name, tmpl string }{
	{"charCodeAt", `a.charCodeAt(b)`},
	{"toLowerCase", `a.toLowerCase()`},
	{"toLowerCase.call", `String.prototype.toLowerCase.call(a)`},
	{"toUpperCase", `a.toUpperCase()`},
	{"toUpperCase.call", `String.prototype.toUpperCase.call(a)`},
	{"split", `a.split(b)`},
	{"split2", `a.split(b, c)`},
	{"split0", `a.split()`},
	{"replace", `a.replace(b, c)`},
	{"replace1", `a.replace(b)`},
	{"JSON.stringify", `JSON.stringify(a)`},
	{"JSON.stringify2", `JSON.stringify(a, b)`},
	{"JSON.stringify3", `JSON.stringify(a, null, b)`},
	{"JSON.parse", `JSON.parse(a)`},
	{"startsWith", `a.startsWith(b)`},
	{"startsWith2", `a.startsWith(b, c)`},
	{"endsWith", `a.endsWith(b)`},
	{"includes", `a.includes(b)`},
	{"includes2", `a.includes(b, c)`},
	{"indexOf", `a.indexOf(b)`},
	{"indexOf2", `a.indexOf(b, c)`},
	{"lastIndexOf", `a.lastIndexOf(b)`},
	{"Map.get", `Map.prototype.get.call(a, b)`},
	{"Map.has", `Map.prototype.has.call(a, b)`},
	{"Set.has", `Set.prototype.has.call(a, b)`},
	{"Array.isArray", `Array.isArray(a)`},
	{"Math.clz32", `Math.clz32(a)`},
	{"Array.includes", `Array.prototype.includes.call(a, b)`},
	{"Array.includes2", `Array.prototype.includes.call(a, b, c)`},
	{"hasOwn", `Object.hasOwn(a, b)`},
	{"hasOwnProperty", `Object.prototype.hasOwnProperty.call(a, b)`},
	{"getPrototypeOf", `Object.getPrototypeOf(a)`},
	{"Boolean", `Boolean(a)`},
	{"String", `String(a)`},
}

func fuzzProgram(rng *rand.Rand, tmpl string, n int) string {
	var b strings.Builder
	b.WriteString("function show(v) { try { return typeof v + ':' + (typeof v === 'object' && v !== null ? Object.prototype.toString.call(v) : String(v)); } catch (e) { return 'S!' + e.name; } }\n")
	fmt.Fprintf(&b, "function f(a, b, c) { return %s; }\n", tmpl)
	b.WriteString("var out = [];\n")
	pick := func() string { return fuzzValues[rng.Intn(len(fuzzValues))] }
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "try { out.push(show(f(%s, %s, %s))); } catch (e) { out.push('E:' + (e && e.name)); }\n", pick(), pick(), pick())
	}
	b.WriteString("var r = out.join('|'); for (var i = 0; i < 60; i++) { try { f(\"warm\", \"a\", 0); f([1], 1, 0); f(new Map(), 1, 0); f(new Set(), 1, 0); } catch (e) {} }\nr")
	return b.String()
}

func TestNativeBuiltinsDifferential(t *testing.T) {
	for _, c := range fuzzCalls {
		t.Run(c.name, func(t *testing.T) {
			for seed := int64(0); seed < 4; seed++ {
				src := fuzzProgram(rand.New(rand.NewSource(seed)), c.tmpl, 120)
				p := compileProgram(t, src)
				want := runGetPropProgram(t, p, false)
				got := runGetPropProgram(t, p, true)
				if got != want {
					gs, ws := strings.Split(got, "|"), strings.Split(want, "|")
					for i := range ws {
						if i >= len(gs) || gs[i] != ws[i] {
							g := "<missing>"
							if i < len(gs) {
								g = gs[i]
							}
							t.Fatalf("seed %d call %d: native %q, bytecode %q", seed, i, g, ws[i])
						}
					}
					t.Fatalf("seed %d: native %q, bytecode %q", seed, got, want)
				}
			}
		})
	}
}

// TestNativeMapProbes: Map.prototype.get/has from machine code answer what the bytecode tier answers
// over a map holding every kind of key (NaN, -0, equal strings in different cells, objects, symbols,
// big maps past a rehash, deleted keys), with garbage made between the probes.
func TestNativeMapProbes(t *testing.T) {
	for _, mapTmpl := range []string{"m.get(k)", "m.has(k)", "Map.prototype.get.call(m, k)", "s.has(k)", "Array.isArray(k)"} {
		t.Run(mapTmpl, func(t *testing.T) {
			src := `var o1 = {}, o2 = [], sy = Symbol("s"), fn = function () {};
var keys = [0, -0, 1, -1, 1.5, NaN, Infinity, "", "a", "ab" + "c", "abc", "x".repeat(40), "é", "😀", true, false, null, undefined, 10n, o1, o2, sy, fn, new String("a")];
var m = new Map(), s = new Set();
for (var i = 0; i < keys.length; i++) { m.set(keys[i], "v" + i); s.add(keys[i]); }
for (var i = 0; i < 300; i++) { m.set("k" + i, i); m.set(i + 0.5, i); s.add("k" + i); }
for (var i = 0; i < 300; i += 3) { m.delete("k" + i); s.delete("k" + i); }
m.delete(1); s.delete(1); m.delete(o1); s.delete(o1);
function f(m, s, k) { return ` + mapTmpl + `; }
function show(v) { return typeof v + ":" + String(v); }
var probes = keys.concat(["k0", "k1", "k299", "k300", 0.5, 299.5, "ab" + "c", "x".repeat(40), "xyz", {}, []]);
var out = [];
for (var round = 0; round < 40; round++) {
  var junk = []; for (var j = 0; j < 400; j++) junk.push({ a: j, s: "j" + j + round });
  for (var i = 0; i < probes.length; i++) out.push(show(f(m, s, probes[i])));
  if (round == 20) { m.set("late", 1); s.add("late"); m.delete("k1"); }
}
out.join("|")`
			p := compileProgram(t, src)
			want := runGetPropProgram(t, p, false)
			got := runGetPropProgram(t, p, true)
			if got != want {
				t.Fatalf("native differs from bytecode:\n%.400s\n%.400s", got, want)
			}
		})
	}
}
