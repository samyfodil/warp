//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"testing"
)

// genCallSrc resumes generators from machine code (handGenResume, docs/89) in every way a for-of,
// next(v) (called, through call and apply) and yield* step them: plain yields, nested pipelines whose
// bodies are themselves resumed so, a return, a covered return whose finally runs, a throw out of a
// body (alone, through a pipeline and a yield*, from next(), with its stack), a try in a body that
// catches, an early exit that calls return(), throw() and next() from
// Go on a frame machine code parked and the reverse, yield* (a tree walk and a delegate's return
// value; return(), throw() and an early exit on a delegating park; a delegate that is not a
// generator), objects yielded under collection, exits in bodies (a host call, a JS getter), and a
// generator with an environment, which machine code does not resume.
const genCallSrc = `var log = [];
function* range(n) { for (let i = 0; i < n; i++) yield i; }
function* squares(it) { for (const x of it) yield x * x; }
function* evens(it) { for (const x of it) if (x % 2 === 0) yield x; }
function sum(it) { let s = 0; for (const x of it) s += x; return s; }
function* withReturn() { yield 1; yield 2; return 3; }
function* covered() { try { yield 1; return 5; } finally { log.push("cf"); } }
function* thrower(n) { for (let i = 0; i < n; i++) { if (i === 5) throw new Error("boom" + i); yield i; } }
function* guarded() { try { yield 1; yield 2; yield 3; } finally { log.push("fin"); } }
function* k() { let c = 0; while (true) { try { yield c; } catch (e) { c += e; } } }
function* inner() { yield 1; yield 2; return 3; }
function* outer() { const r = yield* inner(); yield r; }
function* catcher() { for (let i = 0; i < 4; i++) { try { if (i === 2) throw i; yield i; } catch (e) { yield "c" + e; } } }
function* objs(n) { for (let i = 0; i < n; i++) yield {i, s: "v" + i}; }
const holder = { get g() { return this.n * 2; }, n: 0 };
function* exits(n) { for (let i = 0; i < n; i++) { holder.n = i; yield String(i).length + holder.g + Math.max(i, 3); } }
class Tree {
  constructor(l, v, r) { this.l = l; this.v = v; this.r = r; }
  *[Symbol.iterator]() { if (this.l) yield* this.l; yield this.v; if (this.r) yield* this.r; }
}
function build(lo, hi) { if (lo >= hi) return null; const m = (lo + hi) >> 1; return new Tree(build(lo, m), m, build(m + 1, hi)); }
function* acc() { let t = 0; while (true) { const v = yield t; if (v === undefined) return t; t += v; } }
function* inner2() { try { yield "i1"; yield "i2"; yield "i3"; } finally { log.push("inner2-fin"); } }
function* outer2() { try { yield* inner2(); } finally { log.push("outer2-fin"); } }
function* dthrow() { yield 0; yield* thrower(10); }
function* toArr() { yield* [7, 8]; yield* range(2); yield* "ab"; }
function* deleg() { const v = yield* acc(); yield "got" + v; }
function mkEnv(n) { let c = 0; const bump = () => ++c; return (function* () { for (let i = 0; i < n; i++) yield bump() + i; })(); }
function run() {
  log.push(sum(range(500)));
  log.push(sum(squares(evens(range(300)))));
  let t = 0;
  for (const v of withReturn()) t = t * 10 + v;
  log.push(t);
  for (const v of covered()) log.push("cv" + v);
  try { let s = 0; for (const v of thrower(10)) s += v; } catch (e) { log.push(e.message); }
  try { sum(squares(thrower(10))); } catch (e) { log.push(e.stack.split("\n").slice(0, 6).join(";")); }
  let g = 0;
  for (const v of guarded()) { g += v; if (v === 2) break; }
  log.push(g);
  const kk = k();
  kk.next();
  const out = [];
  for (const v of kk) { out.push(v); if (v === 0) out.push(kk.throw(5).value); if (out.length > 6) break; }
  out.push(kk.next().done);
  log.push(out.join());
  t = 0;
  for (const v of outer()) t = t * 10 + v;
  log.push(t);
  log.push([...catcher()].join());
  let os = 0, ss = "";
  for (const o of objs(200)) { os += o.i; if (o.i % 50 === 0) ss += o.s; }
  log.push(os + ss);
  log.push(sum(exits(100)));
  let w = 0;
  for (let j = 0; j < 50; j++) for (const v of range(3)) w += v;
  log.push(w);
  const a = acc();
  a.next();
  let r1 = a.next(1), r2 = a.next(2);
  log.push([r1.value, r1.done, r2.value, r1 !== r2, a.next(3).value, a.next().done, a.next().value].join());
  const big = acc();
  big.next();
  for (let i = 0; i < 100; i++) big.next(i);
  log.push(big.next().value);
  const n = acc(), nx = n.next;
  nx.call(n); nx.call(n, 5); nx.apply(n, [6]);
  log.push(n.next(0).value);
  let ds = 0;
  for (const v of deleg()) { ds += 1; if (typeof v === "string") log.push(v); if (ds > 3) break; }
  const d = deleg(); d.next(); d.next(4); log.push(d.next(5).value, d.next().value);
  const o2 = outer2();
  log.push(o2.next().value, o2.next().value);
  log.push(JSON.stringify(o2.return(9)), JSON.stringify(o2.next()));
  for (const v of outer2()) { if (v === "i2") break; }
  const o3 = outer2(); o3.next();
  try { o3.throw(new Error("t3")); } catch (e) { log.push("o3 " + e.message); }
  try { sum(dthrow()); } catch (e) { log.push(e.stack.split("\n").slice(0, 6).join(";")); }
  try { const tt = thrower(10); for (;;) tt.next(); } catch (e) { log.push(e.stack.split("\n").slice(0, 4).join(";")); }
  log.push([...toArr()].join());
  log.push(sum(mkEnv(30)));
  const e = mkEnv(5); let es = 0; for (let i = 0; i < 7; i++) { const s = e.next(); es += s.done ? 100 : s.value; }
  log.push(es);
  log.push(sum(build(0, 60)));
}
for (let i = 0; i < 3; i++) run();`

