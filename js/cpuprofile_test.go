package js

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"runtime/pprof"
	"strings"
	"testing"
	"time"
)

type cpuProfileFile struct {
	Nodes []struct {
		ID        int `json:"id"`
		CallFrame struct {
			FunctionName string `json:"functionName"`
			ScriptID     string `json:"scriptId"`
			URL          string `json:"url"`
			LineNumber   int    `json:"lineNumber"`
			ColumnNumber int    `json:"columnNumber"`
		} `json:"callFrame"`
		HitCount      int   `json:"hitCount"`
		Children      []int `json:"children"`
		PositionTicks []struct {
			Line  int `json:"line"`
			Ticks int `json:"ticks"`
		} `json:"positionTicks"`
	} `json:"nodes"`
	StartTime  int64   `json:"startTime"`
	EndTime    int64   `json:"endTime"`
	Samples    []int   `json:"samples"`
	TimeDeltas []int64 `json:"timeDeltas"`
}

func readCPUProfile(t *testing.T, p *CPUProfile) *cpuProfileFile {
	t.Helper()
	if p == nil {
		t.Fatal("no profile")
	}
	var buf bytes.Buffer
	if err := p.WriteJSON(&buf, ProfileFormat{}); err != nil {
		t.Fatal(err)
	}
	var f cpuProfileFile
	if err := json.Unmarshal(buf.Bytes(), &f); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	ids := map[int]int{}
	hits := 0
	for i, n := range f.Nodes {
		ids[n.ID] = i
		hits += n.HitCount
	}
	if len(f.Samples) != len(f.TimeDeltas) || hits != len(f.Samples) || hits != p.Samples() {
		t.Fatalf("%d samples, %d deltas, %d hits", len(f.Samples), len(f.TimeDeltas), hits)
	}
	for i, s := range f.Samples {
		if _, ok := ids[s]; !ok {
			t.Fatalf("sample %d names no node %d", i, s)
		}
		if f.TimeDeltas[i] < 0 {
			t.Fatalf("delta %d is %d", i, f.TimeDeltas[i])
		}
	}
	if f.Nodes[0].CallFrame.FunctionName != "(root)" || f.EndTime < f.StartTime {
		t.Fatalf("root %q, %d..%d", f.Nodes[0].CallFrame.FunctionName, f.StartTime, f.EndTime)
	}
	return &f
}

// hits is the hits of the nodes at the end of path, a chain of function names from any node down.
func (f *cpuProfileFile) hits(path ...string) int {
	byID := map[int]int{}
	for i, n := range f.Nodes {
		byID[n.ID] = i
	}
	var under func(i int, path []string) int
	under = func(i int, path []string) int {
		if f.Nodes[i].CallFrame.FunctionName != path[0] {
			return 0
		}
		if len(path) == 1 {
			return f.Nodes[i].HitCount
		}
		total := 0
		for _, c := range f.Nodes[i].Children {
			total += under(byID[c], path[1:])
		}
		return total
	}
	total := 0
	for i := range f.Nodes {
		total += under(i, path)
	}
	return total
}

// sampled is a profile take made that check finds nothing wrong with, taken up to 10 times: a loaded
// or virtual machine can starve the sampler thread through a span as short as a test's (macOS
// coalesces its timers), V8's as this one. check says what is wrong, "" for nothing.
func sampled(t *testing.T, take func() *cpuProfileFile, check func(*cpuProfileFile) string) *cpuProfileFile {
	t.Helper()
	var why string
	for range 10 {
		f := take()
		if why = check(f); why == "" {
			return f
		}
	}
	t.Fatal(why)
	return nil
}

// profileRun is the profile, at interval, of running src.
func profileRun(t *testing.T, r *Runtime, interval time.Duration, src string) *cpuProfileFile {
	t.Helper()
	if err := r.StartCPUProfile(interval); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(src); err != nil {
		t.Fatal(err)
	}
	return readCPUProfile(t, r.StopCPUProfile())
}

