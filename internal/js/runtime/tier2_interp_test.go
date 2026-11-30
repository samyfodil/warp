package runtime

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// ZZ_TIER2IR=1 runs the package's tests with every function the tier-2 builder takes on the
// tier-2 IR interpreter (SetTier2InterpForTest); ZZ_TIER2IR=osr enters each at its first loop
// (SetTier2InterpOSRForTest); ZZ_TIER2IR_DUMP=1 prints each function built.
func init() {
	switch os.Getenv("ZZ_TIER2IR") {
	case "1":
		SetTier2InterpForTest(true, os.Getenv("ZZ_TIER2IR_DUMP") != "")
	case "osr":
		SetTier2InterpForTest(true, os.Getenv("ZZ_TIER2IR_DUMP") != "")
		SetTier2InterpOSRForTest(true)
	}
}

// tier2Programs are differential programs: each runs on the bytecode tier, then with every
// function on the IR interpreter, and the results must agree.
var tier2Programs = []string{
	// int32 loops, phis, overflow into doubles (a deopt), -0
	`function sum(n){ let s = 0; for (let i = 0; i < n; i++) s += i; return s }
	 let r = []; for (let k = 0; k < 6; k++) r.push(sum(10 * k)); r.push(sum(100000), sum(2.5), sum("7"), sum(null));
	 function scale(a, f){ let t = 0; for (let i = 0; i < 20; i++) { t += i * f; if (i == a) t = t | 0 } return t }
	 for (let k = 0; k < 5; k++) r.push(scale(k, 2)); r.push(scale(3, 0.5), scale(2, "3"), scale(1, 2)); String(r)`,
	`function f(a, b){ return a * b } let o = []; for (let i = 0; i < 5; i++) o.push(f(i, 3));
	 o.push(f(-1, 0)); o.push(1/f(-1, 0)); o.push(f(65536, 65536)); o.push(f(0.5, 3)); String(o)`,
	// mixed kinds: strings arrive after int32 feedback
	`function add(a, b){ return a + b } let o = []; for (let i = 0; i < 5; i++) o.push(add(i, 1));
	 o.push(add("x", 1)); o.push(add(1.5, 2)); o.push(add(2147483647, 1)); String(o)`,
	// bitwise, shifts, unsigned
	`function bits(x){ return [x & 255, x | 1, x ^ -1, x << 3, x >> 1, x >>> 0, ~x] }
	 let o = []; for (const x of [1, -7, 2147483647, -2147483648, 3.7, -0.5, 1e10]) o.push(bits(x).join(":")); String(o)`,
	// compares and branches incl. NaN
	`function cmp(a, b){ let r = 0; if (a < b) r |= 1; if (a <= b) r |= 2; if (a > b) r |= 4; if (a >= b) r |= 8;
	 if (a == b) r |= 16; if (a != b) r |= 32; if (a === b) r |= 64; if (a !== b) r |= 128; return r }
	 let o = []; for (const [a, b] of [[1,2],[2,1],[3,3],[0,-0],[NaN,1],[1.5,1.5],["a","b"],[null,undefined],[1,"1"]]) o.push(cmp(a, b)); String(o)`,
	// inlining: small monomorphic callees, depth 2, then a deopt inside the inlined body
	`function sq(x){ return x * x } function hyp(a, b){ return sq(a) + sq(b) }
	 function run(n){ let t = 0; for (let i = 0; i < n; i++) t += hyp(i, i + 1); return t }
	 let o = []; for (let k = 0; k < 5; k++) o.push(run(20)); o.push(hyp(0.5, 2)); o.push(hyp(40000, 40000)); o.push(run(30)); String(o)`,
	// a callee that changes: the callee guard deopts
	`function a1(x){ return x + 1 } function a2(x){ return x + 2 }
	 function call(f, x){ return f(x) } let o = []; for (let i = 0; i < 6; i++) o.push(call(a1, i));
	 o.push(call(a2, 10)); o.push(call(a1, 10)); String(o)`,
	// one callee code, many closures: the inlined body reads each closure's upvalues
	`function mkAdder(k){ return x => x + k } const adders = [mkAdder(1), mkAdder(2), mkAdder(3.5)];
	 function apply(f, x){ return f(x) } let o = []; for (let i = 0; i < 12; i++) o.push(apply(adders[i % 3], i));
	 o.push(apply(x => x * 100, 3), apply(adders[0], "s")); String(o)`,
	// truthiness, nullish, conditionals, generic ops between
	`function t(v){ return (v ? 1 : 0) + (v == null ? 2 : 0) + (v ?? 4) } let o = [];
	 for (const v of [0, 1, "", "x", null, undefined, NaN, {}, [], -0, 0n]) o.push(String(t(v))); String(o)`,
	// objects, properties, calls, closures (generic ops), exceptions through the interpreter
	`function mk(i){ return { a: i, b: i * 2, f(){ return this.a + this.b } } }
	 function use(n){ let s = 0; for (let i = 0; i < n; i++) { const o = mk(i); s += o.f() } return s }
	 function thrower(x){ if (x > 3) throw new Error("big " + x); return x }
	 let o = [use(10), use(20)]; try { for (let i = 0; i < 10; i++) o.push(thrower(i)) } catch (e) { o.push(e.message) } String(o)`,
	// recursion, increments, doubles, division and modulo
	`function fib(n){ return n < 2 ? n : fib(n - 1) + fib(n - 2) }
	 function m(a, b){ return [a / b, a % b, -a % b, a % -b] } let o = [fib(15)];
	 for (const [a, b] of [[7, 2], [-7, 2], [7, 0], [5.5, 2], [0, 3], [-0, 3]]) o.push(m(a, b).map(x => Object.is(x, -0) ? "-0" : x).join(":")); String(o)`,
	// loops with counters live across calls
	`function loop(n){ let a = 0, b = 1; for (let i = 0; i < n; i++) { const t = a + b; a = b; b = t % 1000003; String(i) } return a }
	 String([loop(10), loop(100), loop(1000)])`,
	// closures: boxes and upvalues, read and written, and the dead zone through an upvalue
	`function counter(){ let n = 0; return { inc(){ n++; return n }, add(k){ n += k; return n }, get(){ return n } } }
	 const c = counter(); let o = []; for (let i = 0; i < 10; i++) o.push(c.inc()); o.push(c.add(0.5), c.add("s"), c.get());
	 function outer(){ const g = () => y; let r; try { r = g() } catch (e) { r = e.name } let y = 5; return [r, g()] }
	 for (let i = 0; i < 4; i++) o.push(outer().join("/"));
	 function loopBox(n){ let fs = []; let t = 0; for (let i = 0; i < n; i++) { fs.push(() => i); t += i } return [t, fs[2]()] }
	 o.push(loopBox(5).join("/"), loopBox(7).join("/")); String(o)`,
	// try regions: throws from safe points land in the handler (in the bytecode tier) with the
	// registers the handler reads; returns inside try and finally; nested handlers
	`function tc(x){ let a = 1, b = 2; try { a = x * 2; if (x > 3) throw new Error("t" + a); b = a + 1 } catch (e) { return e.message + ":" + a + ":" + b } return a + b }
	 function tf(x){ let log = ""; try { log += "t"; if (x & 1) return log + "r"; log += "n" } finally { log += "f" } return log }
	 function nest(x){ let s = 0; for (let i = 0; i < x; i++) { try { try { if (i % 3 == 2) throw i; s += i } finally { s += 100 } } catch (e) { s -= e } } return s }
	 function loopTry(n){ let k = 0; for (let i = 0; i < n; i++) { try { k += JSON.parse("" + i) } catch (e) { k = -1 } } return k }
	 let o = []; for (let i = 0; i < 6; i++) o.push(tc(i), tf(i), nest(i), loopTry(i)); String(o)`,
	// typeof tests, string constants, strict equality over mixed kinds, bool phis
	`function kind(v){ const t = typeof v; if (typeof v === "number") return "n"; if (typeof v === "string") return v === "x" ? "X" : "s";
	   if (typeof v === "function") return "f"; if (typeof v === "object") return v === null ? "null" : "o"; if (typeof v === "undefined") return "u"; return t }
	 function flag(n){ let f = false; for (let i = 0; i < n; i++) f = !f; return f === true ? "on" : "off" }
	 function tok(c){ return c === 34 || c === 40 || c === 41 || (c >= 97 && c <= 122) }
	 let o = []; for (let i = 0; i < 4; i++) for (const v of [1, "x", "y", null, undefined, {}, kind, true, 1n, Symbol.iterator]) o.push(kind(v));
	 for (let i = 0; i < 5; i++) o.push(flag(i)); for (const c of [34, 35, 97, 123, 40, "a", 34.5]) o.push(tok(c)); String(o)`,
	// unused reads and checks that still throw or call: a dead-zone write through an upvalue, an unused
	// sum of an object whose valueOf counts
	`function w(){ var f = function(){ x = 2 }; var keep = f; var r = ""; try { f() } catch (e) { r = e.name } let x = 1; return r }
	 let calls = 0; const obj = { valueOf(){ calls++; return 1 } };
	 function dead(a, b){ let t = a + b; t = 0; return t } let o = [];
	 for (let i = 0; i < 6; i++) { o.push(w()); dead(i, i); } dead(obj, 1); dead(1, obj); o.push(calls); String(o)`,
	// a call whose result a setter on the prototype receives, in a loop (verify's bug_b_call_reexecuted.js)
	`var log = 0, made = 0;
	 var base = { set z(v) { if (++log > 50000) throw new Error("setter runaway, made=" + made); } };
	 function mk() { if (++made > 50000) throw new Error("mk runaway, log=" + log); return Object.create(base); }
	 function run() { for (var i = 0; i < 3000; i++) { var m = mk(); m.z = 1; } return i; }
	 let r; try { r = ["fn", run(), log, made] } catch (e) { r = ["ERR", e.message] } String(r)`,
	// ++/-- on various kinds
	`function inc(x){ let y = x; y++; let z = x; z--; return [y, z] } let o = [];
	 for (const x of [1, 2, 2147483647, -2147483648, 1.5, "3", null, undefined]) o.push(inc(x).join(":")); String(o)`,
}