// TestGenCallResumes steps generators from a for-of in machine code (handGenResume, handGenEnd):
// the log is the bytecode tier's, with and without a collection at every allocation, and the steps
// mostly bypass Go (genBaselineRuns counts the resumes Go drove, genCallGoEnds the ends Go made).
//
// Ablate: leave value.ForOfGenNextID out of the for-of table (installIterStepBlock), and every step
// goes through Go; give a generator's return no template (the linker), and every last step ends in Go;
// leave %GeneratorPrototype%.next without its kernel (armGenNext), or yield* without templates (the
// linker), and Go drives those steps.
func TestGenCallResumes(t *testing.T) {
	want := ""
	for _, native := range []bool{false, true} {
		for _, stress := range []bool{false, true} {
			v := drainVM(t, genCallSrc, native, stress)
			got, err := v.EvalScript(`log.join("|")`)
			if err != nil {
				t.Fatal(err)
			}
			s := v.ToString(got)
			if !native && !stress {
				want = s
				continue
			}
			if s != want {
				t.Errorf("native=%v stress=%v:\n got %s\nwant %s", native, stress, s, want)
			}
			if native {
				checkGenSteps(t, v, fmt.Sprintf("stress=%v", stress), stress)
			}
		}
	}
}

// checkGenSteps checks that genCallSrc's steps, over 5,000 from for-of, next(v) and yield*, stayed
// in machine code; stress says the run collected at every allocation Go made.
func checkGenSteps(t *testing.T, v *VM, mode string, stress bool) {
	t.Helper()
	t.Logf("%s: %d resumes Go drove, %d ends Go made", mode, v.genBaselineRuns, v.genCallGoEnds)
	// Go drives about 60 of its own accord (spreads, return(), throw(), host calls). Under stress no
	// refill batch follows the allocation buffer, and about 180 more are steps whose result object
	// found it exhausted, a number that moves with the heap's layout; handing off old cells where
	// the resume's kernels remember them gives over 700.
	most := uint64(100)
	if stress {
		most = 400
	}
	if v.genBaselineRuns > most && boundsHold() {
		t.Errorf("%s: Go drove %d resumes, want most in machine code", mode, v.genBaselineRuns)
	}
	// A generator's return ends its last step in machine code too (the return template).
	if v.genCallGoEnds > 40 {
		t.Errorf("%s: Go made %d ends of resumes, want most in machine code", mode, v.genCallGoEnds)
	}
}

// TestGenCallResumesRemembers: collections make old the generators, the steps' result objects and
// the for-of's scratch result, and machine code remembers them (docs/95) instead of handing the
// resume or its end to Go.
//
// Ablate: in handGenResume, handGenEnd or handIterNext, hand off an old unremembered cell where
// REMEMBER is.
func TestGenCallResumesRemembers(t *testing.T) {
	for _, mode := range []struct {
		name string
		opt  Option
	}{{"generational", WithGenerational()}, {"incremental", WithIncrementalMarking()}} {
		v := drainVM(t, genCallSrc, true, true, mode.opt)
		checkGenSteps(t, v, mode.name, true)
	}
}
