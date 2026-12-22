package fs

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/blob"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

type export struct {
	name   string
	length int
	fn     js.Func
}

func (a *api) exportList() []export {
	return []export{
		{"appendFile", 4, a.appendFile}, {"appendFileSync", 3, a.appendFileSync},
		{"access", 3, a.access}, {"accessSync", 2, a.accessSync},
		{"chown", 4, a.chown}, {"chownSync", 3, a.chownSync},
		{"chmod", 3, a.chmod}, {"chmodSync", 2, a.chmodSync},
		{"close", 1, a.close}, {"closeSync", 1, a.closeSync},
		{"copyFile", 4, a.copyFile}, {"copyFileSync", 3, a.copyFileSync},
		{"cp", 4, a.cpAPI},
		{"cpSync", 3, a.cpSync},
		{"createReadStream", 2, a.createReadStream}, {"createWriteStream", 2, a.createWriteStream},
		{"exists", 2, a.exists}, {"existsSync", 1, a.existsSync},
		{"fchown", 4, a.fchown}, {"fchownSync", 3, a.fchownSync},
		{"fchmod", 3, a.fchmod}, {"fchmodSync", 2, a.fchmodSync},
		{"fdatasync", 2, a.fdatasync}, {"fdatasyncSync", 1, a.fdatasyncSync},
		{"fstat", 1, a.fstat}, {"fstatSync", 1, a.fstatSync},
		{"fsync", 2, a.fsync}, {"fsyncSync", 1, a.fsyncSync},
		{"ftruncate", 1, a.ftruncate}, {"ftruncateSync", 1, a.ftruncateSync},
		{"futimes", 4, a.futimes}, {"futimesSync", 3, a.futimesSync},
		{"glob", 3, a.glob}, {"globSync", 2, a.globSync},
		{"lchown", 4, a.lchown}, {"lchownSync", 3, a.lchownSync},
		{"lchmod", 3, ifSymlink(a.lchmod)}, {"lchmodSync", 2, ifSymlink(a.lchmodSync)},
		{"link", 3, a.link}, {"linkSync", 2, a.linkSync},
		{"lstat", 1, a.lstat}, {"lstatSync", 1, a.lstatSync},
		{"lutimes", 4, a.lutimes}, {"lutimesSync", 3, a.lutimesSync},
		{"mkdir", 3, a.mkdir}, {"mkdirSync", 2, a.mkdirSync},
		{"mkdtemp", 3, a.mkdtemp}, {"mkdtempSync", 2, a.mkdtempSync},
		{"open", 4, a.open}, {"openSync", 3, a.openSync}, {"openAsBlob", 1, a.openAsBlob},
		{"readdir", 3, a.readdir}, {"readdirSync", 2, a.readdirSync},
		{"read", 6, a.read}, {"readSync", 5, a.readSync},
		{"readv", 4, a.readv}, {"readvSync", 3, a.readvSync},
		{"readFile", 3, a.readFile}, {"readFileSync", 2, a.readFileSync},
		{"readlink", 3, a.readlink}, {"readlinkSync", 2, a.readlinkSync},
		{"realpath", 3, a.realpath}, {"realpathSync", 2, a.realpathSync},
		{"rename", 3, a.rename}, {"renameSync", 2, a.renameSync},
		{"rm", 3, a.rm}, {"rmSync", 2, a.rmSync},
		{"rmdir", 3, a.rmdir}, {"rmdirSync", 2, a.rmdirSync},
		{"stat", 1, a.stat}, {"statfs", 1, a.statfs}, {"statSync", 1, a.statSync}, {"statfsSync", 1, a.statfsSync},
		{"symlink", 4, a.symlink}, {"symlinkSync", 3, a.symlinkSync},
		{"truncate", 3, a.truncate}, {"truncateSync", 2, a.truncateSync},
		{"unwatchFile", 2, a.unwatchFile},
		{"unlink", 2, a.unlink}, {"unlinkSync", 1, a.unlinkSync},
		{"utimes", 4, a.utimes}, {"utimesSync", 3, a.utimesSync},
		{"watch", 3, a.fsWatch},
		{"watchFile", 3, a.watchFile},
		{"writeFile", 4, a.writeFile}, {"writeFileSync", 3, a.writeFileSync},
		{"write", 6, a.write}, {"writeSync", 5, a.writeSync},
		{"writev", 4, a.writev}, {"writevSync", 3, a.writevSync},
	}
}