// A profile charges a hot function's samples to it, under the function that calls it, on every
// tier, each to the line of its body it ran (positionTicks).
func TestCPUProfileJS(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithInterpreterOnly()}} {
		r := newRT(t, opts...)
		if _, err := r.RunString(`
			function hot(n) {
				let s = 0;
				for (let i = 0; i < n; i++) s = (s + i) & 1023;
				return s;
			}
			const fns = [hot]; // a call the compiler does not inline
			function outer(ms) { const end = Date.now() + ms; let t = 0; while (Date.now() < end) t += fns[0](1e6); return t; }`); err != nil {
			t.Fatal(err)
		}
		f := sampled(t, func() *cpuProfileFile { return profileRun(t, r, time.Millisecond, `outer(150)`) }, func(f *cpuProfileFile) string {
			if all, hot := len(f.Samples), f.hits("outer", "hot"); hot < 10 || hot*2 < all {
				return fmt.Sprintf("interp=%v: %d of %d samples in outer>hot", opts != nil, hot, all)
			}
			return ""
		})
		for _, n := range f.Nodes {
			if n.CallFrame.FunctionName != "hot" {
				continue
			}
			if n.CallFrame.LineNumber != 1 || n.CallFrame.ColumnNumber != 15 { // V8's: its parameter list's '('
				t.Fatalf("hot at %d:%d", n.CallFrame.LineNumber, n.CallFrame.ColumnNumber)
			}
			ticks := 0
			for _, pt := range n.PositionTicks {
				if pt.Line < 2 || pt.Line > 6 {
					t.Fatalf("hot's ticks on line %d: %+v", pt.Line, n.PositionTicks)
				}
				ticks += pt.Ticks
			}
			if ticks != n.HitCount {
				t.Fatalf("hot: %d position ticks, %d hits", ticks, n.HitCount)
			}
		}
	}
}

// A builtin's time is its JS caller's, as V8's profiler shows no node for one, and the embedder's
// functions' own (TestCPUProfileHostAndIdle).
//
// Ablate: drop profEnterHost's isCallback test; the time goes to nodes "now", "parse" and "sqrt".
func TestCPUProfileBuiltins(t *testing.T) {
	r := newRT(t)
	f := sampled(t, func() *cpuProfileFile {
		return profileRun(t, r, time.Millisecond, `
		function useNow(ms) { const t = Date.now(); while (Date.now() - t < ms) {} }
		function useJSON(ms) { const t = Date.now(); const s = JSON.stringify({ a: [1, 2, 3], b: 'x'.repeat(200) }); while (Date.now() - t < ms) JSON.parse(s); }
		function useMath(ms) { const t = Date.now(); let s = 0; while (Date.now() - t < ms) for (let i = 0; i < 1000; i++) s += Math.sqrt(i) + Math.sin(i); return s; }
		useNow(50); useJSON(50); useMath(50);`)
	}, func(f *cpuProfileFile) string {
		for _, fn := range []string{"useNow", "useJSON", "useMath"} {
			if f.hits(fn) == 0 {
				return fmt.Sprintf("no sample is %s's own", fn)
			}
		}
		return ""
	})
	for _, n := range f.Nodes {
		if n.CallFrame.ScriptID == "0" && !strings.HasPrefix(n.CallFrame.FunctionName, "(") {
			t.Errorf("builtin %q has a node", n.CallFrame.FunctionName)
		}
	}
}

// A function the compiler spliced into its caller has a node of its own under the caller's, named
// and placed as V8 names and starts it, as V8's inlined functions do.
//
// Ablate: skip frameInlined frames in profSample's emit; spin's samples are main's child's.
func TestCPUProfileSpliced(t *testing.T) {
	r := newRT(t)
	f := sampled(t, func() *cpuProfileFile {
		return profileRun(t, r, time.Millisecond, `'use strict';
		function spin(ms) { const end = Date.now() + ms; let s = 0; while (Date.now() < end) s++; return s; }
		function main() { const outer = () => spin(80); return outer(); }
		main();`)
	}, func(f *cpuProfileFile) string {
		if f.hits("main", "outer", "spin") == 0 {
			return fmt.Sprintf("no sample in main>outer>spin (main>spin: %d)", f.hits("main", "spin"))
		}
		return ""
	})
	for _, n := range f.Nodes {
		if c := n.CallFrame; c.FunctionName == "outer" && (c.LineNumber != 2 || c.ColumnNumber != 34 || c.ScriptID == "0") {
			t.Fatalf("outer at %d:%d, script %s", c.LineNumber, c.ColumnNumber, c.ScriptID)
		}
	}
}

