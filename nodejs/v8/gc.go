package v8

import (
	"strconv"
	"strings"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// gcProfiler is node's GCProfiler: a JSON record of each collection between start and stop, its
// type, the heap before and after and the time it took. A collection that begins inside another is
// not recorded, as node's is not.
type gcProfiler struct {
	r       *js.Runtime
	state   int // 0 initialized, 1 started, 2 stopped
	out     strings.Builder
	first   bool
	began   int64
	current js.GCType
	remove  func()
}

// gcTypeName is node's GetGCTypeName, which names no minor mark-sweep.
func gcTypeName(t js.GCType) string {
	switch t {
	case js.GCMarkSweepCompact:
		return "MarkSweepCompact"
	case js.GCIncrementalMarking:
		return "IncrementalMarking"
	}
	return "Unknown"
}

func (*gcProfiler) LibObject() {}

func gcProfilerClass(r *js.Runtime) (js.Value, error) {
	ctor, err := r.NewAPIConstructor("GCProfiler", func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.SetHostData(call.This, newGCProfiler(r))
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := goutil.DropConstructor(proto); err != nil {
		return js.Value{}, err
	}
	method := func(f func(p *gcProfiler) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			d, ok := r.HostData(call.This)
			p, _ := d.(*gcProfiler)
			if !ok || p == nil {
				return js.Value{}, nil
			}
			return f(p)
		}
	}
	if err := goutil.SetFunc(r, proto, "start", method(func(p *gcProfiler) (js.Value, error) {
		p.start()
		return js.Value{}, nil
	})); err != nil {
		return js.Value{}, err
	}
	if err := goutil.SetFunc(r, proto, "stop", method(func(p *gcProfiler) (js.Value, error) {
		data, ok := p.stop()
		if !ok {
			return js.Value{}, nil
		}
		return r.ToValue(data)
	})); err != nil {
		return js.Value{}, err
	}
	return ctor, goutil.ConstructorLast(proto, ctor)
}

func newGCProfiler(r *js.Runtime) *gcProfiler { return &gcProfiler{r: r, first: true} }

// start records the collections from now on, once.
func (p *gcProfiler) start() {
	if p.state != 0 {
		return
	}
	p.out.WriteString(`{"version":1,"startTime":` + strconv.FormatInt(time.Now().UnixMilli(), 10) + `,"statistics":[`)
	p.remove = p.r.AddGCCallback(p.observe)
	p.state = 1
}

// stop ends the record and is its JSON; ok is false unless the profiler was started and not yet
// stopped.
func (p *gcProfiler) stop() (data string, ok bool) {
	if p.state != 1 {
		return "", false
	}
	p.remove()
	p.out.WriteString(`],"endTime":` + strconv.FormatInt(time.Now().UnixMilli(), 10) + `}`)
	p.state = 2
	return p.out.String(), true
}

func (p *gcProfiler) observe(start bool, typ js.GCType) {
	if start {
		if p.current != 0 {
			return
		}
		if !p.first {
			p.out.WriteByte(',')
		}
		p.first = false
		p.out.WriteString(`{"gcType":"` + gcTypeName(typ) + `","beforeGC":{`)
		p.heap()
		p.out.WriteString(`}`)
		p.current = typ
		p.began = nodehost.Hrtime()
		return
	}
	if typ != p.current {
		return
	}
	p.current = 0
	cost := float64(nodehost.Hrtime()-p.began) / 1e3
	p.out.WriteString(`,"cost":` + strconv.FormatFloat(cost, 'g', 6, 64) + `,"afterGC":{`)
	p.heap()
	p.out.WriteString(`}}`)
}

// heap is node's SetHeapStatistics: the heap's statistics and its spaces'.
func (p *gcProfiler) heap() {
	s := p.r.HeapStatistics()
	w := &p.out
	kv := func(sep, k string, v int) { w.WriteString(sep + `"` + k + `":` + strconv.Itoa(v)) }
	w.WriteString(`"heapStatistics":{`)
	kv("", "totalHeapSize", s.TotalHeapSize)
	kv(",", "totalHeapSizeExecutable", s.TotalHeapSizeExecutable)
	kv(",", "totalPhysicalSize", s.TotalHeapSize)
	kv(",", "totalAvailableSize", s.TotalAvailableSize)
	kv(",", "totalGlobalHandlesSize", 0)
	kv(",", "usedGlobalHandlesSize", 0)
	kv(",", "usedHeapSize", s.UsedHeapSize)
	kv(",", "heapSizeLimit", s.HeapSizeLimit)
	kv(",", "mallocedMemory", 0)
	kv(",", "externalMemory", s.ExternalMemory)
	kv(",", "peakMallocedMemory", 0)
	w.WriteString(`},"heapSpaceStatistics":[`)
	for i, sp := range p.r.HeapSpaces() {
		if i > 0 {
			w.WriteByte(',')
		}
		w.WriteString(`{"spaceName":` + strconv.Quote(sp.Name))
		kv(",", "spaceSize", sp.Size)
		kv(",", "spaceUsedSize", sp.Used)
		kv(",", "spaceAvailableSize", sp.Available)
		kv(",", "physicalSpaceSize", sp.Size)
		w.WriteByte('}')
	}
	w.WriteByte(']')
}

// nearHeapLimit is node's heap-limit snapshot watch: once a collection leaves the heap within a
// tenth of its limit, a snapshot (numbers exposed) is written to --diagnostic-dir or the working
// directory, up to n of them. The engine's limit is fixed, so where V8 raises its limit to make room
// for the snapshot, here the snapshot is taken outside the arena once the collection is done.
func nearHeapLimit(r *js.Runtime, n int) {
	if n <= 0 {
		return
	}
	taken, pending := 0, false
	var remove func()
	remove = r.AddGCCallback(func(start bool, _ js.GCType) {
		if start || pending {
			return
		}
		s := r.HeapStatistics()
		if s.UsedHeapSize < s.HeapSizeLimit-s.HeapSizeLimit/10 {
			return
		}
		loop := eventloop.Get(r)
		if loop == nil {
			return
		}
		pending = true
		loop.RunOnLoop(func(r *js.Runtime) {
			pending = false
			dir, err := diagnosticDir(r)
			if err != nil {
				loop.HandleError(err)
				return
			}
			name := builtin.DiagnosticFilename(r, builtin.ThreadID(r), "Heap", "heapsnapshot")
			if dir != "" {
				name = strings.TrimSuffix(dir, "/") + "/" + name
			}
			if err := writeSnapshotFile(r, name, true); err != nil {
				loop.HandleError(err)
				return
			}
			if taken++; taken == n {
				remove()
			}
		})
	})
}

// diagnosticDir is --diagnostic-dir, "" for the working directory.
func diagnosticDir(r *js.Runtime) (string, error) {
	opts, err := builtinRequire(r, "internal/options")
	if err != nil {
		return "", err
	}
	get, err := opts.Get("getOptionValue")
	if err != nil {
		return "", err
	}
	name, err := r.ToValue("--diagnostic-dir")
	if err != nil {
		return "", err
	}
	v, err := r.Call(get, js.Value{}, name)
	if err != nil {
		return "", err
	}
	if v.IsString() {
		return v.String(), nil
	}
	return "", nil
}
