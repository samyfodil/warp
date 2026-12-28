package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/regexp2"
	"github.com/samyfodil/warp/internal/value"
)

// Feature is a language feature a VM can be made without, as V8 leaves one out behind its flag: a
// host that must behave as an engine of an older version (node, on its V8) turns off what that
// version did not ship.
type Feature uint64

// The features WithoutFeatures can leave out, each named for its V8 flag.
const (
	// FeatureTemporal (--harmony-temporal): Temporal and Date.prototype.toTemporalInstant.
	FeatureTemporal Feature = 1 << iota
	// FeatureShadowRealm (--harmony-shadow-realm): ShadowRealm.
	FeatureShadowRealm
	// FeatureExplicitResourceManagement (--js-explicit-resource-management): using and await using,
	// DisposableStack, AsyncDisposableStack, SuppressedError, %IteratorPrototype%[@@dispose] and
	// %AsyncIteratorPrototype%[@@asyncDispose].
	FeatureExplicitResourceManagement
	// FeatureFloat16Array (--js-float16array): Float16Array, Math.f16round, DataView getFloat16 and
	// setFloat16.
	FeatureFloat16Array
	// FeatureErrorIsError (--js-error-iserror): Error.isError.
	FeatureErrorIsError
	// FeatureAtomicsPause (--js-atomics-pause): Atomics.pause.
	FeatureAtomicsPause
	// FeatureIteratorSequencing (--js-iterator-sequencing): Iterator.concat.
	FeatureIteratorSequencing
	// FeatureJointIteration: Iterator.zip and Iterator.zipKeyed.
	FeatureJointIteration
	// FeatureMathSumPrecise (--js-sum-precise): Math.sumPrecise.
	FeatureMathSumPrecise
	// FeaturePromiseAllKeyed: Promise.allKeyed and Promise.allSettledKeyed.
	FeaturePromiseAllKeyed
	// FeatureRegExpEscape (--js-regexp-escape): RegExp.escape.
	FeatureRegExpEscape
	// FeatureUint8ArrayBase64 (--js-base-64): Uint8Array.fromBase64 and fromHex, and its prototype's
	// toBase64, toHex, setFromBase64 and setFromHex.
	FeatureUint8ArrayBase64
	// FeatureImmutableArrayBuffer (--js-immutable-arraybuffer): ArrayBuffer.prototype's
	// transferToImmutable, sliceToImmutable and immutable.
	FeatureImmutableArrayBuffer
	// FeatureUpsert (--js-upsert): Map and WeakMap getOrInsert and getOrInsertComputed.
	FeatureUpsert
	// FeatureIntlLocaleInfoFunctions (--harmony-intl-locale-info-func): Intl.Locale.prototype's
	// getCalendars, getCollations, getHourCycles, getNumberingSystems, getTextInfo, getTimeZones and
	// getWeekInfo. Without it the locale info is the getters calendars, collations, ... V8 shipped
	// before them.
	FeatureIntlLocaleInfoFunctions
	// FeatureIntlLocaleVariants: Intl.Locale.prototype.variants.
	FeatureIntlLocaleVariants
	// FeatureErrorStackAccessor (the error-stack-accessor proposal): stack is an accessor on
	// Error.prototype. Without it every error gets V8's own unnamed stack accessor, its first property,
	// the one Error.captureStackTrace installs.
	FeatureErrorStackAccessor
	// FeatureStdMathPow (--use-std-math-pow): Math.pow and ** compute the C library's pow, glibc's
	// as this machine's build of it computes it. Without it they compute V8's own (fdlibm's), the
	// only one V8 had before 13.
	FeatureStdMathPow
	// FeatureIteratorHelpers (--harmony-iterator-helpers): Iterator, and %IteratorPrototype%'s map,
	// filter, take, drop, flatMap, reduce, toArray, forEach, some, every, find, constructor and
	// @@toStringTag.
	FeatureIteratorHelpers
	// FeatureSetMethods (--harmony-set-methods): Set.prototype's union, intersection, difference,
	// symmetricDifference, isSubsetOf, isSupersetOf and isDisjointFrom.
	FeatureSetMethods
	// FeaturePromiseTry (--js-promise-try): Promise.try.
	FeaturePromiseTry
	// FeatureIntlDurationFormat (--harmony-intl-duration-format): Intl.DurationFormat.
	FeatureIntlDurationFormat
	// FeatureImportAttributes (--harmony-import-attributes): an import or export's with clause and
	// import()'s options argument.
	FeatureImportAttributes
	// FeatureRegExpModifiers (--js-regexp-modifiers): a regular expression's (?ims-ims:...) groups.
	FeatureRegExpModifiers
	// FeatureRegExpDuplicateNamedGroups (--js-regexp-duplicate-named-groups): one name on captures
	// in different alternatives of a regular expression.
	FeatureRegExpDuplicateNamedGroups
	// FeatureSourcePhaseImports (--js-source-phase-imports): import source x from "m" and
	// import.source().
	FeatureSourcePhaseImports
	// FeatureImportDefer (--js-defer-import-eval, which V8 12.9 does not have): import defer * as x
	// from "m" and import.defer().
	FeatureImportDefer
	// FeatureFunctionNames: stack traces name functions as V8 13.6 does. A method call on a function
	// receiver is typed by the function's debug name ("F.thrower", "Array.from"), and an object by
	// the debug name of the function that made it, a "name" redefined to a string included. Without
	// it they are named as V8 12.9 names them: a function receiver is typed by its constructor's name
	// ("Function.from") in CallSite.getTypeName, and by its debug name in the trace's text only for a
	// class constructor; an object by the compiled name of the function that made it; and a "name"
	// the lookup finds on a function's prototype chain that is a function's own first one (12.9's
	// native accessor) does not name it.
	FeatureFunctionNames
)

