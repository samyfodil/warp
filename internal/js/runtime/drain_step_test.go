//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/value"
)

// TestDrainNativeRunsSteps queues react tos whose handler is a host function with the field-bits
// kernel (clear bit 8 of internal field 2, the Go function wanted for bit 4) on objects whose field
// lets the kernel answer, one with bit 4, one with no internal fields and one whose field is not a
// Number: one DrainJobs call takes the jobs up to the first the kernel hands off, then Go runs the
// rest, the Go function doing the same.
func TestDrainNativeRunsSteps(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	for _, stress := range []bool{false, true} {
		v := drainVM(t, `globalThis.ps = [Promise.resolve(1), Promise.resolve(2)];`, true, false)
		calls := 0
		fn, err := v.DefineHostFunc(func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
			calls++
			f, _ := vm.GetInternalField(args[0], 2)
			if f.IsNumber() {
				return value.Undefined, vm.SetInternalField(args[0], 2, value.Number(float64(int(f.Number())&^8|16)))
			}
			return value.Undefined, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		key, err := v.InternalFieldsKey()
		if err != nil {
			t.Fatal(err)
		}
		if err := v.SetHostKernel(fn, jitcore.HandFieldBits, []value.Value{key, value.Number(2), value.Number(8), value.Number(4)}); err != nil {
			t.Fatal(err)
		}
		ps, err := v.getMember(v.GlobalThis().Ref(), "ps")
		if err != nil {
			t.Fatal(err)
		}
		fields := []value.Value{value.Number(9), value.Number(8), value.Number(12), value.Undefined, value.Number(8)}
		var objs []value.Value
		for i, f := range fields {
			o, err := v.NewObject()
			if err != nil {
				t.Fatal(err)
			}
			if i != 3 {
				if err := v.SetInternalFieldCount(o, 3); err != nil {
					t.Fatal(err)
				}
				if err := v.SetInternalField(o, 2, f); err != nil {
					t.Fatal(err)
				}
			}
			if i == 4 {
				if err := v.SetInternalField(o, 2, value.True); err != nil {
					t.Fatal(err)
				}
			}
			objs = append(objs, o)
			p := v.elemAt(v.arrayElements(ps.Ref()), uint32(i%2))
			if ok, err := v.PromiseReact(p, fn, value.Undefined, []value.Value{o}); !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		if !v.drainsNative(v.jobHead()) {
			t.Fatal("the drain does not take a step job")
		}
		v.mem.SetGCStress(stress)
		st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey)}
		load.NoteGoroutine(v.mem.Bytes())
		r := jitcore.DrainJobs(v.mem.Bytes(), &st)
		if r>>32 != jitcore.DrainSkipped || calls != 0 {
			t.Fatalf("DrainJobs = %#x after %d calls, want the third job skipped and none", r, calls)
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		if calls != 3 {
			t.Fatalf("%d calls of the Go function, want 3", calls)
		}
		want := []value.Value{value.Number(1), value.Number(0), value.Number(20)}
		for i, w := range want {
			if f, _ := v.GetInternalField(objs[i], 2); f != w {
				t.Fatalf("object %d's field %v, want %v", i, v.ToString(f), v.ToString(w))
			}
		}
		if f, _ := v.GetInternalField(objs[4], 2); f != value.True {
			t.Fatalf("object 4's field %v, want true", v.ToString(f))
		}
	}
}

// TestDrainNativeRunsStartSteps queues react tos whose handler is a host function with the
// stream-started kernel (fields: flags 0, stream 1, reader 2, the reader's requests 3, high-water
// mark 4; bits: started 1, close requested 2; the stream readable at state 0 of mask 3) on
// controllers the kernel answers for: a zero high-water mark, a close requested, a closed stream, a
// reader with no requests; then ones it hands off: a positive high-water mark, a reader with a
// request, no stream. One DrainJobs call takes the first four, the Go function (which marks the
// flags with 64) the rest.
func TestDrainNativeRunsStartSteps(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	for _, stress := range []bool{false, true} {
		v := drainVM(t, `globalThis.p = Promise.resolve();`, true, false)
		fn, err := v.DefineHostFunc(func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
			f, _ := vm.GetInternalField(args[0], 0)
			return value.Undefined, vm.SetInternalField(args[0], 0, value.Number(float64(int(f.Number())|1|64)))
		})
		if err != nil {
			t.Fatal(err)
		}
		key, err := v.InternalFieldsKey()
		if err != nil {
			t.Fatal(err)
		}
		data := []value.Value{key}
		for _, n := range []float64{0, 1, 2, 1, 3, 0, 2, 3, 4} {
			data = append(data, value.Number(n))
		}
		if err := v.SetHostKernel(fn, jitcore.HandStreamStarted, data); err != nil {
			t.Fatal(err)
		}
		p, err := v.getMember(v.GlobalThis().Ref(), "p")
		if err != nil {
			t.Fatal(err)
		}
		obj := func(fields ...value.Value) value.Value {
			o, err := v.NewObject()
			if err != nil {
				t.Fatal(err)
			}
			if err := v.SetInternalFieldCount(o, 5); err != nil {
				t.Fatal(err)
			}
			for i, f := range fields {
				if err := v.SetInternalField(o, i, f); err != nil {
					t.Fatal(err)
				}
			}
			return o
		}
		n := value.Number
		readable, closed := obj(n(0)), obj(n(1))
		idle, waiting := obj(n(0), value.Undefined, value.Undefined, n(0)), obj(n(0), value.Undefined, value.Undefined, n(1))
		withIdle, withWaiting := obj(n(0), value.Undefined, idle), obj(n(0), value.Undefined, waiting)
		controllers := []value.Value{
			obj(n(0), readable, value.Undefined, value.Undefined, n(0)),
			obj(n(2), readable, value.Undefined, value.Undefined, n(1)),
			obj(n(0), closed, value.Undefined, value.Undefined, n(1)),
			obj(n(0), withIdle, value.Undefined, value.Undefined, n(0)),
			obj(n(0), readable, value.Undefined, value.Undefined, n(1)),
			obj(n(0), withWaiting, value.Undefined, value.Undefined, n(0)),
			obj(n(0), value.Undefined, value.Undefined, value.Undefined, n(0)),
		}
		for _, c := range controllers {
			if ok, err := v.PromiseReact(p, fn, value.Undefined, []value.Value{c}); !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		v.mem.SetGCStress(stress)
		st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey)}
		load.NoteGoroutine(v.mem.Bytes())
		if r := jitcore.DrainJobs(v.mem.Bytes(), &st); r>>32 != jitcore.DrainSkipped {
			t.Fatalf("DrainJobs = %#x, want the fifth job skipped", r)
		}
		for i, want := range []int{1, 3, 1, 1, 0, 0, 0} {
			if f, _ := v.GetInternalField(controllers[i], 0); f != n(float64(want)) {
				t.Fatalf("controller %d's flags %v after DrainJobs, want %d", i, v.ToString(f), want)
			}
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		for i, want := range []int{1, 3, 1, 1, 65, 65, 65} {
			if f, _ := v.GetInternalField(controllers[i], 0); f != n(float64(want)) {
				t.Fatalf("controller %d's flags %v, want %d", i, v.ToString(f), want)
			}
		}
	}
}

