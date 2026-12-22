package process

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/jsonw"
)

// The report's document, section by section, as node's WriteNodeReport writes it.

const (
	reportVersion = 5
	// reportFrames is how many JS frames a report of the stack now shows (kMaxFrameCountForLogging).
	reportFrames = 10
)

// WorkerReports are the sub-reports of the workers r's thread runs, each made on its worker's thread
// (SubReport), as node's ForEachWorker gets them through RequestInterrupt. The worker package sets it.
var WorkerReports func(r *js.Runtime, trigger string) []string

// SubReport is a worker's sub-report, made on its thread, for the report trigger its parent writes.
func SubReport(r *js.Runtime, trigger string) string {
	p, err := procOf(r)
	if err != nil {
		return ""
	}
	return p.nodeReport(reportRequest{message: "Worker thread subreport", trigger: trigger})
}

func (p *proc) writeNodeReport(w *jsonw.Writer, q reportRequest, filename string) {
	opts := reportOptionsOf(p.r)
	if q.noEnv {
		opts = startupReportOptions(p.r)
	}
	w.Start()
	p.reportHeader(w, q, filename, opts.excludeNetwork)
	w.ObjectStart("javascriptStack")
	p.reportJSStack(w, q)
	w.ObjectEnd()
	p.reportHeap(w)
	reportNativeStack(w, p.inv.ExecPath)
	p.reportResourceUsage(w)
	w.ArrayStart("libuv")
	if !q.noEnv && p.loop != nil {
		p.loop.WriteHandles(w, opts.excludeNetwork)
	}
	w.ArrayEnd()
	w.ArrayStart("workers")
	if !q.noEnv && WorkerReports != nil {
		for _, sub := range WorkerReports(p.r, q.trigger) {
			w.Foreign(sub)
		}
	}
	w.ArrayEnd()
	if !opts.excludeEnv {
		w.ObjectStart("environmentVariables")
		for _, kv := range p.h.Env.Environ() {
			if k, v, ok := strings.Cut(kv, "="); ok {
				w.Str(k, v)
			}
		}
		w.ObjectEnd()
	}
	p.reportLimits(w)
	w.ArrayStart("sharedObjects")
	if l, ok := p.h.Proc.(hostos.LibraryLister); ok {
		if libs, err := l.LoadedLibraries(); err == nil {
			for _, name := range libs {
				w.Element(name)
			}
		}
	}
	w.ArrayEnd()
	w.ObjectEnd()
}

func (p *proc) reportHeader(w *jsonw.Writer, q reportRequest, filename string, excludeNetwork bool) {
	w.ObjectStart("header")
	w.Int("reportVersion", reportVersion)
	w.Str("event", q.message)
	w.Str("trigger", q.trigger)
	if filename != "" {
		w.Str("filename", filename)
	} else {
		w.Null("filename")
	}
	now := time.Now()
	w.Str("dumpEventTime", fmt.Sprintf("%4d-%02d-%02dT%02d:%02d:%02dZ", now.Year(), int(now.Month()), now.Day(), now.Hour(),
		now.Minute(), now.Second()))
	w.Str("dumpEventTimeStamp", strconv.FormatInt(now.UnixMilli(), 10))
	w.Int("processId", int64(p.h.Proc.Getpid()))
	if q.noEnv {
		w.Null("threadId")
	} else {
		w.Uint("threadId", builtin.ThreadID(p.r))
	}
	if cwd, err := p.st.Cwd(); err == nil {
		w.Str("cwd", cwd)
	}
	if cmdline := p.commandLine(); len(cmdline) > 0 {
		w.ArrayStart("commandLine")
		for _, arg := range cmdline {
			w.Element(arg)
		}
		w.ArrayEnd()
	}
	w.Str("nodejsVersion", eventloop.NodeVersion)
	// warp links no C library, so a report has no glibc versions, as a node that links none has not.
	w.Int("wordSize", strconv.IntSize)
	w.Str("arch", arch())
	w.Str("platform", goutil.Platform())
	w.ObjectStart("componentVersions")
	// node writes them from a std::map, in name order.
	versions := componentVersions()
	slices.SortFunc(versions, func(a, b [2]string) int { return strings.Compare(a[0], b[0]) })
	for _, kv := range versions {
		w.Str(kv[0], kv[1])
	}
	w.ObjectEnd()
	w.ObjectStart("release")
	props := releaseProps()
	for _, key := range [...]string{"name", "headersUrl", "sourceUrl", "libUrl"} {
		for _, kv := range props {
			if kv[0] == key {
				w.Str(key, kv[1])
			}
		}
	}
	w.ObjectEnd()
	si, ok := p.h.Proc.(hostos.SysInfo)
	if ok {
		if u, err := si.OSInfo(); err == nil {
			w.Str("osName", u.Sysname)
			w.Str("osRelease", u.Release)
			w.Str("osVersion", u.Version)
			w.Str("osMachine", u.Machine)
		}
		if cpus, err := si.CPUs(); err == nil {
			w.ArrayStart("cpus")
			for _, c := range cpus {
				w.Start()
				w.Str("model", c.Model)
				w.Int("speed", int64(c.Speed))
				w.Uint("user", uint64(c.User))
				w.Uint("nice", uint64(c.Nice))
				w.Uint("sys", uint64(c.Sys))
				w.Uint("idle", uint64(c.Idle))
				w.Uint("irq", uint64(c.Irq))
				w.End()
			}
			w.ArrayEnd()
		}
		if !excludeNetwork {
			reportInterfaces(w, si)
		}
	}
	if host, err := p.h.Proc.Hostname(); err == nil {
		w.Str("host", host)
	}
	w.ObjectEnd()
}