// WithoutFeatures makes a VM without the features f names: their builtins are not there and their
// syntax is a syntax error, and what one changes of a builtin's answer is as before it.
func WithoutFeatures(f Feature) Option { return func(vm *VM) { vm.disabled |= f } }

// SetWithoutFeatures makes f the features the realms made and the code parsed from now on are
// without, in place of WithoutFeatures's, as V8 reads its flags as it makes a context and as it
// parses: a realm made before keeps what it has.
func (vm *VM) SetWithoutFeatures(f Feature) { vm.disabled = f }

// featureOn reports whether the VM has f.
func (vm *VM) featureOn(f Feature) bool { return vm.disabled&f == 0 }

// pow is x**y as the VM computes it, Math.pow's and the ** operator's.
func (vm *VM) pow(x, y float64) float64 {
	// ** in machine code runs the MathPow kernel, which hands off until the math table is pinned;
	// a pin that fails leaves it handing off.
	if vm.mem.ReadUint64(mem.HdrMathTab) == 0 {
		vm.mem.PinTable(value.TagHandlers, fdlibm.Table(), mem.HdrMathTab)
	}
	if vm.featureOn(FeatureStdMathPow) {
		return value.Pow(x, y)
	}
	return fdlibm.LegacyPow(x, y)
}

// legacyPowFlag is mem.HdrLegacyPow's byte for the VM.
func (vm *VM) legacyPowFlag() uint8 {
	if vm.featureOn(FeatureStdMathPow) {
		return 0
	}
	return 1
}

// featureProp is a builtin property a feature brings: key on the object path names, from the
// realm's global ("Math", "Date.prototype"), or one of the intrinsics no global reaches
// ("%AsyncIteratorPrototype%"). A key "@@name" is the well-known symbol Symbol.name.
type featureProp struct {
	path, key string
}