// Time the collector runs is charged to (garbage collector), whose node is there only once it is.
//
// Ablate: drop collect's profGCStart/profGCEnd; no sample is the collector's.
func TestCPUProfileGC(t *testing.T) {
	r := newRT(t)
	if err := r.StartCPUProfile(100 * time.Microsecond); err != nil {
		t.Fatal(err)
	}
	f := readCPUProfile(t, r.StopCPUProfile())
	for _, n := range f.Nodes {
		if name := n.CallFrame.FunctionName; name == "(garbage collector)" || name == "(idle)" {
			t.Fatalf("a profile of nothing has a %s node", name)
		}
	}
	// A sample lands in a collection by chance, and a loaded or virtual machine wakes the sampler
	// far less often than asked (macOS coalesces its timers), so the profile is taken again until one
	// does.
	samples := 0
	for range 20 {
		if err := r.StartCPUProfile(100 * time.Microsecond); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunString(`{
			const end = Date.now() + 150;
			let keep = [];
			while (Date.now() < end) {
				for (let i = 0; i < 1000; i++) keep.push({ i, s: 'x' + i, a: [i, i] });
				if (keep.length > 50000) keep = [];
			}
		}`); err != nil {
			t.Fatal(err)
		}
		f = readCPUProfile(t, r.StopCPUProfile())
		if f.hits("(root)", "(garbage collector)") > 0 {
			return
		}
		samples += len(f.Samples)
	}
	t.Fatalf("no sample of %d is the collector's", samples)
}

// Time a Go function spends is charged to it, under its JS caller, its node of no script as V8's
// API functions' are; time between entries into JS goes to (program), or (idle) while the program
// says it is idle.
func TestCPUProfileHostAndIdle(t *testing.T) {
	r := newRT(t)
	spin := must(t)(r.NewFunction("spin", func(FunctionCall) (Value, error) {
		for end := time.Now().Add(60 * time.Millisecond); time.Now().Before(end); {
		}
		return Value{}, nil
	}))
	if err := r.Set("spin", spin); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`function caller() { spin(); }`); err != nil {
		t.Fatal(err)
	}
	f := sampled(t, func() *cpuProfileFile {
		if err := r.StartCPUProfile(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunString(`caller()`); err != nil {
			t.Fatal(err)
		}
		r.SetProfileIdle(true)
		time.Sleep(40 * time.Millisecond)
		r.SetProfileIdle(false)
		time.Sleep(20 * time.Millisecond)
		return readCPUProfile(t, r.StopCPUProfile())
	}, func(f *cpuProfileFile) string {
		// A loaded host's 1 ms ticker can fire a third as often (darwin CI), and unevenly: a
		// windows-arm64 runner's fired 13 times in the 60 ms spin ran while it averaged 0.61 a ms. Each
		// part is held to a quarter of its share of the ticks the profile counted rather than to a
		// count of them.
		perMS := float64(len(f.Samples)) / (float64(f.EndTime-f.StartTime) / 1000)
		for _, c := range []struct {
			path []string
			ms   float64
		}{{[]string{"caller", "spin"}, 60}, {[]string{"(idle)"}, 40}, {[]string{"(program)"}, 20}} {
			if n := f.hits(c.path...); n == 0 || float64(n) < c.ms*perMS/4 {
				return fmt.Sprintf("%d samples in %s, at %.2f a ms", n, strings.Join(c.path, ">"), perMS)
			}
		}
		return ""
	})
	for _, n := range f.Nodes {
		if c := n.CallFrame; c.FunctionName == "spin" && (c.URL != "" || c.ScriptID != "0") {
			t.Errorf("spin's node is of script %q (id %s), want none", c.URL, c.ScriptID)
		}
	}
	if r.StopCPUProfile() != nil {
		t.Fatal("a second stop has a profile")
	}
}

// TestCPUProfileInAsyncBodies runs async functions' bodies, entered from machine code with no
// return address on the stack, under Go's CPU profiler, whose signal lands in them and in the
// kernels they call: its unwinder must stop at the call rather than find it its own caller.
func TestCPUProfileInAsyncBodies(t *testing.T) {
	if !NativeSupported() {
		t.Skip("no machine code on this platform")
	}
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := pprof.StartCPUProfile(io.Discard); err != nil {
		t.Skip("a CPU profile is already running:", err)
	}
	defer pprof.StopCPUProfile()
	if _, err := r.RunScript("async.js", `
const o = {a: 1, b: 2, get c() { return this.a; }};
async function f(o) { let s = 0; for (let i = 0; i < 2000; i++) s += o.a + o.b + o.c; return s; }
let n = 0;
function run() { for (let k = 0; k < 2000; k++) f(o).then(v => { n += v; }); }
`); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		if _, err := r.RunScript("run.js", "run()"); err != nil {
			t.Fatal(err)
		}
	}
}
