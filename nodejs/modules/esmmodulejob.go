package modules

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

const moduleJobScript = "node:internal/modules/esm/module_job"

func init() { register("internal/modules/esm/module_job", (*mod).moduleJobExports) }

// The #loader of ModuleJob and of ModuleJobSync, two private names.
var (
	jobLoader     = js.NewPrivate("ModuleJob#loader")
	jobSyncLoader = js.NewPrivate("ModuleJobSync#loader")
)

// The internal fields of the data of _link's per-request callback.
const (
	lsJobs = iota // dependencyJobs
	lsIdx         // the request's index
	lsSpecifier
	lsThis // the job, whose url the debug message names
	lsFields
)

// The internal fields of the data of _instantiate's addJobsToDependencyGraph.
const (
	agSet  = iota // jobsInGraph
	agList        // jobsInGraph's jobs in insertion order
	agThis        // the job instantiating
	agSelf        // the function itself
	agFields
)

// moduleJob is node's esm/module_job: ModuleJob, which links, instantiates and runs one module of the
// async loader's graph, and ModuleJobSync, require(esm)'s.
type moduleJob struct {
	m     *mod
	f     *frames
	debug *builtin.Debug

	base, job, jobSync                                                       js.Value
	linkFn, instantiateFn, instantiateImplFn, runSyncFn, runFn               js.Value
	syncModulePromiseFn, syncRunFn, syncRunSyncFn                            js.Value
	moduleWrap, kEvaluationPhase, kInstantiated, entryPoint                  js.Value
	decorateErrorStack, getSourceMapsSupport, assert, assertFail             js.Value
	setHasStarted, urlToFilename, errRequireAsync                            js.Value
	resolvedPromise, noop, promiseResolve, promiseThen, allArrayLike         js.Value
	allVoid, safeSet, setHas, setAdd                                         js.Value
	regExpExec, regExpReplace, strIncludes, strSplit, strStartsWith, arrJoin js.Value
	lineSuffix, exportNamed, braces, as, jsExt                               js.Value // /:\d+$/, …, /\.js(\?[^#]*)?(#.*)?$/

	linkStep, addJobs *js.FunctionTemplate
	hasPausedEntry    bool
}

func (m *mod) moduleJobExports() (js.Value, error) {
	r := m.r
	j := &moduleJob{m: m, f: newFrames(r, moduleJobScript), debug: builtin.Debuglog(r, "esm")}
	if err := j.setup(); err != nil {
		return js.Value{}, err
	}
	return m.object(js.Value{}, "ModuleJob", j.job, "ModuleJobSync", j.jobSync, "ModuleJobBase", j.base)
}

func (j *moduleJob) setup() error {
	r, m := j.m.r, j.m
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	mods := map[string]js.Value{}
	for _, id := range []string{"internal/util", "internal/source_map/source_map_cache", "internal/assert",
		"internal/modules/helpers", "internal/errors"} {
		if mods[id], err = builtin.Require(r, id); err != nil {
			return err
		}
	}
	binding, err := builtin.Binding(r, "module_wrap")
	if err != nil {
		return err
	}
	codes, err := mods["internal/errors"].Get("codes")
	if err != nil {
		return err
	}
	j.assert = mods["internal/assert"]
	for _, p := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&j.moduleWrap, binding, "ModuleWrap"},
		{&j.kEvaluationPhase, binding, "kEvaluationPhase"},
		{&j.kInstantiated, binding, "kInstantiated"},
		{&j.decorateErrorStack, mods["internal/util"], "decorateErrorStack"},
		{&j.getSourceMapsSupport, mods["internal/source_map/source_map_cache"], "getSourceMapsSupport"},
		{&j.assertFail, j.assert, "fail"},
		{&j.setHasStarted, mods["internal/modules/helpers"], "setHasStartedUserESMExecution"},
		{&j.urlToFilename, mods["internal/modules/helpers"], "urlToFilename"},
		{&j.errRequireAsync, codes, "ERR_REQUIRE_ASYNC_MODULE"},
		{&j.noop, prim, "FunctionPrototype"},
		{&j.promiseResolve, prim, "PromiseResolve"},
		{&j.promiseThen, prim, "PromisePrototypeThen"},
		{&j.allArrayLike, prim, "SafePromiseAllReturnArrayLike"},
		{&j.allVoid, prim, "SafePromiseAllReturnVoid"},
		{&j.safeSet, prim, "SafeSet"},
		{&j.regExpExec, prim, "RegExpPrototypeExec"},
		{&j.regExpReplace, prim, "RegExpPrototypeSymbolReplace"},
		{&j.strIncludes, prim, "StringPrototypeIncludes"},
		{&j.strSplit, prim, "StringPrototypeSplit"},
		{&j.strStartsWith, prim, "StringPrototypeStartsWith"},
		{&j.arrJoin, prim, "ArrayPrototypeJoin"},
	} {
		if *p.dst, err = p.from.Get(p.name); err != nil {
			return err
		}
	}
	setProto, err := j.safeSet.Get("prototype")
	if err != nil {
		return err
	}
	if j.setHas, err = setProto.Get("has"); err != nil {
		return err
	}
	if j.setAdd, err = setProto.Get("add"); err != nil {
		return err
	}
	if j.entryPoint, err = builtin.PrivateSymbol(r, "entry_point_module_private_symbol"); err != nil {
		return err
	}
	if j.resolvedPromise, err = r.Call(j.promiseResolve, js.Value{}); err != nil {
		return err
	}
	regExp, err := prim.Get("RegExp")
	if err != nil {
		return err
	}
	for _, p := range []struct {
		dst           *js.Value
		source, flags string
	}{
		{&j.lineSuffix, `:\d+$`, ""},
		{&j.exportNamed, `module '(.*)' does not provide an export named '(.+)'`, ""},
		{&j.braces, `{.*}`, ""},
		{&j.as, `\s+as\s+`, "g"},
		{&j.jsExt, `\.js(\?[^#]*)?(#.*)?$`, ""},
	} {
		if *p.dst, err = r.Construct(regExp, js.Value{}, m.str(p.source), m.str(p.flags)); err != nil {
			return err
		}
	}
	if j.linkStep, err = r.NewFunctionTemplate("", 1, j.linkStepCall); err != nil {
		return err
	}
	if j.addJobs, err = r.NewFunctionTemplate("addJobsToDependencyGraph", 1, j.addJobsToGraph); err != nil {
		return err
	}
	return j.classes()
}

