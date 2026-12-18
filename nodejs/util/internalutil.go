package util

import (
	"errors"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// utilScript is the script node's internal/util frames name.
const utilScript = "node:internal/util"

func init() { builtin.RegisterInternal("internal/util", loadInternalUtil) }

type internalUtilKey struct{}

// internalUtil is node's lib/internal/util.js in a Runtime: its module state, the templates the
// functions it makes per call are born from (their state is their data, in the arena), and the
// frames node's functions show.
type internalUtil struct {
	r     *js.Runtime
	sites utilSites

	process     js.Value
	primordials js.Value
	codesWarned js.Value // codesWarned, node's SafeSet of the deprecation codes warned on

	deprecatedT, pendingT, promisifiedT, callbackT, onceT, lazyT, cachedT, classT, lazyGetT, lazySetT *js.FunctionTemplate

	// the module's functions, each its own frames' callee
	deprecateFn, pendingDeprecateFn, promisifyFn, onceFn, emitExperimentalFn, lazyDOMExceptionFn js.Value
	normalizeEncodingFn                                                                          js.Value

	promisifyCustom, promisifyArgs js.Value // kCustomPromisifiedSymbol, kCustomPromisifyArgsSymbol
	protoKey                       js.PropKey

	namedSites map[namedKey]namedSite // the frames of a function named after another (promisify, createClassWrapper)

	cmp *comparisons // internal/util/comparisons, once loaded

	// lazily, as node makes them
	signals, cwdURL, structuredStack, internalGlobal, crossRealm, domException, uv js.Value
	cwd                                                                            string
	cwdKnown                                                                       bool

	// node's noCrypto and noTypeScript: no process.versions.openssl, no .amaro, when the module loaded
	noCrypto, noTypeScript bool
}

// namedSite is the call and construct frames of a function whose name property is another's.
type namedSite struct{ call, construct js.FrameSite }

type namedKey struct {
	name      string
	line, col int
}

// null is JS null.
func (u *internalUtil) null() js.Value {
	v, _ := u.r.ToValue(nil)
	return v
}

// utilSites are internal/util.js's call sites, at node's lines and columns.
type utilSites struct {
	deprecateValidate, deprecateSetProto, deprecateProto                      js.FrameSite
	deprecatedEmit, deprecatedCall, deprecatedConstruct                       js.FrameSite
	emitExperimental, emitDeprecation, emitDeprecationCode, emitDeprecationNo js.FrameSite
	pendingEmit, pendingCall, pendingConstruct                                js.FrameSite
	promisifyValidate, promisifyCustom, promisifyCustomDefine                 js.FrameSite
	promisifySetProto, promisifyDefine, promisifyDescriptors, promisifyCopy   js.FrameSite
	promiseCtor, executorCall, executorWarn                                   js.FrameSite
	cachedCall, cachedSlice, onceDestructure, onceCall, lazyCall              js.FrameSite
	signal, sleepValidate, sleep, structuredStack, guessHandleType            js.FrameSite
	cwd, cwdRoot, cwdURL, systemErrorMessage, systemErrorName, systemErrorMap js.FrameSite
	lazyDOMException, lazyDOMExceptionPlain                                   js.FrameSite
	regexpExec, regexpReplace, regexpSplit, weakReference                     js.FrameSite
	assertCrypto, assertTypeScript, coverage                                  js.FrameSite
	normalizeEncoding, slowCases, isError                                     js.FrameSite
	slowCasesLower                                                            [10]js.FrameSite // by enc.length
}

func newUtilSites(r *js.Runtime) utilSites {
	at := func(name string, line, col int) js.FrameSite { return r.FrameSite(name, utilScript, line, col) }
	return utilSites{
		deprecateValidate: at("deprecate", 156, 5), deprecateSetProto: at("deprecate", 174, 3),
		deprecateProto: at("deprecate", 175, 10),
		deprecatedEmit: at("deprecated", 165, 7), deprecatedCall: at("deprecated", 170, 12),
		deprecatedConstruct: r.ConstructFrameSite("deprecated", utilScript, 168, 14),
		emitExperimental:    at("emitExperimentalWarning", 285, 11),
		emitDeprecation:     at("", 112, 17), emitDeprecationCode: at("", 118, 11), emitDeprecationNo: at("", 122, 17),
		pendingEmit: at("deprecated", 141, 5), pendingCall: at("deprecated", 142, 12),
		pendingConstruct:  r.ConstructFrameSite("deprecated", utilScript, 142, 12),
		promisifyValidate: at("promisify", 424, 3), promisifyCustom: at("promisify", 429, 5),
		promisifyCustomDefine: at("promisify", 431, 12), promisifySetProto: at("promisify", 463, 3),
		promisifyDefine: at("promisify", 465, 3), promisifyDescriptors: at("promisify", 470, 23),
		promisifyCopy: at("promisify", 477, 10),
		promiseCtor:   r.ConstructFrameSite("Promise", "", 0, 0),
		executorCall:  at("", 456, 21), executorWarn: at("", 457, 17),
		cachedCall: at("", 306, 16), cachedSlice: at("", 307, 12),
		onceDestructure: at("once", 539, 27), onceCall: at("", 545, 20), lazyCall: at("", 761, 15),
		signal:        at("convertToValidSignal", 353, 9),
		sleepValidate: at("sleep", 558, 3), sleep: at("sleep", 559, 3),
		structuredStack: at("getStructuredStack", 536, 10), guessHandleType: at("guessHandleType", 792, 16),
		cwd: at("getCWDURL", 388, 19), cwdRoot: at("getCWDURL", 390, 19), cwdURL: at("getCWDURL", 394, 17),
		systemErrorMessage: at("getSystemErrorMessage", 402, 19), systemErrorName: at("getSystemErrorName", 406, 17),
		systemErrorMap:   at("getSystemErrorMap", 411, 19),
		lazyDOMException: at("lazyDOMException", 663, 16), lazyDOMExceptionPlain: at("lazyDOMException", 668, 10),
		regexpExec:    at("SideEffectFreeRegExpPrototypeExec", 719, 10),
		regexpReplace: at("SideEffectFreeRegExpPrototypeSymbolReplace", 743, 35),
		regexpSplit:   at("SideEffectFreeRegExpPrototypeSymbolSplit", 747, 35),
		weakReference: r.ConstructFrameSite("WeakReference", utilScript, 802, 18),
		assertCrypto:  at("assertCrypto", 199, 11), assertTypeScript: at("assertTypeScript", 204, 11),
		coverage:          at("setupCoverageHooks", 771, 53),
		normalizeEncoding: at("normalizeEncoding", 215, 10), slowCases: at("slowCases", 219, 15),
		isError: at("isError", 94, 32),
		slowCasesLower: [10]js.FrameSite{
			3: at("slowCases", 229, 7), 4: at("slowCases", 223, 13), 5: at("slowCases", 238, 13),
			6: at("slowCases", 248, 13), 7: at("slowCases", 254, 7), 8: at("slowCases", 259, 7),
			9: at("slowCases", 264, 7),
		},
	}
}

// of is r's internal/util, made on first use: by the module's load, or by a Go module calling
// Deprecate before any JS required it.
func of(r *js.Runtime) (*internalUtil, error) {
	if u, ok := r.Data(internalUtilKey{}).(*internalUtil); ok {
		return u, nil
	}
	u := &internalUtil{r: r, sites: newUtilSites(r), namedSites: map[namedKey]namedSite{}}
	if err := u.init(); err != nil {
		return nil, err
	}
	r.SetData(internalUtilKey{}, u)
	return u, nil
}

func (u *internalUtil) init() error {
	r := u.r
	var err error
	keep := func(v js.Value, e error) js.Value {
		if err == nil {
			err = e
		}
		return v.Keep()
	}
	u.primordials = keep(builtin.Primordials(r))
	u.codesWarned = keep(r.NewSet())
	if err != nil {
		return err
	}
	if u.protoKey, err = r.PropKey("prototype"); err != nil {
		return err
	}
	symbolFor, err := u.primordial("SymbolFor")
	if err != nil {
		return err
	}
	if u.promisifyCustom, err = u.call(symbolFor, u.str("nodejs.util.promisify.custom")); err != nil {
		return err
	}
	u.promisifyCustom = u.promisifyCustom.Keep()
	u.promisifyArgs = keep(r.NewSymbol("customPromisifyArgs"))
	tmpl := func(dst **js.FunctionTemplate, name string, length int, ctor, noProto bool, fn js.Func) {
		if err != nil {
			return
		}
		if ctor {
			*dst, err = r.NewConstructorTemplate(name, length, fn)
			if err == nil && noProto {
				(*dst).RemovePrototype()
			}
			return
		}
		*dst, err = r.NewFunctionTemplate(name, length, fn)
	}
	tmpl(&u.deprecatedT, "deprecated", 0, true, true, u.deprecated)
	tmpl(&u.pendingT, "deprecated", 0, true, false, u.pendingDeprecated)
	tmpl(&u.promisifiedT, "fn", 0, true, false, u.promisified)
	tmpl(&u.callbackT, "", 1, false, false, u.promisifyCallback)
	tmpl(&u.onceT, "", 0, true, false, u.onceCall)
	tmpl(&u.lazyT, "", 0, true, false, u.lazyCall)
	tmpl(&u.cachedT, "", 0, false, false, u.cachedCall)
	tmpl(&u.classT, "fn", 0, true, true, u.classCall)
	tmpl(&u.lazyGetT, "get", 0, true, false, u.lazyAttrGet)
	tmpl(&u.lazySetT, "set", 1, true, false, u.lazyAttrSet)
	return err
}

// str is the JS string s; making one fails only on a full arena, which the next operation reports.
func (u *internalUtil) str(s string) js.Value {
	v, _ := u.r.ToValue(s)
	return v
}

func (u *internalUtil) primordial(name string) (js.Value, error) { return u.primordials.Get(name) }

// call calls a primordial (an uncurried function, whose receiver is its first argument).
func (u *internalUtil) call(fn js.Value, args ...js.Value) (js.Value, error) {
	return u.r.Call(fn, js.Value{}, args...)
}

// callPrimordial is call of the primordial name.
func (u *internalUtil) callPrimordial(name string, args ...js.Value) (js.Value, error) {
	fn, err := u.primordial(name)
	if err != nil {
		return js.Value{}, err
	}
	return u.call(fn, args...)
}

// in runs fn in node's frame at site, the function callee called with this.
func (u *internalUtil) in(site js.FrameSite, this, callee js.Value, fn func() error) error {
	return u.r.InFrameOf(site, this, callee, fn)
}

// inV is in for a fn with a result.
func (u *internalUtil) inV(site js.FrameSite, this, callee js.Value, fn func() (js.Value, error)) (js.Value, error) {
	var out js.Value
	err := u.r.InFrameOf(site, this, callee, func() error {
		var err error
		out, err = fn()
		return err
	})
	return out, err
}

// thrown is the value a JS throw err carries, ok false for an error that is no throw (a full arena, a
// terminated runtime), which no JS catch sees.
func thrown(err error) (js.Value, bool) {
	var ex *js.Exception
	if errors.As(err, &ex) {
		return ex.Value(), true
	}
	return js.Value{}, false
}

// processObject is node's process, which the module closes over; found on first use, as internal/util
// loads before the process object is whole.
func (u *internalUtil) processObject() (js.Value, error) {
	if u.process.IsUndefined() {
		p, err := builtin.Require(u.r, "process")
		if err != nil {
			return js.Value{}, err
		}
		u.process = p.Keep()
	}
	return u.process, nil
}

// processGet is process[name].
func (u *internalUtil) processGet(name string) (js.Value, error) {
	p, err := u.processObject()
	if err != nil {
		return js.Value{}, err
	}
	return p.Get(name)
}

// emitWarning is process.emitWarning(args...), looked up as node's code does at each call.
func (u *internalUtil) emitWarning(args ...js.Value) error {
	p, err := u.processObject()
	if err != nil {
		return err
	}
	emit, err := p.Get("emitWarning")
	if err != nil {
		return err
	}
	_, err = u.r.Call(emit, p, args...)
	return err
}

// loadInternalUtil makes internal/util's exports, in node's order.
func loadInternalUtil(r *js.Runtime, module js.Value) error {
	u, err := of(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	put := func(name string, v js.Value) {
		if err == nil {
			err = exports.Set(name, v)
		}
	}
	// fn is a function declaration's, arrow an arrow function's.
	fn := func(name string, length int, f js.Func) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		v, err = goutil.ScopedFunction(r, name, length, f)
		put(name, v)
		return v.Keep()
	}
	arrow := func(name string, length int, f js.Func) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		v, err = r.NewScopedMethod(name, length, f)
		put(name, v)
		return v.Keep()
	}
	value := func(v js.Value, e error) js.Value {
		if err == nil {
			err = e
		}
		return v
	}
	platform := value(u.processGet("platform"))
	utilBinding := value(builtin.Binding(r, "util"))
	versions := value(u.processGet("versions"))
	if err != nil {
		return err
	}
	ssl := value(goutil.Get(r, versions, u.str("openssl")))
	amaro := value(goutil.Get(r, versions, u.str("amaro")))
	if err != nil {
		return err
	}
	u.noCrypto, u.noTypeScript = !ssl.ToBoolean(), !amaro.ToBoolean()
	fn("getLazy", 1, u.getLazy)
	fn("assertCrypto", 0, u.assertCrypto)
	fn("assertTypeScript", 0, u.assertTypeScript)
	fn("cachedResult", 1, u.cachedResult)
	fn("convertToValidSignal", 1, u.convertToValidSignal)
	fn("createClassWrapper", 1, u.createClassWrapper)
	fn("decorateErrorStack", 1, u.decorateErrorStack)
	fn("defineOperation", 3, u.defineOperation)
	put("defineLazyProperties", value(utilBinding.Get("defineLazyProperties")))
	fn("defineReplaceableLazyAttribute", 3, u.defineReplaceableLazyAttribute)
	u.deprecateFn = fn("deprecate", 4, u.deprecate)
	u.emitExperimentalFn = fn("emitExperimentalWarning", 4, u.emitExperimentalWarning)
	put("encodingsMap", value(u.encodingsMap()))
	fn("exposeInterface", 3, u.exposeInterface)
	fn("exposeLazyInterfaces", 3, u.exposeLazyInterfaces)
	fn("exposeNamespace", 3, u.exposeInterface)
	fn("exposeGetterAndSetter", 3, u.exposeGetterAndSetter)
	fn("filterDuplicateStrings", 2, u.filterDuplicateStrings)
	fn("filterOwnProperties", 2, u.filterOwnProperties)
	fn("getConstructorOf", 1, u.getConstructorOf)
	fn("getCWDURL", 0, u.getCWDURL)
	fn("getInternalGlobal", 0, u.getInternalGlobal)
	fn("getStructuredStack", 0, u.getStructuredStack)
	fn("getSystemErrorMap", 0, u.getSystemErrorMap)
	fn("getSystemErrorName", 1, u.getSystemErrorName)
	fn("getSystemErrorMessage", 1, u.getSystemErrorMessage)
	fn("guessHandleType", 1, u.guessHandleType)
	fn("isError", 1, u.isError)
	fn("isUnderNodeModules", 1, u.isUnderNodeModules)
	put("isMacOS", r.Bool(platform.IsString() && platform.String() == "darwin"))
	put("isWindows", r.Bool(platform.IsString() && platform.String() == "win32"))
	fn("join", 2, u.join)
	u.lazyDOMExceptionFn = arrow("lazyDOMException", 2, u.lazyDOMException)
	arrow("lazyDOMExceptionClass", 0, u.lazyDOMExceptionClass)
	u.normalizeEncodingFn = fn("normalizeEncoding", 1, u.normalizeEncoding)
	u.onceFn = fn("once", 1, u.once)
	u.promisifyFn = fn("promisify", 1, u.promisify)
	if err == nil {
		err = u.promisifyFn.SetKeyValue(u.str("custom"), u.promisifyCustom)
	}
	fn("SideEffectFreeRegExpPrototypeExec", 2, u.sideEffectFreeExec)
	fn("SideEffectFreeRegExpPrototypeSymbolReplace", 3, u.sideEffectFreeReplace)
	fn("SideEffectFreeRegExpPrototypeSymbolSplit", 2, u.sideEffectFreeSplit)
	fn("sleep", 1, u.sleep)
	fn("spliceOne", 2, u.spliceOne)
	fn("setupCoverageHooks", 1, u.setupCoverageHooks)
	fn("removeColors", 1, u.removeColors)
	put("customPromisifyArgs", u.promisifyArgs)
	symbolFor := value(u.primordial("SymbolFor"))
	if err != nil {
		return err
	}
	put("customInspectSymbol", value(u.call(symbolFor, u.str("nodejs.util.inspect.custom"))))
	put("kIsEncodingSymbol", value(r.NewSymbol("kIsEncodingSymbol")))
	put("kVmBreakFirstLineSymbol", value(r.NewSymbol("kVmBreakFirstLineSymbol")))
	put("kEmptyObject", value(u.frozen()))
	put("kEnumerableProperty", value(u.frozen("enumerable")))
	fn("setOwnProperty", 3, u.setOwnProperty)
	u.pendingDeprecateFn = fn("pendingDeprecate", 3, u.pendingDeprecate)
	put("WeakReference", value(u.weakReferenceClass()))
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// frozen is a frozen null-prototype object with each of trueKeys true: kEmptyObject, and
// kEnumerableProperty's { enumerable: true }.
func (u *internalUtil) frozen(trueKeys ...string) (js.Value, error) {
	o, err := u.r.NewObjectWithPrototype(u.null())
	if err != nil {
		return js.Value{}, err
	}
	for _, k := range trueKeys {
		if err := o.Set(k, true); err != nil {
			return js.Value{}, err
		}
	}
	return u.callPrimordial("ObjectFreeze", o)
}

// encodingsMap is { __proto__: null } with each of the string_decoder binding's encodings at its
// index.
func (u *internalUtil) encodingsMap() (js.Value, error) {
	b, err := builtin.Binding(u.r, "string_decoder")
	if err != nil {
		return js.Value{}, err
	}
	encodings, err := b.Get("encodings")
	if err != nil {
		return js.Value{}, err
	}
	n, err := encodings.Length()
	if err != nil {
		return js.Value{}, err
	}
	m, err := u.r.NewObjectWithPrototype(u.null())
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); i < n; i++ {
		name, err := encodings.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		idx, err := u.r.ToValue(i)
		if err != nil {
			return js.Value{}, err
		}
		if err := m.SetKeyValue(name, idx); err != nil {
			return js.Value{}, err
		}
	}
	return m, nil
}

// Deprecate is internal/util's deprecate(fn, msg, code) for Go modules: fn wrapped so that its
// first call warns, once per code.
func Deprecate(r *js.Runtime, fn, msg, code js.Value) (js.Value, error) {
	u, err := of(r)
	if err != nil {
		return js.Value{}, err
	}
	return u.newDeprecated(fn, msg, code, js.Value{}, js.Value{})
}
