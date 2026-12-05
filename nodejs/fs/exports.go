package fs

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

type export struct {
	name   string
	length int
	fn     js.Func
}

func (a *api) notImplemented(name, why string) js.Func {
	return func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, errors.Coded(a.r, "Error", "ERR_METHOD_NOT_IMPLEMENTED",
			"The "+name+" method is not implemented: "+why)
	}
}

func (a *api) exportList() []export {
	return []export{
		{"appendFile", 4, a.appendFile}, {"appendFileSync", 3, a.appendFileSync},
		{"access", 3, a.access}, {"accessSync", 2, a.accessSync},
		{"chown", 4, a.chown}, {"chownSync", 3, a.chownSync},
		{"chmod", 3, a.chmod}, {"chmodSync", 2, a.chmodSync},
		{"close", 1, a.close}, {"closeSync", 1, a.closeSync},
		{"copyFile", 4, a.copyFile}, {"copyFileSync", 3, a.copyFileSync},
		{"cp", 0, a.notImplemented("fs.cp()", "recursive copy is not ported")},
		{"cpSync", 0, a.notImplemented("fs.cpSync()", "recursive copy is not ported")},
		{"createReadStream", 2, a.createReadStream}, {"createWriteStream", 2, a.createWriteStream},
		{"exists", 2, a.exists}, {"existsSync", 1, a.existsSync},
		{"fchmod", 3, a.fchmod}, {"fchmodSync", 2, a.fchmodSync},
		{"fdatasync", 2, nil}, {"fdatasyncSync", 1, nil},
		{"fstat", 1, a.fstat}, {"fstatSync", 1, a.fstatSync},
		{"fsync", 2, nil}, {"fsyncSync", 1, nil},
		{"ftruncate", 1, a.ftruncate}, {"ftruncateSync", 1, a.ftruncateSync},
		{"futimes", 4, a.futimes}, {"futimesSync", 3, a.futimesSync},
		{"lchown", 4, a.lchown}, {"lchownSync", 3, a.lchownSync},
		{"link", 3, a.link}, {"linkSync", 2, a.linkSync},
		{"lstat", 1, a.lstat}, {"lstatSync", 1, a.lstatSync},
		{"mkdir", 3, a.mkdir}, {"mkdirSync", 2, a.mkdirSync},
		{"mkdtemp", 3, a.mkdtemp}, {"mkdtempSync", 2, a.mkdtempSync},
		{"open", 4, a.open}, {"openSync", 3, a.openSync},
		{"opendir", 0, a.notImplemented("fs.opendir()", "Dir is not ported")},
		{"opendirSync", 0, a.notImplemented("fs.opendirSync()", "Dir is not ported")},
		{"readdir", 3, a.readdir}, {"readdirSync", 2, a.readdirSync},
		{"read", 6, a.read}, {"readSync", 5, a.readSync},
		{"readFile", 3, a.readFile}, {"readFileSync", 2, a.readFileSync},
		{"readlink", 3, a.readlink}, {"readlinkSync", 2, a.readlinkSync},
		{"realpath", 3, a.realpath}, {"realpathSync", 2, a.realpathSync},
		{"rename", 3, a.rename}, {"renameSync", 2, a.renameSync},
		{"rm", 3, a.rm}, {"rmSync", 2, a.rmSync},
		{"rmdir", 3, a.rmdir}, {"rmdirSync", 2, a.rmdirSync},
		{"stat", 1, a.stat}, {"statSync", 1, a.statSync},
		{"symlink", 4, a.symlink}, {"symlinkSync", 3, a.symlinkSync},
		{"truncate", 3, a.truncate}, {"truncateSync", 2, a.truncateSync},
		{"unwatchFile", 0, a.notImplemented("fs.unwatchFile()", "warp has no file watcher")},
		{"unlink", 2, a.unlink}, {"unlinkSync", 1, a.unlinkSync},
		{"utimes", 4, a.utimes}, {"utimesSync", 3, a.utimesSync},
		{"watch", 0, a.notImplemented("fs.watch()", "warp has no file watcher")},
		{"watchFile", 0, a.notImplemented("fs.watchFile()", "warp has no file watcher")},
		{"writeFile", 4, a.writeFile}, {"writeFileSync", 3, a.writeFileSync},
		{"write", 6, a.write}, {"writeSync", 5, a.writeSync},
		{"writev", 4, a.writev}, {"writevSync", 3, a.writevSync},
	}
}

