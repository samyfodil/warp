package test262

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
)

// installHarness installs the engine standard library (InstallBuiltins) and layers the test262
// harness on top as Go host functions. `assert` is a callable function object (assert(cond) plus
// assert.sameValue/notSameValue/throws), and a failed assertion throws a Test262Error object, the same
// shape `new Test262Error(msg)` builds. assert.throws runs its function through the host->JS seam (jsruntime.Call).
func installHarness(v *jsruntime.VM) error {
	if err := v.InstallBuiltins(); err != nil { // the core stdlib (Object/Array/Error/…) under the harness
		return err
	}
	assertFn, err := v.DefineHostFunc(hostAssert)
	if err != nil {
		return err
	}
	for name, fn := range map[string]jsruntime.HostFunc{"sameValue": hostSameValue, "notSameValue": hostNotSameValue, "throws": hostAssertThrows, "compareArray": hostAssertCompareArray} {
		m, err := v.DefineHostFunc(fn)
		if err != nil {
			return err
		}
		if err := v.SetProperty(assertFn, name, m); err != nil {
			return err
		}
	}
	for name, fn := range map[string]jsruntime.HostFunc{
		"Test262Error":   hostTest262Error,
		"$DONOTEVALUATE": hostDoNotEvaluate,
		// isPrimitive is a free helper in the real assert.js (which we skip in favour of Go
		// builtins); newer testTypedArray.js / deepEqual.js depend on it, so provide it here.
		"isPrimitive": hostIsPrimitive,
		// compareArray(a,b) is likewise a free helper that moved into assert.js (compareArray.js is now
		// a deprecated stub). It returns a boolean (unlike assert.compareArray, which throws).
		"compareArray": hostCompareArray,
		// print(str) is a host-provided global per INTERPRETING.md. It exists here only so referencing
		// it is not a ReferenceError; the async completion path binds $DONE directly rather than
		// through doneprintHandle.js, so nothing needs its output.
		"print": hostPrint,
		// The remaining assert.js free helpers, for a test that calls one directly.
		"formatIdentityFreeValue": hostFormatIdentityFreeValue,
		"formatSimpleValue":       hostFormatSimpleValue,
		"isNegativeZero":          hostIsNegativeZero,
	} {
		gv, err := v.DefineHostFunc(fn)
		if err != nil {
			return err
		}
		// Test262Error is used as a constructor (`new Test262Error()`) AND the target of
		// assert.throws(Test262Error, …), so it needs a real `.prototype` for `instanceof` to find —
		// host funcs don't get one by default. Real test262 sta.js defines it as a plain JS function;
		// giving the host func a prototype object is the Path-A equivalent.
		if name == "Test262Error" {
			proto, err := v.NewObject()
			if err != nil {
				return err
			}
			if err := v.SetProperty(gv, "prototype", proto); err != nil {
				return err
			}
			// A real JS function declaration gives its prototype a `constructor` back-reference; the
			// synthetic Path-A prototype needs it too, or `new Test262Error().constructor` resolves up
			// to Object (the for-await-of dstr error tests destructure `{constructor}` off the rejection).
			if err := v.SetProperty(proto, "constructor", gv); err != nil {
				return err
			}
			// sta.js: Test262Error.thrower(message) throws a Test262Error — the corpus uses it as a
			// callback/capability function that must always throw (e.g. a Promise.all reject element).
			thrower, terr := v.DefineHostFunc(hostTest262Thrower)
			if terr != nil {
				return terr
			}
			if err := v.SetProperty(gv, "thrower", thrower); err != nil {
				return err
			}
		}
		if err := v.DefineGlobal(name, gv); err != nil {
			return err
		}
	}
	if err := installDollar262(v); err != nil {
		return err
	}
	return v.DefineGlobal("assert", assertFn)
}