// commandLine is the process's command line, as the embedder gave it, else as the invocation runs it.
func (p *proc) commandLine() []string {
	if len(p.inv.CommandLine) > 0 {
		return p.inv.CommandLine
	}
	cmd := append([]string{p.inv.Argv0}, p.inv.NodeArgs...)
	cmd = append(cmd, p.inv.ExecArgv...)
	if len(p.inv.Argv) > 1 {
		cmd = append(cmd, p.inv.Argv[1:]...)
	}
	return cmd
}

func reportInterfaces(w *jsonw.Writer, si hostos.SysInfo) {
	addrs, err := si.InterfaceAddrs()
	if err != nil {
		return
	}
	w.ArrayStart("networkInterfaces")
	for _, a := range addrs {
		w.Start()
		w.Str("name", a.Name)
		w.Bool("internal", a.Internal)
		w.Str("mac", a.MAC)
		switch a.Family {
		case "IPv4", "IPv6":
			w.Str("address", a.Addr)
			w.Str("netmask", a.Mask)
			w.Str("family", a.Family)
			if a.Family == "IPv6" {
				w.Int("scopeid", int64(a.Scope))
			}
		default:
			w.Str("family", "unknown")
		}
		w.End()
	}
	w.ArrayEnd()
}

// reportJSStack is the javascriptStack section's members: the error's message, its stack's lines
// and its properties; or, with no error, the trigger and the stack now.
func (p *proc) reportJSStack(w *jsonw.Writer, q reportRequest) {
	if !q.hasErr {
		frames := p.r.CurrentStack(reportFrames)
		if len(frames) == 0 {
			reportEmptyStack(w)
			return
		}
		w.Str("message", q.trigger)
		w.ArrayStart("stack")
		for _, f := range frames {
			w.Element(fmt.Sprintf("at %s (%s:%d:%d)", f.FunctionName, f.ScriptName, f.Line, f.Column))
		}
		w.ArrayEnd()
		w.ObjectStart("errorProperties")
		w.ObjectEnd()
		return
	}
	s, ok := errorToString(q.err)
	if !ok {
		reportEmptyStack(w)
		return
	}
	first, rest, multiline := strings.Cut(s, "\n")
	w.Str("message", first)
	if multiline {
		// Each line that a newline ends, its leading space trimmed: the text after the last newline
		// is not one, as node's loop does not take it.
		w.ArrayStart("stack")
		for {
			line, after, more := strings.Cut(rest, "\n")
			if !more {
				break
			}
			w.Element(strings.TrimLeftFunc(line, isCSpace))
			rest = after
		}
		w.ArrayEnd()
	}
	w.ObjectStart("errorProperties")
	if q.err.IsObject() {
		reportErrorProperties(w, q.err)
	}
	w.ObjectEnd()
}

