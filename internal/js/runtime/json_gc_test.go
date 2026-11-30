package runtime

// JSON.stringify runs JS (a getter, toJSON, the replacer) while it holds the document's objects, keys
// and values in Go. The collector marks them (jsonStringifier.markRoots), so the builtin lifts its hold
// on collection and the garbage that JS makes is collected during the call: Next.js serializes its
// server-component payload with a replacer, and with the hold in place the arena filled mid-call.

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// jsonGCRows are checked against node v23.11.1.
func jsonGCRows() []tierStringCase {
	return []tierStringCase{
		{"fresh", `JSON.stringify({a: [1, 2, {b: 3}], c: {d: "e"}}, function (k, v) { if (typeof v === "number" && k !== "n") return {n: v, s: "#" + v}; return v; })`,
			`{"a":[{"n":1,"s":"#1"},{"n":2,"s":"#2"},{"b":{"n":3,"s":"#3"}}],"c":{"d":"e"}}`},
		{"tojson", `function T(n) { this.n = n } T.prototype.toJSON = function (k) { return {key: k, copy: [this.n, "" + this.n + k]}; };
JSON.stringify({x: new T(1), y: [new T(2), new T(3)]})`,
			`{"x":{"key":"x","copy":[1,"1x"]},"y":[{"key":"0","copy":[2,"20"]},{"key":"1","copy":[3,"31"]}]}`},
		{"mutate", `var o = {a: {p: 1}, b: {q: 2}, c: {r: 3}};
JSON.stringify(o, function (k, v) { if (k === "a") { delete this.b; this.c = {fresh: [k, k + k]}; } return v; })`,
			`{"a":{"p":1},"c":{"fresh":["a","aa"]}}`},
		{"getters", `var o = {}; for (var i = 0; i < 50; i++) Object.defineProperty(o, "k" + i, {enumerable: true, get: function () { return {made: new Array(8).fill(1).join("")}; }});
JSON.stringify(o).length`, "1291"},
		{"held_only_by_the_stringifier", `JSON.stringify({top: 1, keep: [1]}, function (k, v) { if (k === "top") return {first: {x: [1, 2, 3].map(function (n) { return n * 2 })}, second: {y: "z".repeat(3), w: [k + "!"]}}; return v; })`,
			`{"top":{"first":{"x":[2,4,6]},"second":{"y":"zzz","w":["top!"]}},"keep":[1]}`},
		{"held_only_by_the_stringifier_array", `var done = false; JSON.stringify([5, 6], function (k, v) { if (k === "0" && !done) { done = true; return [{a: [k, k]}, {b: {c: "deep" + k}}]; } return v; })`,
			`[[{"a":["0","0"]},{"b":{"c":"deep0"}}],6]`},
		{"proxy", `var p = new Proxy({a: 1, b: {c: 2}}, {get: function (t, k) { return typeof t[k] === "object" ? {wrapped: t[k]} : t[k]; }});
JSON.stringify(p)`, `{"a":1,"b":{"wrapped":{"c":2}}}`},
	}
}

// TestJSONStringifyGCStress collects at every safe point inside the JS the rows run from
// JSON.stringify, with the swept memory poisoned, on both tiers. In the held_only rows the replacer
// makes an object whose first member is serialized, running the replacer on it, while nothing but the
// stringifier holds the object and its second member.
//
// Ablate: drop the jsonActive loop from markRootSet, and the rows read freed cells.
func TestJSONStringifyGCStress(t *testing.T) {
	for _, native := range []bool{false, true} {
		for _, tc := range jsonGCRows() {
			name := tc.name + "/bytecode"
			if native {
				name = tc.name + "/native"
			}
			t.Run(name, func(t *testing.T) {
				p := compileProgram(t, tc.src)
				opts := []Option{}
				if native {
					opts = append(opts, WithNative())
				}
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				v.mem.SetGCStress(true)
				v.mem.SetSweepPoison(true)
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				if s := v.ToString(got); s != tc.want {
					t.Fatalf("got %q, want %q", s, tc.want)
				}
			})
		}
	}
}

// TestJSONStringifyCollectsDuringTheCall: a replacer that makes about 40 MB of garbage over a 470 KB
// document finishes in a 16 MB arena, which it can only if the garbage is collected while
// JSON.stringify runs.
//
// Ablate: drop the hostLifted++/-- around the serialization, and the run fails with the arena full.
func TestJSONStringifyCollectsDuringTheCall(t *testing.T) {
	src := `var big = []; for (var i = 0; i < 20000; i++) big.push({a: i, b: "x" + i});
var s = JSON.stringify(big, function (k, v) { var g = new Array(64).fill(k); return v; }); s.length + ":" + s.slice(0, 40)`
	want := `477781:[{"a":0,"b":"x0"},{"a":1,"b":"x1"},{"a":`
	for _, native := range []bool{false, true} {
		p := compileProgram(t, src)
		opts := []Option{}
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(16<<20, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("native=%v: %v", native, err)
		}
		if s := v.ToString(got); !strings.HasPrefix(s, want) {
			t.Fatalf("native=%v: got %q, want %q", native, s, want)
		}
	}
}
