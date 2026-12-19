package js

import (
	"bytes"
	"encoding/json"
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
		HitCount int   `json:"hitCount"`
		Children []int `json:"children"`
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
	if err := p.WriteJSON(&buf); err != nil {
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

// A profile charges a hot function's samples to it, under the function that calls it, on every
// tier.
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
		if err := r.StartCPUProfile(time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunString(`outer(150)`); err != nil {
			t.Fatal(err)
		}
		f := readCPUProfile(t, r.StopCPUProfile())
		all, hot := len(f.Samples), f.hits("outer", "hot")
		if hot < 10 || hot*2 < all {
			t.Fatalf("interp=%v: %d of %d samples in outer>hot", opts != nil, hot, all)
		}
		for _, n := range f.Nodes {
			if n.CallFrame.FunctionName == "hot" && (n.CallFrame.LineNumber != 1 || n.CallFrame.ColumnNumber != 3) {
				t.Fatalf("hot at %d:%d", n.CallFrame.LineNumber, n.CallFrame.ColumnNumber)
			}
		}
	}
}

// Time a Go function spends is charged to it, under its JS caller; time between entries into JS
// goes to (program), or (idle) while the program says it is idle.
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
	f := readCPUProfile(t, r.StopCPUProfile())
	// A loaded host's 1 ms ticker can fire a third as often (darwin CI), and unevenly: a windows-arm64
	// runner's fired 13 times in the 60 ms spin ran while it averaged 0.61 a ms. Each part is held to
	// a quarter of its share of the ticks the profile counted rather than to a count of them.
	perMS := float64(len(f.Samples)) / (float64(f.EndTime-f.StartTime) / 1000)
	for _, c := range []struct {
		path []string
		ms   float64
	}{{[]string{"caller", "spin"}, 60}, {[]string{"(idle)"}, 40}, {[]string{"(program)"}, 20}} {
		if n := f.hits(c.path...); n == 0 || float64(n) < c.ms*perMS/4 {
			t.Fatalf("%d samples in %s, at %.2f a ms", n, strings.Join(c.path, ">"), perMS)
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