// installDollar262 installs the test262 host object `$262` (see INTERPRETING.md). We provide the two
// members the corpus's global-declaration tests use: `evalScript(src)`, which runs src as global Script
// code, and `global`, the global object. evalScript delegates to the global `eval`: this VM's indirect
// eval already has Script semantics (top-level let/const persist on the shared global lexical record —
// see hostEvalScript), which is exactly what evalScript requires. `agent` is the concurrency API
// (agent_harness_test.go): the MAIN flavor here; an agent VM's own installHarness call gets this too
// and then has it replaced with the worker flavor (installAgentSide).
func installDollar262(v *jsruntime.VM) error {
	d262, err := v.NewObject()
	if err != nil {
		return err
	}
	es, err := v.DefineHostFunc(hostEvalScript)
	if err != nil {
		return err
	}
	if err := v.SetProperty(d262, "evalScript", es); err != nil {
		return err
	}
	da, err := v.DefineHostFunc(hostDetachArrayBuffer)
	if err != nil {
		return err
	}
	if err := v.SetProperty(d262, "detachArrayBuffer", da); err != nil {
		return err
	}
	if err := v.SetProperty(d262, "global", v.GlobalThis()); err != nil {
		return err
	}
	cr, err := v.DefineHostFunc(hostCreateRealm)
	if err != nil {
		return err
	}
	if err := v.SetProperty(d262, "createRealm", cr); err != nil {
		return err
	}
	dda, err := newIsHTMLDDA(v)
	if err != nil {
		return err
	}
	if err := v.SetProperty(d262, "IsHTMLDDA", dda); err != nil {
		return err
	}
	if err := installAgent(v, d262); err != nil {
		return err
	}
	// %AbstractModuleSource% (source-phase-imports) is not a global — test262's host hook for it is
	// $262.AbstractModuleSource (see built-ins/AbstractModuleSource/*.js).
	if err := v.SetProperty(d262, "AbstractModuleSource", v.AbstractModuleSourceCtor()); err != nil {
		return err
	}
	return v.DefineGlobal("$262", d262)
}

// hostCreateRealm is $262.createRealm(): build a fresh realm and return a $262-like object for it —
// {global, evalScript, detachArrayBuffer, createRealm}. evalScript runs Script code in the new realm.
func hostCreateRealm(v *jsruntime.VM, _ value.Value, _ []value.Value) (value.Value, error) {
	g, err := v.CreateRealm()
	if err != nil {
		return value.Undefined, err
	}
	realm262, err := v.NewObject()
	if err != nil {
		return value.Undefined, err
	}
	if err := v.SetProperty(realm262, "global", g); err != nil {
		return value.Undefined, err
	}
	es, err := v.DefineHostFunc(hostRealmEvalScript)
	if err != nil {
		return value.Undefined, err
	}
	if err := v.SetProperty(realm262, "evalScript", es); err != nil {
		return value.Undefined, err
	}
	da, err := v.DefineHostFunc(hostDetachArrayBuffer)
	if err != nil {
		return value.Undefined, err
	}
	if err := v.SetProperty(realm262, "detachArrayBuffer", da); err != nil {
		return value.Undefined, err
	}
	cr, err := v.DefineHostFunc(hostCreateRealm)
	if err != nil {
		return value.Undefined, err
	}
	if err := v.SetProperty(realm262, "createRealm", cr); err != nil {
		return value.Undefined, err
	}
	return realm262, nil
}

// hostRealmEvalScript is the per-realm evalScript: run src as Script code with that realm current.
// `this` is the realm's $262 object, so this.global identifies which realm to run in.
func hostRealmEvalScript(v *jsruntime.VM, this value.Value, args []value.Value) (value.Value, error) {
	g, err := v.GetProperty(this, "global")
	if err != nil {
		return value.Undefined, err
	}
	return v.EvalInRealm(g.Ref(), v.ToString(argAt(args, 0)))
}

// hostEvalScript is $262.evalScript(src): run src as global Script code via jsruntime.EvalScript — like
// indirect eval against the shared global object and global lexical record (top-level var/function →
// global object, let/const/class → global lexical environment, persisting), except a Script's
// top-level var/function bindings are non-configurable (eval's are deletable). A non-string argument
// is coerced to a string (test262 always passes one).
func hostEvalScript(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	return v.EvalScript(v.ToString(argAt(args, 0)))
}

