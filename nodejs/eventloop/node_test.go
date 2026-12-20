package eventloop_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	_ "github.com/samyfodil/warp/nodejs/fs"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// The order node v23.11.1 runs callbacks in: nextTick ahead of promise jobs at every checkpoint
// (the main script's end, each timer, immediate and I/O callback), ticks and promise jobs queued
// by each other, queueMicrotask, setImmediate before setTimeout(0) from an I/O or timer callback,
// immediates queued by immediates, expired timers by expiry (fractional delays, a timer cleared by
// an earlier one in the same phase, one set during the phase), intervals, and an await resumed
// from an fs callback.
func TestOrder(t *testing.T) { nodetest.Check(t, "testdata/order.js", nil) }

// AsyncLocalStorage through await, then, queueMicrotask, nextTick, timers, intervals and immediates,
// nested and parallel stores, exit, enterWith, bind, snapshot, AsyncResource and disable.
func TestAsyncLocalStorage(t *testing.T) { nodetest.Check(t, "testdata/als.js", nil) }

// AsyncLocalStorage in hot loops on machine code, where AsyncContextFrame's current, set and exchange
// are native builtins: run, nested run, exit, a throw inside run, enterWith and reactions made in run.
func TestAsyncLocalStorageHot(t *testing.T) { nodetest.Check(t, "testdata/als_hot.js", nil) }

// perf_hooks over the performance binding: now, timeOrigin, marks and measures, observers,
// nodeTiming's milestones, event-loop utilization, timerify and the globals.
func TestPerfHooks(t *testing.T) { nodetest.Check(t, "testdata/perf.js", nil) }

// createHistogram and monitorEventLoopDelay: the values, bucket precision and percentiles node's
// HdrHistogram gives, the handles' shapes, clones that share a histogram, and the delay monitor's
// timer as a handle wrap.
func TestHistogram(t *testing.T) { nodetest.Check(t, "testdata/histogram.js", nil) }

// vm.compileFunction and vm.Script: a function compiled from a body and parameter names (its
// source text, context extensions, a body that cannot close it early), and frames placed by a script
// origin's offsets.
func TestVMCompile(t *testing.T) { nodetest.Check(t, "testdata/vmcompile.js", nil) }

// Compile errors as node reports them: V8's message, and the arrow of the source line under the
// failing token, above the stack (vm.Script, vm.compileFunction, a CommonJS module) or only attached
// (ModuleWrap), and none for eval and Function.
func TestSyntaxErrors(t *testing.T) {
	nodetest.Check(t, "testdata/syntaxerrors.js", func(r *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		if err := r.Set("TMP", dir); err != nil {
			return err
		}
		return setBindings(r, "util", "module_wrap")
	})
}

// Early errors as node's V8 reports them: the message, and the arrow under the place V8 gives.
func TestEarlyErrors(t *testing.T) {
	nodetest.Check(t, "testdata/earlyerrors.js", func(r *js.Runtime) error { return setBindings(r, "util", "module_wrap") })
}

// setBindings gives a case the internal bindings it names as globalThis.bindings, where node's run of
// it takes them from internalBinding.
func setBindings(r *js.Runtime, names ...string) error {
	bindings, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, name := range names {
		b, err := builtin.Binding(r, name)
		if err != nil {
			return err
		}
		if err := bindings.Set(name, b); err != nil {
			return err
		}
	}
	return r.Set("bindings", bindings)
}

// The language of node's V8: no newer feature's builtins or syntax, Intl.Locale's older getters.
func TestEngineLanguage(t *testing.T) { nodetest.Check(t, "testdata/engine.js", nil) }

// RegExp.prototype.compile, Annex B's, as node's V8 has it.
func TestRegExpCompile(t *testing.T) { nodetest.Check(t, "testdata/recompile.js", nil) }

// globalThis's node properties with node's attributes: process and Buffer as accessors, crypto a
// getter alone.
func TestGlobals(t *testing.T) { nodetest.Check(t, "testdata/globals.js", nil) }

// process.getActiveResourcesInfo / _getActiveHandles / _getActiveRequests.
func TestActiveResources(t *testing.T) { nodetest.Check(t, "testdata/resources.js", nil) }

// The client's connect callback and the server's accept come in node's order when the loop's thread
// is held up between a connect(2) and what follows it, as on a loaded machine.
func TestActiveResourcesSlowConnect(t *testing.T) {
	want, err := os.ReadFile(nodetest.Recording("testdata/resources", ".txt"))
	if err != nil {
		t.Fatal(err)
	}
	h := hostos.Real()
	h.Net = slowConnect{h.Net}
	for _, tier := range nodetest.Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			if got := nodetest.Run(t, "testdata/resources.js", nil, append(tier.Opts, js.WithHost(h))...); got != string(want) {
				nodetest.Diff(t, got, string(want))
			}
		})
	}
}

type slowConnect struct{ hostos.Net }

func (n slowConnect) Connect(fd int, sa hostos.Sockaddr) error {
	err := n.Net.Connect(fd, sa)
	time.Sleep(50 * time.Millisecond)
	return err
}

