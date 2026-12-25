package worker

import (
	"errors"
	"fmt"
	"slices"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/messaging"
	"github.com/samyfodil/warp/nodejs/process"
)

// run is the thread's body (Worker::Run): the environment runs to its end and is freed, and the
// parent joins the thread on its own loop.
func (t *thread) run() {
	t.runEnv()
	t.envPort = js.Value{}
	t.childData.Close()
	close(t.done)
	t.handle.SetImmediateThreadsafe(t.join)
}

// engineOptions are the worker's Runtime's: its host (its own environment store), its process
// (argv0, not the main thread, its execArgv), the descriptors and working directory it shares
// with its parent, and its resource limits. A heap limit sets the arena's size; the stack size
// scales the call-stack budget node's default (4 MB) gets, warp's frames being larger than V8's.
func (t *thread) engineOptions() []js.Option {
	opts := append([]js.Option{js.WithHost(t.host), process.WithInvocation(t.inv), builtin.WithOptions(t.options),
		js.WithData(infoKey{}, t)}, t.engine...)
	opts = append(opts, builtin.EngineOptions(t.options)...)
	if old := t.limits[kMaxOldGenerationSizeMb]; old > 0 {
		opts = append(opts, js.WithMemoryLimit(int(old*mb)))
	}
	stack := int(float64(eventloop.StackBytes) * t.limits[kStackSizeMb] / defaultStackMb)
	return append(opts, js.WithStackLimit(stack))
}

func (t *thread) runEnv() {
	opts := append(slices.Clone(t.parentOpt), eventloop.WithEngineOptions(t.engineOptions()...))
	loop, err := eventloop.NewEventLoop(opts...)
	if err != nil {
		if errors.Is(err, js.ErrOutOfMemory) {
			t.exit(1, "ERR_WORKER_OUT_OF_MEMORY", "JS heap out of memory")
		} else {
			t.exit(1, "ERR_WORKER_INIT_FAILED", err.Error())
		}
		return
	}
	t.mu.Lock()
	if t.stopped {
		t.mu.Unlock()
		loop.Close()
		return
	}
	t.child = loop
	t.mu.Unlock()
	runErr := loop.Run(func(vm *js.Runtime) {
		if enable == nil {
			loop.HandleError(errors.New("worker: no node layer to enable (link nodejs/node)"))
			return
		}
		if err := enable(vm); err != nil {
			loop.HandleError(err)
			return
		}
		// MessagePort's oninit, which makes a port an event target, is internal/worker/io's: node's
		// bootstrap has loaded it when it makes the environment's port.
		if _, err := builtin.Require(vm, "internal/worker/io"); err != nil {
			loop.HandleError(err)
			return
		}
		var port js.Value
		err := loop.BeforeLibuv(func() (err error) {
			port, err = messaging.NewPort(vm, t.childData)
			return err
		})
		if err != nil {
			loop.HandleError(err)
			return
		}
		t.envPort = port.Keep()
		if err := t.main(vm); err != nil {
			loop.HandleError(err)
		}
	})
	t.mu.Lock()
	t.child = nil
	t.stopped = true
	if !t.exitSet {
		t.exitCode, t.exitSet = loop.ExitCode(), true
		var ee *eventloop.ExitError
		switch {
		case errors.As(runErr, &ee) && ee.Signal != 0:
			t.parent.AbortFrom(ee) // node's abort ends the whole process
		case runErr == nil, errors.As(runErr, &ee):
		case errors.Is(runErr, js.ErrOutOfMemory):
			t.exitCode = 1
			t.customErr, t.customMsg = "ERR_WORKER_OUT_OF_MEMORY", "JS heap out of memory"
		default: // an engine fault, which ends node's whole process; here the worker's
			t.exitCode = 1
			fmt.Fprintf(loop.Stderr(), "worker %d: %v\n", t.id, runErr)
		}
	}
	t.mu.Unlock()
	loop.Close()
}

// join is Worker::JoinThread, on the parent's loop: the worker no longer keeps it alive, its
// messagePort is gone, and onexit(exitCode, customErr, customErrReason) runs.
func (t *thread) join(r *js.Runtime) error {
	t.running = false
	subWorkersOf(t.r).remove(t)
	t.uncleanup()
	t.handle.Close()
	defer t.wrap.MakeWeak()
	obj := t.wrap.Object()
	if !obj.IsObject() {
		return nil
	}
	if err := obj.Set("messagePort", js.Value{}); err != nil {
		return err
	}
	onexit, err := obj.Get("onexit")
	if err != nil || !onexit.IsFunction() {
		return err
	}
	t.mu.Lock()
	code, customErr, customMsg := t.exitCode, t.customErr, t.customMsg
	t.mu.Unlock()
	orNull := func(s string) (js.Value, error) {
		if s == "" {
			return r.ToValue(nil)
		}
		return r.ToValue(s)
	}
	ce, err := orNull(customErr)
	if err != nil {
		return err
	}
	cm, err := orNull(customMsg)
	if err != nil {
		return err
	}
	_, err = t.parent.MakeCallback(t.wrap, obj, onexit, r.Number(float64(code)), ce, cm)
	return err
}
