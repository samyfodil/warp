package eventloop

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
)

// profileFile is where one of the environment's profilers (--cpu-prof, --heap-prof), node's
// V8ProfilerConnection, writes its profile as the environment ends (EndStartedProfilers, node's at
// exit, so not at a signal's end): in dir (its --*-prof-dir, or the working directory the
// environment started in) as name (its --*-prof-name, or the DiagnosticFilename made as it starts).
type profileFile struct{ dir, name string }

// newProfileFile is the file of the profiler of options opt, its DiagnosticFilename's prefix and
// ext.
func (loop *EventLoop) newProfileFile(opt, prefix, ext string) profileFile {
	pf := profileFile{dir: builtin.OptionString(loop.vm, opt+"-dir"), name: builtin.OptionString(loop.vm, opt+"-name")}
	if pf.dir == "" {
		pf.dir = loop.startCwd()
	}
	if pf.name == "" {
		pf.name = builtin.DiagnosticFilename(loop.vm, builtin.ThreadID(loop.vm), prefix, ext)
	}
	return pf
}

// startProfilers is node's StartProfilers: the CPU profile starts, then the heap profile.
func (loop *EventLoop) startProfilers() {
	loop.startCPUProfile()
	loop.startHeapProfile()
}

// endProfilers is node's EndStartedProfilers: the CPU profile ends and is written, then the heap
// profile.
func (loop *EventLoop) endProfilers() {
	loop.endCPUProfile()
	loop.endHeapProfile()
}

// cpuProfile is the environment's --cpu-prof, node's V8CpuProfilerConnection.
type cpuProfile struct{ profileFile }

func (loop *EventLoop) startCPUProfile() {
	if !builtin.OptionBool(loop.vm, "--cpu-prof") {
		return
	}
	cp := &cpuProfile{loop.newProfileFile("--cpu-prof", "CPU", "cpuprofile")}
	interval, _ := builtin.OptionValue(loop.vm, "--cpu-prof-interval").(float64)
	if loop.vm.StartCPUProfile(time.Duration(interval*float64(time.Microsecond))) == nil {
		loop.cpuProf = cp
	}
}

// startCwd is Environment::GetCwd: the working directory, or when it cannot be read (it was
// removed), the directory of process.execPath.
func (loop *EventLoop) startCwd() string {
	if wd, err := nodehost.Of(loop.vm).Cwd(); err == nil {
		return wd
	}
	exe := builtin.ExecPath(loop.vm)
	if i := strings.LastIndexByte(exe, os.PathSeparator); i >= 0 {
		return exe[:i]
	}
	return ""
}

func (loop *EventLoop) endCPUProfile() {
	cp := loop.cpuProf
	if cp == nil {
		return
	}
	loop.cpuProf = nil
	p := loop.vm.StopCPUProfile()
	if p == nil || loop.ExitSignal() != 0 {
		return
	}
	loop.writeProfile("CPU", cp.profileFile, func(b *bytes.Buffer) error {
		return p.WriteJSON(b, js.ProfileFormat{URL: inspectorURL, Micros: func(t time.Time) int64 {
			return (nodehost.Hrtime() - time.Since(t).Nanoseconds()) / 1000
		}})
	})
}

// heapProfile is the environment's --heap-prof, node's V8HeapProfilerConnection: the inspector's
// startSampling, of stack depth 128, which refuses an interval of 0 (started false).
type heapProfile struct {
	profileFile
	started bool
}

func (loop *EventLoop) startHeapProfile() {
	if !builtin.OptionBool(loop.vm, "--heap-prof") {
		return
	}
	hp := &heapProfile{profileFile: loop.newProfileFile("--heap-prof", "Heap", "heapprofile")}
	// node's -5 wraps past 2^64, which V8 then crashes on; the interval is the largest instead.
	if interval, _ := builtin.OptionValue(loop.vm, "--heap-prof-interval").(float64); interval > 0 {
		n := uint64(math.MaxUint64)
		if interval < 1<<64 {
			n = uint64(interval)
		}
		hp.started = loop.vm.StartSamplingHeapProfiler(n, 128)
	}
	loop.heapProf = hp
}

// endHeapProfile is the inspector's stopSampling, whose failure for a profile that never started
// node prints as the response it got.
func (loop *EventLoop) endHeapProfile() {
	hp := loop.heapProf
	if hp == nil {
		return
	}
	loop.heapProf = nil
	var p *js.HeapProfile
	if hp.started {
		p = loop.vm.StopSamplingHeapProfiler()
	}
	if loop.ExitSignal() != 0 {
		return
	}
	if p == nil {
		loop.stderr.Write(builtin.CStdio("Failed to get 'result' from heap profile response:\n" +
			`{"id":3,"error":{"code":-32000,"message":"V8 sampling heap profiler was not started."}}` + "\n"))
		return
	}
	loop.writeProfile("heap", hp.profileFile, func(b *bytes.Buffer) error { return p.WriteJSON(b, js.ProfileFormat{}) })
}

// writeProfile writes the profile of the profiler kind names as WriteProfile does: its directory
// made by MKDirpSync, which may find one there, the file mode 0600, a failure written to stderr.
func (loop *EventLoop) writeProfile(kind string, pf profileFile, write func(*bytes.Buffer) error) {
	st := nodehost.Of(loop.vm)
	if _, _, err := builtin.MKDirp(st, pf.dir, 0o777, false, uvCode); err != nil && uvCode(err) != "EEXIST" {
		loop.stderr.Write(builtin.CStdio(fmt.Sprintf("%s: Failed to create %s profile directory %s\n", uvCode(err), kind, pf.dir)))
		return
	}
	path := pf.dir + string(os.PathSeparator) + pf.name
	var b bytes.Buffer
	err := write(&b)
	if err == nil {
		err = writeFile(st, path, b.Bytes())
	}
	if err != nil {
		loop.stderr.Write(builtin.CStdio(fmt.Sprintf("%s: Failed to write file %s\n", uvCode(err), path)))
	}
}

// uvCode is err's libuv code.
func uvCode(err error) string {
	code, _, _ := builtin.UVError(err)
	return code
}

// writeFile is node's WriteFileSync: path made or truncated, mode 0600, data written.
func writeFile(st *nodehost.State, path string, data []byte) error {
	abs, err := st.Abs(path)
	if err != nil {
		return err
	}
	f, err := st.Host.FS.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

// inspectorURL is the url node's inspector client gives a call frame of the script named name
// (resourceNameToUrl): a file path's file: URL, any other name itself.
func inspectorURL(name string) string {
	if isFilePath(name) {
		return whatwgurl.FromFilePath(name)
	}
	return name
}

// isFilePath is the inspector agent's IsFilePath: an absolute path, on Windows a drive's or a
// UNC one.
func isFilePath(p string) bool {
	if runtime.GOOS != "windows" {
		return p != "" && p[0] == '/'
	}
	if len(p) > 2 && p[0] == '\\' && p[1] == '\\' {
		return true
	}
	if len(p) < 3 {
		return false
	}
	c := p[0] | 0x20
	return c >= 'a' && c <= 'z' && p[1] == ':' && (p[2] == '/' || p[2] == '\\')
}
