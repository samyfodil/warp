package process_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/node"
	"github.com/samyfodil/warp/nodejs/require"
)

func testSignal(t *testing.T) (string, int) {
	name := "SIGUSR2"
	if runtime.GOOS == "windows" {
		name = "SIGBREAK" // node defines no SIGUSR2 there
	}
	sig, ok := builtin.SignalNumber(name)
	if !ok {
		t.Fatalf("no %s", name)
	}
	return name, sig
}

// A listener for a signal's name starts watching it (HasSignalHandler, which the embedder asks
// before delivering), a delivery emits it on process with the signal's name, and the last listener's
// removal stops watching it.
func TestSignalListeners(t *testing.T) {
	loop, err := eventloop.NewEventLoop(eventloop.EnableConsole(false), eventloop.WithEngineOptions(js.WithHost(hostos.Real())))
	if err != nil {
		t.Fatal(err)
	}
	name, usr2 := testSignal(t)
	var got []string
	var before, between bool
	err = loop.Run(func(vm *js.Runtime) {
		if err := node.Enable(vm); err != nil {
			t.Fatal(err)
		}
		record, err := vm.NewFunction("record", func(call js.FunctionCall) (js.Value, error) {
			got = append(got, call.Argument(0).String())
			between = loop.HasSignalHandler(usr2)
			return js.Value{}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := vm.Set("record", record); err != nil {
			t.Fatal(err)
		}
		if _, err := vm.RunString(`process.on('` + name + `', (s) => { record(s); process.removeAllListeners('` + name + `'); });`); err != nil {
			t.Fatal(err)
		}
		before = loop.HasSignalHandler(usr2)
		loop.Signal(usr2)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !before || len(got) != 1 || got[0] != name || !between || loop.HasSignalHandler(usr2) {
		t.Errorf("watching before %v, emitted %v, watching in the listener %v, after %v", before, got, between, loop.HasSignalHandler(usr2))
	}
}

// A listener's throw is an uncaught exception, reported while the signal's callback scope is open
// (the handler sees the listener's async id), with the handler's ticks after it; the loop goes on.
func TestSignalListenerThrows(t *testing.T) {
	loop, err := eventloop.NewEventLoop(eventloop.EnableConsole(false), eventloop.WithEngineOptions(js.WithHost(hostos.Real())))
	if err != nil {
		t.Fatal(err)
	}
	name, sig := testSignal(t)
	var got []string
	err = loop.Run(func(vm *js.Runtime) {
		if err := node.Enable(vm); err != nil {
			t.Fatal(err)
		}
		hooks, err := require.Require(vm, "async_hooks")
		if err != nil {
			t.Fatal(err)
		}
		id, err := hooks.Get("executionAsyncId")
		if err != nil {
			t.Fatal(err)
		}
		record, err := vm.NewFunction("record", func(call js.FunctionCall) (js.Value, error) {
			got = append(got, call.Argument(0).String())
			return js.Value{}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := vm.Set("record", record); err != nil {
			t.Fatal(err)
		}
		if err := vm.Set("executionAsyncId", id); err != nil {
			t.Fatal(err)
		}
		_, err = vm.RunString(`let id;
process.on('uncaughtException', (e) => {
  record(e.message + ' ' + (executionAsyncId() === id));
  process.nextTick(() => record('tick'));
});
process.once('` + name + `', () => {
  id = executionAsyncId();
  process.nextTick(() => record('listener tick'));
  throw new Error('listener');
});`)
		if err != nil {
			t.Fatal(err)
		}
		loop.Signal(sig)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(got, ","), "listener true,listener tick,tick"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
