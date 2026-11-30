package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestWriteThroughElision exercises the v2 write-through elision LICM lever: a hot loop wholly
// inside a try (the push/pop are OUTSIDE the loop, so every loop block runs COVERED). The clone omits
// the per-iteration covered-region write-through of the danger accumulator and re-canonicalizes the
// frame in a clone-private RESPILL stub on every covered clone-leaving edge. Every case runs on all
// three tiers (bytecode = the oracle with no elision, emulator, native) and demands they agree. The
// stakes are exception-handling correctness, so the shapes drive a mid-clone throw (respill must make
// the catch observe the CURRENT accumulator), alternating danger sets, loop exits, and every REJECTED
// shape (which must still compute the right answer by running the un-elided original / bytecode).
func TestWriteThroughElision(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want value.Value
	}{
		// (headline) The DANGER-accumulator target: the catch READS s, so s is in the danger set and
		// `s = s + i` write-throughs s to its frame slot every iteration. The clone elides those stores;
		// the loop-exit trampoline respills the final s before the (still-covered) post-loop code. No
		// throw fires, so this is the pure per-iteration-elision case. sum(0..999) = 499500.
		{"danger-steady", "(function(){ var s = 0; try { for (var i = 0; i < 1000; i = i + 1) { s = s + i; } } catch (e) { s = s + 100; } return s })()", value.Number(499500)},

		// (respill correctness) A throw fires mid-clone. The elided clone reaches the covered SvcThrow via
		// a clone-private RESPILL stub that re-spills the danger set from CURRENT registers, so the catch
		// (running on the bytecode/deopt tier, reading s from the frame slot) observes the accumulated s,
		// not a stale one. Throw at i=10 fires after s+=10: sum(0..10)=55, catch s+=100 = 155.
		{"throw-mid-clone", "(function(){ var s = 0; try { for (var i = 0; i < 20; i = i + 1) { s = s + i; if (i === 10) { throw 1; } } } catch (e) { s = s + 100; } return s })()", value.Number(155)},

		// (respill correctness, deep in the clone) Throw at i=500, long after the clone took over. The
		// respill must still spill the current s. sum(0..500)=125250, catch +100 = 125350.
		{"throw-deep-clone", "(function(){ var s = 0; try { for (var i = 0; i < 1000; i = i + 1) { s = s + i; if (i === 500) { throw 1; } } } catch (e) { s = s + 100; } return s })()", value.Number(125350)},

		// (two danger regs) The catch reads BOTH s and i, so both are in the danger set and both are
		// respilled at the throw. Throw at i=15: s=sum(0..15)=120, catch s = 120 + 15 = 135.
		{"two-danger-regs", "(function(){ var s = 0; try { for (var i = 0; i < 30; i = i + 1) { s = s + i; if (i === 15) { throw 0; } } } catch (e) { s = s + i; } return s })()", value.Number(135)},

		// (loop exit is covered) Break out of the loop but STILL inside the try (hdepth unchanged): the
		// clone's break edge is a covered loop-exit → respill trampoline. sum(0..9)=45.
		{"break-in-try", "(function(){ var s = 0; try { for (var i = 0; i < 30; i = i + 1) { if (i === 10) { break; } s = s + i; } } catch (e) { s = -1; } return s })()", value.Number(45)},

		// (finally) try/finally wrapping the loop: the finally must run once after the loop. sum(0..999) +
		// 7 (finally) = 499507. (finally-wrapped loops may elide or reject — either way must be exact.)
		{"try-finally-wrap", "(function(){ var s = 0; try { for (var i = 0; i < 1000; i = i + 1) { s = s + i; } } finally { s = s + 7; } return s })()", value.Number(499507)},

		// (nested wrapping tries) Two tries both wrapping the loop (pushes both OUTSIDE). The danger set is
		// the UNION; the write-through spills it and the respill copies every span, so a throw is caught by
		// the inner handler with a canonical frame. Throw at i=8: s=sum(0..8)=36, inner catch s+=1 = 37.
		{"nested-wrap-throw", "(function(){ var s = 0; try { try { for (var i = 0; i < 20; i = i + 1) { s = s + i; if (i === 8) { throw 1; } } } catch (e) { s = s + 1; } } catch (e2) { s = s + 1000; } return s })()", value.Number(37)},

		// (REJECT: sequential tries INSIDE the loop) Two push/pop pairs in the loop body → in-loop pushes →
		// v2 rejects (and v1's count≠1 rejects too). Runs the un-elided original; must be exact.
		// sum(0..99) for each of the two adds = 9900.
		{"sequential-in-loop-reject", "(function(){ var s = 0; try { for (var i = 0; i < 100; i = i + 1) { try { s = s + i; } catch (e) {} try { s = s + i; } catch (e) {} } } catch (e) { s = -1; } return s })()", value.Number(9900)},

		// (return out of try) Return inside a covered loop — lowers via SvcTryReturn or bails; either way
		// the result is exact. return s at i=20: sum(0..20)=210.
		{"return-out", "(function(){ var s = 0; try { for (var i = 0; i < 30; i = i + 1) { s = s + i; if (i === 20) { return s; } } } catch (e) {} return -1 })()", value.Number(210)},

		// (alternating danger clean/dirty via a mid-loop covered service) A property write inside the loop
		// (o.n = ...) is a covered service (excluded block) on the miss/cold path; the clone's covered edge
		// to it respills. s is danger (catch reads it). No throw fires. sum(0..99)=4950 into both s and
		// o.n; return s + o.n = 9900.
		{"covered-service-in-loop", "(function(){ var s = 0; var o = {n: 0}; try { for (var i = 0; i < 100; i = i + 1) { s = s + i; o.n = o.n + i; } } catch (e) { s = s + o.n; } return s + o.n })()", value.Number(9900)},

		// (wt-composition regression guard) A dense-array for-of INSIDE a wrapping try: the loop is both
		// wt-eligible (s is danger — the catch reads it, so `s = s + x` write-throughs every iteration) AND
		// has a non-empty hoisted[] (the for-of guard chain: intrinsic-table + iterator identity/shape reads
		// hoist via the wt-branch's `defAt/hoisted` omission composed with wt-elision). This is the direct
		// regression guard for that composition. No throw: sum([1..10]) = 55.
		{"forof-hoistable-in-wt", "(function(){ var a=[1,2,3,4,5,6,7,8,9,10]; var s=0; try { for (var x of a) { s = s + x; } } catch (e) { s = s + 100; } return s })()", value.Number(55)},

		// (wt-composition + mid-clone throw) Same shape, but a throw fires after the clone (with the hoisted
		// guard chain) has taken over: the respill must re-canonicalize s from CURRENT registers so the catch
		// observes it, AND the hoisted iterator identity/shape reads must not corrupt the deopt. Throw when
		// x===7: sum([1..7]) = 28, catch s += 100 = 128.
		{"forof-hoistable-in-wt-throw", "(function(){ var a=[1,2,3,4,5,6,7,8,9,10]; var s=0; try { for (var x of a) { s = s + x; if (x === 7) { throw 1; } } } catch (e) { s = s + 100; } return s })()", value.Number(128)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<24, 1<<18), opts...)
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
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}
