//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestReadMemberChainCache: the bytecode tier's [[Get]] (readMember) answers reads past the receiver
// from the chain cache, and a link that gains the name or a new prototype, a holder entry deleted or
// turned into an accessor, toJSON and then lookups added mid-run, and Object.assign's appends past a
// setter or a read-only property a link gains read what node reads.
func TestReadMemberChainCache(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"shadowed on a middle link", `class A { m() { return 2; } } class B extends A {} class C extends B {} var c = new C(), r = 0;
	for (var i = 0; i < 6; i++) { if (i == 3) B.prototype.m = function () { return 7; }; r += c.m(); } r`, "27"},
		{"absent then on Object.prototype", `var o = {a: 1}, r = 0; for (var i = 0; i < 6; i++) { if (i == 3) Object.prototype.zz = 5; r += o.zz === undefined ? 1 : o.zz; }
	delete Object.prototype.zz; r`, "18"},
		{"toJSON added to a prototype", `class A {} var a = new A(), r = ""; for (var i = 0; i < 4; i++) { if (i == 2) A.prototype.toJSON = function () { return "T"; }; r += JSON.stringify([a]); } r`, "[{}][{}][\"T\"][\"T\"]"},
		{"toJSON added to Object.prototype", `var r = ""; for (var i = 0; i < 4; i++) { if (i == 2) Object.prototype.toJSON = function () { return "O"; }; r += JSON.stringify({x: [1]}); }
	delete Object.prototype.toJSON; r`, "{\"x\":[1]}{\"x\":[1]}\"O\"\"O\""},
		{"new prototype on a middle link", `class A { m() { return 2; } } class B extends A {} var Q = {m() { return 5; }}, b = new B(), r = 0;
	for (var i = 0; i < 6; i++) { if (i == 3) Object.setPrototypeOf(B.prototype, Q); r += b.m(); } r`, "21"},
		{"holder deleted", `class A {} A.prototype.v = 3; class B extends A {} var b = new B(), r = 0;
	for (var i = 0; i < 6; i++) { if (i == 3) delete A.prototype.v; r += b.v === undefined ? 100 : b.v; } r`, "309"},
		{"holder turned accessor", `class A {} A.prototype.v = 3; class B extends A {} var b = new B(), r = 0;
	for (var i = 0; i < 6; i++) { if (i == 3) Object.defineProperty(A.prototype, "v", {get() { return 7; }}); r += b.v; } r`, "30"},
		{"then on plain values", `var log = []; async function f(v) { return await v; } var vals = [{}, {a: 1}, []];
	for (var i = 0; i < 3; i++) f(vals[i]); Object.prototype.then = undefined; delete Object.prototype.then; typeof Object.prototype.then`, "undefined"},
		{"array absent then Array.prototype", `var a = [1], r = 0; for (var i = 0; i < 6; i++) { if (i == 3) Array.prototype.zz = 4; r += a.zz === undefined ? 1 : a.zz; }
	delete Array.prototype.zz; r`, "15"},
		{"string absent then String.prototype", `var r = 0; for (var i = 0; i < 6; i++) { if (i == 3) String.prototype.zz = 4; r += "s".zz === undefined ? 1 : "s".zz; }
	delete String.prototype.zz; r`, "15"},
		{"assign then a setter on Object.prototype", `var log = [], r = ""; for (var i = 0; i < 6; i++) { if (i == 3) Object.defineProperty(Object.prototype, "b", {set(v) { log.push(v); }, configurable: true});
	var o = Object.assign({}, {a: i, b: i}); r += Object.keys(o).join("") + ";"; } delete Object.prototype.b; r + log.length`, "ab;ab;ab;a;a;a;3"},
		{"assign then read-only on a prototype", `function P() {} var r = ""; for (var i = 0; i < 6; i++) { if (i == 3) Object.defineProperty(P.prototype, "b", {value: 9, writable: false});
	try { var o = Object.assign(new P(), {a: i, b: i}); r += o.a + "" + o.b + ";"; } catch (e) { r += e.name + ";"; } } r`, "00;11;22;TypeError;TypeError;TypeError;"},
		{"assign then a new prototype with a setter", `var log = [], S = {set b(v) { log.push(v); }}; function P() {} var r = 0;
	for (var i = 0; i < 6; i++) { if (i == 3) Object.setPrototypeOf(P.prototype, S); var o = Object.assign(new P(), {b: i}); r += o.hasOwnProperty("b") ? 1 : 0; } r + ":" + log.length`, "3:3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runGetPropProgram(t, compileProgram(t, c.src), false); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

// TestChainCacheTwoWay: two pairs (start, key) of one set both stay cached, and a third displaces the
// older of them: in a direct-mapped cache two hot lookups that hashed alike evicted each other on
// every request.
func TestChainCacheTwoWay(t *testing.T) {
	vm := New(mem.New(4<<20, 1<<16))
	ov, err := vm.newObject()
	if err != nil {
		t.Fatal(err)
	}
	start := ov.Ref()
	vm.writeU32(start, value.ObjProtoOff, 0)
	var keys []uint32
	var set *[2]chainEntry
	for i := 0; len(keys) < 3; i++ {
		k, err := vm.internPropKey(fmt.Sprintf("k%d", i))
		if err != nil {
			t.Fatal(err)
		}
		if s := vm.chainSet(start, k); set == nil || s == set {
			set = s
			keys = append(keys, k)
		}
	}
	for _, k := range keys[:2] {
		vm.chainFill(start, 0, k, 0, 0)
	}
	for i, k := range keys[:2] {
		if !vm.chainAbsent(start, k) {
			t.Errorf("pair %d of a set of two is not cached", i)
		}
	}
	vm.chainFill(start, 0, keys[2], 0, 0)
	for i, want := range []bool{false, true, true} {
		if got := vm.chainAbsent(start, keys[i]); got != want {
			t.Errorf("after a third pair of the set: pair %d cached %v, want %v", i, got, want)
		}
	}
}