// promisesList is fs.promises: each callback-API function promisified, by node's call().
func (a *api) promisesList() []export {
	p := func(fn js.Func) js.Func {
		return func(c js.FunctionCall) (js.Value, error) {
			return a.promisify(fn, append([]js.Value(nil), c.Arguments...))
		}
	}
	viaHandle := func(method string, fn js.Func) js.Func {
		return func(c js.FunctionCall) (js.Value, error) {
			fh, err := a.isFileHandle(c.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			if !fh {
				return a.promisify(fn, append([]js.Value(nil), c.Arguments...))
			}
			m, err := c.Argument(0).Get(method)
			if err != nil {
				return js.Value{}, err
			}
			return m.Call(c.Argument(0), c.Arguments[1:]...)
		}
	}
	return []export{
		{"access", 0, p(a.access)},
		{"appendFile", 3, viaHandle("appendFile", a.appendFile)},
		{"chmod", 0, p(a.chmod)},
		{"chown", 0, p(a.chown)},
		{"copyFile", 0, p(a.copyFile)},
		{"cp", 0, a.notImplemented("fs.promises.cp()", "recursive copy is not ported")},
		{"lchown", 0, p(a.lchown)},
		{"link", 0, p(a.link)},
		{"lstat", 0, p(a.lstat)},
		{"mkdir", 0, p(a.mkdir)},
		{"mkdtemp", 0, p(a.mkdtemp)},
		{"open", 3, a.promisesOpen},
		{"opendir", 0, a.notImplemented("fs.promises.opendir()", "Dir is not ported")},
		{"readdir", 0, p(a.readdir)},
		{"readFile", 2, viaHandle("readFile", a.readFile)},
		{"readlink", 0, p(a.readlink)},
		{"realpath", 0, p(a.realpath)},
		{"rename", 0, p(a.rename)},
		{"rm", 0, p(a.rm)},
		{"rmdir", 0, p(a.rmdir)},
		{"stat", 0, p(a.stat)},
		{"symlink", 0, p(a.symlink)},
		{"truncate", 0, p(a.truncate)},
		{"unlink", 0, p(a.unlink)},
		{"utimes", 0, p(a.utimes)},
		{"watch", 0, a.notImplemented("fs.promises.watch()", "warp has no file watcher")},
		{"writeFile", 3, viaHandle("writeFile", a.writeFile)},
	}
}

func (a *api) promisesOpen(c js.FunctionCall) (js.Value, error) {
	return a.async(func() (js.Value, error) {
		flags, mode := c.Argument(1), c.Argument(2)
		if flags.IsNullish() {
			flags = a.val("r")
		}
		if mode.IsNullish() {
			mode = a.val(0o666)
		}
		p, err := a.promisify(a.open, []js.Value{c.Argument(0), flags, mode})
		if err != nil {
			return js.Value{}, err
		}
		return a.thenGo(p, a.newFileHandle)
	})
}

func (a *api) setFuncs(o js.Value, list []export) error {
	for _, e := range list {
		f, err := a.r.NewScopedMethod(e.name, e.length, e.fn)
		if err != nil {
			return err
		}
		if err := o.Set(e.name, f); err != nil {
			return err
		}
	}
	return nil
}

func (a *api) lazyStreams() error {
	if a.streamsLoaded {
		return nil
	}
	streams, err := builtin.Require(a.r, "internal/fs/streams")
	if err != nil {
		return err
	}
	rs, err := streams.Get("ReadStream")
	if err != nil {
		return err
	}
	ws, err := streams.Get("WriteStream")
	if err != nil {
		return err
	}
	a.readStream, a.writeStream = rs.Keep(), ws.Keep()
	a.fileReadStream, a.fileWriteStream = a.readStream, a.writeStream
	a.streamsLoaded = true
	return nil
}

func (a *api) createReadStream(c js.FunctionCall) (js.Value, error) {
	if err := a.lazyStreams(); err != nil {
		return js.Value{}, err
	}
	return a.r.New(a.readStream, c.Argument(0), c.Argument(1))
}

func (a *api) createWriteStream(c js.FunctionCall) (js.Value, error) {
	if err := a.lazyStreams(); err != nil {
		return js.Value{}, err
	}
	return a.r.New(a.writeStream, c.Argument(0), c.Argument(1))
}

// streamAccessor defines the lazy ReadStream / WriteStream export name over *slot.
func (a *api) streamAccessor(name string, slot *js.Value, enumerable bool) error {
	get, err := a.r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) {
		if err := a.lazyStreams(); err != nil {
			return js.Value{}, err
		}
		return *slot, nil
	})
	if err != nil {
		return err
	}
	set, err := a.r.NewScopedMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
		if err := a.lazyStreams(); err != nil {
			return js.Value{}, err
		}
		*slot = c.Argument(0).Keep()
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	return a.exports.DefineAccessorProperty(name, get, set, enumerable, true)
}