var featureProps = map[Feature][]featureProp{
	FeatureTemporal:    {{"", "Temporal"}, {"Date.prototype", "toTemporalInstant"}},
	FeatureShadowRealm: {{"", "ShadowRealm"}},
	FeatureExplicitResourceManagement: {{"", "DisposableStack"}, {"", "AsyncDisposableStack"}, {"", "SuppressedError"},
		{"Iterator.prototype", "@@dispose"}, {"%AsyncIteratorPrototype%", "@@asyncDispose"}},
	FeatureFloat16Array: {{"", "Float16Array"}, {"Math", "f16round"}, {"DataView.prototype", "getFloat16"},
		{"DataView.prototype", "setFloat16"}},
	FeatureErrorIsError:       {{"Error", "isError"}},
	FeatureAtomicsPause:       {{"Atomics", "pause"}},
	FeatureIteratorSequencing: {{"Iterator", "concat"}},
	FeatureJointIteration:     {{"Iterator", "zip"}, {"Iterator", "zipKeyed"}},
	FeatureMathSumPrecise:     {{"Math", "sumPrecise"}},
	FeaturePromiseAllKeyed:    {{"Promise", "allKeyed"}, {"Promise", "allSettledKeyed"}},
	FeatureRegExpEscape:       {{"RegExp", "escape"}},
	FeatureUint8ArrayBase64: {{"Uint8Array", "fromBase64"}, {"Uint8Array", "fromHex"}, {"Uint8Array.prototype", "toBase64"},
		{"Uint8Array.prototype", "toHex"}, {"Uint8Array.prototype", "setFromBase64"}, {"Uint8Array.prototype", "setFromHex"}},
	FeatureImmutableArrayBuffer: {{"ArrayBuffer.prototype", "transferToImmutable"}, {"ArrayBuffer.prototype", "sliceToImmutable"},
		{"ArrayBuffer.prototype", "immutable"}},
	FeatureUpsert: {{"Map.prototype", "getOrInsert"}, {"Map.prototype", "getOrInsertComputed"},
		{"WeakMap.prototype", "getOrInsert"}, {"WeakMap.prototype", "getOrInsertComputed"}},
	FeatureIntlLocaleVariants: {{"Intl.Locale.prototype", "variants"}},
	FeatureErrorStackAccessor: {{"Error.prototype", "stack"}},
	FeatureIteratorHelpers: {{"", "Iterator"}, {"%IteratorPrototype%", "map"}, {"%IteratorPrototype%", "filter"},
		{"%IteratorPrototype%", "take"}, {"%IteratorPrototype%", "drop"}, {"%IteratorPrototype%", "flatMap"},
		{"%IteratorPrototype%", "reduce"}, {"%IteratorPrototype%", "toArray"}, {"%IteratorPrototype%", "forEach"},
		{"%IteratorPrototype%", "some"}, {"%IteratorPrototype%", "every"}, {"%IteratorPrototype%", "find"},
		{"%IteratorPrototype%", "constructor"}, {"%IteratorPrototype%", "@@toStringTag"}},
	FeatureSetMethods: {{"Set.prototype", "union"}, {"Set.prototype", "intersection"}, {"Set.prototype", "difference"},
		{"Set.prototype", "symmetricDifference"}, {"Set.prototype", "isSubsetOf"}, {"Set.prototype", "isSupersetOf"},
		{"Set.prototype", "isDisjointFrom"}},
	FeaturePromiseTry:         {{"Promise", "try"}},
	FeatureIntlDurationFormat: {{"Intl", "DurationFormat"}},
}

// removeDisabledFeatures deletes, from the realm installBuiltins is building, the properties of the
// features the VM was made without. It runs once every builtin exists and before the intrinsic
// captures and protectors are armed, and so before any script can see them: a feature off is as if it
// had never been installed.
func (vm *VM) removeDisabledFeatures() error {
	if vm.disabled == 0 {
		return nil
	}
	for f, props := range featureProps {
		if vm.featureOn(f) {
			continue
		}
		for _, p := range props {
			obj, ok := vm.featureObject(p.path)
			if !ok {
				continue
			}
			keyRef, err := vm.featureKey(p.key)
			if err != nil {
				return err
			}
			vm.deleteProp(obj, keyRef)
		}
	}
	if !vm.featureOn(FeatureIntlLocaleInfoFunctions) {
		return vm.localeInfoGetters()
	}
	return nil
}

// featureRemoved reports whether removeDisabledFeatures deleted the property key of the object at path.
func (vm *VM) featureRemoved(path, key string) bool {
	for f, props := range featureProps {
		if vm.featureOn(f) {
			continue
		}
		for _, p := range props {
			if p.path == path && p.key == key {
				return true
			}
		}
	}
	return false
}