func (j *moduleJob) classes() error {
	r := j.m.r
	var err error
	if j.base, err = goutil.Class(r, "ModuleJobBase", 4, r.NewScopedFunction, j.newBase); err != nil {
		return err
	}
	baseProto, err := j.base.Get("prototype")
	if err != nil {
		return err
	}
	if err := baseProto.SetPrototype(j.m.null); err != nil {
		return err
	}
	if j.job, err = goutil.Subclass(r, "ModuleJob", 2, j.base, r.NewScopedFunction, j.newJob); err != nil {
		return err
	}
	if j.jobSync, err = goutil.Subclass(r, "ModuleJobSync", 6, j.base, r.NewScopedFunction, j.newJobSync); err != nil {
		return err
	}
	type method struct {
		dst    *js.Value
		name   string
		length int
		async  bool
		fn     js.Func
	}
	for _, c := range []struct {
		class   js.Value
		methods []method
	}{
		{j.job, []method{
			{&j.linkFn, "_link", 0, true, j.link},
			{&j.instantiateFn, "instantiate", 0, false, j.instantiate},
			{&j.instantiateImplFn, "_instantiate", 0, true, j.instantiateImpl},
			{&j.runSyncFn, "runSync", 1, false, j.runSync},
			{&j.runFn, "run", 0, true, j.run},
		}},
		{j.jobSync, []method{
			{&j.syncRunFn, "run", 0, true, j.syncRun},
			{&j.syncRunSyncFn, "runSync", 1, false, j.syncRunSync},
		}},
	} {
		proto, err := c.class.Get("prototype")
		if err != nil {
			return err
		}
		if c.class.StrictEquals(j.jobSync) {
			if j.syncModulePromiseFn, err = r.NewScopedMethod("get modulePromise", 0, j.syncModulePromise); err != nil {
				return err
			}
			if err := proto.DefineAccessorProperty("modulePromise", j.syncModulePromiseFn, js.Value{}, false, true); err != nil {
				return err
			}
		}
		for _, f := range c.methods {
			if f.async {
				*f.dst, err = goutil.AsyncFunction(r, f.name, f.length, f.fn)
			} else {
				*f.dst, err = r.NewScopedMethod(f.name, f.length, f.fn)
			}
			if err != nil {
				return err
			}
			if err := proto.DefineDataProperty(f.name, *f.dst, true, false, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// newBase is ModuleJobBase's constructor(url, importAttributes, isMain, inspectBrk).
func (j *moduleJob) newBase(c js.FunctionCall) (js.Value, error) {
	for _, f := range []struct {
		name string
		arg  int
	}{{"importAttributes", 1}, {"isMain", 2}, {"inspectBrk", 3}, {"url", 0}} {
		if err := c.This.Set(f.name, c.Argument(f.arg)); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

// initLoader is a class's `#loader = null` field, set once super() returns, and the constructor's
// this.#loader = loader.
func (j *moduleJob) initLoader(this js.Value, p js.Private, loader js.Value) error {
	if this.HasPrivate(p) {
		return j.m.r.ThrowTypeError("Cannot initialize #loader twice on the same object")
	}
	return this.SetPrivate(p, loader)
}

// loaderOf is this.#loader.
func (j *moduleJob) loaderOf(this js.Value, p js.Private) (js.Value, error) {
	if !this.HasPrivate(p) {
		return js.Value{}, j.m.r.ThrowTypeError("Cannot read private member #loader from an object whose class did not declare it")
	}
	return this.GetPrivate(p)
}

// assertWrap is assert(o.module instanceof ModuleWrap), at line:col of the function name (a
// constructor's when ctor).
func (j *moduleJob) assertWrap(o js.Value, name string, line, col int, ctor bool) error {
	r := j.m.r
	module, err := o.Get("module")
	if err != nil {
		return err
	}
	ok, err := r.InstanceOf(module, j.moduleWrap)
	if err != nil {
		return err
	}
	if ctor {
		j.f.constructAt(name, line, col)
	} else {
		j.f.at(name, line, col)
	}
	_, err = r.Call(j.assert, js.Value{}, r.Bool(ok))
	return err
}

// callOn is o[name](args...), called at line:col of the function fn (a constructor's when ctor); src is
// o as the source has it, which V8's TypeError names when o[name] is no function.
func (j *moduleJob) callOn(o js.Value, src, name, fn string, line, col int, ctor bool, args ...js.Value) (js.Value, error) {
	f, err := goutil.Get(j.m.r, o, j.m.str(name))
	if err != nil {
		return js.Value{}, err
	}
	if ctor {
		j.f.constructAt(fn, line, col)
	} else {
		j.f.at(fn, line, col)
	}
	return j.call(f, src+"."+name, o, args...)
}

// call is f(...args) on this, or V8's TypeError naming f by src when it is no function.
func (j *moduleJob) call(f js.Value, src string, this js.Value, args ...js.Value) (js.Value, error) {
	if !f.IsFunction() {
		return js.Value{}, j.m.r.ThrowTypeError("%s is not a function", src)
	}
	return j.m.r.Call(f, this, args...)
}

// moduleCall is this.module[name](args...), called at line:col of the function fn.
func (j *moduleJob) moduleCall(this js.Value, name, fn string, line, col int, ctor bool, args ...js.Value) (js.Value, error) {
	module, err := this.Get("module")
	if err != nil {
		return js.Value{}, err
	}
	return j.callOn(module, "this.module", name, fn, line, col, ctor, args...)
}

// result is { __proto__: null, module: this.module }, with namespace when it is not the zero Value.
func (j *moduleJob) result(this, namespace js.Value) (js.Value, error) {
	module, err := this.Get("module")
	if err != nil {
		return js.Value{}, err
	}
	if namespace == (js.Value{}) {
		return j.m.object(j.m.null, "module", module)
	}
	return j.m.object(j.m.null, "module", module, "namespace", namespace)
}

// array is Array(n), n a length read off an array-like.
func (j *moduleJob) array(n js.Value) (js.Value, error) {
	if n.IsNumber() {
		f, err := n.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		return j.m.r.NewArrayLength(f)
	}
	return j.m.r.NewArray(n)
}

// less is i < o.length.
func less(i int, o js.Value) (bool, error) {
	n, err := o.Get("length")
	if err != nil {
		return false, err
	}
	f, err := n.ToNumber()
	return float64(i) < f, err
}

// plus is the JS a + s for a string s.
func (j *moduleJob) plus(a js.Value, s string) (js.Value, error) {
	p, err := j.m.r.ToPrimitive(a)
	if err != nil {
		return js.Value{}, err
	}
	str, err := p.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return j.m.str(str + s), nil
}

// append is e[key] += s, its store at line:col of the function fn.
func (j *moduleJob) append(e js.Value, key, s, fn string, line, col int) error {
	cur, err := e.Get(key)
	if err != nil {
		return err
	}
	v, err := j.plus(cur, s)
	if err != nil {
		return err
	}
	j.f.at(fn, line, col)
	return goutil.Set(j.m.r, e, j.m.str(key), v)
}

// newJob is ModuleJob's constructor(loader, url, importAttributes = { __proto__: null },
// moduleOrModulePromise, isMain, inspectBrk, isForRequireInImportedCJS = false).
func (j *moduleJob) newJob(c js.FunctionCall) (out js.Value, err error) {
	const name = "ModuleJob"
	r := j.m.r
	loader, url, attrs, module := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	if attrs.IsUndefined() {
		if attrs, err = r.NewObjectWithPrototype(j.m.null); err != nil {
			return js.Value{}, err
		}
	}
	forRequire := c.Argument(6).ToBoolean()
	err = j.f.construct(name, 88, 5, js.Value{}, func() error {
		var err error
		if out, err = r.Construct(j.base, c.NewTarget, url, attrs, c.Argument(4), c.Argument(5)); err != nil {
			return err
		}
		if err := j.initLoader(out, jobLoader, loader); err != nil {
			return err
		}
		if forRequire {
			if err := out.Set("module", module); err != nil {
				return err
			}
			if err := j.assertWrap(out, name, 94, 7, true); err != nil {
				return err
			}
			module, err := out.Get("module")
			if err != nil {
				return err
			}
			j.f.constructAt(name, 95, 28)
			p, err := r.Call(j.promiseResolve, js.Value{}, module)
			if err != nil {
				return err
			}
			if err := out.Set("modulePromise", p); err != nil {
				return err
			}
		} else if err := out.Set("modulePromise", module); err != nil {
			return err
		}
		linked, err := j.callOn(out, "this", "_link", name, 101, 24, true)
		if err != nil {
			return err
		}
		if err := out.Set("linked", linked); err != nil {
			return err
		}
		if linked, err = out.Get("linked"); err != nil {
			return err
		}
		j.f.constructAt(name, 104, 5)
		if _, err := r.Call(j.promiseThen, js.Value{}, linked, js.Value{}, j.noop); err != nil {
			return err
		}
		return out.Set("instantiated", js.Value{})
	})
	return out, err
}

// link is async _link(): this.module, awaited, linked to the modules of the jobs the loader gives
// for its requests; it returns those jobs.
func (j *moduleJob) link(c js.FunctionCall) (js.Value, error) {
	const fn = "_link"
	r := j.m.r
	this := c.This.Keep()
	return j.m.callAsync(j.f.site(fn, 116, 30), this, j.linkFn, func(a asyncCall) error {
		modulePromise, err := this.Get("modulePromise")
		if err != nil {
			return err
		}
		return a.then(modulePromise, j.f.site(fn, 116, 19), this, func(module js.Value) error {
			if err := goutil.Set(r, this, j.m.str("module"), module); err != nil {
				return err
			}
			if err := j.assertWrap(this, fn, 117, 5, false); err != nil {
				return err
			}
			requests, err := j.moduleCall(this, "getModuleRequests", fn, 119, 40, false)
			if err != nil {
				return err
			}
			var jobs, specifiers, modulePromises js.Value
			for _, dst := range []*js.Value{&jobs, &specifiers, &modulePromises} {
				n, err := goutil.Get(r, requests, j.m.str("length"))
				if err != nil {
					return err
				}
				if *dst, err = j.array(n); err != nil {
					return err
				}
				if dst == &jobs {
					if err := jobs.SetPrototype(j.m.null); err != nil {
						return err
					}
				}
			}
			for idx := 0; ; idx++ {
				more, err := less(idx, requests)
				if err != nil {
					return err
				}
				if !more {
					break
				}
				req, err := requests.GetIndex(int64(idx))
				if err != nil {
					return err
				}
				specifier, err := goutil.Destructure(r, req, "specifier", "moduleRequests[idx]")
				if err != nil {
					return err
				}
				attributes, err := req.Get("attributes")
				if err != nil {
					return err
				}
				loader, err := j.loaderOf(this, jobLoader)
				if err != nil {
					return err
				}
				get, err := goutil.Get(r, loader, j.m.str("getModuleJobForImport"))
				if err != nil {
					return err
				}
				url, err := this.Get("url")
				if err != nil {
					return err
				}
				j.f.at(fn, 137, 49)
				depJob, err := j.call(get, "this[#loader].getModuleJobForImport", loader, specifier, url, attributes)
				if err != nil {
					return err
				}
				step, err := j.linkStepFor(jobs, idx, specifier, this)
				if err != nil {
					return err
				}
				j.f.at(fn, 140, 29)
				p, err := r.Call(j.promiseThen, js.Value{}, depJob, step)
				if err != nil {
					return err
				}
				if err := modulePromises.SetIndex(int64(idx), p); err != nil {
					return err
				}
				if err := specifiers.SetIndex(int64(idx), specifier); err != nil {
					return err
				}
			}
			j.f.at(fn, 149, 27)
			all, err := r.Call(j.allArrayLike, js.Value{}, modulePromises)
			if err != nil {
				return err
			}
			jobs, specifiers = jobs.Keep(), specifiers.Keep()
			return a.then(all, j.f.site(fn, 149, 21), this, func(modules js.Value) error {
				if _, err := j.moduleCall(this, "link", fn, 150, 17, false, specifiers, modules); err != nil {
					return err
				}
				return a.ret(jobs)
			})
		})
	})
}

// linkStepFor is _link's (job) => { …; dependencyJobs[idx] = job; return job.modulePromise; } for
// the request idx.
func (j *moduleJob) linkStepFor(jobs js.Value, idx int, specifier, this js.Value) (js.Value, error) {
	r := j.m.r
	data, err := r.NewObjectWithPrototype(j.m.null)
	if err != nil {
		return js.Value{}, err
	}
	if err := data.SetInternalFieldCount(lsFields); err != nil {
		return js.Value{}, err
	}
	for i, v := range [...]js.Value{lsJobs: jobs, lsSpecifier: specifier, lsThis: this} {
		if i == lsIdx {
			continue
		}
		if err := data.SetInternalField(i, v); err != nil {
			return js.Value{}, err
		}
	}
	if err := data.SetInternalFieldNumber(lsIdx, float64(idx)); err != nil {
		return js.Value{}, err
	}
	return j.linkStep.New(data)
}

func (j *moduleJob) linkStepCall(c js.FunctionCall) (out js.Value, err error) {
	r := j.m.r
	job, data := c.Argument(0), c.Data
	err = j.f.in("", 141, 9, func() error {
		this, err := data.GetInternalField(lsThis)
		if err != nil {
			return err
		}
		specifier, err := data.GetInternalField(lsSpecifier)
		if err != nil {
			return err
		}
		if err := j.logf(job, "async link() ", this, " -> ", specifier); err != nil {
			return err
		}
		jobs, err := data.GetInternalField(lsJobs)
		if err != nil {
			return err
		}
		idx, _ := data.GetInternalFieldNumber(lsIdx)
		if err := jobs.SetIndex(int64(idx), job); err != nil {
			return err
		}
		j.f.at("", 143, 20)
		out, err = goutil.Get(r, job, j.m.str("modulePromise"))
		return err
	})
	return out, err
}

// logf is debug(`${a}${b.url}${c}${d}`, arg), or debug(`${a}${b.url}`, arg) when c is "": the
// message is made whether debug logs or not, as node's template literal is.
func (j *moduleJob) logf(arg js.Value, a string, b js.Value, c string, d js.Value) error {
	url, err := b.Get("url")
	if err != nil {
		return err
	}
	s, err := url.ToString()
	if err != nil {
		return err
	}
	msg := a + s
	if c != "" {
		ds, err := d.ToString()
		if err != nil {
			return err
		}
		msg += c + ds
	}
	if !j.debug.On() {
		return nil
	}
	return j.debug.Log(j.m.str(msg), arg)
}

// instantiate is instantiate(): this.instantiated, made by this._instantiate() the first time.
func (j *moduleJob) instantiate(c js.FunctionCall) (out js.Value, err error) {
	const fn = "instantiate"
	this := c.This
	err = j.f.method(fn, 156, 14, this, j.instantiateFn, func() error {
		inst, err := goutil.Get(j.m.r, this, j.m.str("instantiated"))
		if err != nil {
			return err
		}
		if inst.IsUndefined() {
			p, err := j.callOn(this, "this", "_instantiate", fn, 157, 32, false)
			if err != nil {
				return err
			}
			if err := goutil.Set(j.m.r, this, j.m.str("instantiated"), p); err != nil {
				return err
			}
		}
		out, err = this.Get("instantiated")
		return err
	})
	return out, err
}

// instantiateImpl is async _instantiate(): this job's graph gathered (each job's linked awaited),
// this.module instantiated, and every job in the graph marked instantiated. A missing export a
// CommonJS module would provide gets node's hint in its message.
func (j *moduleJob) instantiateImpl(c js.FunctionCall) (js.Value, error) {
	const fn = "_instantiate"
	r := j.m.r
	this := c.This.Keep()
	return j.m.callAsync(j.f.site(fn, 163, 25), this, j.instantiateImplFn, func(a asyncCall) error {
		set, err := r.Construct(j.safeSet, js.Value{})
		if err != nil {
			return err
		}
		list, err := r.NewArray()
		if err != nil {
			return err
		}
		data, err := r.NewObjectWithPrototype(j.m.null)
		if err != nil {
			return err
		}
		if err := data.SetInternalFieldCount(agFields); err != nil {
			return err
		}
		add, err := j.addJobs.New(data)
		if err != nil {
			return err
		}
		for i, v := range [...]js.Value{agSet: set, agList: list, agThis: this, agSelf: add} {
			if err := data.SetInternalField(i, v); err != nil {
				return err
			}
		}
		j.f.at(fn, 174, 11)
		p, err := r.Call(add, js.Value{}, this)
		if err != nil {
			return err
		}
		list = list.Keep()
		return a.then(p, j.f.site(fn, 174, 5), this, func(js.Value) error {
			if err := j.instantiateModule(this); err != nil {
				e, ok := goutil.Thrown(err)
				if !ok {
					return err
				}
				return j.decorateMissingExport(a, this, e.Keep())
			}
			n, err := list.Length()
			if err != nil {
				return err
			}
			for i := range n {
				job, err := list.GetIndex(i)
				if err != nil {
					return err
				}
				j.f.at(fn, 245, 34)
				if err := goutil.Set(r, job, j.m.str("instantiated"), j.resolvedPromise); err != nil {
					return err
				}
			}
			return a.ret(js.Value{})
		})
	})
}

// instantiateModule is _instantiate's try block: this.module.instantiate(), or, for the first
// --inspect-brk entry, that call paused on its start.
func (j *moduleJob) instantiateModule(this js.Value) error {
	const fn = "_instantiate"
	r := j.m.r
	if !j.hasPausedEntry {
		brk, err := this.Get("inspectBrk")
		if err != nil {
			return err
		}
		if brk.ToBoolean() {
			j.hasPausedEntry = true
			inspector, err := builtin.Binding(r, "inspector")
			if err != nil {
				return err
			}
			pause, err := inspector.Get("callAndPauseOnStart")
			if err != nil {
				return err
			}
			module, err := this.Get("module")
			if err != nil {
				return err
			}
			inst, err := goutil.Get(r, module, j.m.str("instantiate"))
			if err != nil {
				return err
			}
			if module, err = this.Get("module"); err != nil {
				return err
			}
			j.f.at(fn, 180, 9)
			_, err = j.call(pause, "initWrapper", js.Value{}, inst, module)
			return err
		}
	}
	_, err := j.moduleCall(this, "instantiate", fn, 182, 21, false)
	return err
}

// decorateMissingExport is _instantiate's catch (e): the stack decorated and, for a missing export
// of a module the loader says is CommonJS, node's hint in the message; then e rethrown.
func (j *moduleJob) decorateMissingExport(a asyncCall, this, e js.Value) error {
	const fn = "_instantiate"
	r := j.m.r
	j.f.at(fn, 185, 7)
	if _, err := r.Call(j.decorateErrorStack, js.Value{}, e); err != nil {
		return err
	}
	j.f.at(fn, 190, 12)
	support, err := r.Call(j.getSourceMapsSupport, js.Value{})
	if err != nil {
		return err
	}
	enabled, err := goutil.Get(r, support, j.m.str("enabled"))
	if err != nil {
		return err
	}
	if enabled.ToBoolean() {
		return r.Throw(e)
	}
	msg, err := goutil.Get(r, e, j.m.str("message"))
	if err != nil {
		return err
	}
	j.f.at(fn, 191, 11)
	has, err := r.Call(j.strIncludes, js.Value{}, msg, j.m.str(" does not provide an export named"))
	if err != nil {
		return err
	}
	if !has.ToBoolean() {
		return r.Throw(e)
	}
	stack, err := goutil.Get(r, e, j.m.str("stack"))
	if err != nil {
		return err
	}
	j.f.at(fn, 193, 28)
	split, err := r.Call(j.strSplit, js.Value{}, stack, j.m.str("\n"), r.Number(2))
	if err != nil {
		return err
	}
	first, err := split.GetIndex(0)
	if err != nil {
		return err
	}
	j.f.at(fn, 194, 31)
	parentURL, err := r.Call(j.regExpReplace, js.Value{}, j.lineSuffix, first, j.m.str(""))
	if err != nil {
		return err
	}
	if msg, err = e.Get("message"); err != nil {
		return err
	}
	j.f.at(fn, 199, 48)
	match, err := r.Call(j.regExpExec, js.Value{}, j.exportNamed, msg)
	if err != nil {
		return err
	}
	childSpecifier, err := goutil.Destructure(r, match, "1", "RegExpPrototypeExec(...)")
	if err != nil {
		return err
	}
	name, err := match.Get("2")
	if err != nil {
		return err
	}
	loader, err := j.loaderOf(this, jobLoader)
	if err != nil {
		return err
	}
	resolved, err := j.callOn(loader, "this[#loader]", "resolve", fn, 202, 58, false, childSpecifier, parentURL, j.m.emptyObject)
	if err != nil {
		return err
	}
	split, childSpecifier, name = split.Keep(), childSpecifier.Keep(), name.Keep()
	return a.then(resolved, j.f.site(fn, 202, 39), this, func(resolved js.Value) error {
		childURL, err := goutil.Destructure(r, resolved, "url", "(intermediate value)")
		if err != nil {
			return err
		}
		format := js.Value{}
		loaded, err := func() (js.Value, error) {
			loader, err := j.loaderOf(this, jobLoader)
			if err != nil {
				return js.Value{}, err
			}
			return j.callOn(loader, "this[#loader]", "load", fn, 213, 25, false, childURL)
		}()
		hint := func() error {
			if !is(format, "commonjs") {
				return r.Throw(e)
			}
			return j.commonJSHint(e, split, childSpecifier, name)
		}
		if err != nil {
			if _, ok := goutil.Thrown(err); !ok {
				return err
			}
			return hint()
		}
		return a.await(loaded, j.f.site(fn, 213, 13), this, func(ok bool, v js.Value) error {
			if ok {
				f, err := goutil.Destructure(r, v, "format", "")
				if _, thrown := goutil.Thrown(err); err != nil && !thrown {
					return err
				}
				if err == nil {
					format = f
				}
			}
			return hint()
		})
	})
}

// commonJSHint is the catch's rewrite of e's message and stack for a missing export of a CommonJS
// module, and its throw e.
func (j *moduleJob) commonJSHint(e, split, childSpecifier, name js.Value) error {
	const fn = "_instantiate"
	r := j.m.r
	statement, err := split.GetIndex(1)
	if err != nil {
		return err
	}
	j.f.at(fn, 224, 39)
	named, err := r.Call(j.regExpExec, js.Value{}, j.braces, statement)
	if err != nil {
		return err
	}
	assignment := named
	if named.ToBoolean() {
		j.f.at(fn, 226, 13)
		if assignment, err = r.Call(j.regExpReplace, js.Value{}, j.as, named, j.m.str(": ")); err != nil {
			return err
		}
	}
	nameStr, err := name.ToString()
	if err != nil {
		return err
	}
	spec, err := childSpecifier.ToString()
	if err != nil {
		return err
	}
	tail := ""
	if assignment.ToBoolean() {
		s, err := assignment.ToString()
		if err != nil {
			return err
		}
		tail = "const " + s + " = pkg;\n"
	}
	msg := "Named export '" + nameStr + "' not found. The requested module '" + spec + "' is a CommonJS module, " +
		"which may not support all module.exports as named exports.\nCommonJS modules can always be imported via " +
		"the default export, for example using:\n\nimport pkg from '" + spec + "';\n" + tail
	j.f.at(fn, 227, 21)
	if err := goutil.Set(r, e, j.m.str("message"), j.m.str(msg)); err != nil {
		return err
	}
	stack, err := e.Get("stack")
	if err != nil {
		return err
	}
	j.f.at(fn, 234, 28)
	lines, err := r.Call(j.strSplit, js.Value{}, stack, j.m.str("\n"))
	if err != nil {
		return err
	}
	cur, err := e.Get("message")
	if err != nil {
		return err
	}
	curStr, err := cur.ToString()
	if err != nil {
		return err
	}
	if err := lines.SetIndex(3, j.m.str("SyntaxError: "+curStr)); err != nil {
		return err
	}
	j.f.at(fn, 236, 21)
	joined, err := r.Call(j.arrJoin, js.Value{}, lines, j.m.str("\n"))
	if err != nil {
		return err
	}
	j.f.at(fn, 236, 19)
	if err := goutil.Set(r, e, j.m.str("stack"), joined); err != nil {
		return err
	}
	return r.Throw(e)
}

// addJobsToGraph is _instantiate's async (moduleJob) => …: moduleJob and, once its linked settles,
// the jobs it links to, added to jobsInGraph.
func (j *moduleJob) addJobsToGraph(c js.FunctionCall) (js.Value, error) {
	const fn = "addJobsToDependencyGraph"
	r := j.m.r
	data, moduleJob := c.Data, c.Argument(0)
	self, err := data.GetInternalField(agSelf)
	if err != nil {
		return js.Value{}, err
	}
	return j.m.callAsync(j.f.site(fn, 165, 7), js.Value{}, self, func(a asyncCall) error {
		this, err := data.GetInternalField(agThis)
		if err != nil {
			return err
		}
		if err := j.logf(moduleJob, "async addJobsToDependencyGraph() ", this, "", js.Value{}); err != nil {
			return err
		}
		set, err := data.GetInternalField(agSet)
		if err != nil {
			return err
		}
		j.f.at(fn, 167, 23)
		has, err := r.Call(j.setHas, set, moduleJob)
		if err != nil {
			return err
		}
		if has.ToBoolean() {
			return a.ret(js.Value{})
		}
		j.f.at(fn, 170, 19)
		if _, err := r.Call(j.setAdd, set, moduleJob); err != nil {
			return err
		}
		list, err := data.GetInternalField(agList)
		if err != nil {
			return err
		}
		n, err := list.Length()
		if err != nil {
			return err
		}
		if err := list.SetIndex(n, moduleJob); err != nil {
			return err
		}
		j.f.at(fn, 171, 46)
		linked, err := goutil.Get(r, moduleJob, j.m.str("linked"))
		if err != nil {
			return err
		}
		self := self.Keep()
		return a.then(linked, j.f.site(fn, 171, 30), js.Value{}, func(deps js.Value) error {
			j.f.at(fn, 172, 14)
			p, err := r.Call(j.allVoid, js.Value{}, deps, self)
			if err != nil {
				return err
			}
			return a.ret(p)
		})
	})
}

// runSync is ModuleJob's runSync(parent): this.module instantiated and evaluated synchronously,
// require(esm) of a module the async loader has; { module } alone once instantiated.
func (j *moduleJob) runSync(c js.FunctionCall) (out js.Value, err error) {
	const fn = "runSync"
	r := j.m.r
	this, parent := c.This, c.Argument(0)
	err = j.f.method(fn, 250, 5, this, j.runSyncFn, func() error {
		phase, err := goutil.Get(r, this, j.m.str("phase"))
		if err != nil {
			return err
		}
		j.f.at(fn, 250, 5)
		if _, err := r.Call(j.assert, js.Value{}, r.Bool(phase.StrictEquals(j.kEvaluationPhase))); err != nil {
			return err
		}
		if err := j.assertWrap(this, fn, 251, 5, false); err != nil {
			return err
		}
		inst, err := this.Get("instantiated")
		if err != nil {
			return err
		}
		if !inst.IsUndefined() {
			out, err = j.result(this, js.Value{})
			return err
		}
		if _, err := j.moduleCall(this, "instantiate", fn, 256, 17, false); err != nil {
			return err
		}
		j.f.at(fn, 257, 25)
		p, err := r.Call(j.promiseResolve, js.Value{})
		if err != nil {
			return err
		}
		if err := this.Set("instantiated", p); err != nil {
			return err
		}
		j.f.at(fn, 258, 5)
		if _, err := r.Call(j.setHasStarted, js.Value{}); err != nil {
			return err
		}
		filename, parentFilename, err := j.filenames(this, parent, fn, 259, 22, 260, 28)
		if err != nil {
			return err
		}
		ns, err := j.moduleCall(this, "evaluateSync", fn, 261, 35, false, filename, parentFilename)
		if err != nil {
			return err
		}
		out, err = j.result(this, ns)
		return err
	})
	return out, err
}

// filenames is urlToFilename(this.url) at line:col and urlToFilename(parent?.filename) at
// pline:pcol, called in that order.
func (j *moduleJob) filenames(this, parent js.Value, fn string, line, col, pline, pcol int) (filename, parentFilename js.Value, err error) {
	r := j.m.r
	parentFile := func() error {
		var pf js.Value
		if !parent.IsNullish() {
			if pf, err = parent.Get("filename"); err != nil {
				return err
			}
		}
		j.f.at(fn, pline, pcol)
		parentFilename, err = r.Call(j.urlToFilename, js.Value{}, pf)
		return err
	}
	file := func() error {
		url, err := this.Get("url")
		if err != nil {
			return err
		}
		j.f.at(fn, line, col)
		filename, err = r.Call(j.urlToFilename, js.Value{}, url)
		return err
	}
	first, second := file, parentFile
	if pline < line {
		first, second = parentFile, file
	}
	if err := first(); err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := second(); err != nil {
		return js.Value{}, js.Value{}, err
	}
	return filename, parentFilename, nil
}

// run is ModuleJob's async run(isEntryPoint = false): this job instantiated, then this.module
// evaluated; a ReferenceError for a CommonJS global gets node's hint.
func (j *moduleJob) run(c js.FunctionCall) (js.Value, error) {
	const fn = "run"
	r := j.m.r
	this, isEntryPoint := c.This.Keep(), c.Argument(0).ToBoolean()
	return j.m.callAsync(j.f.site(fn, 266, 16), this, j.runFn, func(a asyncCall) error {
		p, err := j.callOn(this, "this", "instantiate", fn, 266, 16, false)
		if err != nil {
			return err
		}
		return a.then(p, j.f.site(fn, 266, 5), this, func(js.Value) error {
			if isEntryPoint {
				module, err := this.Get("module")
				if err != nil {
					return err
				}
				global, err := r.GlobalObject()
				if err != nil {
					return err
				}
				j.f.at(fn, 268, 7)
				if err := global.SetKey(j.entryPoint, module); err != nil {
					return err
				}
			}
			j.f.at(fn, 272, 5)
			if _, err := r.Call(j.setHasStarted, js.Value{}); err != nil {
				return err
			}
			evaluated, err := j.moduleCall(this, "evaluate", fn, 274, 25, false, r.Number(-1), r.Bool(false))
			if err != nil {
				e, ok := goutil.Thrown(err)
				if !ok {
					return err
				}
				return j.commonJSGlobal(this, e)
			}
			return a.await(evaluated, j.f.site(fn, 274, 7), this, func(ok bool, v js.Value) error {
				if !ok {
					return j.commonJSGlobal(this, v)
				}
				res, err := j.result(this, js.Value{})
				if err != nil {
					return err
				}
				return a.ret(res)
			})
		})
	})
}

// cjsGlobals are the CommonJS globals whose `x is not defined` run explains.
var cjsGlobals = [...]string{"require", "module", "exports", "__filename", "__dirname"}

// commonJSGlobal is run's catch (e): a ReferenceError for one of CommonJS's globals told it is ES
// module scope, and why when a package.json says so; then e rethrown.
func (j *moduleJob) commonJSGlobal(this, e js.Value) error {
	const fn = "run"
	r := j.m.r
	var name js.Value
	if !e.IsNullish() {
		var err error
		if name, err = e.Get("name"); err != nil {
			return err
		}
	}
	if !is(name, "ReferenceError") {
		return r.Throw(e)
	}
	msg, err := e.Get("message")
	if err != nil {
		return err
	}
	found := false
	if msg.IsString() {
		s := msg.String()
		for _, g := range cjsGlobals {
			if s == g+" is not defined" {
				found = true
				break
			}
		}
	}
	if !found {
		return r.Throw(e)
	}
	if err := j.append(e, "message", " in ES module scope", fn, 278, 19); err != nil {
		return err
	}
	if msg, err = e.Get("message"); err != nil {
		return err
	}
	j.f.at(fn, 280, 13)
	starts, err := r.Call(j.strStartsWith, js.Value{}, msg, j.m.str("require "))
	if err != nil {
		return err
	}
	if starts.ToBoolean() {
		if err := j.append(e, "message", ", you can use import instead", fn, 281, 21); err != nil {
			return err
		}
	}
	config, err := j.packageScope(this)
	if err != nil {
		return err
	}
	typ, err := config.Get("type")
	if err != nil {
		return err
	}
	if is(typ, "module") {
		cur, err := e.Get("message")
		if err != nil {
			return err
		}
		path, err := config.Get("pjsonPath")
		if err != nil {
			return err
		}
		ps, err := path.ToString()
		if err != nil {
			return err
		}
		v, err := j.plus(cur, "\nThis file is being treated as an ES module because it has a '.js' file extension and '"+
			ps+"' contains \"type\": \"module\". To treat it as a CommonJS script, rename it to use the '.cjs' file extension.")
		if err != nil {
			return err
		}
		j.f.at(fn, 290, 21)
		if err := goutil.Set(r, e, j.m.str("message"), v); err != nil {
			return err
		}
	}
	return r.Throw(e)
}

// packageScope is run's packageConfig: the package scope of this.module.url, a .js file URL's, or
// false.
func (j *moduleJob) packageScope(this js.Value) (js.Value, error) {
	const fn = "run"
	r := j.m.r
	moduleURL := func() (js.Value, error) {
		module, err := this.Get("module")
		if err != nil {
			return js.Value{}, err
		}
		return goutil.Get(r, module, j.m.str("url"))
	}
	url, err := moduleURL()
	if err != nil {
		return js.Value{}, err
	}
	j.f.at(fn, 285, 11)
	file, err := r.Call(j.strStartsWith, js.Value{}, url, j.m.str("file://"))
	if err != nil || !file.ToBoolean() {
		return file, err
	}
	if url, err = moduleURL(); err != nil {
		return js.Value{}, err
	}
	j.f.at(fn, 286, 13)
	ext, err := r.Call(j.regExpExec, js.Value{}, j.jsExt, url)
	if err != nil {
		return js.Value{}, err
	}
	if ext.IsNull() {
		return r.Bool(false), nil
	}
	j.f.at(fn, 287, 13)
	reader, err := builtin.Require(r, "internal/modules/package_json_reader")
	if err != nil {
		return js.Value{}, err
	}
	get, err := reader.Get("getPackageScopeConfig")
	if err != nil {
		return js.Value{}, err
	}
	if url, err = moduleURL(); err != nil {
		return js.Value{}, err
	}
	j.f.at(fn, 288, 16)
	return j.call(get, "require(...).getPackageScopeConfig", reader, url)
}

// newJobSync is ModuleJobSync's constructor(loader, url, importAttributes, moduleWrap, isMain,
// inspectBrk): the module linked synchronously to the modules of the jobs the loader requires, with
// this job in loader.loadCache meanwhile.
func (j *moduleJob) newJobSync(c js.FunctionCall) (out js.Value, err error) {
	const name = "ModuleJobSync"
	r := j.m.r
	loader, url, attrs := c.Argument(0), c.Argument(1), c.Argument(2)
	err = j.f.construct(name, 326, 5, js.Value{}, func() error {
		var err error
		if out, err = r.Construct(j.base, c.NewTarget, url, attrs, c.Argument(4), c.Argument(5), r.Bool(true)); err != nil {
			return err
		}
		if err := j.initLoader(out, jobSyncLoader, loader); err != nil {
			return err
		}
		if err := out.Set("module", c.Argument(3)); err != nil {
			return err
		}
		if err := j.assertWrap(out, name, 331, 5, true); err != nil {
			return err
		}
		if err := j.loadCache(loader, "set", url, attrs, out, 334, 12, 334, 48, 334, 22); err != nil {
			return err
		}
		linkErr := j.linkSync(out, url)
		if err := j.loadCache(loader, "delete", url, attrs, js.Value{}, 354, 14, 354, 53, 354, 30); err != nil {
			return err
		}
		return linkErr
	})
	return out, err
}

// loadCache is loader.loadCache[op](url, importAttributes.type[, job]): loadCache read at line:col,
// type at tline:tcol, the call made at cline:ccol.
func (j *moduleJob) loadCache(loader js.Value, op string, url, attrs, job js.Value, line, col, tline, tcol, cline, ccol int) error {
	const name = "ModuleJobSync"
	r := j.m.r
	j.f.constructAt(name, line, col)
	cache, err := goutil.Get(r, loader, j.m.str("loadCache"))
	if err != nil {
		return err
	}
	f, err := goutil.Get(r, cache, j.m.str(op))
	if err != nil {
		return err
	}
	j.f.constructAt(name, tline, tcol)
	typ, err := goutil.Get(r, attrs, j.m.str("type"))
	if err != nil {
		return err
	}
	j.f.constructAt(name, cline, ccol)
	if job == (js.Value{}) {
		_, err = j.call(f, "loader.loadCache."+op, cache, url, typ)
	} else {
		_, err = j.call(f, "loader.loadCache."+op, cache, url, typ, job)
	}
	return err
}

// linkSync is ModuleJobSync's try block: this.module linked to the modules of the jobs
// this.#loader.getModuleJobForRequire gives for its requests, which become this.linked.
func (j *moduleJob) linkSync(this, url js.Value) error {
	const name = "ModuleJobSync"
	r := j.m.r
	requests, err := j.moduleCall(this, "getModuleRequests", name, 337, 42, true)
	if err != nil {
		return err
	}
	var specifiers, modules, jobs js.Value
	for _, dst := range []*js.Value{&specifiers, &modules, &jobs} {
		n, err := goutil.Get(r, requests, j.m.str("length"))
		if err != nil {
			return err
		}
		if *dst, err = j.array(n); err != nil {
			return err
		}
	}
	for i := 0; ; i++ {
		more, err := less(i, requests)
		if err != nil {
			return err
		}
		if !more {
			break
		}
		req, err := requests.GetIndex(int64(i))
		if err != nil {
			return err
		}
		specifier, err := goutil.Destructure(r, req, "specifier", "moduleRequests[i]")
		if err != nil {
			return err
		}
		attributes, err := req.Get("attributes")
		if err != nil {
			return err
		}
		loader, err := j.loaderOf(this, jobSyncLoader)
		if err != nil {
			return err
		}
		job, err := j.callOn(loader, "this[#loader]", "getModuleJobForRequire", name, 344, 34, true, specifier, url, attributes)
		if err != nil {
			return err
		}
		if err := specifiers.SetIndex(int64(i), specifier); err != nil {
			return err
		}
		j.f.constructAt(name, 346, 26)
		module, err := goutil.Get(r, job, j.m.str("module"))
		if err != nil {
			return err
		}
		if err := modules.SetIndex(int64(i), module); err != nil {
			return err
		}
		if err := jobs.SetIndex(int64(i), job); err != nil {
			return err
		}
	}
	if _, err := j.moduleCall(this, "link", name, 349, 19, true, specifiers, modules); err != nil {
		return err
	}
	return this.Set("linked", jobs)
}

// syncModulePromise is ModuleJobSync's get modulePromise(): PromiseResolve(this.module).
func (j *moduleJob) syncModulePromise(c js.FunctionCall) (out js.Value, err error) {
	const fn = "get modulePromise"
	err = j.f.method(fn, 359, 12, c.This, j.syncModulePromiseFn, func() error {
		module, err := c.This.Get("module")
		if err != nil {
			return err
		}
		out, err = j.m.r.Call(j.promiseResolve, js.Value{}, module)
		return err
	})
	return out, err
}

// syncRun is ModuleJobSync's async run(): an import of a module require() loaded, which evaluates it
// if require() only instantiated it, or waits for the evaluation under way.
func (j *moduleJob) syncRun(c js.FunctionCall) (js.Value, error) {
	const fn = "run"
	r := j.m.r
	this := c.This.Keep()
	return j.m.callAsync(j.f.site(fn, 364, 32), this, j.syncRunFn, func(a asyncCall) error {
		status, err := j.moduleCall(this, "getStatus", fn, 364, 32, false)
		if err != nil {
			return err
		}
		done := func(js.Value) error {
			res, err := j.result(this, js.Value{})
			if err != nil {
				return err
			}
			return a.ret(res)
		}
		s, err := status.ToNumber()
		if err != nil {
			return err
		}
		k, err := j.kInstantiated.ToNumber()
		if err != nil {
			return err
		}
		switch {
		case s > k:
			p, err := this.Get("evaluationPromise")
			if err != nil {
				return err
			}
			if !p.ToBoolean() {
				return done(js.Value{})
			}
			if p, err = this.Get("evaluationPromise"); err != nil {
				return err
			}
			return a.then(p, j.f.site(fn, 367, 9), this, done)
		case status.StrictEquals(j.kInstantiated):
			p, err := j.moduleCall(this, "evaluate", fn, 375, 44, false, r.Number(-1), r.Bool(false))
			if err != nil {
				return err
			}
			if err := this.Set("evaluationPromise", p); err != nil {
				return err
			}
			if p, err = this.Get("evaluationPromise"); err != nil {
				return err
			}
			return a.then(p, j.f.site(fn, 376, 7), this, func(js.Value) error {
				if err := this.Set("evaluationPromise", js.Value{}); err != nil {
					return err
				}
				return done(js.Value{})
			})
		}
		ss, err := status.ToString()
		if err != nil {
			return err
		}
		j.f.at(fn, 381, 12)
		_, err = r.Call(j.assertFail, j.assert, j.m.str("Unexpected status of a module that is imported again after being required. Status = "+ss))
		return err
	})
}

// syncRunSync is ModuleJobSync's runSync(parent): this.module instantiated and evaluated
// synchronously, ERR_REQUIRE_ASYNC_MODULE for a graph with top-level await.
func (j *moduleJob) syncRunSync(c js.FunctionCall) (out js.Value, err error) {
	const fn = "runSync"
	r := j.m.r
	this, parent := c.This, c.Argument(0)
	err = j.f.method(fn, 387, 5, this, j.syncRunSyncFn, func() error {
		target, err := this.Get("module")
		if err != nil {
			return err
		}
		async, err := j.moduleCall(this, "instantiateSync", fn, 387, 37, false)
		if err != nil {
			return err
		}
		j.f.at(fn, 387, 23)
		if err := goutil.Set(r, target, j.m.str("async"), async); err != nil {
			return err
		}
		filename, parentFilename, err := j.filenames(this, parent, fn, 395, 22, 394, 28)
		if err != nil {
			return err
		}
		module, err := this.Get("module")
		if err != nil {
			return err
		}
		if async, err = goutil.Get(r, module, j.m.str("async")); err != nil {
			return err
		}
		if async.ToBoolean() {
			if print, _ := builtin.OptionValue("--experimental-print-required-tla").(bool); !print {
				j.f.at(fn, 397, 13)
				e, err := r.Construct(j.errRequireAsync, js.Value{}, filename, parentFilename)
				if err != nil {
					return err
				}
				return r.Throw(e)
			}
		}
		j.f.at(fn, 399, 5)
		if _, err := r.Call(j.setHasStarted, js.Value{}); err != nil {
			return err
		}
		ns, err := j.moduleCall(this, "evaluateSync", fn, 400, 35, false, filename, parentFilename)
		if err != nil {
			return err
		}
		out, err = j.result(this, ns)
		return err
	})
	return out, err
}
