package js

import (
	"bytes"
	"encoding/json"
	"testing"
)

type snapshotFile struct {
	Snapshot struct {
		NodeCount int `json:"node_count"`
		EdgeCount int `json:"edge_count"`
	} `json:"snapshot"`
	Nodes   []uint64 `json:"nodes"`
	Edges   []uint64 `json:"edges"`
	Strings []string `json:"strings"`
}

// A snapshot is V8's format, consistent with itself, and names what the script holds; the walk
// leaves the collector as it found it.
func TestHeapSnapshot(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithInterpreterOnly()}} {
		r := newRT(t, opts...)
		foo, err := r.RunString(`
			class Foo { constructor(n) { this.n = n; this.label = "foo-" + n; } }
			const counter = (() => { let hits = 0; return function counterFn() { return ++hits; }; })();
			globalThis.keep = {
				foos: [new Foo(1), new Foo(2)],
				map: new Map([["k", { inMap: true }]]),
				text: "hello-snapshot",
				counter,
				re: /snap+/g,
				big: 12345678901234567890n,
				sym: Symbol("snapsym"),
				pi: 3.25,
			};
			keep.self = keep;
			Foo`)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := r.WriteHeapSnapshot(&buf, true); err != nil {
			t.Fatal(err)
		}
		var s snapshotFile
		if err := json.Unmarshal(buf.Bytes(), &s); err != nil {
			t.Fatalf("not JSON: %v", err)
		}
		if len(s.Nodes) != s.Snapshot.NodeCount*7 || len(s.Edges) != s.Snapshot.EdgeCount*3 {
			t.Fatalf("counts: %d nodes (%d fields), %d edges (%d fields)", s.Snapshot.NodeCount, len(s.Nodes), s.Snapshot.EdgeCount, len(s.Edges))
		}
		sum := 0
		for i := 0; i < len(s.Nodes); i += 7 {
			sum += int(s.Nodes[i+4])
		}
		if sum != s.Snapshot.EdgeCount {
			t.Fatalf("edge counts sum to %d, want %d", sum, s.Snapshot.EdgeCount)
		}
		for i := 0; i < len(s.Edges); i += 3 {
			if to := s.Edges[i+2]; to%7 != 0 || int(to) >= len(s.Nodes) {
				t.Fatalf("edge %d points at %d", i/3, to)
			}
		}
		types := map[string]int{}
		names := map[string]bool{}
		typeNames := []string{"hidden", "array", "string", "object", "code", "closure", "regexp", "number", "native", "synthetic", "concatenated string", "sliced string", "symbol", "bigint", "object shape"}
		for i := 0; i < len(s.Nodes); i += 7 {
			name := s.Strings[s.Nodes[i+1]]
			names[typeNames[s.Nodes[i]]+":"+name] = true
			if name == "Foo" {
				types[typeNames[s.Nodes[i]]]++
			}
		}
		for _, want := range []string{"synthetic:(GC roots)", "string:hello-snapshot", "closure:counterFn", "closure:Foo",
			"regexp:snap+", "bigint:bigint", "symbol:symbol", "object:Map", "object:Array", "number:3.25", "object:system / Context"} {
			if !names[want] {
				t.Errorf("no %s node", want)
			}
		}
		if types["object"] != 2 {
			t.Errorf("%d Foo objects, want 2", types["object"])
		}
		edges := map[string]bool{}
		for i := 0; i < len(s.Edges); i += 3 {
			if s.Edges[i] == 2 {
				edges[s.Strings[s.Edges[i+1]]] = true
			}
		}
		for _, want := range []string{"foos", "label", "self", "__proto__", "counter"} {
			if !edges[want] {
				t.Errorf("no property edge %q", want)
			}
		}

		proto, err := foo.Get("prototype")
		if err != nil {
			t.Fatal(err)
		}
		found, err := r.QueryObjects(proto)
		if err != nil {
			t.Fatal(err)
		}
		if len(found) != 2 {
			t.Errorf("QueryObjects found %d, want 2", len(found))
		}
		v, err := r.RunString(`
			let junk = [];
			for (let i = 0; i < 20000; i++) junk.push({ i, s: "x" + i });
			junk = null;
			for (let i = 0; i < 20000; i++) ({ i });
			keep.foos.map(f => f.label).join() + "," + keep.counter() + keep.counter() + "," + keep.self.text`)
		if err != nil {
			t.Fatal(err)
		}
		if got := v.String(); got != "foo-1,foo-2,12,hello-snapshot" {
			t.Errorf("after the snapshot: %q", got)
		}
	}
}

