package v8

import (
	"strconv"
	"strings"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// gcListeners fans the Runtime's one collection observer out to the profilers and the
// near-heap-limit watch.
type gcListeners struct {
	list []func(start bool)
}

type gcListenersKey struct{}

func listeners(r *js.Runtime) *gcListeners {
	if l, ok := r.Data(gcListenersKey{}).(*gcListeners); ok {
		return l
	}
	l := &gcListeners{}
	r.SetData(gcListenersKey{}, l)
	r.OnGC(func(start bool) {
		for _, f := range l.list {
			f(start)
		}
	})
	return l
}

func (l *gcListeners) add(f func(start bool)) int {
	l.list = append(l.list, f)
	return len(l.list) - 1
}

func (l *gcListeners) remove(i int) { l.list[i] = func(bool) {} }

// gcProfiler is node's GCProfiler: a JSON record of each collection between start and stop, the
// heap before and after and the time it took. Every collection here is a full mark-sweep, the kind
// V8 calls MarkSweepCompact.
type gcProfiler struct {
	r       *js.Runtime
	state   int // 0 initialized, 1 started, 2 stopped
	out     strings.Builder
	first   bool
	began   int64
	inGC    bool
	handler int
}

func (*gcProfiler) LibObject() {}

func gcProfilerClass(r *js.Runtime) (js.Value, error) {
	ctor, err := r.NewAPIConstructor("GCProfiler", func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.SetHostData(call.This, &gcProfiler{r: r, first: true})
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
		if p.state != 0 {
			return js.Value{}, nil
		}
		p.out.WriteString(`{"version":1,"startTime":` + strconv.FormatInt(time.Now().UnixMilli(), 10) + `,"statistics":[`)
		p.handler = listeners(r).add(p.observe)
		p.state = 1
		return js.Value{}, nil
	})); err != nil {
		return js.Value{}, err
	}
	if err := goutil.SetFunc(r, proto, "stop", method(func(p *gcProfiler) (js.Value, error) {
		if p.state != 1 {
			return js.Value{}, nil
		}
		listeners(r).remove(p.handler)
		p.out.WriteString(`],"endTime":` + strconv.FormatInt(time.Now().UnixMilli(), 10) + `}`)
		p.state = 2
		return r.ToValue(p.out.String())
	})); err != nil {
		return js.Value{}, err
	}
	return ctor, goutil.ConstructorLast(proto, ctor)
}

func (p *gcProfiler) observe(start bool) {
	if start {
		if p.inGC {
			return
		}
		if !p.first {
			p.out.WriteByte(',')
		}
		p.first = false
		p.out.WriteString(`{"gcType":"MarkSweepCompact","beforeGC":{`)
		p.heap()
		p.out.WriteString(`}`)
		p.inGC = true
		p.began = nodehost.Hrtime()
		return
	}
	if !p.inGC {
		return
	}
	p.inGC = false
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
	l := listeners(r)
	taken, pending := 0, false
	var handler int
	handler = l.add(func(start bool) {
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
			name := diagnosticFilename(r, "Heap", "heapsnapshot")
			if dir != "" {
				name = strings.TrimSuffix(dir, "/") + "/" + name
			}
			if err := writeSnapshotFile(r, name, true); err != nil {
				loop.HandleError(err)
				return
			}
			if taken++; taken == n {
				l.remove(handler)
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
