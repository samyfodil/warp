package tier2

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/parser"
)

func compile(t *testing.T, src string) *bytecode.Artifact {
	t.Helper()
	prog, err := parser.Parse("t.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return art
}

func fnNamed(t *testing.T, art *bytecode.Artifact, name string) *Fn {
	t.Helper()
	for i := range art.Funcs {
		if art.Funcs[i].Name == name {
			return &Fn{Art: art, Idx: i, Proto: &art.Funcs[i]}
		}
	}
	t.Fatalf("no function %s", name)
	return nil
}

// int32Feedback says every site saw int32 operands, and calls go to the named callees.
type int32Feedback struct{ callees map[int]*Fn }

func (int32Feedback) Operands(*Fn, int) (KindSet, KindSet) { return SeenInt32, SeenInt32 }

func (fb int32Feedback) Callee(fn *Fn, ip int) (*Fn, bool) {
	c, ok := fb.callees[ip]
	return c, ok
}

func count(f *Func, op Op, rep Rep) int {
	n := 0
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			if v.Op == op && (rep == RepNone || v.Rep == rep) {
				n++
			}
		}
	}
	return n
}

// TestBuildInt32Loop checks representation selection: an int32-fed loop keeps its counter and sum
// unboxed in int32 phis, with checked adds. Its compare with n, which nothing else reads as an int32,
// is on float64 (floatCompares): n's kind test and the counter widened; when the sum reads n too, n's
// int32 check stays and so does the int32 compare.
//
// Ablate: drop floatCompares from Optimize; sum keeps an int32 compare and n's int32 check.
func TestBuildInt32Loop(t *testing.T) {
	art := compile(t, `function sum(n){ let s = 0; for (let i = 0; i < n; i++) s += i; return s }
		function sumN(n){ let s = 0; for (let i = 0; i < n; i++) s += n; return s }`)
	f, err := Build(fnNamed(t, art, "sum"), int32Feedback{}, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := Optimize(f); err != nil {
		t.Fatal(err)
	}
	if count(f, OpPhi, RepInt32) < 2 || count(f, OpAddI32, RepNone) < 2 || count(f, OpLtF64, RepNone) != 1 ||
		count(f, OpLtI32, RepNone) != 0 || count(f, OpGeneric, RepNone) != 0 || count(f, OpCheckI32, RepNone) != 0 ||
		count(f, OpCheckF64, RepNone) != 1 || count(f, OpI32ToF64, RepNone) != 1 {
		t.Errorf("want two int32 phis, checked adds, one float64 compare of the widened counter and n's kind test, no generic op:\n%s", f)
	}
	g, err := Build(fnNamed(t, art, "sumN"), int32Feedback{}, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := Optimize(g); err != nil {
		t.Fatal(err)
	}
	if count(g, OpLtI32, RepNone) != 1 || count(g, OpCheckI32, RepNone) != 1 || count(g, OpCheckF64, RepNone) != 0 {
		t.Errorf("want n's one int32 check read by the compare and the sum, an int32 compare:\n%s", g)
	}
}

// TestFloatArith checks which int32 operations floatArith widens: sums of parameters that are only
// returned become float64 adds with kind checks alone; a sum a bitwise op reads stays int32 at that
// add, which checks the widened partial sum; a loop's int32 phis stay int32.
//
// Ablate: drop floatArith from Optimize; add3 keeps two int32 adds and three int32 checks.
func TestFloatArith(t *testing.T) {
	art := compile(t, `function add3(a, b, c){ return a + b + c }
		function masked(a, b, c){ return (a + b + c) & 1 }
		function sum(n){ let s = 0; for (let i = 0; i < n; i++) s += i; return s }`)
	for _, tc := range []struct {
		name                                     string
		addF64, addI32, checkF64, checkI32, back int
	}{
		{"add3", 2, 0, 3, 0, 0},
		{"masked", 1, 1, 2, 1, 1},
		{"sum", 0, 2, 1, 0, 0},
	} {
		f, err := Build(fnNamed(t, art, tc.name), int32Feedback{}, DefaultOptions())
		if err != nil {
			t.Fatal(err)
		}
		if err := Optimize(f); err != nil {
			t.Fatal(err)
		}
		if count(f, OpAddF64, RepNone) != tc.addF64 || count(f, OpAddI32, RepNone) != tc.addI32 ||
			count(f, OpCheckF64, RepNone) != tc.checkF64 || count(f, OpCheckI32, RepNone) != tc.checkI32 ||
			count(f, OpF64CheckI32, RepNone) != tc.back {
			t.Errorf("%s: want %d float64 and %d int32 adds, %d and %d checks, %d checks of a widened result:\n%s",
				tc.name, tc.addF64, tc.addI32, tc.checkF64, tc.checkI32, tc.back, f)
		}
	}
}

// TestBuildInline checks inlining:a monomorphic callee's body replaces the call, under a callee
// guard, and its guards deopt through a two-frame state.
func TestBuildInline(t *testing.T) {
	art := compile(t, `"use strict"; function sq(x){ return x * x } function hyp(a, b){ return sq(a) + sq(b) }`)
	hyp, sq := fnNamed(t, art, "hyp"), fnNamed(t, art, "sq")
	calls := map[int]*Fn{}
	for ip := 0; ip < hyp.Len(); ip++ {
		if op, _, _, _ := hyp.Instr(ip); op == bytecode.OpCall {
			calls[ip] = sq
		}
	}
	if len(calls) != 2 {
		t.Fatalf("want 2 calls in hyp, have %d", len(calls))
	}
	f, err := Build(hyp, int32Feedback{calls}, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := Optimize(f); err != nil {
		t.Fatal(err)
	}
	// The multiplies are on float64s (floatArith), behind the arguments' kind checks in the callee.
	if count(f, OpCheckCallee, RepNone) != 2 || count(f, OpMulF64, RepNone) != 2 || count(f, OpCheckF64, RepNone) != 2 ||
		len(f.Inlined) != 2 {
		t.Fatalf("want two callee guards and two inlined multiplies:\n%s", f)
	}
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			if v.Op == OpCheckF64 && (v.State == nil || v.State.Depth() != 1 || v.State.Outer.Fn != hyp) {
				t.Errorf("v%d: an inlined guard needs the callee's frame over hyp's: %s", v.ID, v.State)
			}
		}
	}
	opt := DefaultOptions()
	opt.MaxInlineDepth = 0
	if f, err := Build(hyp, int32Feedback{calls}, opt); err != nil || count(f, OpCheckCallee, RepNone) != 0 {
		t.Errorf("inlining past the depth budget: %v\n%s", err, f)
	}
}

// TestBuildInlineOrigin: the values the passes make in an inlined body (floatArith's conversions)
// are the callee's, of the call it was inlined for, as the builder's are: the perf map names their
// code by them and the deopt counts take the call's instruction.
func TestBuildInlineOrigin(t *testing.T) {
	art := compile(t, `"use strict"; function f(x, y){ return x * x + (y | 0) } function g(a, b){ return f(a, b) + 1 }`)
	g, f := fnNamed(t, art, "g"), fnNamed(t, art, "f")
	calls := map[int]*Fn{}
	for ip := 0; ip < g.Len(); ip++ {
		if op, _, _, _ := g.Instr(ip); op == bytecode.OpCall {
			calls[ip] = f
		}
	}
	fn, err := Build(g, int32Feedback{calls}, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := Optimize(fn); err != nil {
		t.Fatal(err)
	}
	if len(fn.Inlined) != 1 || count(fn, OpI32ToF64, RepNone) == 0 {
		t.Fatalf("want f inlined with a conversion in it:\n%s", fn)
	}
	for _, b := range fn.Blocks {
		for _, v := range b.Values {
			if v.Op == OpI32ToF64 && (v.In != f || v.Call == 0) {
				t.Errorf("v%d %s: from %v, call %d", v.ID, v.Op, v.In, v.Call)
			}
		}
	}
}

// TestBuildCorpus builds every function of the bytecode corpus without feedback, optimizes and
// checks it, and reports the build time per function against the budget.
func TestBuildCorpus(t *testing.T) {
	src, err := os.ReadFile("../../js/testdata/bytecode_corpus.js")
	if err != nil {
		t.Skip(err)
	}
	var arts []*bytecode.Artifact
	for _, part := range strings.Split("\n"+string(src), "\n//// ")[1:] {
		name, body, _ := strings.Cut(part, "\n")
		var art *bytecode.Artifact
		switch {
		case strings.HasPrefix(name, "eval: "):
			continue
		case strings.HasPrefix(name, "module: "):
			prog, perr := parser.ParseModule(name+".mjs", body)
			if perr != nil {
				t.Fatalf("%s: %v", name, perr)
			}
			art, err = compiler.CompileModule(prog)
		default:
			prog, perr := parser.Parse(name+".js", body)
			if perr != nil {
				t.Fatalf("%s: %v", name, perr)
			}
			art, err = compiler.Compile(prog)
		}
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		arts = append(arts, art)
	}
	var built, declined, instrs int
	why := map[string]int{}
	t0 := time.Now()
	for _, art := range arts {
		for i := range art.Funcs {
			fn := &Fn{Art: art, Idx: i, Proto: &art.Funcs[i]}
			f, err := Build(fn, nil, DefaultOptions())
			var d *Declined
			if errors.As(err, &d) {
				declined++
				why[d.Why]++
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := Optimize(f); err != nil {
				t.Fatalf("%s: %v", fn.Proto.Name, err)
			}
			built++
			instrs += fn.Len()
		}
	}
	el := time.Since(t0)
	t.Logf("%d functions built (%d instructions), %d declined %v; %.1f us per function, %.0f ns per instruction",
		built, instrs, declined, why, float64(el.Microseconds())/float64(max(1, built+declined)), float64(el.Nanoseconds())/float64(max(1, instrs)))
	if built == 0 {
		t.Fatal("nothing built")
	}
}

func TestDeclines(t *testing.T) {
	art := compile(t, `function* h(){ yield 1 } function m(a){ arguments[0] = 2; return a }`)
	for _, name := range []string{"h", "m"} {
		_, err := Build(fnNamed(t, art, name), nil, DefaultOptions())
		var d *Declined
		if !errors.As(err, &d) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: want declined, got %v", name, err)
		}
	}
}

// TestBuildDir builds and optimizes every function of every .js/.mjs file under $ZZ_TIER2_CORPUS
// (a directory, e.g. a Next app's node_modules/next/dist) without feedback: any error other than a
// decline, or a panic, is a builder bug. It reports declines by reason and build times.
func TestBuildDir(t *testing.T) {
	root := os.Getenv("ZZ_TIER2_CORPUS")
	if root == "" {
		t.Skip("ZZ_TIER2_CORPUS names no directory")
	}
	var files, parseFail, built, declined, instrs int
	why, generic := map[string]int{}, map[string]int{}
	var total, worst time.Duration
	var worstName string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".mjs")) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil || len(src) > 8<<20 {
			return nil
		}
		var art *bytecode.Artifact
		if strings.HasSuffix(path, ".mjs") {
			prog, perr := parser.ParseModule(path, string(src))
			if perr == nil {
				art, err = compiler.CompileModule(prog)
			} else {
				err = perr
			}
		} else {
			prog, perr := parser.Parse(path, string(src))
			if perr == nil {
				art, err = compiler.Compile(prog)
			} else {
				err = perr
			}
		}
		if err != nil {
			parseFail++
			return nil
		}
		files++
		for i := range art.Funcs {
			fn := &Fn{Art: art, Idx: i, Proto: &art.Funcs[i]}
			t0 := time.Now()
			f, err := buildOne(fn)
			el := time.Since(t0)
			total += el
			var d *Declined
			switch {
			case errors.As(err, &d):
				declined++
				why[d.Why]++
				continue
			case err != nil:
				t.Errorf("%s: %s: %v", path, fn.Proto.Name, err)
				continue
			}
			built++
			instrs += fn.Len()
			for _, b := range f.Blocks {
				for _, v := range b.Values {
					if v.Op == OpGeneric || v.Op == OpGenericTest {
						op, _, _, _ := v.State.Fn.Instr(int(v.Aux))
						generic[op.String()]++
					}
				}
			}
			if el > worst {
				worst, worstName = el, fmt.Sprintf("%s (%d instructions, %d values)", fn.Proto.Name, fn.Len(), f.NumValues())
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d files (%d not parsed), %d functions built (%d instructions), %d declined %v; %.0f ns per instruction, slowest %v: %s",
		files, parseFail, built, instrs, declined, why, float64(total.Nanoseconds())/float64(max(1, instrs)), worst, worstName)
	names := make([]string, 0, len(generic))
	all := 0
	for k, n := range generic {
		names = append(names, k)
		all += n
	}
	sort.Slice(names, func(i, j int) bool { return generic[names[i]] > generic[names[j]] })
	var sb strings.Builder
	for _, k := range names[:min(25, len(names))] {
		fmt.Fprintf(&sb, " %s:%d", k, generic[k])
	}
	t.Logf("instructions left generic (safe points): %d of %d (%.1f%%):%s", all, instrs, 100*float64(all)/float64(max(1, instrs)), sb.String())
}

// buildOne builds and optimizes fn, a panic turned into an error.
func buildOne(fn *Fn) (f *Func, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	f, err = Build(fn, nil, DefaultOptions())
	if err == nil {
		err = Check(f)
	}
	if err == nil {
		err = Optimize(f)
	}
	return f, err
}

// TestBuildStaticKinds checks the kinds the bytecode alone gives: with no feedback, a counted loop
// over constants still runs on int32 phis and a bitwise result is an int32.
func TestBuildStaticKinds(t *testing.T) {
	art := compile(t, `function sum(){ let s = 0; for (let i = 0; i < 100; i++) s += i & 7; return s }`)
	f, err := Build(fnNamed(t, art, "sum"), nil, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := Optimize(f); err != nil {
		t.Fatal(err)
	}
	if count(f, OpPhi, RepInt32) < 2 || count(f, OpLtI32, RepNone) != 1 || count(f, OpAndI32, RepNone) != 1 ||
		count(f, OpGeneric, RepNone)+count(f, OpGenericTest, RepNone) != 0 {
		t.Errorf("want int32 phis, an int32 compare and an int32 and, no generic instruction:\n%s", f)
	}
}

// TestHoistGuard checks that the check of a loop-invariant argument leaves the loop for its
// preheader, with a state at the loop header.
func TestHoistGuard(t *testing.T) {
	art := compile(t, `function sum(n){ let s = 0; for (let i = 0; i < n; i++) s += i; return s }`)
	f, err := Build(fnNamed(t, art, "sum"), int32Feedback{}, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := Optimize(f); err != nil {
		t.Fatal(err)
	}
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			if v.Op == OpCheckI32 && v.Args[0].Op == OpLoadReg {
				for _, p := range b.Succs {
					if p.ID < b.ID {
						t.Errorf("v%d checks n inside the loop:\n%s", v.ID, f)
					}
				}
				if len(b.Succs) != 1 || v.State == nil {
					t.Errorf("v%d: want it in the preheader with a state:\n%s", v.ID, f)
				}
			}
		}
	}
}

// TestPhiRegisters checks that every phi names the register it merges, at its block's depth.
func TestPhiRegisters(t *testing.T) {
	art := compile(t, `"use strict"; function pick(x){ return x > 0 ? x : -x }
		function f(a, b){ let s = 0; for (let i = 0; i < a; i++) s += pick(i - b); return s }`)
	f, pk := fnNamed(t, art, "f"), fnNamed(t, art, "pick")
	calls := map[int]*Fn{}
	for ip := 0; ip < f.Len(); ip++ {
		if op, _, _, _ := f.Instr(ip); op == bytecode.OpCall {
			calls[ip] = pk
		}
	}
	g, err := Build(f, int32Feedback{calls}, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := Optimize(g); err != nil {
		t.Fatal(err)
	}
	phis := 0
	for _, b := range g.Blocks {
		for _, v := range b.Values {
			if v.Op != OpPhi {
				continue
			}
			phis++
			n := f.Proto.NumRegs
			if b.Depth > 0 {
				n = pk.Proto.NumRegs
			}
			if v.Aux < 0 || v.Aux >= int64(n) {
				t.Errorf("v%d in b%d (depth %d): register %d out of range", v.ID, b.ID, b.Depth, v.Aux)
			}
		}
	}
	if phis == 0 || len(g.Inlined) != 1 {
		t.Errorf("want phis and pick inlined:\n%s", g)
	}
}

// TestBuildOSR checks an entry at a loop's backward jump: the code before the loop is left out,
// registers come from their slots, and the loop still runs on int32s.
func TestBuildOSR(t *testing.T) {
	art := compile(t, `function sum(){ let s = 0; g(); for (let i = 0; i < 100; i++) s += i & 7; return s }`)
	fn := fnNamed(t, art, "sum")
	back := -1
	for ip := 0; ip < fn.Len(); ip++ {
		if op, _, _, _ := fn.Instr(ip); isJump(op) && fn.Target(ip) <= ip {
			back = ip
		}
	}
	opt := DefaultOptions()
	opt.OSR = back
	f, err := Build(fn, nil, opt)
	if err != nil {
		t.Fatal(err)
	}
	if err := Optimize(f); err != nil {
		t.Fatal(err)
	}
	if count(f, OpGeneric, RepNone) != 0 || count(f, OpLoadReg, RepNone) == 0 || count(f, OpAndI32, RepNone) != 1 {
		t.Errorf("want no generic instruction (the call to g is before the loop), slot reads, the int32 and:\n%s", f)
	}
}

// TestBuildToPropertyKey checks that a compound element access's key coercion is no generic op for a
// key that is its own: a number, a constant.
//
// Ablate: drop Build's OpToPropertyKey case; the coercions are generic ops.
func TestBuildToPropertyKey(t *testing.T) {
	art := compile(t, `function f(a, n){ for (let i = 0; i < n; i++) { a[0] += 1; a["x"] -= 1; a[i] *= 2 } return a }`)
	fn := fnNamed(t, art, "f")
	keys := 0
	for ip := range fn.Len() {
		if op, _, _, _ := fn.Instr(ip); op == bytecode.OpToPropertyKey {
			keys++
		}
	}
	if keys != 3 {
		t.Fatalf("%d key coercions, want 3", keys)
	}
	f, err := Build(fn, int32Feedback{}, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			if v.Op != OpGeneric {
				continue
			}
			if op, _, _, _ := fn.Instr(int(v.Aux)); op == bytecode.OpToPropertyKey {
				t.Errorf("a generic key coercion:\n%s", f)
			}
		}
	}
}
