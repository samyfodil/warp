//go:build amd64 || arm64

package runtime

import "testing"

// genCallSrc resumes generators from machine code (handGenResume, docs/89) in every way a for-of
// steps them: plain yields, nested pipelines whose bodies are themselves resumed so, a return, a
// covered return whose finally runs, a throw out of a body (alone, through a pipeline, with its
// stack), a try in a body that catches, an early exit that calls return(), throw() and next() from
// Go on a frame machine code parked and the reverse, yield* (a tree walk and a delegate's return
// value), objects yielded under collection, and exits in bodies (a host call, a JS getter).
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
  log.push(sum(build(0, 60)));
}
for (let i = 0; i < 3; i++) run();`

// TestGenCallResumes steps generators from a for-of in machine code (handGenResume, handGenEnd):
// the log is the bytecode tier's, with and without a collection at every allocation, and the steps
// mostly bypass Go (genBaselineRuns counts the resumes Go drove, genCallGoEnds the ends Go made).
//
// Ablate: leave value.ForOfGenNextID out of the for-of table (installIterStepBlock), and every step
// goes through Go; give a generator's return no template (the linker), and every last step ends in Go.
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
			// Three runs step generators over 4,000 times; Go drives the resumes of a delegating park.
			t.Logf("native=%v stress=%v: %d resumes Go drove, %d ends Go made", native, stress, v.genBaselineRuns, v.genCallGoEnds)
			if native && v.genBaselineRuns > 1200 {
				t.Errorf("native=%v stress=%v: Go drove %d resumes, want most in machine code", native, stress, v.genBaselineRuns)
			}
			// A generator's return ends its last step in machine code too (the return template).
			if native && v.genCallGoEnds > 40 {
				t.Errorf("native=%v stress=%v: Go made %d ends of resumes, want most in machine code", native, stress, v.genCallGoEnds)
			}
		}
	}
}
