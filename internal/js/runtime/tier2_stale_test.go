//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/value"
)

// TestTier2InstallUnderSameFrame: a's activation at one frame takes an exit, then calls itself through
// a host function, where the nested activation installs a's newer code. The outer activation returns
// and run, which takes no exit of its own between its calls, calls a again at the same frame, on the
// newer code: its exits, a counting check's yield among them, index that code's tables, not those of
// the code the driver saw at that frame before.
func TestTier2InstallUnderSameFrame(t *testing.T) {
	for _, name := range []string{"b", "relink"} {
		if baseline.Tier2(name) == nil {
			continue
		}
		for _, calls := range []uint32{1, 2, 3} {
			for _, hot := range []uint32{0, 2, 4, 8} {
				t.Run(fmt.Sprintf("%s/%d/%d", name, calls, hot), func(t *testing.T) {
					defer SetTier2ForTest(name, calls)()
					defer SetTier2HotForTest(hot)()
					var body strings.Builder
					for k := range 300 {
						fmt.Fprintf(&body, "r += a(%d, %v);\n", k%9, k%2 == 0)
					}
					v := drainVM(t, `function a(n, inner) {
	var s = 0;
	for (var i = 0; i < n; i++) s += i;
	if (inner) s += via(a, n + 1);
	return s;
}
globalThis.run = function () { var r = 0;
`+body.String()+`return r; };`, true, false)
					via, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
						return vm.Call(args[0], value.Undefined, []value.Value{args[1], value.False})
					})
					if err != nil {
						t.Fatal(err)
					}
					if err := v.DefineGlobal("via", via); err != nil {
						t.Fatal(err)
					}
					run, err := v.getMember(v.GlobalThis().Ref(), "run")
					if err != nil {
						t.Fatal(err)
					}
					got, err := v.Call(run, value.Undefined, nil)
					if err != nil {
						t.Fatal(err)
					}
					want := 0
					for k := range 300 {
						n := k % 9
						want += n * (n - 1) / 2
						if k%2 == 0 {
							want += (n + 1) * n / 2
						}
					}
					if s := v.ToString(got); s != fmt.Sprint(want) {
						t.Fatalf("run() = %s, want %d", s, want)
					}
					if st, _ := v.Tier2Stats(); st.Installed+st.Recording == 0 {
						t.Fatalf("%+v: a got no newer code", st)
					}
				})
			}
		}
	}
}

// TestTier2InstallDuringHostCall: a's activation calls itself through a host function its code calls
// in place, where the nested activation installs a's newer code. The outer activation goes on past
// the host call and then calls through a builtin, whose record names the resume by its offset in the
// code the native table names: the newer code, which the activation must have moved to.
func TestTier2InstallDuringHostCall(t *testing.T) {
	for _, calls := range []uint32{1, 2, 3} {
		for _, hot := range []uint32{0, 2, 4, 8} {
			t.Run(fmt.Sprintf("%d/%d", calls, hot), func(t *testing.T) {
				defer SetTier2ForTest("b", calls)()
				defer SetTier2HotForTest(hot)()
				v := drainVM(t, `function g(x) { return x + 1; }
var o = { n: 0, get v() { return this.n + 1; } };
function a(n, inner) {
	var s = 0;
	for (var i = 0; i < n; i++) s += i;
	if (inner) s += via(a, n + 1);
	o.n = n;
	return s + Array.from([n], g)[0] + g.call(null, n) + o.v;
}
globalThis.run = function () {
	var r = 0;
	for (var k = 0; k < 100; k++) r += a(k % 9, true);
	return r;
};`, true, false)
				via, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
					return vm.Call(args[0], value.Undefined, []value.Value{args[1], value.False})
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := v.DefineGlobal("via", via); err != nil {
					t.Fatal(err)
				}
				run, err := v.getMember(v.GlobalThis().Ref(), "run")
				if err != nil {
					t.Fatal(err)
				}
				got, err := v.Call(run, value.Undefined, nil)
				if err != nil {
					t.Fatal(err)
				}
				want := 0
				for k := range 100 {
					n := k % 9
					want += n*(n-1)/2 + (n+1)*n/2 + 3*(n+1) + 3*(n+2)
				}
				if s := v.ToString(got); s != fmt.Sprint(want) {
					t.Fatalf("run() = %s, want %d", s, want)
				}
			})
		}
	}
}

// TestTier2CellsReleased: a collected realm's functions give back the cells the second tier pinned for
// them, their deopt counts and the copies of their feedback cells.
//
// Ablate: drop the snaps or the deopts release from releaseFnCode, and each dropped realm stays.
func TestTier2CellsReleased(t *testing.T) {
	defer SetTier2ForTest("b", 2)()
	defer SetTier2HotForTest(8)()
	var src strings.Builder
	src.WriteString("function f(o) { return 0")
	for k := range 200 {
		fmt.Fprintf(&src, " + o.p%d", k)
	}
	src.WriteString("; } for (var i = 0; i < 40; i++) f({p0: i});")
	v := newRealmTestVM(t, []Option{WithNative()}, nil)
	round := func() {
		for range 20 {
			newTestRealm(t, v, "", src.String())
		}
		fullCollection(v)
	}
	round()
	if st, _ := v.Tier2Stats(); st.Installed < 20 {
		t.Fatalf("no tier-2 code: %+v", st)
	}
	base := v.HeapUsed()
	for range 3 {
		round()
	}
	// Unreleased, the 60 realms keep over 2 MB.
	if grew := int(v.HeapUsed()) - int(base); grew > 256<<10 {
		t.Fatalf("the heap grew %d KB over 60 dropped realms", grew>>10)
	}
}
