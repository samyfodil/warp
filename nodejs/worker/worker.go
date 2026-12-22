// Package worker is node's worker threads: internalBinding('worker') (src/node_worker.cc), whose
// Worker runs a node environment of its own (a Runtime, its event loop and node's bootstrap) on a
// goroutine, and the worker's main (lib/internal/main/worker_thread.js), written in Go.
package worker

import (
	"encoding/binary"
	"math"
	"sync"
	"sync/atomic"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
	"github.com/samyfodil/warp/nodejs/messaging"
	"github.com/samyfodil/warp/nodejs/process"
	"github.com/samyfodil/warp/nodejs/v8"
)

func init() {
	builtin.RegisterBinding("worker", binding)
}

// node's resource limit indices (src/node_worker.h).
const (
	kMaxYoungGenerationSizeMb = iota
	kMaxOldGenerationSizeMb
	kCodeRangeSizeMb
	kStackSizeMb
	kTotalResourceLimitCount
)

const mb = 1 << 20

// kStackBufferSize is the part of a worker's stack node keeps for itself (src/node_worker.h): a
// smaller stack size is raised to it.
const kStackBufferSize = 192 << 10

// defaultStackMb is node's default stack size for a worker's thread.
const defaultStackMb = 4

var enable func(*js.Runtime) error

// SetEnable sets what gives a worker's Runtime node's globals: nodejs/node's Enable, which imports
// this package.
func SetEnable(fn func(*js.Runtime) error) { enable = fn }

type infoKey struct{}

type idsKey struct{}

// threadIDs is node's next_thread_id, its process's: the counter the Runtime of r's main thread
// keeps and the threads it starts share. The main thread's id is 0.
func threadIDs(r *js.Runtime) *atomic.Int64 {
	if t, ok := r.Data(infoKey{}).(*thread); ok {
		return t.ids
	}
	if ids, ok := r.Data(idsKey{}).(*atomic.Int64); ok {
		return ids
	}
	ids := new(atomic.Int64)
	r.SetData(idsKey{}, ids)
	return ids
}

// thread is a Worker: its parent's side (the handle on the parent's loop that keeps it alive while
// the thread runs, and the JS object) and the environment it runs on its goroutine.
type thread struct {
	r         *js.Runtime   // the parent's
	ids       *atomic.Int64 // its process's thread ids (threadIDs)
	id        int64
	internal  bool
	limits    [kTotalResourceLimitCount]float64
	host      *hostos.Host
	inv       process.Invocation
	options   *builtin.Options
	childData *messaging.PortData
	engine    []js.Option // the parent's engine options for the worker's Runtime: its state over the host

	parent    *eventloop.EventLoop
	parentOpt []eventloop.Option
	wrap      *eventloop.AsyncWrap
	handle    *eventloop.Handle // made when the thread starts
	hasRef    bool
	running   bool // started and not joined (node's tid_)
	uncleanup func()
	done      chan struct{}

	mu        sync.Mutex
	stopped   bool
	child     *eventloop.EventLoop // the worker's loop while it runs (node's env_)
	exitCode  int
	exitSet   bool
	customErr string
	customMsg string

	envPort js.Value // getEnvMessagePort, on the worker's Runtime
}

// exit is Worker::Exit: the worker's environment stops, with code (and an error the parent's
// 'exit' handling turns into one) unless it has one already; before it runs, it never starts.
func (t *thread) exit(code int, errCode, errMsg string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if errCode != "" {
		t.customErr, t.customMsg = errCode, errMsg
	}
	if t.child != nil {
		if !t.exitSet {
			t.exitCode, t.exitSet = code, true
		}
		t.child.Exit()
		return
	}
	t.stopped = true
}

