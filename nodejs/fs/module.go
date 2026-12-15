// Package fs is Node.js's "fs" core module: the sync API, the callback API, fs.promises (also
// require('fs/promises')), Stats and Dirent, and Node-shaped errors.
//
// The layering is Node's own. The API (api.go, filehandle.go, stats.go: node's lib/fs.js,
// internal/fs/utils.js and internal/fs/promises.js) does argument validation and defaults, flags
// and modes, encodings, Stats / Dirent / FileHandle and the callback and promise forms, over binding
// operations (ops.go) that each do one file-system operation. An asynchronous operation runs off the
// JS goroutine and finishes on the event loop (eventloop.RunAsyncErr), the way libuv's thread pool
// serves node; a synchronous one runs in place and returns its result or throws. A Runtime with no
// event loop still gets the callback API: the operation runs in place and the callback runs as a job.
//
// The streams (createReadStream / createWriteStream, ReadStream / WriteStream,
// FileHandle.createReadStream / createWriteStream) are node's lib/internal/fs/streams.js in Go
// (streams.go); FileHandle.readLines is readline's Interface over such a stream, as in node.
//
// Stubbed (they need a watcher or are not ported): watch, watchFile, unwatchFile, opendir / Dir,
// cp, fs.promises.watch. Each throws ERR_METHOD_NOT_IMPLEMENTED.
package fs

import (
	"embed"
	"io"
	iofs "io/fs"
	"path/filepath"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	_ "github.com/samyfodil/warp/nodejs/events" // FileHandle extends EventEmitter
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
	_ "github.com/samyfodil/warp/nodejs/path"
	_ "github.com/samyfodil/warp/nodejs/readline" // FileHandle.readLines
	"github.com/samyfodil/warp/nodejs/require"
	_ "github.com/samyfodil/warp/nodejs/stream" // the fs streams
	_ "github.com/samyfodil/warp/nodejs/url"
)

const ModuleName = "fs"

//go:embed lib
var lib embed.FS

type internalsKey struct{}

type apiKey struct{}

type binding struct {
	r  *js.Runtime
	st *nodehost.State // the host, the descriptors and the working directory
	// redirect is where the embedder took fd 1 and 2 (eventloop.Redirect), nil for one it did not.
	redirect [3]io.Writer
}

func newBinding(r *js.Runtime) *binding {
	return &binding{r: r, st: nodehost.Of(r), redirect: [3]io.Writer{nil, eventloop.Redirect(r, 1), eventloop.Redirect(r, 2)}}
}

// An op is one binding function. prep runs on the JS goroutine: it reads the call's arguments
// (nargs of them; a function at index nargs makes the call async) and returns the operation, which
// must not touch the Runtime when async is true, since it then runs on a worker goroutine. The
// operation's result becomes the JS value by toJS, on the JS goroutine: nil is undefined (and
// "no value" for a callback), a jsResult converts itself.
type op struct {
	nargs int
	prep  func(b *binding, call *callArgs, async bool) func() (any, error)
}

type jsResult interface {
	toJS(r *js.Runtime) (js.Value, error)
}

func (b *binding) toJS(res any) (js.Value, error) {
	switch v := res.(type) {
	case nil:
		return js.Value{}, nil
	case jsResult:
		return v.toJS(b.r)
	case []byte:
		return buffer.WrapBytes(b.r, v)
	case statVals:
		items := make([]js.Value, len(v))
		for i := range v {
			var err error
			if items[i], err = b.r.ToValue(v.num(i)); err != nil {
				return js.Value{}, err
			}
		}
		return b.r.NewArray(items...)
	case []float64:
		items := make([]js.Value, len(v))
		for i, f := range v {
			var err error
			if items[i], err = b.r.ToValue(f); err != nil {
				return js.Value{}, err
			}
		}
		return b.r.NewArray(items...)
	}
	return b.r.ToValue(res)
}

func Require(r *js.Runtime, module js.Value) error {
	a := &api{r: r, b: newBinding(r)}
	return a.build(module)
}

func init() {
	builtin.RegisterFS(lib, "lib")
	builtin.RegisterBinding("fs_internals", func(r *js.Runtime) (js.Value, error) {
		if _, err := require.Require(r, ModuleName); err != nil { // the module makes them as it loads
			return js.Value{}, err
		}
		v, _ := r.Data(internalsKey{}).(js.Value)
		return v, nil
	})
	builtin.RegisterInternal("internal/fs/streams", loadStreams)
	builtin.RegisterConstants("fs", constantsObject)
	builtin.RegisterBinding("fs", fsBinding)
	require.RegisterCoreModule(ModuleName, Require)
	require.RegisterCoreModule("fs/promises", func(r *js.Runtime, module js.Value) error {
		fs, err := require.Require(r, ModuleName)
		if err != nil {
			return err
		}
		promises, err := fs.Get("promises")
		if err != nil {
			return err
		}
		return module.Set("exports", promises)
	})
}