// hostDetachArrayBuffer is $262.detachArrayBuffer(buf): detaches the ArrayBuffer (returns null).
func hostDetachArrayBuffer(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	return v.DetachArrayBuffer(argAt(args, 0))
}

// isHTMLDDACallRoot is the host root slot that keeps newIsHTMLDDA's call handler alive.
const isHTMLDDACallRoot = 0

// newIsHTMLDDA makes $262.IsHTMLDDA: an object with the [[IsHTMLDDA]] slot that, called with no
// argument or "", returns null (INTERPRETING.md).
func newIsHTMLDDA(v *jsruntime.VM) (value.Value, error) {
	call, err := v.DefineHostFunc(func(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
		if a := argAt(args, 0); a == value.Undefined || a.IsString() && v.ToString(a) == "" {
			return value.Null, nil
		}
		return value.Undefined, nil
	})
	if err != nil {
		return value.Undefined, err
	}
	// The instance calls through the handler's host-table entry, which a collection frees with the
	// handler's cell.
	v.SetHostRoot(isHTMLDDACallRoot, call)
	object, err := v.GetProperty(v.GlobalThis(), "Object")
	if err != nil {
		return value.Undefined, err
	}
	proto, err := v.GetProperty(object, "prototype")
	if err != nil {
		return value.Undefined, err
	}
	return v.NewTemplateInstance(nil, nil, call, true, false, proto, nil, nil)
}

func argAt(args []value.Value, i int) value.Value {
	if i < len(args) {
		return args[i]
	}
	return value.Undefined
}

// optMessage returns args[i] coerced to a string, or dflt when that argument is absent.
func optMessage(v *jsruntime.VM, args []value.Value, i int, dflt string) string {
	if a := argAt(args, i); a != value.Undefined {
		return v.ToString(a)
	}
	return dflt
}

// setErrorFields writes the name/message own properties of a Test262Error onto target.
func setErrorFields(v *jsruntime.VM, target value.Value, msg string) error {
	nameV, err := v.AllocString("Test262Error")
	if err != nil {
		return err
	}
	msgV, err := v.AllocString(msg)
	if err != nil {
		return err
	}
	if err := v.SetProperty(target, "name", nameV); err != nil {
		return err
	}
	return v.SetProperty(target, "message", msgV)
}

// throwTest262 throws a fresh Test262Error object (a failed assertion).
func throwTest262(v *jsruntime.VM, msg string) (value.Value, error) {
	obj, err := v.NewObject()
	if err != nil {
		return value.Undefined, err
	}
	if err := setErrorFields(v, obj, msg); err != nil {
		return value.Undefined, err
	}
	return value.Undefined, &jsruntime.ThrownError{Value: obj}
}

// hostTest262Error is the Test262Error constructor: `new Test262Error(msg)` sets this.name and
// this.message on the object the engine allocated for the `new`.
func hostTest262Error(v *jsruntime.VM, this value.Value, args []value.Value) (value.Value, error) {
	return value.Undefined, setErrorFields(v, this, optMessage(v, args, 0, ""))
}

// hostTest262Thrower is Test262Error.thrower(message): throw new Test262Error(message).
func hostTest262Thrower(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	return throwTest262(v, optMessage(v, args, 0, ""))
}

// hostAssert is `assert(mustBeTrue, message)`: it returns only when the argument is exactly true.
func hostAssert(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	if argAt(args, 0) == value.True {
		return value.Undefined, nil
	}
	return throwTest262(v, optMessage(v, args, 1, "Expected true but got a non-true value"))
}

// sameValue implements ECMAScript SameValue over engine values. For numbers the raw [2]uint64
// already encodes it (canonical NaN, ±0 sign bit); strings compare by content; everything else
// (bool, undefined, null, object identity) is the raw compare too.
func sameValue(v *jsruntime.VM, a, b value.Value) bool {
	return v.SameValue(a, b) // strings by content, BigInts by value, numbers by bits, else identity
}

func hostSameValue(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	if sameValue(v, argAt(args, 0), argAt(args, 1)) {
		return value.Undefined, nil
	}
	return throwTest262(v, optMessage(v, args, 2,
		"Expected SameValue("+valueRepr(v, argAt(args, 0))+", "+valueRepr(v, argAt(args, 1))+") to be true"))
}

