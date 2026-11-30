package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestHandlerElision exercises the handler-state elision LICM lever. Every case runs on all three
// tiers (bytecode = the oracle with no elision, emulator, native) and demands they agree; the shapes
// drive a mid-clone throw, alternating clean/dirty iterations, cap growth, and every REJECTED shape
// (which must still compute the right answer by running the un-elided original).
func TestHandlerElision(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want value.Value
	}{
		// (iii) The headline target: a bare try in a hot loop. 1000 iterations, so the handler cap
		// grows once cold (first push → SvcPushHandler → cap 8) and then the clone runs steadily with
		// NO push/pop maintenance. catch writes s without reading it, so s is NOT in the danger set.
		{"try_in_loop", "(function(){ var s = 0; for (var i = 0; i < 1000; i = i + 1) { try { s = s + i; } catch (e) { s = -1; } } return s })()", value.Number(499500)},

		// (i) A throw at ONE iteration mid-clone. The elided clone reaches the covered throw service via
		// a clone-private REPLAY stub that re-spills the danger set (here s IS danger — catch reads it)
		// and re-pushes the handler, so the catch binds and its continuation observes the CURRENT s
		// (accumulated through i=10, including the s+=10 that ran before the throw), not a stale value.
		// sum(0..19)=190, plus one catch (+100) = 290.
		{"throw-mid-clone", "(function(){ var s = 0; for (var i = 0; i < 20; i = i + 1) { try { s = s + i; if (i === 10) { throw 1; } } catch (e) { s = s + 100; } } return s })()", value.Number(290)},

		// (i-bis) The throw fires on the FIRST clone iteration and MANY times, so the replay stub is the
		// steady path, not a one-off. Every even i throws after accumulating; the catch reads+writes s.
		// even i in [0,200): 100 of them, each s+=i then catch s+=1; odd i: 100 of them, s+=i.
		// sum(all i 0..199)=19900, plus 100 catches (+1 each) = 20000.
		{"throw-every-even", "(function(){ var s = 0; for (var i = 0; i < 200; i = i + 1) { try { s = s + i; if ((i & 1) === 0) { throw i; } } catch (e) { s = s + 1; } } return s })()", value.Number(20000)},

		// (ii) Alternating clean/dirty with a POST-LOOP throw/catch that only binds correctly if the
		// inner handler stack stayed BALANCED across all iterations. A double-push (the trap) would
		// leak a handler slot per dirty iteration and the post-loop `throw 5` would be caught by a stale
		// leaked inner record (wrong frame/pc) → wrong t or a crash. Balanced ⇒ t=7.
		// s: even i (100) → catch (+1) → 100; odd i (100) → s+=i → sum(odds 1..199)=10000; s=10100.
		// result = s*1000 + t = 10100*1000 + 7.
		{"alternating-no-double-push", "(function(){ var s = 0; for (var i = 0; i < 200; i = i + 1) { try { if ((i & 1) === 0) { throw i; } s = s + i; } catch (e) { s = s + 1; } } var t = 0; try { throw 5; } catch (e) { t = 7; } return s * 1000 + t })()", value.Number(10100007)},

		// (ii-bis) The same shape run for MANY more iterations to catch slow sp drift: a leak that is
		// benign for 200 iterations would corrupt the post-loop catch after 5000.
		// even i (2500)→+1 =2500; odd i (2500)→sum(odds 1..9999)=2500^2=6250000; s=6252500.
		{"alternating-long", "(function(){ var s = 0; for (var i = 0; i < 5000; i = i + 1) { try { if ((i & 1) === 0) { throw i; } s = s + i; } catch (e) { s = s + 1; } } var t = 0; try { throw 5; } catch (e) { t = 7; } return s * 1000 + t })()", value.Number(6252500*1000 + 7)},

		// (iii) Two distinct danger registers spilled at the replay: both s and i are read by the catch.
		{"two-danger-regs", "(function(){ var s = 0; for (var i = 0; i < 30; i = i + 1) { try { s = s + i; if (i === 15) { throw 0; } } catch (e) { s = s + i; } } return s })()", value.Number(435 + 15)},

		// (iv) SEQUENTIAL tries in the loop body → two push/pop pairs → count≠1 → REJECTED. Runs the
		// un-elided original; result must still be exact. sum(0..99)=4950 for each of the two adds.
		{"sequential-tries-rejected", "(function(){ var s = 0; for (var i = 0; i < 100; i = i + 1) { try { s = s + i; } catch (e) {} try { s = s + i; } catch (e) {} } return s })()", value.Number(9900)},

		// (iv-bis) NESTED tries in the loop body → two pairs → REJECTED, still correct.
		{"nested-tries-rejected", "(function(){ var s = 0; for (var i = 0; i < 50; i = i + 1) { try { try { s = s + i; } catch (e) {} } catch (e2) {} } return s })()", value.Number(1225)},

		// (v) try/FINALLY in the loop. The finally handler either elides or is rejected — either way the
		// finally must run every iteration and the result must be exact. finally adds 1 each of 40 iters.
		{"try-finally", "(function(){ var s = 0; for (var i = 0; i < 40; i = i + 1) { try { s = s + i; } finally { s = s + 1; } } return s })()", value.Number(780 + 40)},

		// (v-bis) try/catch/finally together in the loop, with a mid-loop throw routed through the
		// finally on its way to the catch.
		{"try-catch-finally", "(function(){ var s = 0; for (var i = 0; i < 20; i = i + 1) { try { s = s + i; if (i === 7) { throw 1; } } catch (e) { s = s + 5; } finally { s = s + 2; } } return s })()", value.Number(190 + 5 + 40)},

		// (vi) return out of the try (a non-local exit) — bails lowering; runs bytecode; still correct.
		{"return-out-of-try", "(function(){ var s = 0; for (var i = 0; i < 30; i = i + 1) { try { s = s + i; if (i === 20) { return s; } } catch (e) {} } return -1 })()", value.Number(210)},

		// (vi-bis) break out of the try.
		{"break-out-of-try", "(function(){ var s = 0; for (var i = 0; i < 30; i = i + 1) { try { if (i === 10) { break; } s = s + i; } catch (e) {} } return s })()", value.Number(45)},

		// (vi-ter) continue out of the try.
		{"continue-out-of-try", "(function(){ var s = 0; for (var i = 0; i < 20; i = i + 1) { try { if ((i & 1) === 0) { continue; } s = s + i; } catch (e) {} } return s })()", value.Number(100)},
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
