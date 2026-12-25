package js

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strconv"
	"time"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
)

// CPUProfile is a sampled CPU profile of the JS a Runtime ran (StartCPUProfile).
type CPUProfile struct {
	p *jsruntime.CPUProfile
}

// StartCPUProfile starts sampling the running JS stack every interval, as V8's CpuProfiler does
// (DevTools' default is 1ms; 0 picks that). Time no JS runs is charged to "(program)", or to
// "(idle)" while SetProfileIdle says the program waits for work. A profile already running is
// restarted.
func (r *Runtime) StartCPUProfile(interval time.Duration) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	r.vm.StartCPUProfile(interval)
	return nil
}

// StopCPUProfile stops the profile StartCPUProfile started and returns it; nil if none runs.
func (r *Runtime) StopCPUProfile() *CPUProfile {
	p := r.vm.StopCPUProfile()
	if p == nil {
		return nil
	}
	return &CPUProfile{p: p}
}

// SetProfileIdle says whether the program is idle, waiting for work rather than running code of
// its own, until it says otherwise (V8's CpuProfiler::SetIdle).
func (r *Runtime) SetProfileIdle(idle bool) {
	r.vm.SetProfileIdle(idle)
}

// Samples is how many samples the profile took.
func (p *CPUProfile) Samples() int { return len(p.p.Samples) }

// ProfileFormat is how WriteJSON writes what V8's inspector client decides: a call frame's url, and
// the clock of the profile's times.
type ProfileFormat struct {
	// URL is the url of a call frame of the script named name; nil keeps the name.
	URL func(name string) string
	// Micros is t on the clock the profile's startTime and endTime are on, in microseconds; nil is the
	// Unix epoch's.
	Micros func(t time.Time) int64
}

// WriteJSON writes the profile as the .cpuprofile JSON Chrome DevTools loads, as V8's inspector
// writes its Profile: the nodes in preorder from the root, each a child of the node before it or of
// one of that node's ancestors, their ids in the order they were made, their call frames' lines
// and columns 0-based, their positionTicks' lines 1-based and in order.
func (p *CPUProfile) WriteJSON(w io.Writer, f ProfileFormat) error {
	type callFrame struct {
		FunctionName string `json:"functionName"`
		ScriptID     string `json:"scriptId"`
		URL          string `json:"url"`
		LineNumber   int    `json:"lineNumber"`
		ColumnNumber int    `json:"columnNumber"`
	}
	type positionTick struct {
		Line  int `json:"line"`
		Ticks int `json:"ticks"`
	}
	type node struct {
		ID            int            `json:"id"`
		CallFrame     callFrame      `json:"callFrame"`
		HitCount      int            `json:"hitCount"`
		Children      []int          `json:"children,omitempty"`
		PositionTicks []positionTick `json:"positionTicks,omitempty"`
	}
	type profile struct {
		Nodes      []node  `json:"nodes"`
		StartTime  int64   `json:"startTime"`
		EndTime    int64   `json:"endTime"`
		Samples    []int   `json:"samples"`
		TimeDeltas []int64 `json:"timeDeltas"`
	}
	url, micros := f.URL, f.Micros
	if url == nil {
		url = func(name string) string { return name }
	}
	if micros == nil {
		micros = time.Time.UnixMicro
	}
	nodes := make([]node, len(p.p.Nodes))
	for i, n := range p.p.Nodes {
		on := &nodes[i]
		*on = node{ID: i + 1, HitCount: n.HitCount, CallFrame: callFrame{FunctionName: n.FunctionName,
			ScriptID: strconv.Itoa(n.ScriptID), URL: url(n.ScriptName), LineNumber: n.Line - 1, ColumnNumber: n.Column - 1}}
		for _, line := range slices.Sorted(maps.Keys(n.LineTicks)) {
			on.PositionTicks = append(on.PositionTicks, positionTick{line, n.LineTicks[line]})
		}
		if n.Parent >= 0 {
			nodes[n.Parent].Children = append(nodes[n.Parent].Children, i+1)
		}
	}
	out := profile{Nodes: make([]node, 0, len(nodes)), Samples: make([]int, len(p.p.Samples)),
		TimeDeltas: make([]int64, len(p.p.Times))}
	if len(nodes) > 0 {
		for stack := []int{1}; len(stack) > 0; {
			n := &nodes[stack[len(stack)-1]-1]
			stack = stack[:len(stack)-1]
			out.Nodes = append(out.Nodes, *n)
			for i := len(n.Children) - 1; i >= 0; i-- {
				stack = append(stack, n.Children[i])
			}
		}
	}
	for i, s := range p.p.Samples {
		out.Samples[i] = s + 1
	}
	out.StartTime, out.EndTime = micros(p.p.Start), micros(p.p.End)
	last := int64(0)
	for i, t := range p.p.Times {
		at := t.Microseconds()
		out.TimeDeltas[i] = at - last
		last = at
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return err
	}
	_, err := w.Write(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
	return err
}