func reportEmptyStack(w *jsonw.Writer) {
	w.Str("message", "No stack.")
	w.ArrayStart("stack")
	w.Element("Unavailable.")
	w.ArrayEnd()
	w.ObjectStart("errorProperties")
	w.ObjectEnd()
}

// isCSpace is iswspace in the C locale.
func isCSpace(r rune) bool { return r == ' ' || r >= '\t' && r <= '\r' }

// errorToString is the report's text of an error: a symbol's description, a primitive's string,
// an object's stack when that is a string. ok is false for an object whose stack is not, or whose
// stack getter throws.
func errorToString(err js.Value) (string, bool) {
	switch {
	case err.IsSymbol():
		return err.String(), true
	case !err.IsObject():
		s, e := err.ToString()
		return s, e == nil
	}
	stack, e := err.Get("stack")
	if e != nil || !stack.IsString() {
		return "", false
	}
	return stack.String(), true
}

// reportErrorProperties writes the error's own enumerable string-keyed properties, but its stack
// and message, as strings; one whose read or ToString throws is left out.
func reportErrorProperties(w *jsonw.Writer, err js.Value) {
	keys, e := err.OwnPropertyNames(js.OnlyEnumerable|js.SkipSymbols, true)
	if e != nil {
		return
	}
	for _, k := range keys {
		if !k.IsString() {
			continue
		}
		v, e := err.GetKey(k)
		if e != nil {
			continue
		}
		s, e := v.ToString()
		if e != nil {
			continue
		}
		if name := k.String(); name != "stack" && name != "message" {
			w.Str(name, s)
		}
	}
}

func (p *proc) reportHeap(w *jsonw.Writer) {
	s := p.r.HeapStatistics()
	w.ObjectStart("javascriptHeap")
	w.Int("totalMemory", int64(s.TotalHeapSize))
	w.Int("executableMemory", int64(s.TotalHeapSizeExecutable))
	w.Int("totalCommittedMemory", int64(s.TotalHeapSize))
	w.Int("availableMemory", int64(s.TotalAvailableSize))
	w.Int("totalGlobalHandlesMemory", 0)
	w.Int("usedGlobalHandlesMemory", 0)
	w.Int("usedMemory", int64(s.UsedHeapSize))
	w.Int("memoryLimit", int64(s.HeapSizeLimit))
	w.Int("mallocedMemory", 0)
	w.Int("externalMemory", int64(s.ExternalMemory))
	w.Int("peakMallocedMemory", 0)
	w.Int("nativeContextCount", int64(s.NativeContexts))
	w.Int("detachedContextCount", 0)
	w.Int("doesZapGarbage", 0)
	w.ObjectStart("heapSpaces")
	for _, sp := range p.r.HeapSpaces() {
		w.ObjectStart(sp.Name)
		w.Int("memorySize", int64(sp.Size))
		w.Int("committedMemory", int64(sp.Size))
		w.Int("capacity", int64(sp.Used+sp.Available))
		w.Int("used", int64(sp.Used))
		w.Int("available", int64(sp.Available))
		w.ObjectEnd()
	}
	w.ObjectEnd()
	w.ObjectEnd()
}

// reportNativeStack writes the Go stack of the goroutine writing the report, from this function
// out, each frame its return address and its function in the executable.
func reportNativeStack(w *jsonw.Writer, exe string) {
	w.ArrayStart("nativeStack")
	for _, f := range nativeFrames(exe) {
		w.Start()
		w.Str("pc", fmt.Sprintf("0x%016x", f.pc))
		w.Str("symbol", f.symbol)
		w.End()
	}
	w.ArrayEnd()
}

type nativeFrame struct {
	pc     uintptr
	symbol string
}

