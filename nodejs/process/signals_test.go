package process_test

import (
	"runtime"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/node"
)

// A listener for a signal's name starts watching it (HasSignalHandler, which the embedder asks
// before delivering), a delivery emits it on process with the signal's name, and the last listener's
// removal stops watching it.
func TestSignalListeners(t *testing.T) {
	loop, err := eventloop.NewEventLoop(eventloop.EnableConsole(false), eventloop.WithEngineOptions(js.WithHost(hostos.Real())))
	if err != nil {
		t.Fatal(err)
	}
	name := "SIGUSR2"
	if runtime.GOOS == "windows" {
		name = "SIGBREAK" // node defines no SIGUSR2 there
	}
	usr2, ok := builtin.SignalNumber(name)
	if !ok {
		t.Fatalf("no %s", name)
	}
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
