package js

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
)

// HeapProfile is a sampling heap profile of the JS a Runtime ran (StartSamplingHeapProfiler).
type HeapProfile struct {
	p *jsruntime.HeapProfile
}

// StartSamplingHeapProfiler starts sampling the allocations about every interval bytes, as V8's
// SamplingHeapProfiler does (0 picks V8's 512 KB), each sample's stack depth frames deep at most (0
// picks the 128 DevTools asks for). A sample lasts while its cell does. It reports whether it
// started: false while a profile runs.
func (r *Runtime) StartSamplingHeapProfiler(interval uint64, depth int) bool {
	if interval == 0 {
		interval = 512 << 10
	}
	if depth == 0 {
		depth = 128
	}
	return r.vm.StartSamplingHeapProfiler(interval, depth)
}

// StopSamplingHeapProfiler stops the profile StartSamplingHeapProfiler started and returns it; nil if
// none runs.
func (r *Runtime) StopSamplingHeapProfiler() *HeapProfile {
	p := r.vm.StopSamplingHeapProfiler()
	if p == nil {
		return nil
	}
	return &HeapProfile{p: p}
}

// Samples is how many samples the profile holds, those of the cells still live.
func (p *HeapProfile) Samples() int { return len(p.p.Samples) }

// WriteJSON writes the profile as the .heapprofile JSON Chrome DevTools loads, as V8's inspector
// writes its SamplingHeapProfile: the tree from the root, a node's selfSize the bytes its samples
// stand for, its call frame's line and column 0-based; the samples by ordinal, each its size the
// bytes it stands for. Only f.URL applies.
func (p *HeapProfile) WriteJSON(w io.Writer, f ProfileFormat) error {
	type callFrame struct {
		FunctionName string `json:"functionName"`
		ScriptID     string `json:"scriptId"`
		URL          string `json:"url"`
		LineNumber   int    `json:"lineNumber"`
		ColumnNumber int    `json:"columnNumber"`
	}
	type node struct {
		CallFrame callFrame `json:"callFrame"`
		SelfSize  uint64    `json:"selfSize"`
		ID        int       `json:"id"`
		Children  []*node   `json:"children"`
	}
	type sample struct {
		Size    uint64 `json:"size"`
		NodeID  int    `json:"nodeId"`
		Ordinal uint64 `json:"ordinal"`
	}
	type profile struct {
		Head    *node    `json:"head"`
		Samples []sample `json:"samples"`
	}
	url := f.URL
	if url == nil {
		url = func(name string) string { return name }
	}
	nodes := make([]*node, len(p.p.Nodes))
	for i, n := range p.p.Nodes {
		on := &node{ID: n.ID, Children: []*node{}, CallFrame: callFrame{FunctionName: n.FunctionName,
			ScriptID: strconv.Itoa(n.ScriptID), URL: url(n.ScriptName), LineNumber: n.Line - 1, ColumnNumber: n.Column - 1}}
		for _, a := range n.Allocations {
			on.SelfSize += a.Size * a.Count
		}
		nodes[i] = on
		if n.Parent >= 0 {
			nodes[n.Parent].Children = append(nodes[n.Parent].Children, on)
		}
	}
	out := profile{Samples: make([]sample, len(p.p.Samples))}
	if len(nodes) > 0 {
		out.Head = nodes[0]
	}
	for i, s := range p.p.Samples {
		out.Samples[i] = sample{Size: s.Size * s.Count, NodeID: p.p.Nodes[s.Node].ID, Ordinal: s.Ordinal}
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
