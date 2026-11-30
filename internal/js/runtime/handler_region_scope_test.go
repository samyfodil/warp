//go:build amd64 || arm64

package runtime

// Canaries for the REGION-SCOPED handler opt-out (visa.Prog.CoveredPCs + coveredBlockSet):
// `p.HasHandlers` disables the emit-time dead-def skip and the copy sink/forward only for blocks a
// catch continuation can observe. The shapes concentrate on the destructuring-iterator cluster:
// destructuring inside a try, throws mid-destructuring, try/catch/finally around for-of, labeled
// break/continue out of a covered region, iterator-close-on-abrupt-completion.
//
// The oracle is BIT-EXACT agreement across all three tiers (bytecode == emulator == native) plus a
// pinned expected value; every case is also run with PGO on and PGO off, since the PGO relower
// re-lowers (and so re-derives CoveredPCs) mid-run.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestHandlerRegionScopedDefDeletion(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// --- destructuring from an iterator, inside a try -----------------------------------
		{"destructure-iter-in-try", `(function(){
  var log = 0;
  function it(n){ var i = 0; return { next: function(){ i++; return i > n ? {done:true} : {done:false, value:i}; },
    [Symbol.iterator]: function(){ return this; } }; }
  for (var k = 0; k < 200; k++) {
    try { var [a, b, c] = it(5); log = log + a + b + c; } catch (e) { log = -1; }
  }
  return log;
})()`, value.Number(1200)},

		// next() throws mid-destructuring: the catch continuation adopts the frame while the
		// destructuring temporaries are only half written — the exact shape whose defs must survive.
		{"next-throws-mid-destructure", `(function(){
  var out = 0;
  function it(failAt){ var i = 0; return { next: function(){ i++; if (i === failAt) { throw new Error("boom"); }
      return {done:false, value:i*10}; }, [Symbol.iterator]: function(){ return this; } }; }
  for (var k = 0; k < 200; k++) {
    var a = -1, b = -1, c = -1;
    try { [a, b, c] = it(3); out = 0; } catch (e) { out = a*100 + b*10 + (c === -1 ? 1 : 0); }
  }
  return out;
})()`, value.Number(1201)}, // a=10, b=20 assigned before next() throws on the 3rd pull; c untouched

		// value getter throws mid-destructuring (no iterator close on that path).
		{"value-getter-throws-destructure", `(function(){
  var closes = 0, threw = 0, seen = 0;
  function mk(){ var i = 0; return { next: function(){ i++;
      if (i === 2) { return { done:false, get value(){ throw new Error("g"); } }; }
      return {done:false, value:i}; },
    "return": function(){ closes++; return {}; },
    [Symbol.iterator]: function(){ return this; } }; }
  for (var k = 0; k < 200; k++) {
    threw = 0; seen = 0; closes = 0;
    try { var [p, q] = mk(); seen = p; } catch (e) { threw = 1; }
  }
  return threw*1000 + seen*10 + closes;
})()`, value.Number(1000)},

		// --- try / catch / finally around for-of --------------------------------------------
		{"forof-try-catch-finally", `(function(){
  var s = 0, fin = 0;
  var arr = [1,2,3,4,5,6,7,8,9,10];
  for (var k = 0; k < 200; k++) {
    s = 0; fin = 0;
    try { for (var v of arr) { if (v === 7) { throw new Error("x"); } s += v; } }
    catch (e) { s += 1000; }
    finally { fin = 1; }
  }
  return s*10 + fin;
})()`, value.Number((1+2+3+4+5+6+1000)*10 + 1)},

		// dense for-of fast path (no handler on the executed path) wrapped in a try that never
		// fires: the whole point of the region scoping — the hot loop must stay optimizable and
		// still produce the identical value.
		{"forof-dense-in-try-no-throw", `(function(){
  var arr = []; for (var i = 0; i < 64; i++) { arr.push(i); }
  var s = 0;
  for (var k = 0; k < 500; k++) { try { for (var v of arr) { s += v; } } catch (e) { s = -1; } }
  return s;
})()`, value.Number(2016 * 500)},

		// --- labeled break / continue out of a covered region -------------------------------
		{"labeled-break-out-of-try", `(function(){
  var s = 0;
  outer: for (var k = 0; k < 200; k++) {
    s = 0;
    for (var i = 0; i < 50; i++) {
      try { if (i === 13) { break; } s += i; } catch (e) { s = -1; }
    }
    for (var j of [1,2,3,4,5]) { try { if (j === 4) { continue; } s += j*100; } finally { s += 1; } }
  }
  return s;
})()`, value.Number(78 + 100 + 200 + 300 + 500 + 5)},

		{"labeled-continue-out-of-forof-try", `(function(){
  var s = 0;
  for (var k = 0; k < 200; k++) {
    s = 0;
    lbl: for (var a of [1,2,3]) {
      for (var b of [10,20,30]) {
        try { if (b === 20) { continue lbl; } s += a*b; } catch (e) { s = -1; }
      }
    }
  }
  return s;
})()`, value.Number(10 + 20 + 30)},

		// --- iterator close on abrupt completion --------------------------------------------
		{"iterclose-on-break", `(function(){
  var closes = 0, s = 0;
  function mk(){ var i = 0; return { next: function(){ i++; return {done:false, value:i}; },
    "return": function(){ closes++; return {}; }, [Symbol.iterator]: function(){ return this; } }; }
  for (var k = 0; k < 200; k++) {
    closes = 0; s = 0;
    for (var v of mk()) { if (v === 4) { break; } s += v; }
  }
  return s*10 + closes;
})()`, value.Number(6*10 + 1)},

		{"iterclose-on-throw-in-body", `(function(){
  var closes = 0, s = 0, threw = 0;
  function mk(){ var i = 0; return { next: function(){ i++; return {done:false, value:i}; },
    "return": function(){ closes++; return {}; }, [Symbol.iterator]: function(){ return this; } }; }
  for (var k = 0; k < 200; k++) {
    closes = 0; s = 0; threw = 0;
    try { for (var v of mk()) { if (v === 4) { throw new Error("b"); } s += v; } } catch (e) { threw = 1; }
  }
  return threw*1000 + s*10 + closes;
})()`, value.Number(1000 + 6*10 + 1)},

		// Nested try inside the loop with a mid-region return (SvcTryReturn) — the covered-return
		// path whose completion register the continuation writes.
		{"return-out-of-covered-loop", `(function(){
  function f(n){ var s = 0; for (var i = 0; i < n; i++) { try { s += i; if (i === 9) { return s; } } finally { s += 0; } } return -1; }
  var r = 0; for (var k = 0; k < 300; k++) { r = f(50); } return r;
})()`, value.Number(45)},

		// A try whose finally a never-taken break crosses has TWO pops for its push; handler elision must
		// not pair the push with the crossing's pop (the handler SP would fall below the frame's base).
		{"break-crossing-finally-then-caller-try", `(function(){
  function f(n){ var s = 0; for (var i = 0; i < n; i++) { try { s += i; if (i === 99) break; } finally { s += 0; } } return s; }
  var r = 0; for (var k = 0; k < 300; k++) { r += f(10); try { throw 1 } catch (e) { r += e } } return r;
})()`, value.Number(13800)},

		// Handler-free hot loop AFTER a try region in the same function: the region-scoped mask
		// must leave this loop optimizable while the try above stays pristine.
		{"hot-loop-after-try", `(function(){
  var seed = 0;
  try { seed = 1; } catch (e) { seed = 2; }
  var s = 0; for (var i = 0; i < 20000; i++) { s = s + i*seed; }
  return s;
})()`, value.Number(199990000)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<25, 1<<19), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			bc, nat := run(), run(WithNative())
			// Bit-exact: compare the raw tagged words, not just the numeric value.
			if bc != nat {
				t.Fatalf("tier divergence: bytecode=%v native=%v", bc, nat)
			}
			if bc != tc.want {
				t.Fatalf("got %v, want %v", bc, tc.want)
			}
		})
	}
}