// runTier2Program runs src on the bytecode tier, with the IR interpreter hook when on.
func runTier2Program(t *testing.T, src string, on bool) string {
	t.Helper()
	prog, err := parser.Parse("t2.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if on {
		defer SetTier2InterpForTest(true, os.Getenv("ZZ_TIER2IR_DUMP") != "")()
	}
	return runStrProgram(t, art, false)
}

// TestTier2InterpDifferential runs each program on the bytecode tier and on the tier-2 IR
// interpreter, and checks the IR actually ran (built, optimized with feedback, deopted).
func TestTier2InterpDifferential(t *testing.T) {
	defer SetTier2InterpOSRForTest(false)() // its counts are the entry builds' (ZZ_TIER2IR=osr runs TestTier2InterpOSR's way)
	b0, o0, d0, r0 := tier2Stats.built.Load(), tier2Stats.optimized.Load(), tier2Stats.deopts.Load(), tier2Stats.runs.Load()
	for i, src := range tier2Programs {
		want := runTier2Program(t, src, false)
		got := runTier2Program(t, src, true)
		if got != want {
			t.Errorf("program %d: IR %q, bytecode %q\n%s", i, got, want, src)
		}
	}
	built, opt, deopts, runs := tier2Stats.built.Load()-b0, tier2Stats.optimized.Load()-o0, tier2Stats.deopts.Load()-d0, tier2Stats.runs.Load()-r0
	t.Logf("tier2 interp: %d builds (%d with feedback), %d runs, %d deopts, %d declined, build %.1f us/function, slowest %.1f us (%v)",
		built, opt, runs, deopts, tier2Stats.declined.Load(),
		float64(tier2Stats.buildNanos.Load())/1e3/float64(max(1, tier2Stats.built.Load()+tier2Stats.declined.Load())),
		float64(tier2Stats.slowest.Load())/1e3, tier2Stats.slowestName.Load())
	if built == 0 || opt == 0 || deopts == 0 || runs == 0 {
		t.Errorf("the IR did not run as intended: built %d, optimized %d, deopts %d, runs %d", built, opt, deopts, runs)
	}
}