// loadStreams is node's internal/fs/streams: the ReadStream and WriteStream classes of fs.
func loadStreams(r *js.Runtime, module js.Value) error {
	if _, err := require.Require(r, ModuleName); err != nil {
		return err
	}
	a, _ := r.Data(apiKey{}).(*api)
	rs, ws, err := a.fsStreams()
	if err != nil {
		return err
	}
	exports, err := a.options("ReadStream", rs, "WriteStream", ws)()
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// fsBinding is the part of node's internalBinding('fs') (src/node_file.cc) the ported modules call
// directly: writeBuffer, which internal/net's makeSyncWrite uses for a stream it writes
// synchronously. Its synchronous form reports an error in ctx (errno, code, syscall), as node's
// SyncCall does.
func fsBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	b := newBinding(r)
	err = goutil.SetScopedFunc(r, o, "writeBuffer", func(call js.FunctionCall) (js.Value, error) {
		fd, err := call.Argument(0).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		data, ok := r.Bytes(call.Argument(1))
		if !ok {
			return js.Value{}, r.ThrowTypeError("writeBuffer: not a buffer")
		}
		off, err := call.Argument(2).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		n, err := call.Argument(3).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		if off < 0 || n < 0 || off+n > int64(len(data)) {
			return js.Value{}, r.ThrowTypeError("writeBuffer: out of bounds")
		}
		pos := int64(-1)
		if p := call.Argument(4); p.IsNumber() {
			if pos, err = p.ToInteger(); err != nil {
				return js.Value{}, err
			}
		}
		chunk := append([]byte(nil), data[off:off+n]...)
		written, werr := b.writeFD(int(fd), chunk, pos)
		if werr != nil {
			ctx := call.Argument(6)
			if !ctx.IsObject() {
				return js.Value{}, werr
			}
			code, errno, _ := builtin.UVError(werr)
			for k, v := range map[string]any{"errno": errno, "code": code, "syscall": "write"} {
				if err := ctx.Set(k, v); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		}
		return r.ToValue(written)
	})
	if err != nil {
		return js.Value{}, err
	}
	// internalModuleStat(receiver, path): 0 for a file, 1 for a directory, else the negative errno.
	err = goutil.SetScopedFunc(r, o, "internalModuleStat", func(call js.FunctionCall) (js.Value, error) {
		return r.ToValue(b.moduleStat(call.Argument(1).String()))
	})
	if err != nil {
		return js.Value{}, err
	}
	// readFileUtf8(path | fd, flags): the whole file as a string; failures throw node's
	// UVException.
	err = goutil.SetScopedFunc(r, o, "readFileUtf8", func(call js.FunctionCall) (js.Value, error) {
		flags, err := call.Argument(1).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		var fd int
		if a := call.Argument(0); a.IsNumber() {
			n, err := a.ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			fd = int(n)
		} else {
			path := a.String()
			if fd, err = b.openFD(path, hostFlags(int(flags)), 0o666); err != nil {
				return js.Value{}, errors.Throw(jsError(r, wrap(err, "open", path)))
			}
			defer b.closeFD(fd)
		}
		data, err := b.readAllFD(fd)
		if err != nil {
			return js.Value{}, errors.Throw(jsError(r, wrap(err, "read", "")))
		}
		return r.ToValue(string(data))
	})
	if err != nil {
		return js.Value{}, err
	}
	err = goutil.SetScopedFunc(r, o, "legacyMainResolve", func(call js.FunctionCall) (js.Value, error) {
		return b.legacyMainResolve(call)
	})
	return o, err
}

// moduleStat is node's InternalModuleStat of path.
func (b *binding) moduleStat(path string) int {
	p, err := b.st.Abs(path)
	if err == nil {
		var fi iofs.FileInfo
		if fi, err = b.st.Host.FS.Stat(p); err == nil {
			if fi.IsDir() {
				return 1
			}
			return 0
		}
	}
	_, errno := uvCode(err)
	return errno
}

// legacyMainExtensions are node's legacy_main_extensions: with "main" (up to index 7), then the
// package's ./index fallbacks.
var legacyMainExtensions = []string{"", ".js", ".json", ".node", "/index.js", "/index.json", "/index.node", ".js", ".json", ".node"}

// legacyMainResolve(packagePath, packageConfigMain, base) is node's LegacyMainResolve: the index
// of the first of legacyMainExtensions that names a file, or ERR_MODULE_NOT_FOUND.
func (b *binding) legacyMainResolve(call js.FunctionCall) (js.Value, error) {
	pkg := call.Argument(0).String()
	initial := ""
	if m := call.Argument(1); m.IsString() {
		initial = filepath.Join(pkg, m.String())
		for i := 0; i < 7; i++ {
			if b.moduleStat(initial+legacyMainExtensions[i]) == 0 {
				return b.r.ToValue(i)
			}
		}
	}
	index := filepath.Join(pkg, "index")
	for i := 7; i < 10; i++ {
		if b.moduleStat(index+legacyMainExtensions[i]) == 0 {
			return b.r.ToValue(i)
		}
	}
	if initial == "" {
		initial = index + ".js"
	}
	base := call.Argument(2)
	if !base.IsString() {
		return js.Value{}, errors.Throw(errors.NewTypeError(b.r, "ERR_INVALID_ARG_TYPE", "The \"base\" argument must be of type string or an instance of URL."))
	}
	u, ok := whatwgurl.Parse(base.String(), nil)
	if !ok {
		return js.Value{}, errors.Throw(errors.NewTypeError(b.r, "ERR_INVALID_URL", "Invalid URL"))
	}
	from, reason, ok := whatwgurl.FileURLToPath(u, filepath.Separator == '\\')
	if !ok {
		return js.Value{}, errors.Throw(errors.NewTypeError(b.r, "ERR_INVALID_FILE_URL_PATH", "%s", reason))
	}
	return js.Value{}, errors.Throw(errors.NewError(b.r, js.Value{}, "ERR_MODULE_NOT_FOUND", "Cannot find package '%s' imported from %s", initial, from))
}