// TestDrainNativeRunsWritableStartSteps queues react tos whose handler is a host function with the
// writable-started kernel (controller fields: flags 0, stream 1, queue head 2 and count 3; the
// stream's: flags 0, write in flight 2; bits: started 1; erroring is state 2 of mask 3) on
// controllers it answers for: a write in flight, an empty queue, a write in flight on an erroring
// stream; then ones it hands off: an erroring stream, a queued write. One DrainJobs call takes the
// first three, the Go function (which marks the flags with 64) the rest.
func TestDrainNativeRunsWritableStartSteps(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	for _, stress := range []bool{false, true} {
		v := drainVM(t, `globalThis.p = Promise.resolve();`, true, false)
		fn, err := v.DefineHostFunc(func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
			f, _ := vm.GetInternalField(args[0], 0)
			return value.Undefined, vm.SetInternalField(args[0], 0, value.Number(float64(int(f.Number())|1|64)))
		})
		if err != nil {
			t.Fatal(err)
		}
		key, err := v.InternalFieldsKey()
		if err != nil {
			t.Fatal(err)
		}
		data := []value.Value{key}
		for _, n := range []float64{0, 1, 1, 2, 3, 2, 2, 3} {
			data = append(data, value.Number(n))
		}
		if err := v.SetHostKernel(fn, jitcore.HandWritableStarted, data); err != nil {
			t.Fatal(err)
		}
		p, err := v.getMember(v.GlobalThis().Ref(), "p")
		if err != nil {
			t.Fatal(err)
		}
		obj := func(fields ...value.Value) value.Value {
			o, err := v.NewObject()
			if err != nil {
				t.Fatal(err)
			}
			if err := v.SetInternalFieldCount(o, 4); err != nil {
				t.Fatal(err)
			}
			for i, f := range fields {
				if err := v.SetInternalField(o, i, f); err != nil {
					t.Fatal(err)
				}
			}
			return o
		}
		n := value.Number
		inFlight := obj()
		writing, writable := obj(n(0), value.Undefined, inFlight), obj(n(0))
		erroringWriting, erroring := obj(n(2), value.Undefined, inFlight), obj(n(2))
		controllers := []value.Value{
			obj(n(0), writing, n(0), n(1)),
			obj(n(0), writable, n(3), n(3)),
			obj(n(0), erroringWriting, n(0), n(1)),
			obj(n(0), erroring, n(0), n(0)),
			obj(n(0), writable, n(0), n(1)),
		}
		for _, c := range controllers {
			if ok, err := v.PromiseReact(p, fn, value.Undefined, []value.Value{c}); !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		v.mem.SetGCStress(stress)
		st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey)}
		load.NoteGoroutine(v.mem.Bytes())
		if r := jitcore.DrainJobs(v.mem.Bytes(), &st); r>>32 != jitcore.DrainSkipped {
			t.Fatalf("DrainJobs = %#x, want the fourth job skipped", r)
		}
		for i, want := range []int{1, 1, 1, 0, 0} {
			if f, _ := v.GetInternalField(controllers[i], 0); f != n(float64(want)) {
				t.Fatalf("controller %d's flags %v after DrainJobs, want %d", i, v.ToString(f), want)
			}
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		for i, want := range []int{1, 1, 1, 65, 65} {
			if f, _ := v.GetInternalField(controllers[i], 0); f != n(float64(want)) {
				t.Fatalf("controller %d's flags %v, want %d", i, v.ToString(f), want)
			}
		}
	}
}