func hostNotSameValue(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	if !sameValue(v, argAt(args, 0), argAt(args, 1)) {
		return value.Undefined, nil
	}
	return throwTest262(v, optMessage(v, args, 2,
		"Expected SameValue("+valueRepr(v, argAt(args, 0))+", "+valueRepr(v, argAt(args, 1))+") to be false"))
}

// valueRepr renders val as its type category — "undefined", "null", "boolean", "number", "string",
// "object", "function", "symbol". Used in the default assertion-failure message so the assert_fail
// clusterer groups divergences by SHAPE (e.g. actual undefined vs expected string) without leaking
// test-specific values; the failing files themselves carry the concrete values for drill-down.
func valueRepr(v *jsruntime.VM, val value.Value) string {
	switch val {
	case value.Undefined:
		return "undefined"
	case value.Null:
		return "null"
	case value.True, value.False:
		return "boolean"
	}
	switch {
	case val.IsNumber():
		return "number"
	case val.IsFunction():
		return "function"
	case val.IsSymbol():
		return "symbol"
	case val.IsObjectLike():
		return "object"
	}
	if _, ok := v.StringContent(val); ok {
		return "string"
	}
	return "value"
}

// hostAssertCompareArray is assert.compareArray(actual, expected, message): it passes when the two
// array-likes have equal .length and SameValue at every index. (assert.compareArray moved into
// assert.js, which we skip in favour of Go builtins — so it must be provided here.)
func hostAssertCompareArray(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	actual, expected := argAt(args, 0), argAt(args, 1)
	if !actual.IsObjectLike() || !expected.IsObjectLike() {
		return throwTest262(v, optMessage(v, args, 2, "compareArray argument should not be primitive"))
	}
	al, el := arrayLikeLen(v, actual), arrayLikeLen(v, expected)
	equal := al == el
	for i := 0; equal && i < al; i++ {
		a, _ := v.GetProperty(actual, strconv.Itoa(i))
		e, _ := v.GetProperty(expected, strconv.Itoa(i))
		if !sameValue(v, a, e) {
			equal = false
		}
	}
	if equal {
		return value.Undefined, nil
	}
	return throwTest262(v, optMessage(v, args, 2, "arrays should have the same contents"))
}

// arrayLikeLen reads ToLength(v.length) as an int.
func arrayLikeLen(m *jsruntime.VM, v value.Value) int {
	n, _ := m.GetProperty(v, "length")
	l := int(m.ToNumber(n))
	if l < 0 {
		return 0
	}
	return l
}

// hostAssertThrows is assert.throws(expectedErrorConstructor, func, message): it runs func via the
// host→JS seam (jsruntime.Call) and passes only if func threw a value that is `instanceof` the expected
// constructor — no throw, or the wrong type, is a Test262Error. A non-JS-throw error (an engine
// fault) propagates unchanged.
func hostAssertThrows(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	ctor := argAt(args, 0)
	_, callErr := v.Call(argAt(args, 1), value.Undefined, nil)
	if callErr == nil {
		return throwTest262(v, optMessage(v, args, 2, "Expected a "+ctorName(v, ctor)+" but no exception was thrown"))
	}
	var te *jsruntime.ThrownError
	if !errors.As(callErr, &te) {
		return value.Undefined, callErr // engine fault, not a JS throw
	}
	ok, ierr := v.InstanceOf(te.Value, ctor)
	if ierr != nil {
		return value.Undefined, ierr
	}
	if !ok {
		return throwTest262(v, optMessage(v, args, 2, "Expected a "+ctorName(v, ctor)+" but a different error was thrown"))
	}
	return value.Undefined, nil
}

// ctorName reads an error constructor's prototype.name for assert.throws failure messages.
func ctorName(v *jsruntime.VM, ctor value.Value) string {
	if proto, _ := v.GetProperty(ctor, "prototype"); proto != value.Undefined {
		if n, _ := v.GetProperty(proto, "name"); n.IsString() {
			s, _ := v.StringContent(n)
			return s
		}
	}
	return "the expected error"
}

