package process_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	"github.com/samyfodil/warp/nodejs/node"
)

func TestMain(m *testing.M) { nodetest.Main(m) }

// withTMP gives a case TMP, a fresh directory, as gen.js gives it under node.
func withTMP(t *testing.T) func(vm *js.Runtime) error {
	return func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		return vm.Set("TMP", dir)
	}
}

// process.report against node: its properties and their validation, getReport's sections, the
// files writeReport writes, the libuv handles it lists and a worker's sub-reports.
func TestReport(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the report's handles, limits and header are linux's")
	}
	nodetest.Check(t, "testdata/report.js", withTMP(t))
}

// The reports a child writes of itself on an uncaught exception.
func TestReportChild(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the cases compare linux's text")
	}
	nodetest.Check(t, "testdata/report_child.js", withTMP(t))
}

// reportOnSignal: a delivery of the report signal writes a report, as node 23 writes it ("Writing
// Node.js report to file: s.json", the header's event the signal's name and its trigger "Signal"),
// and the program goes on; a signal set while the reports are on moves the listener to it. The
// signals come from the embedder (loop.Signal), as the CLI forwards the process's.
func TestReportOnSignal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("node has no report signal on windows")
	}
	dir := t.TempDir()
	var stderr strings.Builder
	loop, err := eventloop.NewEventLoop(eventloop.EnableConsole(false), eventloop.WithStderr(&stderr),
		eventloop.WithEngineOptions(append([]js.Option{js.WithHost(hostos.Real())}, node.EngineOptions()...)...))
	if err != nil {
		t.Fatal(err)
	}
	usr1, _ := builtin.SignalNumber("SIGUSR1")
	usr2, _ := builtin.SignalNumber("SIGUSR2")
	main := filepath.Join(dir, "main.js")
	if err := os.WriteFile(main, []byte(`process.report.directory = __dirname;
process.report.filename = 'usr2.json';
process.report.reportOnSignal = true;
process.once('SIGUSR2', () => setImmediate(() => { process.report.signal = 'SIGUSR1'; }));`), 0o644); err != nil {
		t.Fatal(err)
	}
	err = loop.Run(func(vm *js.Runtime) {
		if err := node.Enable(vm); err != nil {
			t.Fatal(err)
		}
		loop.RunMain(main)
		loop.Signal(usr2)
	})
	if err != nil {
		t.Fatal(err)
	}
	if loop.HasSignalHandler(usr2) || !loop.HasSignalHandler(usr1) {
		t.Errorf("after moving to SIGUSR1: SIGUSR2 watched %v, SIGUSR1 %v", loop.HasSignalHandler(usr2), loop.HasSignalHandler(usr1))
	}
	if want := "\nWriting Node.js report to file: usr2.json\nNode.js report completed\n"; stderr.String() != want {
		t.Errorf("stderr %q, want %q", stderr.String(), want)
	}
	b, err := os.ReadFile(filepath.Join(dir, "usr2.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rep struct {
		Header struct{ Event, Trigger, Filename string }
	}
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatal(err)
	}
	if h := rep.Header; h.Event != "SIGUSR2" || h.Trigger != "Signal" || h.Filename != "usr2.json" {
		t.Errorf("header %+v, want SIGUSR2 / Signal / usr2.json", h)
	}
}