// funcMaker makes an export's function: a `function` declaration's shape (goutil.ScopedFunction)
// or a method's, as an async function has no prototype (js.Runtime.NewScopedMethod).
type funcMaker func(name string, length int, fn js.Func) (js.Value, error)

func (a *api) function(name string, length int, fn js.Func) (js.Value, error) {
	return goutil.ScopedFunction(a.r, name, length, fn)
}

// setFuncs sets each export as a function of o made by mk; one without a function is there as
// undefined. One in frames runs in node's frame of the function, from the site it maps it to.
func (a *api) setFuncs(o js.Value, list []export, mk funcMaker, frames map[string]fsite) error {
	for _, e := range list {
		var f js.Value
		if e.fn != nil {
			var err error
			if s, ok := frames[e.name]; ok {
				f, err = a.framedFn(mk, e.name, e.length, s, e.fn)
			} else {
				f, err = mk(e.name, e.length, e.fn)
			}
			if err != nil {
				return err
			}
		}
		if err := o.Set(e.name, f); err != nil {
			return err
		}
	}
	return nil
}

// ifSymlink is fn where the system has O_SYMLINK, else nil: node defines lchmod only there.
func ifSymlink(fn js.Func) js.Func {
	if _, ok := oSymlink(); ok {
		return fn
	}
	return nil
}

// fsStreams is internal/fs/streams' ReadStream and WriteStream, loaded at first use.
func (a *api) fsStreams() (rs, ws js.Value, err error) {
	if !a.streamsLoaded {
		st := &streams{a: a, r: a.r}
		if err := st.load(); err != nil {
			return js.Value{}, js.Value{}, err
		}
		a.streamRead, a.streamWrite = st.readStream, st.writeStream
		a.streamsLoaded = true
	}
	return a.streamRead, a.streamWrite, nil
}

// lazyStreams is fs.js's lazyLoadStreams: fs's stream classes are internal/fs/streams' unless
// the program set fs.ReadStream first.
func (a *api) lazyStreams() error {
	if a.readStream.ToBoolean() {
		return nil
	}
	rs, ws, err := a.fsStreams()
	if err != nil {
		return err
	}
	a.readStream, a.writeStream = rs, ws
	a.fileReadStream, a.fileWriteStream = rs, ws
	return nil
}

// openAsBlob is fs.openAsBlob(path[, options]): a promise of a Blob over the file as it is now;
// a file it cannot stat throws.
func (a *api) openAsBlob(c js.FunctionCall) (js.Value, error) {
	options := c.Argument(1)
	if options.IsUndefined() {
		options = a.emptyObject
	}
	if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
		return js.Value{}, err
	}
	typ, err := options.Get("type")
	if err != nil {
		return js.Value{}, err
	}
	if !typ.ToBoolean() {
		typ = a.val("")
	}
	if err := errors.ValidateString(a.r, typ, "options.type"); err != nil {
		return js.Value{}, err
	}
	p, err := a.validatedPath(c.Argument(0), "path")
	if err != nil {
		return js.Value{}, err
	}
	b, err := blob.FromFile(a.r, p, typ.String())
	if err != nil {
		if _, ok := caught(err); ok {
			return js.Value{}, err
		}
		return js.Value{}, errors.Coded(a.r, "TypeError", "ERR_INVALID_ARG_VALUE", "Unable to open file as blob")
	}
	pr, err := a.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return pr, a.r.ResolvePromise(pr, b)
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

