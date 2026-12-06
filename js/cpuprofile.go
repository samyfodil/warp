package js

import (
	"bufio"
	"encoding/json"
	"io"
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

// WriteJSON writes the profile as the .cpuprofile JSON Chrome DevTools loads: V8's Profile of the
// DevTools protocol, its nodes' call frames' lines and columns 0-based.
func (p *CPUProfile) WriteJSON(w io.Writer) error {
	type callFrame struct {
		FunctionName string `json:"functionName"`
		ScriptID     string `json:"scriptId"`
		URL          string `json:"url"`
		LineNumber   int    `json:"lineNumber"`
		ColumnNumber int    `json:"columnNumber"`
	}
	type node struct {
		ID        int       `json:"id"`
		CallFrame callFrame `json:"callFrame"`
		HitCount  int       `json:"hitCount"`
		Children  []int     `json:"children,omitempty"`
	}
	type profile struct {
		Nodes      []node  `json:"nodes"`
		StartTime  int64   `json:"startTime"`
		EndTime    int64   `json:"endTime"`
		Samples    []int   `json:"samples"`
		TimeDeltas []int64 `json:"timeDeltas"`
	}
	scripts := map[string]string{"": "0"}
	out := profile{Nodes: make([]node, len(p.p.Nodes)), Samples: make([]int, len(p.p.Samples)),
		TimeDeltas: make([]int64, len(p.p.Times))}
	for i, n := range p.p.Nodes {
		id, ok := scripts[n.ScriptName]
		if !ok {
			id = strconv.Itoa(len(scripts))
			scripts[n.ScriptName] = id
		}
		out.Nodes[i] = node{ID: i + 1, HitCount: n.HitCount, CallFrame: callFrame{FunctionName: n.FunctionName, ScriptID: id,
			URL: n.ScriptName, LineNumber: n.Line - 1, ColumnNumber: n.Column - 1}}
		if n.Parent >= 0 {
			out.Nodes[n.Parent].Children = append(out.Nodes[n.Parent].Children, i+1)
		}
	}
	for i, s := range p.p.Samples {
		out.Samples[i] = s + 1
	}
	start := p.p.Start.UnixMicro()
	out.StartTime, out.EndTime = start, p.p.End.UnixMicro()
	last := int64(0)
	for i, t := range p.p.Times {
		at := t.Microseconds()
		out.TimeDeltas[i] = at - last
		last = at
	}
	bw := bufio.NewWriter(w)
	if err := json.NewEncoder(bw).Encode(out); err != nil {
		return err
	}
	return bw.Flush()
}
