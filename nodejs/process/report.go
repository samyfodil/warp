package process

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"syscall"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/jsonw"
)

// The diagnostic report binding (src/node_report_module.cc), which process.report runs on
// (reportlib.go), and node's TriggerNodeReport and GetNodeReport (src/node_report.cc), which write the
// report reportwrite.go makes.

func init() {
	builtin.RegisterBinding("report", reportBinding)
	eventloop.ReportFatal = func(r *js.Runtime, message string, err js.Value) {
		if !reportOptionsOf(r).onUncaught {
			return
		}
		if p, perr := procOf(r); perr == nil {
			p.triggerReport(reportRequest{message: message, trigger: "Exception", err: err, hasErr: true}, "")
		}
	}
}

// reportProcess are the report options a process shares with its workers, which process.report
// changes for every thread (node's per_process::cli_options).
type reportProcess struct {
	mu                    sync.Mutex
	compact, onFatalError bool
	directory, filename   string
}

type reportProcessKey struct{}

func reportProcessOf(r *js.Runtime) *reportProcess {
	return builtin.ProcessData(r, reportProcessKey{}, func() any {
		o := builtin.RuntimeOptions(r)
		return &reportProcess{compact: boolOption(o, "--report-compact"), onFatalError: boolOption(o, "--report-on-fatalerror"),
			directory: stringOption(o, "--report-dir"), filename: stringOption(o, "--report-filename")}
	}).(*reportProcess)
}

// reportOptions are a thread's report options: its environment's (excludeNetwork, excludeEnv) and
// its isolate's (the signal, and whether a signal or an uncaught exception writes a report). A
// worker's start from the command line's or its execArgv's, as node makes them afresh for it.
type reportOptions struct {
	excludeNetwork, excludeEnv, onSignal, onUncaught bool
	signal                                           string
}

type reportOptionsKey struct{}

func reportOptionsOf(r *js.Runtime) *reportOptions {
	if o, ok := r.Data(reportOptionsKey{}).(*reportOptions); ok {
		return o
	}
	o := startupReportOptions(r)
	r.SetData(reportOptionsKey{}, o)
	return o
}

func startupReportOptions(r *js.Runtime) *reportOptions {
	o := builtin.RuntimeOptions(r)
	return &reportOptions{excludeNetwork: boolOption(o, "--report-exclude-network"), excludeEnv: boolOption(o, "--report-exclude-env"),
		onSignal: boolOption(o, "--report-on-signal"), onUncaught: boolOption(o, "--report-uncaught-exception"),
		signal: stringOption(o, "--report-signal")}
}

func boolOption(o *builtin.Options, name string) bool {
	b, _ := o.Value(name).(bool)
	return b
}

func stringOption(o *builtin.Options, name string) string {
	s, _ := o.Value(name).(string)
	return s
}

func reportBinding(r *js.Runtime) (js.Value, error) {
	p, err := procOf(r)
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	ps, opts := reportProcessOf(r), reportOptionsOf(r)
	locked := func(fn func()) {
		ps.mu.Lock()
		defer ps.mu.Unlock()
		fn()
	}
	boolGet := func(b *bool, shared bool) js.Func {
		return func(js.FunctionCall) (js.Value, error) {
			v := *b
			if shared {
				locked(func() { v = *b })
			}
			return r.Bool(v), nil
		}
	}
	boolSet := func(b *bool, shared bool) js.Func {
		return func(c js.FunctionCall) (js.Value, error) {
			v := c.Argument(0).ToBoolean()
			if shared {
				locked(func() { *b = v })
			} else {
				*b = v
			}
			return js.Value{}, nil
		}
	}
	strGet := func(s *string, shared bool) js.Func {
		return func(js.FunctionCall) (js.Value, error) {
			v := *s
			if shared {
				locked(func() { v = *s })
			}
			return r.ToValue(v)
		}
	}
	strSet := func(s *string, shared bool) js.Func {
		return func(c js.FunctionCall) (js.Value, error) {
			v := c.Argument(0).String()
			if shared {
				locked(func() { *s = v })
			} else {
				*s = v
			}
			return js.Value{}, nil
		}
	}
	fns := map[string]js.Func{
		// writeReport(message, trigger, file, error) writes a report of error, and returns its file's
		// name, "" when it could not be opened.
		"writeReport": func(c js.FunctionCall) (js.Value, error) {
			var file string
			if f := c.Argument(2); f.IsString() {
				file = f.String()
			}
			return r.ToValue(p.triggerReport(reportRequest{message: c.Argument(0).String(), trigger: c.Argument(1).String(),
				err: c.Argument(3), hasErr: true}, file))
		},
		// getReport(error) is the report of error, or of the stack now for a non-object, as JSON.
		"getReport": func(c js.FunctionCall) (js.Value, error) {
			err := c.Argument(0)
			return r.ToValue(p.nodeReport(reportRequest{message: "JavaScript API", trigger: "GetReport", err: err,
				hasErr: err.IsObject()}))
		},
		"getCompact":                      boolGet(&ps.compact, true),
		"setCompact":                      boolSet(&ps.compact, true),
		"getExcludeNetwork":               boolGet(&opts.excludeNetwork, false),
		"setExcludeNetwork":               boolSet(&opts.excludeNetwork, false),
		"getExcludeEnv":                   boolGet(&opts.excludeEnv, false),
		"setExcludeEnv":                   boolSet(&opts.excludeEnv, false),
		"getDirectory":                    strGet(&ps.directory, true),
		"setDirectory":                    strSet(&ps.directory, true),
		"getFilename":                     strGet(&ps.filename, true),
		"setFilename":                     strSet(&ps.filename, true),
		"getSignal":                       strGet(&opts.signal, false),
		"setSignal":                       strSet(&opts.signal, false),
		"shouldReportOnFatalError":        boolGet(&ps.onFatalError, true),
		"setReportOnFatalError":           boolSet(&ps.onFatalError, true),
		"shouldReportOnSignal":            boolGet(&opts.onSignal, false),
		"setReportOnSignal":               boolSet(&opts.onSignal, false),
		"shouldReportOnUncaughtException": boolGet(&opts.onUncaught, false),
		"setReportOnUncaughtException":    boolSet(&opts.onUncaught, false),
	}
	err = goutil.SetFuncs(r, o, fns, "writeReport", "getReport", "getCompact", "setCompact", "getExcludeNetwork",
		"setExcludeNetwork", "getExcludeEnv", "setExcludeEnv", "getDirectory", "setDirectory", "getFilename", "setFilename",
		"getSignal", "setSignal", "shouldReportOnFatalError", "setReportOnFatalError", "shouldReportOnSignal",
		"setReportOnSignal", "shouldReportOnUncaughtException", "setReportOnUncaughtException")
	return o, err
}