// featureObject resolves a featureProp path in the current realm: own data properties from the
// global, or from an intrinsic (%Name%, intrinsicObject).
func (vm *VM) featureObject(path string) (uint32, bool) {
	obj := vm.globalObj
	if len(path) > 1 && path[0] == '%' {
		end := strings.IndexByte(path[1:], '%') + 2
		if end == 1 {
			return 0, false
		}
		if obj = vm.intrinsicObject(path[:end]); obj == 0 {
			return 0, false
		}
		path = strings.TrimPrefix(path[end:], ".")
	}
	if path == "" {
		return obj, obj != 0
	}
	for start := 0; start <= len(path); {
		end := start
		for end < len(path) && path[end] != '.' {
			end++
		}
		v, ok := vm.ownDataValue(obj, path[start:end])
		if !ok || !v.IsObjectLike() {
			return 0, false
		}
		obj = v.Ref()
		start = end + 1
	}
	return obj, true
}

func (vm *VM) featureKey(key string) (uint32, error) {
	if len(key) > 2 && key[:2] == "@@" {
		sym, err := vm.wellKnownSymbol(key[2:])
		if err != nil {
			return 0, err
		}
		return sym.Ref(), nil
	}
	return vm.internPropKey(key)
}

// localeInfoGetters puts V8's getters in the place of the locale info functions: calendars, ... each
// returning what its getX function does.
func (vm *VM) localeInfoGetters() error {
	proto, ok := vm.featureObject("Intl.Locale.prototype")
	if !ok {
		return nil
	}
	for _, g := range []struct {
		name string
		fn   HostFunc
	}{{"calendars", hostLocaleGetCalendars}, {"collations", hostLocaleGetCollations}, {"hourCycles", hostLocaleGetHourCycles},
		{"numberingSystems", hostLocaleGetNumberingSystems}, {"textInfo", hostLocaleGetTextInfo},
		{"timeZones", hostLocaleGetTimeZones}, {"weekInfo", hostLocaleGetWeekInfo}} {
		method := "get" + string(g.name[0]-'a'+'A') + g.name[1:]
		keyRef, err := vm.internPropKey(method)
		if err != nil {
			return err
		}
		vm.deleteProp(proto, keyRef)
		fn, brand := g.fn, "Intl.Locale.prototype."+g.name
		getter := func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
			if _, err := vm.thisLocale(this, brand); err != nil {
				return value.Undefined, err
			}
			return fn(vm, this, args)
		}
		if err := vm.installGetter(proto, g.name, getter); err != nil {
			return err
		}
	}
	return nil
}

// ParseOptions are the parser options the VM's features call for: a parse of its code accepts the
// syntax it has and no other.
func (vm *VM) ParseOptions() []parser.Option { return ParseOptionsWithout(vm.disabled) }

// ParseOptionsWithout are the parser options of a VM without the features disabled.
func ParseOptionsWithout(disabled Feature) []parser.Option {
	s := syntaxWithout(disabled)
	if s == 0 {
		return nil
	}
	return []parser.Option{parser.Without(s)}
}

// syntaxWithout is the syntax a VM without the features disabled does not have.
func syntaxWithout(disabled Feature) ast.Syntax {
	var s ast.Syntax
	for _, f := range []struct {
		feature Feature
		syntax  ast.Syntax
	}{{FeatureExplicitResourceManagement, ast.SyntaxUsing}, {FeatureImportAttributes, ast.SyntaxImportAttributes},
		{FeatureRegExpModifiers, ast.SyntaxRegExpModifiers},
		{FeatureRegExpDuplicateNamedGroups, ast.SyntaxRegExpDuplicateNamedGroups},
		{FeatureSourcePhaseImports, ast.SyntaxSourcePhaseImports}, {FeatureImportDefer, ast.SyntaxImportDefer}} {
		if disabled&f.feature != 0 {
			s |= f.syntax
		}
	}
	return s
}

// regExpWithout is the pattern syntax the RegExp constructor of a VM without the features disabled
// leaves out.
func regExpWithout(disabled Feature) regexp2.Without {
	var w regexp2.Without
	if disabled&FeatureRegExpModifiers != 0 {
		w |= regexp2.WithoutModifiers
	}
	if disabled&FeatureRegExpDuplicateNamedGroups != 0 {
		w |= regexp2.WithoutDuplicateNamedGroups
	}
	return w
}

// DisabledFeatures are the features the VM is without now.
func (vm *VM) DisabledFeatures() Feature { return vm.disabled }