// nativeFrames is the native stack of nativeFrames' caller, from it outward, as node's
// NativeSymbolDebuggingContext gives it: each return address with the name of its function and the
// file, exe, that has it ("" for code no function has, as JIT code).
func nativeFrames(exe string) []nativeFrame {
	var pcs [256]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := make([]nativeFrame, n)
	for i, pc := range pcs[:n] {
		frames[i].pc = pc
		if fn := runtime.FuncForPC(pc - 1); fn != nil {
			frames[i].symbol = fn.Name() + " [" + exe + "]"
		}
	}
	return frames
}

func (p *proc) reportResourceUsage(w *jsonw.Writer) {
	uptime := uint64(nodehost.Hrtime() / int64(time.Second))
	if uptime == 0 {
		uptime = 1
	}
	w.ObjectStart("resourceUsage")
	var free, total uint64
	if si, ok := p.h.Proc.(hostos.SysInfo); ok {
		free, total = si.FreeMem(), si.TotalMem()
	}
	w.Uint("free_memory", free)
	w.Uint("total_memory", total)
	if rm, ok := p.h.Proc.(hostos.ResidentMemory); ok {
		if rss, err := rm.ResidentMemory(); err == nil {
			w.Uint("rss", rss)
		}
	}
	if c := p.constrainedMemory(); c != 0 {
		w.Uint("constrained_memory", c)
	}
	w.Uint("available_memory", p.availableMemory())
	if ru, err := p.rusage(rusageSelf); err == nil {
		reportCPU(w, ru, uptime)
		maxRSS := ru.Maxrss
		if runtime.GOOS == "darwin" { // bytes there, which libuv makes kilobytes
			maxRSS /= 1024
		}
		w.Int("maxRss", maxRSS*1024)
		w.ObjectStart("pageFaults")
		w.Int("IORequired", ru.Majflt)
		w.Int("IONotRequired", ru.Minflt)
		w.ObjectEnd()
		reportFsActivity(w, ru)
	}
	w.ObjectEnd()
	if runtime.GOOS != "linux" { // RUSAGE_THREAD is Linux's
		return
	}
	if ru, err := p.rusage(rusageThread); err == nil {
		w.ObjectStart("uvthreadResourceUsage")
		reportCPU(w, ru, uptime)
		reportFsActivity(w, ru)
		w.ObjectEnd()
	}
}

func reportCPU(w *jsonw.Writer, ru hostos.Rusage, uptime uint64) {
	user, kernel := cpuSeconds(ru.Utime), cpuSeconds(ru.Stime)
	w.Float("userCpuSeconds", user)
	w.Float("kernelCpuSeconds", kernel)
	up := float64(uptime)
	w.Float("cpuConsumptionPercent", (user+kernel)/up*100)
	w.Float("userCpuConsumptionPercent", user/up*100)
	w.Float("kernelCpuConsumptionPercent", kernel/up*100)
}

// cpuSeconds is a timeval's seconds, as node sums tv_sec and tv_usec.
func cpuSeconds(d time.Duration) float64 {
	return float64(d/time.Second) + 1e-6*float64(d%time.Second/time.Microsecond)
}

func reportFsActivity(w *jsonw.Writer, ru hostos.Rusage) {
	w.ObjectStart("fsActivity")
	w.Int("reads", ru.Inblock)
	w.Int("writes", ru.Oublock)
	w.ObjectEnd()
}

// reportLimits writes the process's resource limits, which a report on Windows has none of.
func (p *proc) reportLimits(w *jsonw.Writer) {
	if runtime.GOOS == "windows" {
		return
	}
	w.ObjectStart("userLimits")
	if l, ok := p.h.Proc.(hostos.Limiter); ok {
		for _, rl := range reportRlimits {
			soft, hard, err := l.Getrlimit(rl.id)
			if err != nil {
				continue
			}
			w.ObjectStart(rl.name)
			reportLimit(w, "soft", soft)
			reportLimit(w, "hard", hard)
			w.ObjectEnd()
		}
	}
	w.ObjectEnd()
}

func reportLimit(w *jsonw.Writer, key string, v uint64) {
	if v == rlimInfinity {
		w.Str(key, "unlimited")
	} else {
		w.Uint(key, v)
	}
}
