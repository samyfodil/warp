package js

import (
	"bufio"
	"io"
	"slices"
	"strconv"
	"time"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
)

// HeapSpace is one region of the engine's arena: the immortal prefix sealed at startup
// ("tenured_space"), the collected heap above it ("heap_space"), the stack ("stack_space").
type HeapSpace struct {
	Name                  string
	Size, Used, Available int
}

// HeapStatistics is the engine's heap as V8's GetHeapStatistics reports one.
type HeapStatistics struct {
	TotalHeapSize           int // what the arena has laid out, live or free
	TotalHeapSizeExecutable int // installed machine code
	TotalAvailableSize      int // what the memory limit still allows
	UsedHeapSize            int
	HeapSizeLimit           int
	ExternalMemory          int // bytes held outside the arena (SharedArrayBuffer stores)
	NativeContexts          int // realms
}

// HeapStatistics reports the heap now.
func (r *Runtime) HeapStatistics() HeapStatistics {
	if r.faultErr != nil {
		return HeapStatistics{}
	}
	used := int(r.vm.HeapUsed())
	limit := r.memBytes
	avail := limit - used
	if avail < 0 {
		avail = 0
	}
	machine, _, _ := r.vm.CodeStatistics()
	return HeapStatistics{
		TotalHeapSizeExecutable: machine,
		TotalHeapSize:           int(r.vm.HeapSize()),
		TotalAvailableSize:      avail,
		UsedHeapSize:            used,
		HeapSizeLimit:           limit,
		ExternalMemory:          int(r.vm.ExternalMemory()),
		NativeContexts:          r.vm.Realms(),
	}
}

// CodeStatistics is the code the Runtime holds, as V8's GetHeapCodeAndMetadataStatistics reports
// it: installed machine code, the bytecode of every unit loaded, and their source text.
type CodeStatistics struct {
	MachineCode, Bytecode, Source int
}

// CodeStatistics reports the code held now.
func (r *Runtime) CodeStatistics() CodeStatistics {
	if r.faultErr != nil {
		return CodeStatistics{}
	}
	m, b, s := r.vm.CodeStatistics()
	return CodeStatistics{MachineCode: m, Bytecode: b, Source: s}
}

// HeapSpaces reports the arena's regions now.
func (r *Runtime) HeapSpaces() []HeapSpace {
	if r.faultErr != nil {
		return nil
	}
	var out []HeapSpace
	for _, s := range r.vm.HeapSpaces() {
		out = append(out, HeapSpace{Name: s.Name, Size: int(s.Size), Used: int(s.Used), Available: int(s.Available)})
	}
	return out
}

// ReduceMemory collects garbage and gives back to the system every whole page of the heap's free
// memory, not only those of the large free runs every collection gives back, as V8's memory reducer
// collects once allocation has slowed: it is for when the program has allocated little for a while,
// and so is not soon to need the pages again. It does nothing while JS runs.
func (r *Runtime) ReduceMemory() {
	if r.faultErr != nil {
		return
	}
	r.sweep(false)
	r.vm.ReduceMemory()
}

// MemoryReducer runs V8's memory reducer: some time after a collection grew the heap, once the
// program allocates slowly, it collects twice as ReduceMemory does, so that a heap grown while the
// program was busy gives back what it no longer holds once the program idles. It is to be called
// between tasks, as V8's platform runs the reducer's timer task, and again once the time it returns
// has passed, false while it waits for a collection.
func (r *Runtime) MemoryReducer() (time.Duration, bool) {
	if r.faultErr != nil {
		return 0, false
	}
	return r.vm.MemoryReducer()
}

// OnGC installs fn to hear each garbage collection begin (start true) and end; nil removes it. fn
// runs inside the collection: it must not call into the Runtime.
func (r *Runtime) OnGC(fn func(start bool)) {
	r.onGC = fn
	r.observeGC()
}

// GCType is a collection's kind, by V8's GCType value.
type GCType int

const (
	GCMinorMarkSweep     GCType = GCType(jsruntime.GCMinorMarkSweep)     // a young-generation collection
	GCMarkSweepCompact   GCType = GCType(jsruntime.GCMarkSweepCompact)   // a full collection, an incremental mark's final pause too
	GCIncrementalMarking GCType = GCType(jsruntime.GCIncrementalMarking) // the start of an incremental mark
)

type gcCallback struct{ fn func(start bool, typ GCType) }

// AddGCCallback installs fn to hear each garbage collection begin (start true) and end, with its
// type, as V8's AddGCPrologueCallback and AddGCEpilogueCallback do; remove takes it out, and may be
// called from a callback. fn runs inside the collection: it must not call into the Runtime.
func (r *Runtime) AddGCCallback(fn func(start bool, typ GCType)) (remove func()) {
	c := &gcCallback{fn}
	r.gcCallbacks = append(r.gcCallbacks, c)
	r.observeGC()
	return func() {
		if i := slices.Index(r.gcCallbacks, c); i >= 0 {
			// A new slice: a dispatch under way ranges over the old one.
			r.gcCallbacks = slices.Concat(r.gcCallbacks[:i], r.gcCallbacks[i+1:])
			r.observeGC()
		}
	}
}

// observeGC installs the collector's observer while anyone listens.
func (r *Runtime) observeGC() {
	if r.onGC == nil && len(r.gcCallbacks) == 0 {
		r.vm.SetGCObserver(nil)
		return
	}
	r.vm.SetGCObserver(func(start bool, typ jsruntime.GCType) {
		if r.onGC != nil {
			r.onGC(start)
		}
		for _, c := range r.gcCallbacks {
			c.fn(start, GCType(typ))
		}
	})
}