// An error's stack property as node's V8 has it.
func TestErrorStackShape(t *testing.T) { nodetest.Check(t, "testdata/errstack.js", nil) }

// constants: every os, fs and crypto constant in node's order, frozen.
func TestConstants(t *testing.T) { nodetest.Check(t, "testdata/constants.js", nil) }

// The constants objects of os, fs, crypto and zlib: null prototypes, read-only constants, and
// crypto's defaultCipherList accessor.
func TestConstantsShape(t *testing.T) { nodetest.Check(t, "testdata/constants_shape.js", nil) }

// diagnostics_channel: channels, subscribe/unsubscribe, tracing channels over sync, promise and
// callback functions, bindStore/runStores with AsyncLocalStorage, and a throwing subscriber.
func TestDiagnosticsChannel(t *testing.T) { nodetest.Check(t, "testdata/diagch.js", nil) }

// diagnostics_channel's shapes and errors: the module's exports, the Channel/ActiveChannel
// prototype swap, instanceof, argument errors, store transforms and the trace* edge cases.
func TestDiagnosticsChannelMore(t *testing.T) { nodetest.Check(t, "testdata/diagch_more.js", nil) }

// The frames of diagnostics_channel's functions: the trace methods with and without subscribers,
// publish, runStores and a store's run and transform, the argument errors, and require's traceSync.
func TestDiagnosticsChannelFrames(t *testing.T) { nodetest.Check(t, "testdata/diagch_frames.js", nil) }

// async_hooks.createHook: init, before, after, destroy and promiseResolve for AsyncResource,
// timers, immediates and promises, and the execution and trigger ids inside each.
func TestAsyncHooks(t *testing.T) { nodetest.Check(t, "testdata/hooks.js", nil) }

// async_hooks' surface: exports, AsyncHook, AsyncResource and AsyncLocalStorage (warp's default,
// node's --experimental-async-context-frame), inspection, errors and their frames.
func TestAsyncHooksAPI(t *testing.T) { nodetest.Check(t, "testdata/async_hooks_api.js", nil) }

// process.nextTick and queueMicrotask under async_hooks: ids, resources, hooks and their frames.
func TestAsyncHooksTicks(t *testing.T) { nodetest.Check(t, "testdata/async_hooks_ticks.js", nil) }

// querystring, constants, punycode, assert and assert/strict: node's own modules.
func TestCoreModules(t *testing.T) { nodetest.Check(t, "testdata/coremods.js", nil) }

// timers and timers/promises as scripts see them: exports, Timeout, Immediate and their lists,
// inspection, coercion to an id, the legacy enroll API, errors and warnings.
func TestTimersShape(t *testing.T) { nodetest.Check(t, "testdata/timers_shape.js", nil) }

// How timers and immediates run: arguments, replaced callbacks, refresh, intervals, one list,
// exceptions, clearing while the queue runs, async_hooks, the active resources.
func TestTimersRun(t *testing.T) { nodetest.Check(t, "testdata/timers_run.js", nil) }

// timers/promises: values, ref, order, argument errors, abort signals, setInterval's iterator and
// the scheduler.
func TestTimersPromises(t *testing.T) { nodetest.Check(t, "testdata/timers_promises.js", nil) }

// Whether the trace methods trace with hasSubscribers redefined or shadowed, on receivers whose
// channels are accessors, null, plain objects or proxies; the getters run as often as node's do.
//
// Ablate: take a tracing channel as inactive in traced (diagchannel.go) once its own getter is the
// tracing one, without its channels' (channel getter 1 fails: no result).
func TestDiagnosticsChannelGetters(t *testing.T) {
	nodetest.Check(t, "testdata/diagch_getters.js", nil)
}

// A tracing channel's trace methods with no subscribers call fn directly, and traced once one subscribes.
func TestDiagnosticsChannelUntraced(t *testing.T) {
	nodetest.Check(t, "testdata/diagch_untraced.js", nil)
}

// Atomics.waitAsync on node's loop: settled by a task in the poll phase, a notify from the same
// thread's too; a timeout's delayed task; and outstanding waits that keep no process alive.
func TestWaitAsync(t *testing.T) { nodetest.Check(t, "testdata/waitasync.js", nil) }

// A callback scope's close: the microtasks run from the loop when no tick is queued, a rejection
// waiting to be reported or not, then processTicksAndRejections for ticks and rejections.
func TestCallbackScope(t *testing.T) { nodetest.Check(t, "testdata/callback_scope.js", nil) }

// internal/process/task_queues: setupTaskQueue's nextTick and runNextTicks, queueMicrotask, and the
// frames of a tick runNextTicks runs, against node with --expose-internals.
func TestTaskQueues(t *testing.T) {
	nodetest.Check(t, "testdata/task_queues.js", func(r *js.Runtime) error {
		m, err := builtin.Require(r, "internal/process/task_queues")
		if err != nil {
			return err
		}
		return r.Set("taskQueues", m)
	})
}