// TestDrainNativeRunsSinkWroteSteps queues react tos whose handler is a host function with the
// sink-wrote kernel (controller fields: stream 0, queue 1, its head 2, count 3, total 4, sizes 5,
// high-water mark 6; the stream's: flags 0, write in flight 1, close requested 2, close in flight 3,
// writer 4; the writer's: ready 0; backpressure is bit 4, writable state 0 of mask 3): a write that
// empties the queue and ends backpressure, its writer's ready promise fulfilled after the write's,
// then one with a second write queued, which the Go function answers. One DrainJobs call takes the
// first; the promises' reactions then run in their order.
func TestDrainNativeRunsSinkWroteSteps(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	for _, stress := range []bool{false, true} {
		v := drainVM(t, `globalThis.log = []; globalThis.p = Promise.resolve();
			globalThis.pending = function (name) { var p = new Promise(function () {}); p.then(function () { log.push(name); }); return p; };
			globalThis.queue = function (n) { var a = []; for (var i = 0; i < n; i++) a.push({chunk: i}); return a; };`, true, false)
		calls := 0
		fn, err := v.DefineHostFunc(func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
			calls++
			return value.Undefined, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		key, err := v.InternalFieldsKey()
		if err != nil {
			t.Fatal(err)
		}
		data := []value.Value{key}
		for _, n := range []float64{0, 1, 2, 3, 0, 3, 0, 4, 1, 2, 3, 4, 5, 6, 4, 0} {
			data = append(data, value.Number(n))
		}
		if err := v.SetHostKernel(fn, jitcore.HandSinkWrote, data); err != nil {
			t.Fatal(err)
		}
		call := func(name string, args ...value.Value) value.Value {
			f, err := v.getMember(v.GlobalThis().Ref(), name)
			if err != nil {
				t.Fatal(err)
			}
			r, err := v.Call(f, value.Undefined, args)
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		obj := func(fields ...value.Value) value.Value {
			o, err := v.NewObject()
			if err != nil {
				t.Fatal(err)
			}
			if err := v.SetInternalFieldCount(o, 7); err != nil {
				t.Fatal(err)
			}
			for i, f := range fields {
				if err := v.SetInternalField(o, i, f); err != nil {
					t.Fatal(err)
				}
			}
			return o
		}
		str := func(s string) value.Value {
			x, err := v.AllocString(s)
			if err != nil {
				t.Fatal(err)
			}
			return x
		}
		n, u := value.Number, value.Undefined
		writer := obj(call("pending", str("ready")))
		stream := obj(n(4), call("pending", str("write")), u, u, writer)
		q := call("queue", n(1))
		controller := obj(stream, q, n(0), n(1), n(1), u, n(1))
		stream2 := obj(n(4), call("pending", str("write2")), u, u, writer)
		controller2 := obj(stream2, call("queue", n(2)), n(0), n(2), n(2), u, n(1))
		p, err := v.getMember(v.GlobalThis().Ref(), "p")
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []value.Value{controller, controller2} {
			if ok, err := v.PromiseReact(p, fn, value.Undefined, []value.Value{c}); !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		v.mem.SetGCStress(stress)
		st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey)}
		load.NoteGoroutine(v.mem.Bytes())
		if r := jitcore.DrainJobs(v.mem.Bytes(), &st); r>>32 != jitcore.DrainSkipped || calls != 0 {
			t.Fatalf("DrainJobs = %#x after %d calls, want the second job skipped and none", r, calls)
		}
		for i, want := range []value.Value{n(0), n(0), n(0), u, n(1)} {
			if f, _ := v.GetInternalField(controller, i+2); f != want {
				t.Fatalf("controller field %d %v, want %v", i+2, v.ToString(f), v.ToString(want))
			}
		}
		stream, _ = v.GetInternalField(controller, 0)
		if f, _ := v.GetInternalField(stream, 0); f != n(0) {
			t.Fatalf("stream flags %v, want 0", v.ToString(f))
		}
		if f, _ := v.GetInternalField(stream, 1); f != u {
			t.Fatalf("write in flight %v, want undefined", v.ToString(f))
		}
		q, _ = v.GetInternalField(controller, 1)
		if l := v.readU32(v.arrayElements(q.Ref()), value.ElemLengthOff); l != 0 {
			t.Fatalf("queue length %d, want 0", l)
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		if calls != 1 {
			t.Fatalf("%d calls of the Go function, want 1", calls)
		}
		got, err := v.EvalScript(`log.join()`)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != "write,ready" {
			t.Fatalf("reactions ran %q, want write,ready", s)
		}
	}
}

// TestDrainNativeRunsPipeReadSteps queues react tos whose handler is a host function with the
// pipe-read kernel on pipe states whose read the kernel answers: one that pulls a transform (its
// backpressure-change promise, with a reaction, fulfilled and replaced by a new one the controller
// reacts to with the pulled function), one whose controller is pulling (pull again), one not started
// (no pull), one shutting down (nothing); then one with a queued chunk, which the Go function
// answers. One DrainJobs call takes the first four; the old promise's reaction runs after, and the
// new promise's runs the pulled function with the controller.
func TestDrainNativeRunsPipeReadSteps(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	for _, stress := range []bool{false, true} {
		v := drainVM(t, `globalThis.log = []; globalThis.p = Promise.resolve();
			globalThis.pending = function () { var p = new Promise(function () {}); p.then(function () { log.push("old"); }); return p; };
			globalThis.requests = function () { var a = [{}, {}, {}, {}]; a.length = 0; return a; };`, true, false)
		calls, pulled := 0, 0
		var pulledWith value.Value
		host := func(f func(args []value.Value)) value.Value {
			fn, err := v.DefineHostFunc(func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
				f(args)
				return value.Undefined, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			return fn
		}
		fn := host(func([]value.Value) { calls++ })
		onPulled := host(func(args []value.Value) { pulled++; pulledWith = args[0] })
		onFailed := host(func([]value.Value) { t.Error("pull failed") })
		key, err := v.InternalFieldsKey()
		if err != nil {
			t.Fatal(err)
		}
		// Fields: flags 0; a state's and a stream's reader 1; a reader's stream 2, requests 3, their
		// count 4; a stream's controller 5; a controller's queue head 6, count 7, algorithm 8 and its
		// this 9; a transform's backpressure-change promise 10.
		data := []value.Value{key}
		for _, n := range []float64{0, 512, 1, 2, 3, 0, 8, 4, 5, 6, 7, 3, 4, 2, 1, 8, 4, 8, 4, 9, 10, 1, 2} {
			data = append(data, value.Number(n))
		}
		data = append(data, onPulled, onFailed)
		if err := v.SetHostKernel(fn, jitcore.HandPipeRead, data); err != nil {
			t.Fatal(err)
		}
		call := func(name string) value.Value {
			f, err := v.getMember(v.GlobalThis().Ref(), name)
			if err != nil {
				t.Fatal(err)
			}
			r, err := v.Call(f, value.Undefined, nil)
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		obj := func(fields map[int]value.Value) value.Value {
			o, err := v.NewObject()
			if err != nil {
				t.Fatal(err)
			}
			if err := v.SetInternalFieldCount(o, 11); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 11; i++ {
				f, ok := fields[i]
				if !ok {
					f = value.Number(0)
				}
				if err := v.SetInternalField(o, i, f); err != nil {
					t.Fatal(err)
				}
			}
			return o
		}
		n := value.Number
		pipe := func(stateFlags, controllerFlags, queued float64, ts value.Value) (state, reader, stream, controller value.Value) {
			reqs := call("requests")
			controller = obj(map[int]value.Value{0: n(controllerFlags), 7: n(queued), 8: n(4), 9: ts})
			stream = obj(map[int]value.Value{5: controller})
			reader = obj(map[int]value.Value{2: stream, 3: reqs})
			if err := v.SetInternalField(stream, 1, reader); err != nil {
				t.Fatal(err)
			}
			state = obj(map[int]value.Value{0: n(stateFlags), 1: reader})
			return
		}
		ts := obj(map[int]value.Value{0: n(3), 10: call("pending")})
		oldPromise, _ := v.GetInternalField(ts, 10)
		pulls, pullsReader, pullsStream, pullsController := pipe(0, 1, 0, ts)
		again, againReader, _, againController := pipe(0, 1|8, 0, value.Undefined)
		idle, idleReader, _, idleController := pipe(0, 0, 0, value.Undefined)
		closing, closingReader, _, _ := pipe(512, 1, 0, value.Undefined)
		queued, queuedReader, _, _ := pipe(0, 1, 1, value.Undefined)
		p, err := v.getMember(v.GlobalThis().Ref(), "p")
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []value.Value{pulls, again, idle, closing, queued} {
			if ok, err := v.PromiseReact(p, fn, value.Undefined, []value.Value{s}); !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		// The pulling pipe stays reachable (its transform holds the new promise) once its job is done.
		if err := v.setMember(v.GlobalThis().Ref(), "pipe", pulls); err != nil {
			t.Fatal(err)
		}
		v.mem.SetGCStress(stress)
		st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey)}
		load.NoteGoroutine(v.mem.Bytes())
		if r := jitcore.DrainJobs(v.mem.Bytes(), &st); r>>32 != jitcore.DrainSkipped || calls != 0 {
			t.Fatalf("DrainJobs = %#x after %d calls, want the fifth job skipped and none", r, calls)
		}
		field := func(o value.Value, i int) value.Value {
			f, _ := v.GetInternalField(o, i)
			return f
		}
		requests := func(reader, state value.Value) int {
			elems := v.arrayElements(field(reader, 3).Ref())
			l := int(v.readU32(elems, value.ElemLengthOff))
			if l == 1 && v.elemAt(elems, 0) != state {
				t.Fatal("the request is not the state")
			}
			return l
		}
		for i, c := range []struct {
			state, reader, controller value.Value
			reqs                      int
			flags                     float64
		}{
			{pulls, pullsReader, pullsController, 1, 1 | 8},
			{again, againReader, againController, 1, 1 | 8 | 4},
			{idle, idleReader, idleController, 1, 0},
			{closing, closingReader, value.Undefined, 0, 0},
			{queued, queuedReader, value.Undefined, 0, 0},
		} {
			if got := requests(c.reader, c.state); got != c.reqs || field(c.reader, 4) != n(float64(c.reqs)) {
				t.Fatalf("pipe %d: %d requests, count %v, want %d", i, got, v.ToString(field(c.reader, 4)), c.reqs)
			}
			if c.controller != value.Undefined && field(c.controller, 0) != n(c.flags) {
				t.Fatalf("pipe %d: controller flags %v, want %v", i, v.ToString(field(c.controller, 0)), c.flags)
			}
		}
		if field(pullsStream, 0) != n(4) {
			t.Fatalf("stream flags %v, want disturbed", v.ToString(field(pullsStream, 0)))
		}
		if field(ts, 0) != n(2) {
			t.Fatalf("transform flags %v, want 2", v.ToString(field(ts, 0)))
		}
		newPromise := field(ts, 10)
		if newPromise == oldPromise || v.readU32(v.promiseCellOf(oldPromise), value.PromStateOff) != value.PromiseFulfilled ||
			v.readU32(v.promiseCellOf(newPromise), value.PromStateOff) != value.PromisePending {
			t.Fatal("the backpressure-change promise was not fulfilled and replaced")
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		if calls != 1 || pulled != 0 {
			t.Fatalf("%d Go calls, %d pulled, want 1 and 0", calls, pulled)
		}
		if got, err := v.EvalScript(`log.join()`); err != nil || v.ToString(got) != "old" {
			t.Fatalf("reactions ran %q (%v), want old", v.ToString(got), err)
		}
		if ok, err := v.SettlePromise(newPromise, value.Undefined, false); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		if pulled != 1 || pulledWith != pullsController {
			t.Fatalf("pulled %d times with %v, want once with the controller", pulled, v.ToString(pulledWith))
		}
	}
}

// TestDrainNativeRunsSinkClosedSteps queues react tos whose handler is a host function with the
// sink-closed kernel (the stream's fields: flags 0, close in flight 1, writer 2; the writer's: closed
// 0; writable state 0 of mask 3, closed 1, erroring 2): a writable stream with a writer, its close's
// promise fulfilled before the writer's closed promise, one with no writer, then an erroring one,
// which the Go function answers. One DrainJobs call takes the first two; the promises' reactions then
// run in their order.
func TestDrainNativeRunsSinkClosedSteps(t *testing.T) {
	defer SetTier2ForTest("", 0)()
	for _, stress := range []bool{false, true} {
		v := drainVM(t, `globalThis.log = []; globalThis.p = Promise.resolve();
			globalThis.pending = function (name) { var p = new Promise(function () {}); p.then(function () { log.push(name); }); return p; };`, true, false)
		calls := 0
		fn, err := v.DefineHostFunc(func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
			calls++
			return value.Undefined, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		key, err := v.InternalFieldsKey()
		if err != nil {
			t.Fatal(err)
		}
		data := []value.Value{key}
		for _, n := range []float64{1, 0, 3, 0, 1, 2, 0} {
			data = append(data, value.Number(n))
		}
		if err := v.SetHostKernel(fn, jitcore.HandSinkClosed, data); err != nil {
			t.Fatal(err)
		}
		pending := func(name string) value.Value {
			f, err := v.getMember(v.GlobalThis().Ref(), "pending")
			if err != nil {
				t.Fatal(err)
			}
			s, err := v.AllocString(name)
			if err != nil {
				t.Fatal(err)
			}
			r, err := v.Call(f, value.Undefined, []value.Value{s})
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		obj := func(fields ...value.Value) value.Value {
			o, err := v.NewObject()
			if err != nil {
				t.Fatal(err)
			}
			if err := v.SetInternalFieldCount(o, 3); err != nil {
				t.Fatal(err)
			}
			for i, f := range fields {
				if err := v.SetInternalField(o, i, f); err != nil {
					t.Fatal(err)
				}
			}
			return o
		}
		n, u := value.Number, value.Undefined
		writer := obj(pending("closed"))
		stream := obj(n(0), pending("close"), writer)
		alone := obj(n(4), pending("close2"), u)
		erroring := obj(n(2), pending("close3"), u)
		p, err := v.getMember(v.GlobalThis().Ref(), "p")
		if err != nil {
			t.Fatal(err)
		}
		streams := []value.Value{stream, alone, erroring}
		for _, s := range streams {
			if ok, err := v.PromiseReact(p, fn, value.Undefined, []value.Value{s}); !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		v.mem.SetGCStress(stress)
		st := jitcore.DrainState{Then: v.protectedThen(), ThenKey: uint64(v.thenKey)}
		load.NoteGoroutine(v.mem.Bytes())
		if r := jitcore.DrainJobs(v.mem.Bytes(), &st); r>>32 != jitcore.DrainSkipped || calls != 0 {
			t.Fatalf("DrainJobs = %#x after %d calls, want the third job skipped and none", r, calls)
		}
		for i, want := range []value.Value{n(1), n(5), n(2)} {
			if f, _ := v.GetInternalField(streams[i], 0); f != want {
				t.Fatalf("stream %d flags %v, want %v", i, v.ToString(f), v.ToString(want))
			}
			if f, _ := v.GetInternalField(streams[i], 1); (f == u) != (i < 2) {
				t.Fatalf("stream %d close in flight %v", i, v.ToString(f))
			}
		}
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		if calls != 1 {
			t.Fatalf("%d calls of the Go function, want 1", calls)
		}
		got, err := v.EvalScript(`log.join()`)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != "close,closed,close2" {
			t.Fatalf("reactions ran %q, want close,closed,close2", s)
		}
	}
}