// forInKeys is the keys for-in visits: enumerable string keys, own then inherited, each once.
func forInKeys(o js.Value) ([]js.Value, error) {
	seen := map[string]bool{}
	var keys []js.Value
	for o.IsObject() {
		all, err := o.OwnPropertyNames(js.SkipSymbols, false)
		if err != nil {
			return nil, err
		}
		enum, err := o.OwnPropertyNames(js.SkipSymbols|js.OnlyEnumerable, false)
		if err != nil {
			return nil, err
		}
		enumerable := make(map[string]bool, len(enum))
		for _, k := range enum {
			enumerable[k.String()] = true
		}
		for _, k := range all {
			s := k.String()
			if seen[s] {
				continue
			}
			seen[s] = true
			if enumerable[s] {
				keys = append(keys, k)
			}
		}
		if o, err = o.Prototype(); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// internals is what node's lib/internal/fs/streams.js requires from internal/fs/utils and
// internal/fs/promises.
func (a *api) internals() (js.Value, error) {
	r := a.r
	utils, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	err = a.setFuncs(utils, []export{
		{"copyObject", 1, func(c js.FunctionCall) (js.Value, error) { return a.copyObject(c.Argument(0)) }},
		{"getOptions", 0, func(c js.FunctionCall) (js.Value, error) {
			def := c.Argument(1)
			if def.IsUndefined() {
				return a.getOptions(c.Argument(0), nil)
			}
			return a.getOptions(c.Argument(0), func() (js.Value, error) { return def, nil })
		}},
		{"getValidatedFd", 0, func(c js.FunctionCall) (js.Value, error) {
			fd, err := a.validatedFd(c.Argument(0), propName(c.Argument(1), "fd"))
			return a.val(fd), err
		}},
		{"getValidatedPath", 0, func(c js.FunctionCall) (js.Value, error) {
			p, err := a.validatedPath(c.Argument(0), propName(c.Argument(1), "path"))
			return a.val(p), err
		}},
		{"validatePath", 1, func(c js.FunctionCall) (js.Value, error) {
			_, err := a.validatedPath(c.Argument(0), propName(c.Argument(1), "path"))
			return js.Value{}, err
		}},
	})
	if err != nil {
		return js.Value{}, err
	}
	promises, err := a.options("exports", a.promises, "FileHandle", a.fileHandle, "kRef", a.kRef, "kUnref", a.kUnref)()
	if err != nil {
		return js.Value{}, err
	}
	return a.options("utils", utils, "promises", promises)()
}

func propName(v js.Value, def string) string {
	if v.IsUndefined() {
		return def
	}
	return v.String()
}

// build makes the fs exports onto module.exports.
func (a *api) build(module js.Value) error {
	r := a.r
	empty, err := r.NewObjectWithPrototype(a.null())
	if err != nil {
		return err
	}
	if err := empty.SetIntegrityLevel(true); err != nil {
		return err
	}
	a.emptyObject = empty.Keep()
	if err := a.installStats(); err != nil {
		return err
	}
	if err := a.installDirent(); err != nil {
		return err
	}
	if err := a.installFileHandle(); err != nil {
		return err
	}
	consts, err := constantsObject(r)
	if err != nil {
		return err
	}

	fsync, err := r.NewScopedMethod("fsync", 2, a.fsyncFn)
	if err != nil {
		return err
	}
	fsyncSync, err := r.NewScopedMethod("fsyncSync", 1, a.fsyncSyncFn)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	a.exports = exports.Keep()
	for _, e := range a.exportList() {
		var f js.Value
		switch e.name {
		case "fdatasync", "fsync":
			f = fsync
		case "fdatasyncSync", "fsyncSync":
			f = fsyncSync
		default:
			if f, err = r.NewScopedMethod(e.name, e.length, e.fn); err != nil {
				return err
			}
		}
		if err := exports.Set(e.name, f); err != nil {
			return err
		}
	}
	for _, n := range []struct {
		host, name string
		length     int
		fn         js.Func
	}{{"realpathSync", "realpathSyncNative", 2, a.realpathSyncNative}, {"realpath", "realpathNative", 3, a.realpathNative}} {
		host, err := exports.Get(n.host)
		if err != nil {
			return err
		}
		f, err := r.NewScopedMethod(n.name, n.length, n.fn)
		if err != nil {
			return err
		}
		if err := host.Set("native", f); err != nil {
			return err
		}
	}

	promises, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := a.setFuncs(promises, a.promisesList()); err != nil {
		return err
	}
	if err := promises.Set("constants", consts); err != nil {
		return err
	}
	a.promises = promises.Keep()

	for _, kv := range []struct {
		name string
		v    js.Value
	}{{"Dirent", a.dirent}, {"Stats", a.stats}} {
		if err := exports.Set(kv.name, kv.v); err != nil {
			return err
		}
	}
	for _, name := range []string{"F_OK", "R_OK", "W_OK", "X_OK"} {
		v, err := consts.Get(name)
		if err != nil {
			return err
		}
		if err := exports.Set(name, v); err != nil {
			return err
		}
	}
	if err := exports.Set("constants", consts); err != nil {
		return err
	}
	if err := exports.Set("promises", promises); err != nil {
		return err
	}
	for _, s := range []struct {
		name       string
		slot       *js.Value
		enumerable bool
	}{
		{"ReadStream", &a.readStream, true},
		{"WriteStream", &a.writeStream, true},
		{"FileReadStream", &a.fileReadStream, false},
		{"FileWriteStream", &a.fileWriteStream, false},
	} {
		if err := a.streamAccessor(s.name, s.slot, s.enumerable); err != nil {
			return err
		}
	}
	internals, err := a.internals()
	if err != nil {
		return err
	}
	a.r.SetData(internalsKey{}, internals.Keep())
	return module.Set("exports", exports)
}

// run runs binding op name on args: in place when done is nil, returning its result or throwing
// its error; else asynchronously, done getting the result or the error on the loop.
func (b *binding) run(name string, args []js.Value, done func(res any, err error) error) (any, error) {
	call := &callArgs{FunctionCall: js.FunctionCall{Arguments: args}}
	work := ops[name].prep(b, call, done != nil)
	if call.err != nil {
		return nil, call.err
	}
	if done == nil {
		res, err := work()
		if err != nil {
			return nil, errors.Throw(jsError(b.r, err))
		}
		return res, nil
	}
	var res any
	var werr error
	finish := func(*js.Runtime) error { return done(res, werr) }
	if loop := eventloop.Get(b.r); loop != nil {
		// FSReqCallback's MakeCallback: the callback in a callback scope
		loop.RunAsyncErr(func() { res, werr = work() }, func(r *js.Runtime) error {
			return loop.CallbackScope(func() error { return finish(r) })
		})
		return nil, nil
	}
	res, werr = work()
	job, err := b.r.NewFunction("", func(js.FunctionCall) (js.Value, error) { return js.Value{}, finish(b.r) })
	if err != nil {
		return nil, err
	}
	return nil, b.r.QueueJob(job)
}
