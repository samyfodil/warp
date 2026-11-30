//go:build arm64 || amd64

package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// tierDiffPrelude gives every tierdiff program print, which appends its arguments, joined by spaces,
// as one line of the program's output.
const tierDiffPrelude = `var __text = "";
function print() {
  var s = "";
  for (var i = 0; i < arguments.length; i++) s += (i ? " " : "") + String(arguments[i]);
  __text += s + "\n";
}
`

// A tierLeg is one way to run a program: VM options, a test knob to set for the run, and whether
// the collector runs at every safe point.
type tierLeg struct {
	name   string
	opts   []Option
	knob   func() (restore func())
	stress bool
}

// tierDiffLegs are the tiers TestTierDiff compares against the bytecode tier: baseline code, JIT mode,
// and for each second-tier compiler tierDiffTier2 names (docs/74) baseline code with every function
// compiled at its first call, and with functions recording feedback at once and compiling in the
// background a few calls later. A recording leg keeps every function recording.
func tierDiffLegs() []tierLeg {
	legs := []tierLeg{
		{name: "aot", opts: []Option{WithNative()}},
		{name: "jit", opts: []Option{WithJIT()}, knob: func() func() { return SetJITThresholdForTest(2) }},
		{name: "aot-gcstress", opts: []Option{WithNative()}, stress: true},
	}
	unforced := func(warm, hot uint32) func() func() {
		return func() func() {
			restoreForced, restoreThresholds := SetTier2ForTest("", 0), SetTier2ThresholdsForTest(warm, hot)
			return func() { restoreThresholds(); restoreForced() }
		}
	}
	for _, name := range tierDiffTier2() {
		forced := func() func() { return SetTier2ForTest(name, 1) }
		legs = append(legs,
			tierLeg{name: name + "-first-call", opts: []Option{WithNative()}, knob: forced},
			tierLeg{name: name + "-background", opts: []Option{WithNative(), WithTier2(name)}, knob: unforced(1, 4)},
			tierLeg{name: name + "-first-call-gcstress", opts: []Option{WithNative()}, knob: forced, stress: true})
	}
	return append(legs,
		tierLeg{name: "recording", opts: []Option{WithNative(), WithTier2("relink")}, knob: unforced(1, 1<<30)},
		tierLeg{name: "recording-gcstress", opts: []Option{WithNative(), WithTier2("relink")}, knob: unforced(1, 1<<30), stress: true})
}

// tierDiffTier2 is the registered second-tier compilers TestTierDiff runs: ZZ_TIERDIFF_T2's comma
// list ("" for none), else "relink".
func tierDiffTier2() []string {
	names, ok := os.LookupEnv("ZZ_TIERDIFF_T2")
	if !ok {
		names = "relink"
	}
	var out []string
	for _, n := range strings.Split(names, ",") {
		if n != "" && baseline.Tier2(n) != nil {
			out = append(out, n)
		}
	}
	return out
}

// TestTierDiff runs each program in testdata/tierdiff on every tier and compares what it printed and
// how it ended (an uncaught throw is the last line): the bytecode tier is the reference, and a program
// with a .node.txt beside it must print what node printed (node --harmony-shadow-realm, print as
// console.log). The legs that collect at every safe point run only the programs that contain
// "tierdiff: gcstress". ZZ_TIERDIFF=s runs only the programs whose file name contains s;
// ZZ_TIERDIFF_T2=b,a runs those second tiers.
func TestTierDiff(t *testing.T) {
	files, err := filepath.Glob("testdata/tierdiff/*.js")
	if err != nil || len(files) == 0 {
		t.Fatalf("no tierdiff programs: %v", err)
	}
	only := os.Getenv("ZZ_TIERDIFF")
	clear(tierLegInstalls)
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".js")
		if only != "" && !strings.Contains(name, only) {
			continue
		}
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			art := compileProgram(t, tierDiffPrelude+string(src))
			ref := runTierLeg(t, art, tierLeg{name: "bytecode"})
			if want, err := os.ReadFile(strings.TrimSuffix(f, ".js") + ".node.txt"); err == nil {
				if d := lineDiff(string(want), ref); d != "" {
					t.Errorf("bytecode vs node: %s", d)
				}
			}
			stress := strings.Contains(string(src), "tierdiff: gcstress")
			for _, leg := range tierDiffLegs() {
				if leg.stress && !stress {
					continue
				}
				if got := runTierLeg(t, art, leg); got != ref {
					t.Errorf("%s vs bytecode: %s", leg.name, lineDiff(ref, got))
				}
			}
		})
	}
	if only != "" {
		return
	}
	for _, leg := range tierDiffLegs() {
		if strings.HasSuffix(leg.name, "-first-call") && tierLegInstalls[leg.name] == 0 {
			t.Errorf("%s installed no second-tier code in any program", leg.name)
		}
	}
}

// tierLegInstalls counts, by leg, the functions that got second-tier code in TestTierDiff's runs.
var tierLegInstalls = map[string]uint64{}

// runTierLeg runs art on one leg and returns its output, ending in "Uncaught <error>" when it threw
// and "ENGINE: <error>" when the engine failed.
func runTierLeg(t *testing.T, art *bytecode.Artifact, leg tierLeg) string {
	t.Helper()
	if leg.knob != nil {
		defer leg.knob()()
	}
	v := New(mem.New(1<<26, 1<<20), leg.opts...)
	if err := v.LoadProgram(art); err != nil {
		t.Fatalf("%s: LoadProgram: %v", leg.name, err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("%s: InstallBuiltins: %v", leg.name, err)
	}
	if leg.stress {
		v.mem.SetGCStress(true)
	}
	_, rerr := v.Run()
	if st, ok := v.Tier2Stats(); ok {
		tierLegInstalls[leg.name] += st.Installed
	}
	v.mem.SetGCStress(false)
	var end string
	var thrown *ThrownError
	switch {
	case errors.As(rerr, &thrown):
		end = "Uncaught " + describeThrown(v, thrown.Value) + "\n"
	case rerr != nil:
		end = "ENGINE: " + rerr.Error() + "\n"
	}
	text, err := v.GetProperty(value.NewObject(v.globalObj), "__text")
	if err != nil {
		t.Fatalf("%s: read output: %v", leg.name, err)
	}
	return v.ToString(text) + end
}

// lineDiff describes the first five lines where got differs from want, "" when they are equal.
func lineDiff(want, got string) string {
	if want == got {
		return ""
	}
	var b strings.Builder
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i, n := 0, 0; (i < len(w) || i < len(g)) && n < 5; i++ {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl || i >= len(w) || i >= len(g) {
			fmt.Fprintf(&b, "\n\tline %d: want %s, got %s", i+1, quoteLine(wl, i < len(w)), quoteLine(gl, i < len(g)))
			n++
		}
	}
	return b.String()
}

func quoteLine(s string, ok bool) string {
	if !ok {
		return "<end>"
	}
	return strconv.Quote(s)
}
