//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestAppendSpreadKernel: spreading arrays into array literals and calls in machine code
// (handAppendSpread) gives what the bytecode tier gives, and node: Number, double, object and empty
// sources, a regrown target, a target appended to after the spread, Sets with deleted keys, and with
// GC stress. A hole, an accessor element, an own @@iterator, a subclass, a string, a Map, a patched
// %ArrayIteratorPrototype%.next, Array.prototype[@@iterator], %SetIteratorPrototype%.next and
// Set.prototype[@@iterator] hand off. The `want` is what node
// v26.0.0 prints; spreads bounds the APPENDSPREADs a case hands off (a full allocation buffer hands a
// regrowth off; -1: unbounded).
func TestAppendSpreadKernel(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		spreads         int
	}{
		{"arrays", `var out = ""; function g() { return arguments.length + ":" + Array.prototype.join.call(arguments, "|"); }
			function f(i) { const o = {k: i}, s = "s" + i; let r = "";
				const nums = [1, 2, 3], dbl = [1.5, 2.5], objs = [o, s, null, undefined, true], empty = [];
				const big = []; for (let k = 0; k < 50; k++) big.push(k & 1 ? s : k);
				const a1 = [...nums, ...dbl, ...objs, ...empty]; r += a1.length + JSON.stringify(a1.slice(0, 8)) + typeof a1[5];
				const a2 = [0, ...big, 9]; r += a2.length + a2[1] + a2[2] + a2[50] + a2[51];
				const a3 = [...empty, ...empty]; a3.push(i); r += a3.length + a3[0];
				const a5 = [...dbl, ...objs]; a5[1] += 1; r += a5.join("/");
				r += g(...nums, ...objs) + g(...dbl, 7) + g(...big, ...nums).length;
				return r; }
			for (var i = 0; i < 300; i++) out = f(i);`,
			`10[1,2,3,1.5,2.5,{"k":299},"s299",null]object52s299s29993001.5/3.5/[object Object]/s299///true8:1|2|3|[object Object]|s299|||true3:1.5|2.5|7203`, 3},
		{"handed off", `var out = ""; function f(i) { let r = "";
				const a4 = [...[1, , 3]]; r += a4.length + "," + (1 in a4) + a4[1];
				const acc = [1, 2]; Object.defineProperty(acc, 0, {get() { return "got" + i; }}); r += [...acc].join();
				const own = [5]; own[Symbol.iterator] = function* () { yield "own"; }; r += [...own].join();
				class Sub extends Array {} const sub = Sub.from([4, 5]); r += [...sub].join();
				r += [..."ab", ...new Set([i, "x"]), ...new Map([[1, 2]])].join();
				if (i === 250) { const AIP = Object.getPrototypeOf([][Symbol.iterator]()); const saved = AIP.next; AIP.next = function () { return {done: true}; }; r += [...[9, 8]].length; AIP.next = saved; }
				if (i === 260) { const savedIt = Array.prototype[Symbol.iterator]; Array.prototype[Symbol.iterator] = function* () { yield "p"; }; r += [...[7, 6]].join(); Array.prototype[Symbol.iterator] = savedIt; }
				r += [...[3, 2]].join();
				return r; }
			var acc = ""; for (var i = 0; i < 300; i++) { out = f(i); if (i === 250 || i === 260) acc += out + ";"; } out = acc + out;`,
			"3,trueundefinedgot250,2own4,5a,b,250,x,1,203,2;3,trueundefinedgot260,2own4,5a,b,260,x,1,2p3,2;3,trueundefinedgot299,2own4,5a,b,299,x,1,23,2", -1},
		{"sets", `var out = ""; function g() { return arguments.length + ":" + Array.prototype.join.call(arguments, "|"); }
			function f(i) { const o = {k: i}; let r = "";
				const s1 = new Set([1, "two", o, 3.5, null]); s1.delete("two"); s1.add("five");
				const a1 = [...s1]; r += a1.length + JSON.stringify(a1);
				const big = new Set(); for (let k = 0; k < 40; k++) big.add(k & 1 ? "s" + k : k); for (let k = 0; k < 40; k += 3) big.delete(k & 1 ? "s" + k : k);
				const a2 = [0, ...big, 9]; r += a2.length + a2[1] + a2[2] + a2[a2.length - 2];
				r += [...new Set()].length + g(...s1, ...new Set([i])) + [...new Set([1, 2])].concat(3).join("");
				const nums = new Set([1, 2, 3]); const a3 = [...nums]; a3.push(4); r += a3.join("") + (a3[0] + a3[2]);
				return r; }
			for (var i = 0; i < 300; i++) out = f(i);`,
			`5[1,{"k":299},3.5,null,"five"]28s123806:1|[object Object]|3.5||five|29912312344`, 3},
		{"sets handed off", `var out = ""; function f(i) { let r = "";
				class S extends Set {} r += [...new S([1, 2])].join();
				const own = new Set([5]); own[Symbol.iterator] = function* () { yield "own"; }; r += [...own].join();
				if (i === 250) { const SIP = Object.getPrototypeOf(new Set()[Symbol.iterator]()); const saved = SIP.next; SIP.next = function () { return {done: true}; }; r += [...new Set([9, 8])].length; SIP.next = saved; }
				if (i === 260) { const saved = Set.prototype[Symbol.iterator]; Set.prototype[Symbol.iterator] = function* () { yield "p"; }; r += [...new Set([7])].join(); Set.prototype[Symbol.iterator] = saved; }
				r += [...new Set([3, 2])].join();
				return r; }
			var acc = ""; for (var i = 0; i < 300; i++) { out = f(i); if (i === 250 || i === 260) acc += out + ";"; } out = acc + out;`,
			"1,2own03,2;1,2ownp3,2;1,2own3,2", -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runToOut(t, c.src, false); got != c.want {
				t.Fatalf("bytecode %q\nnode %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpAppendSpread {
					n++
				}
			}
			got := runToOut(t, c.src, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q\nnode %q", got, c.want)
			}
			if c.spreads >= 0 && n > c.spreads && boundsHold() {
				t.Fatalf("%d APPENDSPREADs handed off, want at most %d", n, c.spreads)
			}
			if got := runToOutStress(t, c.src); got != c.want {
				t.Fatalf("native under GC stress %q\nnode %q", got, c.want)
			}
		})
	}
}

// runToOutStress is runToOut in machine code with a collection at every allocation.
func runToOutStress(t *testing.T, src string) string {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), boolOpt(true)...)
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	v.mem.SetGCStress(true)
	defer v.mem.SetGCStress(false)
	if _, err := v.Run(); err != nil {
		return "THROW: " + err.Error()
	}
	if err := v.RunJobs(); err != nil {
		return "JOBS: " + err.Error()
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	return v.ToString(value.Value(out))
}
