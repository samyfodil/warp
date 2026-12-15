//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

const hotRealmScript = `function add(a, b) { return a + b; }
function sum(n) { let s = 0; for (let i = 0; i < n; i++) s = add(s, i); return s; }
var o = {k: 1}; function getK(x) { return x.k; }
function run() { let t = 0; for (let i = 0; i < 300; i++) t += sum(20) + getK(o); return t; }
run;`

// TestRealmCodeReleased: the machine code, native table entries and second-tier state of a dead
// realm's functions go with it, compiles of them still queued or running included, while the realms
// that live keep running theirs.
func TestRealmCodeReleased(t *testing.T) {
	defer SetTier2ThresholdsForTest(4, 16)()
	for _, mode := range []struct {
		name string
		set  func() func()
		opts []Option
	}{
		{"background", func() func() { return func() {} }, []Option{WithNative(), WithTier2("relink")}},
		{"recording", func() func() {
			r1 := SetTier2ForTest("relink", 1)
			r2 := SetTier2HotForTest(3)
			return func() { r2(); r1() }
		}, []Option{WithNative()}},
		{"stress", func() func() { return func() {} }, []Option{WithNative(), WithTier2("relink")}},
	} {
		t.Run(mode.name, func(t *testing.T) {
			defer mode.set()()
			v := newRealmTestVM(t, mode.opts, nil)
			if mode.name == "stress" {
				v.mem.SetGCStress(true)
			}
			const want = "57300"
			_, keep := newTestRealm(t, v, "kept", hotRealmScript)
			if err := v.DefineGlobal("keptRun", keep); err != nil {
				t.Fatal(err)
			}
			var dead []*module
			for round := range 4 {
				for range 5 {
					_, run := newTestRealm(t, v, "", hotRealmScript)
					v.SetHostRoot(1, run)
					res, err := v.Call(v.HostRoot(1), value.Undefined, nil)
					v.ClearHostRoot(1)
					if err != nil {
						t.Fatal(err)
					}
					if s := v.ToString(res); s != want {
						t.Fatalf("round %d: run() = %s, want %s", round, s, want)
					}
				}
				if got := realmEval(t, v, "keptRun()"); got != want {
					t.Fatalf("round %d: the kept realm's run() = %s", round, got)
				}
				fullCollection(v)
				for _, m := range v.modules {
					if m.dead {
						dead = append(dead, m)
					}
				}
			}
			if st, ok := v.Tier2Stats(); !ok || st.Queued+st.Recording == 0 {
				t.Fatalf("no function reached the second tier: %+v", st)
			}
			if v.Realms() != 2 {
				t.Fatalf("%d realms, want 2", v.Realms())
			}
			if len(dead) == 0 {
				t.Fatal("no module died")
			}
			for _, m := range dead {
				if m.pins != nil || m.constsRef != 0 {
					t.Fatalf("a dead module keeps %d pinned cells", len(m.pins))
				}
				for idx := int(m.fnBase); idx < int(m.fnBase)+len(m.art.Funcs); idx++ {
					if idx < len(v.nat.Fns) && v.nat.Fns[idx] != nil {
						t.Fatalf("dead function %d keeps its code", idx)
					}
					if v.nat.Tab != 0 && idx < v.nat.TabEntries() {
						e := v.nat.Tab + mem.Ref(mem.CellHeaderSize) + mem.Ref(idx)*mem.FnTabEntrySize
						if v.mem.ReadUint64(e) != 0 {
							t.Fatalf("dead function %d keeps its native table entry", idx)
						}
					}
				}
			}
			if got := realmEval(t, v, "keptRun()"); got != want {
				t.Fatalf("the kept realm's run() = %s at the end", got)
			}
		})
	}
}
