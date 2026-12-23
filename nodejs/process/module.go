// Package process is Node.js's "process" core module, the process object as node builds it
// (object.go): its members in node's order, process.env over the host's environment (env.go),
// emitWarning (warning.go), process.stdin, stdout and stderr (stdio.go), the process_methods
// binding (binding.go) and internal/process/per_thread (perthread.go).
package process

import (
	"io"
	"os"
	"runtime"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	_ "github.com/samyfodil/warp/nodejs/fs" // stdin on a file is an fs.ReadStream
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
	_ "github.com/samyfodil/warp/nodejs/stream"
	_ "github.com/samyfodil/warp/nodejs/util"
)

const ModuleName = "process"

var isWindows = runtime.GOOS == "windows"

// newRelease is process.release: node's release name and its source and headers tarballs, and on
// Windows its import library (node_metadata.cc), read-only.
func newRelease(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range releaseProps() {
		v, err := r.ToValue(kv[1])
		if err != nil {
			return js.Value{}, err
		}
		if err := o.DefineDataProperty(kv[0], v, false, true, true); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// releaseProps are process.release's members, in its order.
func releaseProps() [][2]string {
	dir := "https://nodejs.org/download/release/" + eventloop.NodeVersion + "/"
	base := dir + "node-" + eventloop.NodeVersion
	props := [][2]string{{"name", "node"}, {"sourceUrl", base + ".tar.gz"}, {"headersUrl", base + "-headers.tar.gz"}}
	if isWindows {
		a := arch()
		if a == "ia32" {
			a = "x86"
		}
		props = append(props, [2]string{"libUrl", dir + "win-" + a + "/node.lib"})
	}
	return props
}

// envValue is the host environment's value of key.
func envValue(env hostos.Env, key string) (string, bool) {
	return (&envInterceptor{env: env}).lookup(key)
}

func Enable(runtime *js.Runtime) error {
	p, err := require.Require(runtime, ModuleName)
	if err != nil {
		return err
	}
	g, err := runtime.GlobalObject()
	if err != nil {
		return err
	}
	return goutil.ExposeGetterAndSetter(runtime, g, "process", p)
}

// stderrOf is where the process writes fd 2: the loop's stderr (eventloop.WithStderr), else
// os.Stderr.
func stderrOf(r *js.Runtime) io.Writer {
	if loop := eventloop.Get(r); loop != nil {
		return loop.Stderr()
	}
	return os.Stderr
}

func init() {
	require.RegisterCoreModule(ModuleName, Require)
	eventloop.Argv0 = func(r *js.Runtime) string { return InvocationOf(r).Argv0 }
	builtin.ProcessTitle = func(r *js.Runtime) string {
		if p, ok := r.Data(procKey{}).(*proc); ok && p.title != "" {
			return p.title
		}
		return InvocationOf(r).Argv0
	}
	builtin.ExecPath = func(r *js.Runtime) string { return InvocationOf(r).ExecPath }
}
