//go:build arm64

package runtime

// The arm64 half of the gap map. Uses wall clock (darwin's Go syscall surface lacks
// CLOCK_THREAD_CPUTIME_ID), builds each VM once, measures one shape at a time and carries null
// controls so the floor is visible.
//
// NOT named *_arm_test.go: Go reads a trailing _arm as GOARCH=arm (32-bit) and silently drops the file
// from an arm64 build.
//
// Run: a cross-compiled vm.test, codesigned for JIT, with -test.run TestZZGapMapM4 -test.v. V8 side: run
// a V8 timing script on the same machine with its node (a Homebrew node may be missing from the
// non-interactive ssh PATH).

import (
	"fmt"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"os"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func m4Build(t *testing.T, src string) (*VM, bool) {
	t.Helper()
	v, nat, err := m4BuildErr(src, true)
	if err != nil {
		t.Fatal(err)
	}
	return v, nat
}

// m4BuildErr builds and warms one VM, and reports whether any function ran native during the
// warm-up. native=false builds the bytecode-tier VM used as the value oracle. The failure is
// returned so one broken shape costs its own row, not the other sixty-odd.
func m4BuildErr(src string, native bool) (*VM, bool, error) {
	ast, err := parser.Parse("g.js", src)
	if err != nil {
		return nil, false, err
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		return nil, false, err
	}
	var v *VM
	if native {
		v = New(mem.New(1<<28, 1<<20), WithNative())
	} else {
		v = New(mem.New(1<<28, 1<<20))
	}
	if err := v.LoadProgram(art); err != nil {
		return nil, false, err
	}
	if err := v.InstallBuiltins(); err != nil {
		return nil, false, err
	}
	ranNative := false
	FuncEntryHook = func(mid, idx uint32, isNative bool) {
		if isNative {
			ranNative = true
		}
	}
	defer func() { FuncEntryHook = nil }()
	for i := 0; i < 200; i++ {
		if _, err := v.Run(); err != nil {
			return nil, false, err
		}
	}
	return v, ranNative, nil
}

func m4BlockErr(v *VM) (float64, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	v.collect()
	st := time.Now()
	for i := 0; i < xbenchR; i++ {
		if _, err := v.Run(); err != nil {
			return 0, err
		}
	}
	return float64(time.Since(st).Nanoseconds()) / xbenchR, nil
}

// m4Measure returns the min and the median over blocks of one built VM.
func m4Measure(v *VM) (min, med float64, err error) {
	n := gapMapBlocks()
	xs := make([]float64, 0, n)
	for b := 0; b < n; b++ {
		x, err := m4BlockErr(v)
		if err != nil {
			return 0, 0, err
		}
		xs = append(xs, x)
	}
	sort.Float64s(xs)
	return xs[0], xs[len(xs)/2], nil
}

// TestZZGapMapM4 times every shape of the shared table (zz_gapshapes_test.go) on wall clock: each VM
// is built ONCE and warmed, its result is checked against a bytecode-tier VM of the same source (the
// table carries no expected values; the oracle supplies them) and it must have run native. A
// shape that is correct but not native is printed with native=0 and listed at the end: it is a
// finding about the arm64 backend, not a harness failure. Two replica rows (the same source built
// a second time) show the floor. Shapes whose bytes did not change between two binaries are the
// other null controls.
//
// Output is one `name min median native` row per shape between a `shape` header and an `(ns per`
// footer, the block scripts/mac-ab.sh cuts out and scripts/ab_table.py reads. Run with
// ZZ_GAPMAP=1; ZZ_GAPMAP_SHAPE=a,b restricts the table; ZZ_GAPMAP_BLOCKS sets the block count.
func TestZZGapMapM4(t *testing.T) {
	if os.Getenv("ZZ_GAPMAP") == "" {
		t.Skip("set ZZ_GAPMAP=1")
	}
	shapes := zzGapShapes()
	if only := os.Getenv("ZZ_GAPMAP_SHAPE"); only != "" {
		want := map[string]bool{}
		for _, n := range strings.Split(only, ",") {
			want[n] = true
		}
		var keep []struct{ name, src string }
		for _, sh := range shapes {
			if want[sh.name] {
				keep = append(keep, sh)
			}
		}
		if len(keep) == 0 {
			t.Fatalf("ZZ_GAPMAP_SHAPE=%q matches no shape", only)
		}
		shapes = keep
	}
	type row struct {
		name     string
		min, med float64
		native   bool
	}
	var rows []row
	var notNative []string
	measure := func(name, src string) {
		v, nat, err := m4BuildErr(src, os.Getenv("ZZ_GAPMAP_TIER") != "bytecode") // the interpreter's dispatch (docs/56)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			return
		}
		got, err := v.Run()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			return
		}
		oracle, _, err := m4BuildErr(src, false)
		if err != nil {
			t.Errorf("%s: oracle: %v", name, err)
			return
		}
		want, err := oracle.Run()
		if err != nil {
			t.Errorf("%s: oracle: %v", name, err)
			return
		}
		if got != want {
			t.Errorf("%s: MISCOMPILE native=%v bytecode=%v", name, got, want)
			return
		}
		mn, md, err := m4Measure(v)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			return
		}
		rows = append(rows, row{name, mn, md, nat})
		if !nat {
			notNative = append(notNative, name)
		}
	}
	for _, sh := range shapes {
		measure(sh.name, sh.src)
	}
	// Replicas: the same source built a second time. null_alen_sum is a true null for any lever that
	// does not touch alen_sum, and its distance from alen_sum is the per-VM layout lottery.
	// rep_push8_call is a replica of a shape a lever DOES touch: it must move with its original.
	for _, sh := range shapes {
		switch sh.name {
		case "alen_sum":
			measure("null_"+sh.name, sh.src)
		case "push8_call":
			measure("rep_"+sh.name, sh.src)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].name < rows[j].name })
	fmt.Printf("\n%-18s %10s %10s %7s\n", "shape", "min", "median", "native")
	for _, r := range rows {
		n := 0
		if r.native {
			n = 1
		}
		fmt.Printf("%-18s %10.0f %10.0f %7d\n", r.name, r.min, r.med, n)
	}
	list := ""
	if len(notNative) > 0 {
		list = ": " + strings.Join(notNative, " ")
	}
	fmt.Printf("(ns per full-program Run; min and median of %d blocks x %d runs, wall clock. %d shapes, %d not native%s)\n",
		gapMapBlocks(), xbenchR, len(rows), len(notNative), list)
}