// reportRequest is what a report is of (node's WriteNodeReport arguments).
type reportRequest struct {
	message, trigger string
	err              js.Value
	// hasErr is that err is the report's error; without one, the report shows the JS stack now.
	hasErr bool
	// noEnv is a report that does not know the thread's environment, as node's of a fatal error in
	// V8 may not: it has no thread id, handles or workers, and the startup options.
	noEnv bool
}

// triggerReport is TriggerNodeReport: the report written to the file name, else --report-filename's
// (process.report.filename), else a diagnostic file name, in the report directory when there is one,
// or to stdout or stderr for those names. It returns the name, or "" when the file cannot be opened.
func (p *proc) triggerReport(q reportRequest, name string) string {
	ps := reportProcessOf(p.r)
	ps.mu.Lock()
	filename, dir, compact := ps.filename, ps.directory, ps.compact
	ps.mu.Unlock()
	switch {
	case name != "":
		filename = name
	case filename == "":
		var thread uint64
		if !q.noEnv {
			thread = builtin.ThreadID(p.r)
		}
		filename = builtin.DiagnosticFilename(p.r, thread, "report", "json")
	}
	stderr := stderrOf(p.r)
	var out io.Writer
	var file io.Closer
	switch filename {
	case "stdout":
		out = stdoutOf(p.r)
	case "stderr":
		out = stderr
	default:
		path := filename
		if dir != "" {
			path = dir + string(os.PathSeparator) + filename
		}
		f, err := p.createFile(path)
		if err != nil {
			msg := "\nFailed to open Node.js report file: " + filename
			if dir != "" {
				msg += " directory: " + dir
			}
			fmt.Fprintf(stderr, "%s (errno: %d)\n", msg, errnoOf(err))
			return ""
		}
		out, file = f, f
		io.WriteString(stderr, "\nWriting Node.js report to file: "+filename)
	}
	w := jsonw.New(compact)
	p.writeNodeReport(w, q, filename)
	io.WriteString(out, w.String())
	if file != nil {
		file.Close()
	}
	if filename != "stderr" {
		io.WriteString(stderr, "\nNode.js report completed\n")
	}
	return filename
}

// nodeReport is GetNodeReport: the report, laid out and of no file.
func (p *proc) nodeReport(q reportRequest) string {
	w := jsonw.New(false)
	p.writeNodeReport(w, q, "")
	return w.String()
}

// createFile opens path for writing, truncated, made when missing, as an ofstream opens it.
func (p *proc) createFile(path string) (io.WriteCloser, error) {
	abs, err := p.st.Abs(path)
	if err != nil {
		return nil, err
	}
	return p.h.FS.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
}

// errnoOf is err's errno, 0 for an error with none.
func errnoOf(err error) int {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return int(errno)
	}
	return 0
}

// stdoutOf is where the process writes fd 1: the loop's stdout, else os.Stdout.
func stdoutOf(r *js.Runtime) io.Writer {
	if loop := eventloop.Get(r); loop != nil {
		return loop.Stdout()
	}
	return os.Stdout
}