// TestTier2InterpOverflowSettles checks that an int32 site that overflows is rebuilt on doubles:
// the deopts stop.
func TestTier2InterpOverflowSettles(t *testing.T) {
	src := `function h(s){ let x = 7; for (let i = 0; i < s.length; i++) x = x * 31 + s.charCodeAt(i); return x }
	 let o = 0; for (let k = 0; k < 40; k++) o += h(k < 5 ? "ab" : "abcdefghijklmnop") % 1000; String(o)`
	d0 := tier2Stats.deopts.Load()
	want := runTier2Program(t, src, false)
	if got := runTier2Program(t, src, true); got != want {
		t.Fatalf("IR %q, bytecode %q", got, want)
	}
	if d := tier2Stats.deopts.Load() - d0; d > tier2MaxRebuilds+1 {
		t.Errorf("%d deopts: the overflowing site did not settle on doubles", d)
	}
}

// TestTier2InterpOSR runs the differential programs with every function entered on the IR at its
// first loop's backward jump, the code before it run by the bytecode tier.
func TestTier2InterpOSR(t *testing.T) {
	defer SetTier2InterpOSRForTest(true)()
	r0 := tier2Stats.runs.Load()
	for i, src := range tier2Programs {
		want := runTier2Program(t, src, false)
		if got := runTier2Program(t, src, true); got != want {
			t.Errorf("program %d: OSR IR %q, bytecode %q", i, got, want)
		}
	}
	if tier2Stats.runs.Load() == r0 {
		t.Error("no function ran on an OSR entry")
	}
}

// TestTier2InterpDeadline runs a loop only a deadline ends on the IR interpreter: the back edge's
// poll has to see it.
func TestTier2InterpDeadline(t *testing.T) {
	defer SetTier2InterpForTest(true, false)()
	prog, err := parser.Parse("spin.js", `function spin(){ let i = 0; while (true) i++ } spin()`)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(1<<24, 1<<18))
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	runs := tier2Stats.runs.Load()
	v.SetDeadline(time.Now().Add(200 * time.Millisecond))
	if _, err := v.Run(); !errors.Is(err, ErrDeadlineExceeded) {
		t.Fatalf("want the deadline, got %v", err)
	}
	if tier2Stats.runs.Load() == runs {
		t.Fatal("spin did not run on the IR interpreter")
	}
}
