package js

import (
	"bytes"
	"encoding/json"
	"testing"
)

type heapProfileNode struct {
	CallFrame struct {
		FunctionName string `json:"functionName"`
		ScriptID     string `json:"scriptId"`
		URL          string `json:"url"`
		LineNumber   int    `json:"lineNumber"`
		ColumnNumber int    `json:"columnNumber"`
	} `json:"callFrame"`
	SelfSize uint64             `json:"selfSize"`
	ID       int                `json:"id"`
	Children []*heapProfileNode `json:"children"`
}

type heapProfileFile struct {
	Head    *heapProfileNode `json:"head"`
	Samples []struct {
		Size    uint64 `json:"size"`
		NodeID  int    `json:"nodeId"`
		Ordinal uint64 `json:"ordinal"`
	} `json:"samples"`
	byID map[int]*heapProfileNode
}

func readHeapProfile(t *testing.T, p *HeapProfile) *heapProfileFile {
	t.Helper()
	if p == nil {
		t.Fatal("no profile")
	}
	var buf bytes.Buffer
	if err := p.WriteJSON(&buf, ProfileFormat{}); err != nil {
		t.Fatal(err)
	}
	f := &heapProfileFile{byID: map[int]*heapProfileNode{}}
	if err := json.Unmarshal(buf.Bytes(), f); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if f.Head == nil || f.Head.ID != 1 || f.Head.CallFrame.FunctionName != "(root)" || f.Head.CallFrame.LineNumber != -1 {
		t.Fatalf("head %+v", f.Head)
	}
	var walk func(n *heapProfileNode)
	walk = func(n *heapProfileNode) {
		if f.byID[n.ID] != nil {
			t.Fatalf("node id %d twice", n.ID)
		}
		f.byID[n.ID] = n
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(f.Head)
	sampled := map[int]bool{}
	for i, s := range f.Samples {
		if f.byID[s.NodeID] == nil || s.Size == 0 || i > 0 && s.Ordinal <= f.Samples[i-1].Ordinal {
			t.Fatalf("sample %d: %+v", i, s)
		}
		sampled[s.NodeID] = true
	}
	if len(f.Samples) != p.Samples() {
		t.Fatalf("%d samples written of %d", len(f.Samples), p.Samples())
	}
	for id, n := range f.byID {
		if (n.SelfSize != 0) != sampled[id] {
			t.Fatalf("node %d %q: self size %d, sampled %v", id, n.CallFrame.FunctionName, n.SelfSize, sampled[id])
		}
		if len(n.Children) == 0 && !sampled[id] {
			t.Fatalf("leaf %d %q has no sample", id, n.CallFrame.FunctionName)
		}
	}
	return f
}

// find is the first node named name, preorder.
func (f *heapProfileFile) find(name string) *heapProfileNode {
	var found *heapProfileNode
	var walk func(n *heapProfileNode)
	walk = func(n *heapProfileNode) {
		if found == nil && n.CallFrame.FunctionName == name {
			found = n
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(f.Head)
	return found
}

// The cells a function keeps are sampled under it, at where V8 starts it; those it lets die are gone
// once the collector has found them dead, and so is its node.
func TestHeapProfileLive(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithInterpreterOnly()}} {
		r := newRT(t, append(opts, WithExposeGC("gc"))...)
		if !r.StartSamplingHeapProfiler(1024, 0) || r.StartSamplingHeapProfiler(1024, 0) {
			t.Fatal("start: want true, then false while it runs")
		}
		if _, err := r.RunString(`var kept = [];
function leaf(i) { return { i, a: [i, i + 1] }; }
function keep(n) { for (let i = 0; i < n; i++) kept.push(leaf(i)); }
function churn(n) { let s = 0; for (let i = 0; i < n; i++) s += [i, i].length; return s; }
keep(20000); churn(200000); gc();`); err != nil {
			t.Fatal(err)
		}
		f := readHeapProfile(t, r.StopSamplingHeapProfiler())
		if r.StopSamplingHeapProfiler() != nil {
			t.Fatal("a second stop returned a profile")
		}
		keep := f.find("keep")
		if keep == nil || keep.CallFrame.LineNumber != 2 || keep.CallFrame.ColumnNumber != 13 || keep.CallFrame.ScriptID == "0" {
			t.Fatalf("keep: %+v", keep)
		}
		if leaf := f.find("leaf"); leaf == nil || leaf.SelfSize == 0 {
			t.Fatalf("leaf: %+v", leaf)
		}
		if churn := f.find("churn"); churn != nil {
			t.Fatalf("churn's dead cells kept its node: %+v", churn)
		}
	}
}

// A builtin with a frame is a node of no script's between its caller and its callback, and a cell
// made with no JS running is "(V8 API)"'s.
func TestHeapProfileFrames(t *testing.T) {
	r := newRT(t)
	r.StartSamplingHeapProfiler(512, 0)
	if _, err := r.RunString(`var kept = [];
function viaMap() { kept.push([...Array(3000).keys()].map((i) => ({ i, t: [i] }))); }
viaMap();`); err != nil {
		t.Fatal(err)
	}
	var objs []Value
	for range 3000 {
		o, err := r.NewObject()
		if err != nil {
			t.Fatal(err)
		}
		objs = append(objs, o)
	}
	held, err := r.NewArray(objs...)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("held", held); err != nil {
		t.Fatal(err)
	}
	f := readHeapProfile(t, r.StopSamplingHeapProfiler())
	m := f.find("map")
	if m == nil || m.CallFrame.ScriptID != "0" || m.CallFrame.URL != "" || m.CallFrame.LineNumber != -1 {
		t.Fatalf("map: %+v", m)
	}
	if len(m.Children) != 1 || m.Children[0].CallFrame.FunctionName != "" || m.Children[0].SelfSize == 0 {
		t.Fatalf("map's callback: %+v", m.Children)
	}
	if api := f.find("(V8 API)"); api == nil || api.SelfSize == 0 || api.CallFrame.ScriptID != "0" {
		t.Fatalf("(V8 API): %+v", api)
	}
}