// streamAccessor defines fs's accessor name over *slot: its getter loads the streams first, its
// setter only sets the variable.
func (a *api) streamAccessor(name string, slot *js.Value) error {
	get, err := a.r.NewScopedMethod("get "+name, 0, func(js.FunctionCall) (js.Value, error) {
		if err := a.lazyStreams(); err != nil {
			return js.Value{}, err
		}
		return *slot, nil
	})
	if err != nil {
		return err
	}
	set, err := a.r.NewScopedMethod("set "+name, 1, func(c js.FunctionCall) (js.Value, error) {
		*slot = c.Argument(0).Keep()
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	return a.exports.DefineAccessorProperty(name, get, set, true, true)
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

// cacheKey is internal/fs/utils' realpathCacheKey: realpathSync's options key for a cache of real
// paths (realpathCache).
func (a *api) cacheKey() (js.Value, error) {
	if a.realpathCacheKey.IsSymbol() {
		return a.realpathCacheKey, nil
	}
	key, err := a.r.NewSymbol("realpathCacheKey")
	if err != nil {
		return js.Value{}, err
	}
	a.realpathCacheKey = key.Keep()
	return a.realpathCacheKey, nil
}

// internals is what node's lib files require from internal/fs/utils and
// internal/fs/promises.
func (a *api) internals() (js.Value, error) {
	r := a.r
	utils, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	err = a.setFuncs(utils, []export{
		{"getValidatedPath", 0, func(c js.FunctionCall) (js.Value, error) {
			p, err := a.validatedPath(c.Argument(0), propName(c.Argument(1), "path"))
			return a.val(p), err
		}},
	}, r.NewScopedMethod, nil)
	if err != nil {
		return js.Value{}, err
	}
	key, err := a.cacheKey()
	if err != nil {
		return js.Value{}, err
	}
	if err := utils.Set("realpathCacheKey", key); err != nil {
		return js.Value{}, err
	}
	promises, err := a.options("exports", a.promises, "FileHandle", a.fileHandle,
		"kRef", a.fh.keys.kRef, "kUnref", a.fh.keys.kUnref)()
	if err != nil {
		return js.Value{}, err
	}
	return a.options("utils", utils, "promises", promises)()
}

// promisifyMarks is what node's fs leaves for util.promisify: exists' own promise form, the names
// read, readv, write and writev call back with, and promises.opendir as promisify(opendir) makes
// it, its own custom form with opendir's prototype.
func (a *api) promisifyMarks(exports, pOpendir js.Value) error {
	r := a.r
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	args, err := util.Get("customPromisifyArgs")
	if err != nil {
		return err
	}
	promisify, err := util.Get("promisify")
	if err != nil {
		return err
	}
	custom, err := promisify.Get("custom")
	if err != nil {
		return err
	}
	for _, m := range []struct {
		fn    string
		names [2]string
	}{
		{"read", [2]string{"bytesRead", "buffer"}}, {"readv", [2]string{"bytesRead", "buffers"}},
		{"write", [2]string{"bytesWritten", "buffer"}}, {"writev", [2]string{"bytesWritten", "buffer"}},
	} {
		fn, err := exports.Get(m.fn)
		if err != nil {
			return err
		}
		names, err := r.NewArray(a.val(m.names[0]), a.val(m.names[1]))
		if err != nil {
			return err
		}
		if err := fn.DefineDataProperty(args, names, false, false, false); err != nil {
			return err
		}
	}
	exists, err := exports.Get("exists")
	if err != nil {
		return err
	}
	if a.resolveT, err = r.NewFunctionTemplate("", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.ResolvePromise(c.Data, c.Argument(0))
	}); err != nil {
		return err
	}
	existsP, err := goutil.ScopedFunction(r, "exists", 1, a.existsPromise)
	if err != nil {
		return err
	}
	if err := exists.DefineDataProperty(custom, existsP, false, false, false); err != nil {
		return err
	}
	opendir, err := exports.Get("opendir")
	if err != nil {
		return err
	}
	proto, err := opendir.Get("prototype")
	if err != nil {
		return err
	}
	if err := pOpendir.DefineDataProperty("prototype", proto, true, false, false); err != nil {
		return err
	}
	return pOpendir.DefineDataProperty(custom, pOpendir, false, false, true)
}

// existsPromise is new Promise((resolve) => fs.exists(path, resolve)).
func (a *api) existsPromise(c js.FunctionCall) (js.Value, error) {
	r := a.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	resolve, err := a.resolveT.New(p)
	if err != nil {
		return js.Value{}, err
	}
	err = func() error {
		f, err := a.member(a.exports, "exists")
		if err != nil {
			return err
		}
		_, err = a.call(a.exports, f, "fs.exists", c.Argument(0), resolve)
		return err
	}()
	if err != nil {
		v, ok := caught(err)
		if !ok {
			return js.Value{}, err
		}
		return p, r.RejectPromise(p, v)
	}
	return p, nil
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
	if err := a.installStatFs(); err != nil {
		return err
	}
	if err := a.installDirent(); err != nil {
		return err
	}
	if err := a.installFileHandle(); err != nil {
		return err
	}
	if err := a.installDir(); err != nil {
		return err
	}
	binding, err := builtin.Binding(r, "constants")
	if err != nil {
		return err
	}
	consts, err := binding.Get("fs")
	if err != nil {
		return err
	}

	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	a.exports = exports.Keep()
	if err := a.setFuncs(exports, a.exportList(), a.function, exportFrames); err != nil {
		return err
	}
	// realpathSync.native and realpath.native are arrow functions, assigned with no name
	for _, n := range []struct {
		host   string
		length int
		fn     js.Func
		site   fsite
	}{{"realpathSync", 2, a.realpathSyncNative, sRealpathNativeOptions}, {"realpath", 3, a.realpathNative, sRealpathNativeCallback}} {
		host, err := exports.Get(n.host)
		if err != nil {
			return err
		}
		f, err := a.framedFn(r.NewScopedMethod, "", n.length, n.site, n.fn)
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
	if err := a.setFuncs(promises, a.promisesList(), r.NewScopedMethod, promisesFrames); err != nil {
		return err
	}
	if err := a.installPromisesWatch(promises); err != nil {
		return err
	}
	if err := a.installPromisesGlob(promises); err != nil {
		return err
	}
	// promisify(opendir) is a `function`, not an async function: promisify's fn
	pOpendir, err := a.framedFn(a.function, "opendir", 3, sPromisifyFn, a.pOpendir)
	if err != nil {
		return err
	}
	if err := promises.Set("opendir", pOpendir); err != nil {
		return err
	}
	if err := promises.Set("constants", consts); err != nil {
		return err
	}
	a.promises = promises.Keep()
	if err := a.exportTail(consts); err != nil {
		return err
	}
	if err := a.promisifyMarks(exports, pOpendir); err != nil {
		return err
	}
	internals, err := a.internals()
	if err != nil {
		return err
	}
	a.r.SetData(internalsKey{}, internals.Keep())
	a.r.SetData(apiKey{}, a)
	return module.Set("exports", exports)
}

// exportTail is the end of fs.js's module.exports: Dirent, Stats (DEP0180's deprecate wrapper), the
// stream accessors and _toUnixTimestamp in the object literal; Dir, opendir and opendirSync, which
// defineLazyProperties adds and node's startup leaves resolved, plain properties; then F_OK to
// X_OK, constants and the promises getter, as ObjectDefineProperties adds them.
func (a *api) exportTail(consts js.Value) error {
	r, exports := a.r, a.exports
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	deprecate, err := util.Get("deprecate")
	if err != nil {
		return err
	}
	stats, err := deprecate.Call(js.Value{}, a.stats, a.val("fs.Stats constructor is deprecated."), a.val("DEP0180"))
	if err != nil {
		return err
	}
	if err := exports.Set("Dirent", a.dirent); err != nil {
		return err
	}
	if err := exports.Set("Stats", stats); err != nil {
		return err
	}
	for _, s := range []struct {
		name string
		slot *js.Value
	}{
		{"ReadStream", &a.readStream}, {"WriteStream", &a.writeStream},
		{"FileReadStream", &a.fileReadStream}, {"FileWriteStream", &a.fileWriteStream},
	} {
		if err := a.streamAccessor(s.name, s.slot); err != nil {
			return err
		}
	}
	toUnix, err := a.function("toUnixTimestamp", 1, func(c js.FunctionCall) (js.Value, error) {
		name := "time"
		if n := c.Argument(1); !n.IsUndefined() {
			s, err := n.ToString()
			if err != nil {
				return js.Value{}, err
			}
			name = s
		}
		t, err := a.toUnixTimestamp(c.Argument(0), name)
		return a.val(t), err
	})
	if err != nil {
		return err
	}
	if err := exports.Set("_toUnixTimestamp", toUnix); err != nil {
		return err
	}
	if err := exports.Set("Dir", a.dir.ctor); err != nil {
		return err
	}
	opendirFrames := map[string]fsite{"opendir": sOpendirCallback, "opendirSync": sOpendirSyncPath}
	if err := a.setFuncs(exports, []export{{"opendir", 3, a.opendir}, {"opendirSync", 2, a.opendirSync}}, a.function, opendirFrames); err != nil {
		return err
	}
	for _, name := range []string{"F_OK", "R_OK", "W_OK", "X_OK"} {
		v, err := consts.Get(name)
		if err != nil {
			return err
		}
		if err := exports.DefineDataProperty(name, v, false, true, false); err != nil {
			return err
		}
	}
	if err := exports.DefineDataProperty("constants", consts, false, true, false); err != nil {
		return err
	}
	get, err := r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) { return a.promises, nil })
	if err != nil {
		return err
	}
	return exports.DefineAccessorProperty("promises", get, js.Value{}, true, true)
}

// run runs binding op name on args: in place when done is nil, returning its result or throwing
// its error; else asynchronously, done getting the result or the error on the loop.
func (b *binding) run(name string, args []js.Value, done func(res any, err error) error) (any, error) {
	if done == nil {
		var trace func(error)
		if loop := b.syncTracing(); loop != nil {
			trace = func(error) { loop.PrintSyncTrace() }
		}
		res, fail, err := b.runRaw(name, args, trace)
		if err == nil && fail != nil {
			err = errors.Throw(jsError(b.r, fail))
		}
		return res, err
	}
	call := &callArgs{FunctionCall: js.FunctionCall{Arguments: args}}
	work := ops[name].prep(b, call, true)
	if call.err != nil {
		return nil, call.err
	}
	return nil, b.later(work, done)
}

// runRaw runs binding op name on args in place: its result, or the Go error it failed with (fail),
// for the caller to throw where node's call that failed is; err is what the arguments threw. trace,
// when --trace-sync-io traces, is called before each of node's calls the op makes, with a
// syncCall error naming it.
func (b *binding) runRaw(name string, args []js.Value, trace func(call error)) (res any, fail, err error) {
	call := &callArgs{FunctionCall: js.FunctionCall{Arguments: args}}
	work := ops[name].prep(b, call, false)
	if call.err != nil {
		return nil, nil, call.err
	}
	if trace != nil {
		switch opCalls[name] {
		case callsEach:
			call.trace = trace
		case callsOnce:
			trace(syncCall(name))
		}
	}
	res, fail = work()
	return res, fail, nil
}

// printSyncTrace is node's PrintSyncTrace, for a synchronous call of the binding outside its ops.
func (b *binding) printSyncTrace() {
	if loop := b.syncTracing(); loop != nil {
		loop.PrintSyncTrace()
	}
}

// syncTracing is the loop while --trace-sync-io traces node's synchronous calls, else nil.
func (b *binding) syncTracing() *eventloop.EventLoop {
	if loop := eventloop.Get(b.r); loop != nil && loop.TracesSync() {
		return loop
	}
	return nil
}

// later runs work off the loop and done with its outcome on the loop, in a callback scope as
// FSReqCallback's MakeCallback calls; without a loop, work runs in place and done from a job.
func (b *binding) later(work func() (any, error), done func(res any, err error) error) error {
	var res any
	var werr error
	if loop := eventloop.Get(b.r); loop != nil {
		loop.RunAsyncErr(func() { res, werr = work() }, func(*js.Runtime) error {
			return loop.CallbackScope(func() error { return done(res, werr) })
		})
		return nil
	}
	res, werr = work()
	job, err := b.r.NewFunction("", func(js.FunctionCall) (js.Value, error) { return js.Value{}, done(res, werr) })
	if err != nil {
		return err
	}
	return b.r.QueueJob(job)
}
