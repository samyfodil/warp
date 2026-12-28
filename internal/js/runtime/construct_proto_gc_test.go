//go:build arm64 || amd64

package runtime

import "testing"

// TestConstructProtoReadSurvivesCollection constructs with a new.target proxy whose "prototype" read
// runs JS that allocates, under GC stress with sweep poison. The instance must not exist yet, or be
// held, through that read: one allocated first and held by nothing is swept, and the writes that
// follow land in freed memory.
func TestConstructProtoReadSurvivesCollection(t *testing.T) {
	const prelude = `
var P = { tag: "P" };
function churn() { var a = []; for (var k = 0; k < 64; k++) a.push({ x: "junk" + k }); return a.length }
function nt(f) {
	return new Proxy(f, { get(t, k) { if (k === "prototype") { churn(); return P } return t[k] } });
}
function check(o) { return (Object.getPrototypeOf(o) === P) + ":" + o.tag }
`
	for _, c := range []struct{ name, src, want string }{
		{"function", `function F(a, b) { this.v = a + b; this.w = { n: a } }
			var o = Reflect.construct(F, ["x", "y"], nt(function () {})); check(o) + ":" + o.v + o.w.n`, "true:P:xyx"},
		{"class", `class C { constructor(a) { this.v = a; this.w = [a, a] } }
			var o = Reflect.construct(C, ["c"], nt(function () {})); check(o) + ":" + o.v + o.w.join()`, "true:P:cc,c"},
		{"Array", `var o = Reflect.construct(Array, [1, 2, 3], nt(function () {})); Array.prototype.push.call(o, 4); check(o) + ":" + Array.prototype.join.call(o)`, "true:P:1,2,3,4"},
		{"Array length", `var o = Reflect.construct(Array, [5], nt(function () {})); o[4] = "e"; check(o) + ":" + o.length + o[4]`, "true:P:5e"},
		{"ArrayBuffer", `var o = Reflect.construct(ArrayBuffer, [8], nt(function () {})); o.v = 1; check(o) + ":" + ArrayBuffer.prototype.slice.call(o, 2).byteLength + o.v`, "true:P:61"},
		{"SharedArrayBuffer", `var o = Reflect.construct(SharedArrayBuffer, [8], nt(function () {})); o.v = 1; check(o) + ":" + o.v`, "true:P:1"},
		{"Uint8Array", `var o = Reflect.construct(Uint8Array, [4], nt(function () {})); Uint8Array.prototype.fill.call(o, 7); check(o) + ":" + Array.prototype.join.call(o)`, "true:P:7,7,7,7"},
		{"Map", `var o = Reflect.construct(Map, [], nt(function () {})); Map.prototype.set.call(o, "k", "v"); check(o) + ":" + Map.prototype.get.call(o, "k")`, "true:P:v"},
		{"Error", `var o = Reflect.construct(Error, ["m"], nt(function () {})); check(o) + ":" + o.message`, "true:P:m"},
		{"Promise", `var o = Reflect.construct(Promise, [function (r) { r(1) }], nt(function () {})); o.v = 2; check(o) + ":" + o.v`, "true:P:2"},
		{"Date", `var o = Reflect.construct(Date, [0], nt(function () {})); check(o) + ":" + Date.prototype.getTime.call(o)`, "true:P:0"},
	} {
		for _, native := range []bool{false, true} {
			name := c.name
			if native {
				name += "/native"
			}
			t.Run(name, func(t *testing.T) {
				if got, _ := runProxyProgram(t, prelude+c.src, native, true, false); got != c.want {
					t.Fatalf("got %q, want %q", got, c.want)
				}
			})
		}
	}
}