func binding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := workerClass(r)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("Worker", ctor); err != nil {
		return js.Value{}, err
	}
	t, _ := r.Data(infoKey{}).(*thread)
	err = goutil.SetFunc(r, o, "getEnvMessagePort", func(js.FunctionCall) (js.Value, error) {
		if t == nil {
			return js.Value{}, nil
		}
		return t.envPort, nil
	})
	if err != nil {
		return js.Value{}, err
	}
	props := []struct {
		k string
		v any
	}{{"threadId", 0}, {"isMainThread", true}, {"isInternalThread", false}, {"ownsProcessState", true}}
	if t != nil {
		props = []struct {
			k string
			v any
		}{{"threadId", float64(t.id)}, {"isMainThread", false}, {"isInternalThread", t.internal}, {"ownsProcessState", false}}
		limits, err := limitsArray(r, t.limits)
		if err != nil {
			return js.Value{}, err
		}
		props = append(props, struct {
			k string
			v any
		}{"resourceLimits", limits})
	}
	for _, kv := range props {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	for i, name := range []string{"kMaxYoungGenerationSizeMb", "kMaxOldGenerationSizeMb", "kCodeRangeSizeMb",
		"kStackSizeMb", "kTotalResourceLimitCount"} {
		if err := o.Set(name, i); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// limitsArray is Worker::GetResourceLimits: a Float64Array copy of the limits.
func limitsArray(r *js.Runtime, limits [kTotalResourceLimitCount]float64) (js.Value, error) {
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := prim.Get("Float64Array")
	if err != nil {
		return js.Value{}, err
	}
	a, err := r.New(ctor, r.Number(kTotalResourceLimitCount))
	if err != nil {
		return js.Value{}, err
	}
	if b, ok := r.Bytes(a); ok {
		for i, v := range limits {
			binary.NativeEndian.PutUint64(b[8*i:], math.Float64bits(v))
		}
	}
	return a, nil
}

// workerClass is the binding's Worker: new Worker(url, env, execArgv, resourceLimits,
// trackUnmanagedFds, isInternal, name), an AsyncWrap whose prototype has node's methods.
func workerClass(r *js.Runtime) (js.Value, error) {
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := r.NewAPIConstructor("Worker", func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, newWorker(r, call)
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(asyncProto); err != nil {
		return js.Value{}, err
	}
	asyncCtor, err := asyncProto.Get("constructor")
	if err != nil {
		return js.Value{}, err
	}
	if asyncCtor.IsFunction() {
		if err := ctor.SetPrototype(asyncCtor); err != nil {
			return js.Value{}, err
		}
	}
	if err := goutil.DropConstructor(proto); err != nil {
		return js.Value{}, err
	}
	methods := []struct {
		name string
		fn   func(*thread, js.FunctionCall) (js.Value, error)
	}{
		{"startThread", (*thread).startThread},
		{"stopThread", func(t *thread, _ js.FunctionCall) (js.Value, error) {
			t.exit(1, "", "")
			return js.Value{}, nil
		}},
		{"hasRef", func(t *thread, _ js.FunctionCall) (js.Value, error) { return r.Bool(t.hasRef), nil }},
		{"ref", func(t *thread, _ js.FunctionCall) (js.Value, error) {
			if !t.hasRef && t.running {
				t.hasRef = true
				t.handle.Ref()
			}
			return js.Value{}, nil
		}},
		{"unref", func(t *thread, _ js.FunctionCall) (js.Value, error) {
			if t.hasRef && t.running {
				t.hasRef = false
				t.handle.Unref()
			}
			return js.Value{}, nil
		}},
		{"getResourceLimits", func(t *thread, _ js.FunctionCall) (js.Value, error) {
			return limitsArray(r, t.limits)
		}},
		{"takeHeapSnapshot", (*thread).takeHeapSnapshot},
		{"loopIdleTime", func(t *thread, _ js.FunctionCall) (js.Value, error) {
			t.mu.Lock()
			defer t.mu.Unlock()
			if t.stopped || t.child == nil {
				return r.Number(-1), nil
			}
			return r.Number(float64(t.child.IdleTime()) / 1e6), nil
		}},
		{"loopStartTime", func(t *thread, _ js.FunctionCall) (js.Value, error) {
			t.mu.Lock()
			defer t.mu.Unlock()
			if t.stopped || t.child == nil {
				return r.Number(-1), nil
			}
			return r.Number(float64(t.child.LoopStartTime()) / 1e6), nil
		}},
	}
	for _, m := range methods {
		err := goutil.SetMethod(r, proto, m.name, func(call js.FunctionCall) (js.Value, error) {
			d, _ := r.HostData(call.This)
			t, ok := d.(*thread)
			if !ok {
				return js.Value{}, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
			}
			return m.fn(t, call)
		})
		if err != nil {
			return js.Value{}, err
		}
	}
	return ctor, goutil.ConstructorLast(proto, ctor)
}

// newWorker is Worker::New: the new thread's environment, process and port, entangled with the
// messagePort it sets on the parent's object.
func newWorker(r *js.Runtime, call js.FunctionCall) error {
	loop := eventloop.Get(r)
	if loop == nil {
		return nerrors.Throw(r.NewError("Error", "a Worker needs an event loop (nodejs/eventloop)"))
	}
	this := call.This
	parentHost := r.Host()
	host := *parentHost
	envArg, execArgv := call.Argument(1), call.Argument(2)
	switch {
	case envArg.IsNull():
		host.Env = cloneEnv(parentHost.Env)
	case envArg.IsObject():
		e := newMapEnv()
		keys, err := envArg.Keys()
		if err != nil {
			return err
		}
		for _, k := range keys {
			v, err := envArg.Get(k)
			if err != nil {
				return err
			}
			s, err := v.ToString()
			if err != nil {
				return err
			}
			e.Setenv(k, s)
		}
		host.Env = e
	}
	inv := process.InvocationOf(r)
	inv.Argv = append([]string(nil), inv.Argv[:min(len(inv.Argv), 1)]...)
	inv.Worker = true
	var args []string
	if execArgv.IsArray() {
		var err error
		if args, err = stringsOf(execArgv); err != nil {
			return err
		}
	}
	options, execOut, invalidNodeOptions, invalidExecArgv := builtin.WorkerOptions(builtin.RuntimeOptions(r),
		parentHost.LookupEnv, host.LookupEnv, envArg.IsObject(), args, execArgv.IsArray())
	switch {
	case invalidNodeOptions != nil:
		return this.Set("invalidNodeOptions", invalidNodeOptions)
	case invalidExecArgv != nil:
		return this.Set("invalidExecArgv", invalidExecArgv)
	}
	inv.ExecArgv = execOut
	ids := threadIDs(r)
	t := &thread{
		r:        r,
		ids:      ids,
		id:       ids.Add(1),
		internal: call.Argument(5).ToBoolean(),
		host:     &host,
		inv:      inv,
		options:  options,
		parent:   loop,
		hasRef:   true,
		done:     make(chan struct{}),
	}
	if b, ok := r.Bytes(call.Argument(3)); ok && len(b) >= 8*kTotalResourceLimitCount {
		for i := range t.limits {
			t.limits[i] = math.Float64frombits(binary.NativeEndian.Uint64(b[8*i:]))
		}
	}
	t.engine = []js.Option{nodehost.Of(r).Thread(&host, call.Argument(4).ToBoolean())}
	t.parentOpt = loop.Options()
	port, data, err := messaging.EntangledPort(r)
	if err != nil {
		return err
	}
	t.childData = data
	if err := r.SetHostData(this, t); err != nil {
		return err
	}
	if t.wrap, err = loop.NewAsyncWrap(this, eventloop.Provider("WORKER")); err != nil {
		return err
	}
	t.wrap.MakeWeak()
	if err := this.Set("messagePort", port); err != nil {
		return err
	}
	return this.Set("threadId", float64(t.id))
}

// stringsOf is a JS array's elements as strings.
func stringsOf(a js.Value) ([]string, error) {
	n, err := a.Length()
	if err != nil {
		return nil, err
	}
	out := make([]string, n)
	for i := range out {
		v, err := a.GetIndex(int64(i))
		if err != nil {
			return nil, err
		}
		if out[i], err = v.ToString(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// startThread is Worker::StartThread: the stack size settles, the worker keeps its parent alive
// while it runs (unless unref'd), and its environment starts on a goroutine of its own.
func (t *thread) startThread(call js.FunctionCall) (js.Value, error) {
	t.mu.Lock()
	t.stopped = false
	if s := t.limits[kStackSizeMb]; s > 0 {
		if s*mb < kStackBufferSize {
			t.limits[kStackSizeMb] = float64(kStackBufferSize) / mb
		}
	} else {
		t.limits[kStackSizeMb] = defaultStackMb
	}
	// The heap is one arena, whose size the parent's is by default: there is no young generation
	// or code range to size apart from it.
	if t.limits[kMaxOldGenerationSizeMb] <= 0 {
		t.limits[kMaxOldGenerationSizeMb] = float64(t.r.MemoryLimit()) / mb
	}
	t.mu.Unlock()
	t.wrap.ClearWeak()
	t.running = true
	subs := subWorkersOf(t.r)
	subs.threads = append(subs.threads, t)
	t.handle = t.parent.NewHandle()
	if !t.hasRef {
		t.handle.Unref()
	}
	// A parent that ends stops its workers and waits for them, as node's
	// Environment::stop_sub_worker_contexts does.
	t.uncleanup = t.parent.AddCleanupHook(func() {
		t.exit(1, "", "")
		<-t.done
	})
	go t.run()
	return js.Value{}, nil
}

// takeHeapSnapshot is Worker::TakeHeapSnapshot: a WorkerHeapSnapshotTaker whose ondone gets a
// HeapSnapshotStream of the snapshot the worker takes on its own thread; undefined when the worker
// is not running.
func (t *thread) takeHeapSnapshot(call js.FunctionCall) (js.Value, error) {
	r := t.r
	numeric := false
	if b, ok := r.Bytes(call.Argument(0)); ok && len(b) > 1 {
		numeric = b[1] != 0
	}
	taker, err := snapshotTaker(r)
	if err != nil {
		return js.Value{}, err
	}
	obj, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := obj.SetPrototype(taker); err != nil {
		return js.Value{}, err
	}
	w, err := t.parent.NewAsyncWrap(obj, eventloop.Provider("WORKERHEAPSNAPSHOT"))
	if err != nil {
		return js.Value{}, err
	}
	handle := t.parent.NewHandle()
	handle.Unref()
	t.mu.Lock()
	child := t.child
	t.mu.Unlock()
	if child == nil || !child.RunOnLoop(func(cr *js.Runtime) {
		data, err := v8.HeapSnapshot(cr, numeric)
		handle.Post(func(r *js.Runtime) error {
			handle.Close()
			if err != nil {
				return nerrors.Throw(r.NewError("Error", err.Error()))
			}
			stream, err := v8.NewHeapSnapshotStream(r, data)
			if err != nil {
				return err
			}
			ondone, err := w.Object().Get("ondone")
			if err != nil || !ondone.IsFunction() {
				return err
			}
			_, err = t.parent.MakeCallback(w, w.Object(), ondone, stream)
			return err
		})
	}) {
		handle.Close()
		return js.Value{}, nil
	}
	return obj, nil
}

type takerKey struct{}

// snapshotTaker is WorkerHeapSnapshotTaker.prototype: AsyncWrap's.
func snapshotTaker(r *js.Runtime) (js.Value, error) {
	if p, ok := r.Data(takerKey{}).(js.Value); ok {
		return p, nil
	}
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := r.NewAPIConstructor("WorkerHeapSnapshotTaker", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, nerrors.Throw(r.NewError("TypeError", "Illegal constructor"))
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(asyncProto); err != nil {
		return js.Value{}, err
	}
	proto = proto.Keep()
	r.SetData(takerKey{}, proto)
	return proto, nil
}