// hostIsPrimitive is the assert.js free helper isPrimitive(v): true unless v is an Object or
// Function (null/undefined/number/string/boolean/symbol/bigint are all primitive).
// hostPrint is the host `print` global (INTERPRETING.md). The runner captures outcomes through $DONE
// and the returned bucket, so printing would only interleave noise into the sweep output — the
// function exists to be referenceable, not to write anything.
func hostPrint(_ *jsruntime.VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, nil
}

// hostFormatIdentityFreeValue / hostFormatSimpleValue are the assert.js free helpers of the same
// names — a readable rendering of a value for an assertion message. Like isPrimitive/compareArray
// they are plain JS in the real assert.js, which this runner replaces with Go builtins, so a test
// that calls one directly (rather than through assert) needs it defined here.
//
// formatIdentityFreeValue returns undefined for anything with identity (objects, functions, symbols);
// formatSimpleValue falls back to ToString for those. assert.js guards that ToString with a try/catch
// for a throwing toString — this cannot, since jsruntime.ToString does not surface a throw. No corpus file
// formats an object through it.
func hostFormatIdentityFreeValue(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	s, ok := formatIdentityFree(v, argAt(args, 0))
	if !ok {
		return value.Undefined, nil
	}
	return v.AllocString(s)
}

func hostFormatSimpleValue(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	a := argAt(args, 0)
	if s, ok := formatIdentityFree(v, a); ok {
		return v.AllocString(s)
	}
	return v.AllocString(v.ToString(a))
}

func formatIdentityFree(v *jsruntime.VM, a value.Value) (string, bool) {
	switch {
	case a.IsString():
		q, err := json.Marshal(v.ToString(a)) // assert.js uses JSON.stringify
		if err != nil {
			return "", false
		}
		return string(q), true
	case a.IsBigInt() || a.IsBigIntConst():
		return v.ToString(a) + "n", true
	case a.IsNumber():
		if f := a.Number(); f == 0 && math.Signbit(f) {
			return "-0", true // isNegativeZero: String(-0) is "0"
		}
		return v.ToString(a), true
	case a.IsBool(), a == value.Undefined, a == value.Null:
		return v.ToString(a), true
	}
	return "", false
}

// hostIsNegativeZero is the assert.js free helper isNegativeZero(value).
func hostIsNegativeZero(_ *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	a := argAt(args, 0)
	if a.IsNumber() {
		if f := a.Number(); f == 0 && math.Signbit(f) {
			return value.True, nil
		}
	}
	return value.False, nil
}

func hostIsPrimitive(_ *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	if argAt(args, 0).IsObjectLike() {
		return value.False, nil
	}
	return value.True, nil
}

// hostCompareArray is the assert.js free helper compareArray(a, b): true when the two array-likes have
// equal .length and SameValue at every index. Unlike assert.compareArray it returns a boolean rather
// than throwing — tests use it as `assert(compareArray(ta, [..]))`.
func hostCompareArray(v *jsruntime.VM, _ value.Value, args []value.Value) (value.Value, error) {
	a, b := argAt(args, 0), argAt(args, 1)
	if !a.IsObjectLike() || !b.IsObjectLike() {
		return value.False, nil
	}
	if arrayLikeLen(v, a) != arrayLikeLen(v, b) {
		return value.False, nil
	}
	n := arrayLikeLen(v, a)
	for i := 0; i < n; i++ {
		av, _ := v.GetProperty(a, strconv.Itoa(i))
		bv, _ := v.GetProperty(b, strconv.Itoa(i))
		if !sameValue(v, av, bv) {
			return value.False, nil
		}
	}
	return value.True, nil
}

// hostDoNotEvaluate is $DONOTEVALUATE: reaching it means a statement that should have been
// rejected earlier ran, so it throws (as the JS harness does).
func hostDoNotEvaluate(v *jsruntime.VM, _ value.Value, _ []value.Value) (value.Value, error) {
	s, err := v.AllocString("Test262: This statement should not be evaluated.")
	if err != nil {
		return value.Undefined, err
	}
	return value.Undefined, &jsruntime.ThrownError{Value: s}
}
