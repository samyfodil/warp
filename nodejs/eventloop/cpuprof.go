package eventloop

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
)

// cpuProfile is the environment's --cpu-prof, node's V8CpuProfilerConnection: the profile starts
// as the environment does and is written as it ends (EndStartedProfilers, node's at exit), in dir
// (--cpu-prof-dir, or the working directory it started in) as name (--cpu-prof-name, or the
// DiagnosticFilename made as it starts).
type cpuProfile struct{ dir, name string }

func (loop *EventLoop) startCPUProfile() {
	if !builtin.OptionBool(loop.vm, "--cpu-prof") {
		return
	}
	cp := &cpuProfile{dir: builtin.OptionString(loop.vm, "--cpu-prof-dir"), name: builtin.OptionString(loop.vm, "--cpu-prof-name")}
	if cp.dir == "" {
		cp.dir = loop.startCwd()
	}
	if cp.name == "" {
		cp.name = builtin.DiagnosticFilename(loop.vm, builtin.ThreadID(loop.vm), "CPU", "cpuprofile")
	}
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

// endCPUProfile writes the profile as WriteProfile does, unless the environment ends by a signal,
// where node's process ends with no exit to write it at: its directory made by MKDirpSync, which
// may find one there, the file mode 0600, a failure written to stderr.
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
	st := nodehost.Of(loop.vm)
	if _, _, err := builtin.MKDirp(st, cp.dir, 0o777, false, uvCode); err != nil && uvCode(err) != "EEXIST" {
		loop.stderr.Write(builtin.CStdio(fmt.Sprintf("%s: Failed to create CPU profile directory %s\n", uvCode(err), cp.dir)))
		return
	}
	path := cp.dir + string(os.PathSeparator) + cp.name
	var b bytes.Buffer
	err := p.WriteJSON(&b, js.ProfileFormat{URL: inspectorURL, Micros: func(t time.Time) int64 {
		return (nodehost.Hrtime() - time.Since(t).Nanoseconds()) / 1000
	}})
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