// OnGC hears a collection begin and end, and HeapSpaces add up to what HeapStatistics reports.
func TestHeapStatistics(t *testing.T) {
	r := newRT(t, WithMemoryLimit(64<<20))
	var starts, ends int
	r.OnGC(func(start bool) {
		if start {
			starts++
		} else {
			ends++
		}
	})
	if _, err := r.RunString(`for (let i = 0; i < 300000; i++) ({ i, s: "x" + i });`); err != nil {
		t.Fatal(err)
	}
	if starts == 0 || starts != ends {
		t.Errorf("%d collections began, %d ended", starts, ends)
	}
	st := r.HeapStatistics()
	if st.HeapSizeLimit != 64<<20 || st.UsedHeapSize <= 0 || st.TotalHeapSize < st.UsedHeapSize || st.NativeContexts != 1 {
		t.Errorf("statistics: %+v", st)
	}
	used, size := 0, 0
	for _, s := range r.HeapSpaces() {
		used += s.Used
		size += s.Size
	}
	if used != st.UsedHeapSize || size != st.TotalHeapSize {
		t.Errorf("spaces sum to used %d size %d; statistics say %d and %d", used, size, st.UsedHeapSize, st.TotalHeapSize)
	}
}

// AddGCCallback's callbacks each hear every collection begin and end with its type, a young one's
// and a full one's both, beside OnGC's; a removed one hears no more.
func TestGCCallbacks(t *testing.T) {
	r := newRT(t, WithMemoryLimit(64<<20))
	types := map[GCType]int{}
	var open []GCType
	removeA := r.AddGCCallback(func(start bool, typ GCType) {
		if start {
			open = append(open, typ)
			types[typ]++
			return
		}
		if n := len(open); n == 0 || open[n-1] != typ {
			t.Errorf("a %d collection ended; open: %v", typ, open)
		} else {
			open = open[:n-1]
		}
	})
	var b, onGC int
	removeB := r.AddGCCallback(func(start bool, _ GCType) {
		if start {
			b++
		}
	})
	r.OnGC(func(start bool) {
		if start {
			onGC++
		}
	})
	if _, err := r.RunString(`globalThis.kept = []; for (let i = 0; i < 600000; i++) { const o = { i, s: "x" + i }; if (i % 7 == 0) kept.push(o) }`); err != nil {
		t.Fatal(err)
	}
	// One generation (ZZ_GC=eager) has no young collection to hear of.
	if (types[GCMinorMarkSweep] == 0) != ZZEagerCollection || types[GCMarkSweepCompact] == 0 {
		t.Errorf("collections by type: %v", types)
	}
	all := 0
	for _, n := range types {
		all += n
	}
	if b != all || onGC != all || len(open) != 0 {
		t.Errorf("A heard %d, B %d, OnGC %d; open %v", all, b, onGC, open)
	}
	removeA()
	removeB()
	if _, err := r.RunString(`kept = []; for (let i = 0; i < 300000; i++) ({ i, s: "y" + i });`); err != nil {
		t.Fatal(err)
	}
	heard := 0
	for _, n := range types {
		heard += n
	}
	if heard != all || b != all || onGC <= all {
		t.Errorf("after removal A heard %d, B %d (were %d); OnGC %d", heard, b, all, onGC)
	}
}

// ReduceMemory collects what the script dropped, so the heap uses less than it did.
func TestReduceMemory(t *testing.T) {
	r := newRT(t, WithMemoryLimit(64<<20))
	if _, err := r.RunString(`globalThis.kept = []; for (let i = 0; i < 20000; i++) { const a = new Array(16).fill(i); if (i % 2) kept.push(a) }`); err != nil {
		t.Fatal(err)
	}
	gcs := 0
	r.OnGC(func(start bool) {
		if start {
			gcs++
		}
	})
	before := r.HeapStatistics().UsedHeapSize
	r.ReduceMemory()
	if after := r.HeapStatistics().UsedHeapSize; gcs != 1 || after >= before {
		t.Errorf("%d collections; heap used %d before, %d after", gcs, before, after)
	}
}

// A split into many pieces on a heap whose free memory is small blocks runs again from its start
// only a few times, each time with room for more than it made before, rather than once per block,
// leaving each full of pieces made for nothing.
func TestSplitOnFragmentedHeap(t *testing.T) {
	r := newRT(t, WithMemoryLimit(64<<20))
	if _, err := r.RunString(`globalThis.keep = []; { const drop = []; for (let i = 0; i < 4000; i++) (i % 2 ? keep : drop).push(new Array(60).fill(i)) }
globalThis.codes = Array.from({length: 250}, (_, i) => String.fromCharCode(65 + i % 26, 65 + (i / 26 | 0))).join(" ");`); err != nil {
		t.Fatal(err)
	}
	r.ReduceMemory()
	before := r.HeapStatistics().UsedHeapSize
	v, err := r.RunString(`codes.split(" ").length`)
	if err != nil {
		t.Fatal(err)
	}
	grew := r.HeapStatistics().UsedHeapSize - before
	if n, _ := v.ToInteger(); n != 250 || grew > 64<<10 {
		t.Fatalf("split into %d pieces; the heap grew %d bytes", n, grew)
	}
}