// QueryObjects returns every object reachable now whose prototype chain holds proto (V8's
// HeapProfiler::QueryObjects), after the Values Go dropped are released, as V8 collects first.
func (r *Runtime) QueryObjects(proto Value) ([]Value, error) {
	if r.faultErr != nil {
		return nil, r.faultErr
	}
	r.releaseDropped()
	raw, err := r.vm.QueryObjects(r.own(proto))
	if err != nil {
		return nil, err
	}
	out := make([]Value, len(raw))
	for i, v := range raw {
		if out[i], err = r.wrap(v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// WriteHeapSnapshot writes what is reachable now as a V8 heap snapshot, the .heapsnapshot JSON
// Chrome DevTools loads. exposeNumericValues gives each non-integer number a property holds a
// node of its own. Like QueryObjects it releases the Values Go dropped first.
func (r *Runtime) WriteHeapSnapshot(w io.Writer, exposeNumericValues bool) error {
	if r.faultErr != nil {
		return r.faultErr
	}
	r.releaseDropped()
	g, err := r.vm.HeapGraph(exposeNumericValues)
	if err != nil {
		return err
	}
	return writeSnapshot(w, g)
}

const snapshotMeta = `{"snapshot":{"meta":{"node_fields":["type","name","id","self_size","edge_count","trace_node_id","detachedness"],` +
	`"node_types":[["hidden","array","string","object","code","closure","regexp","number","native","synthetic","concatenated string","sliced string","symbol","bigint","object shape"],"string","number","number","number","number","number"],` +
	`"edge_fields":["type","name_or_index","to_node"],` +
	`"edge_types":[["context","element","property","internal","hidden","shortcut","weak"],"string_or_number","node"],` +
	`"trace_function_info_fields":["function_id","name","script_name","script_id","line","column"],` +
	`"trace_node_fields":["id","function_info_index","count","size","children"],` +
	`"sample_fields":["timestamp_us","last_assigned_id"],` +
	`"location_fields":["object_index","script_id","line","column"]},`

const nodeFieldCount = 7

func writeSnapshot(w io.Writer, g *jsruntime.HeapGraph) error {
	bw := bufio.NewWriterSize(w, 64<<10)
	strs := []string{"<dummy>"}
	index := map[string]int{"<dummy>": 0}
	str := func(s string) int {
		if i, ok := index[s]; ok {
			return i
		}
		index[s] = len(strs)
		strs = append(strs, s)
		return len(strs) - 1
	}
	var num []byte
	field := func(sep string, n uint64) {
		bw.WriteString(sep)
		num = strconv.AppendUint(num[:0], n, 10)
		bw.Write(num)
	}
	bw.WriteString(snapshotMeta)
	bw.WriteString(`"node_count":` + strconv.Itoa(len(g.Nodes)) + `,"edge_count":` + strconv.Itoa(len(g.Edges)) + `,"trace_function_count":0},` + "\n" + `"nodes":[`)
	for i, n := range g.Nodes {
		sep := ","
		if i == 0 {
			sep = ""
		} else {
			bw.WriteString("\n")
		}
		field(sep, uint64(n.Type))
		field(",", uint64(str(n.Name)))
		field(",", n.ID)
		field(",", n.SelfSize)
		field(",", uint64(n.EdgeCount))
		bw.WriteString(",0,0")
	}
	bw.WriteString("],\n" + `"edges":[`)
	for i, e := range g.Edges {
		sep := ","
		if i == 0 {
			sep = ""
		} else {
			bw.WriteString("\n")
		}
		field(sep, uint64(e.Type))
		if e.Type == jsruntime.EdgeElement || e.Type == jsruntime.EdgeHidden {
			field(",", uint64(e.Index))
		} else {
			field(",", uint64(str(e.Name)))
		}
		field(",", uint64(e.To*nodeFieldCount))
	}
	bw.WriteString("],\n" + `"trace_function_infos":[],` + "\n" + `"trace_tree":[],` + "\n" + `"samples":[],` + "\n" + `"locations":[],` + "\n" + `"strings":[`)
	for i, s := range strs {
		if i > 0 {
			bw.WriteString(",\n")
		}
		writeJSONString(bw, s)
	}
	bw.WriteString("]}")
	return bw.Flush()
}

func writeJSONString(bw *bufio.Writer, s string) {
	const hex = "0123456789abcdef"
	bw.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			bw.WriteByte('\\')
			bw.WriteByte(c)
		case c == '\n':
			bw.WriteString(`\n`)
		case c == '\r':
			bw.WriteString(`\r`)
		case c == '\t':
			bw.WriteString(`\t`)
		case c < 0x20:
			bw.WriteString(`\u00`)
			bw.WriteByte(hex[c>>4])
			bw.WriteByte(hex[c&0xF])
		case c == 0xED && i+2 < len(s) && s[i+1] >= 0xA0: // a lone surrogate, which a string holds as WTF-8
			u := uint16(c&0x0F)<<12 | uint16(s[i+1]&0x3F)<<6 | uint16(s[i+2]&0x3F)
			bw.WriteString(`\u`)
			for shift := 12; shift >= 0; shift -= 4 {
				bw.WriteByte(hex[u>>shift&0xF])
			}
			i += 2
		default:
			bw.WriteByte(c)
		}
	}
	bw.WriteByte('"')
}

// releaseDropped runs the Go collector and releases every pin and Global it finds dropped: the first
// sweep splits every batch, so a Value Go kept holds only its own slot by the second.
func (r *Runtime) releaseDropped() {
	r.goGC()
	r.sweep(true)
	r.goGC()
	r.sweepPins()
	r.pinsAtGoGC = r.nextSlot - len(r.freeSlots)
}
