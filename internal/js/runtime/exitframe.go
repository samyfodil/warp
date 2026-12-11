package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// v8ExitFrameBuiltins are the builtins V8 runs as C++ (its CPP builtins, on an exit frame) or with no
// frame of their own (ASM, TFC), by the path they are reached at from the global object: "get " and
// "set " name an accessor's halves, and a %name% root an intrinsic. A legacy caller walk looks through
// their activations, where any other builtin's stops it: V8 runs its TFJ and Torque builtins as JS
// functions, strict ones.
//
// The list is V8 12.9's (node 23): node --allow-natives-syntax names each function reachable from the
// global with %DebugPrint ("- builtin: JsonParse"), classified by src/builtins/builtins-definitions.h.
var v8ExitFrameBuiltins = []string{
	"Object.prototype.__defineGetter__", "Object.prototype.__defineSetter__",
	"Object.prototype.__lookupGetter__", "Object.prototype.__lookupSetter__",
	"Object.prototype.propertyIsEnumerable", "get Object.prototype.__proto__",
	"set Object.prototype.__proto__", "Object.getOwnPropertyDescriptors", "Object.getOwnPropertySymbols",
	"Object.seal", "Object.defineProperties", "Object.defineProperty", "Object.freeze", "Object.isFrozen",
	"Object.isSealed", "Function", "Function.prototype", "get Function.prototype.arguments",
	"Function.prototype.apply", "Function.prototype.call", "Function.prototype.toString", "Array",
	"Array.prototype.fill", "Number.prototype.toExponential", "Number.prototype.toFixed",
	"Number.prototype.toPrecision", "Number.prototype.toLocaleString", "String.prototype.lastIndexOf",
	"String.prototype.localeCompare", "String.prototype.normalize", "String.prototype.toLocaleUpperCase",
	"String.prototype.toUpperCase", "String.fromCodePoint", "String.raw", "Symbol", "Symbol.for",
	"Symbol.keyFor", "Date", "Date.prototype.toString", "Date.prototype.toDateString",
	"Date.prototype.toTimeString", "Date.prototype.toISOString", "Date.prototype.toUTCString",
	"Date.prototype.setDate", "Date.prototype.setFullYear", "Date.prototype.setHours",
	"Date.prototype.setMilliseconds", "Date.prototype.setMinutes", "Date.prototype.setMonth",
	"Date.prototype.setSeconds", "Date.prototype.setTime", "Date.prototype.setUTCDate",
	"Date.prototype.setUTCFullYear", "Date.prototype.setUTCHours", "Date.prototype.setUTCMilliseconds",
	"Date.prototype.setUTCMinutes", "Date.prototype.setUTCMonth", "Date.prototype.setUTCSeconds",
	"Date.prototype.getYear", "Date.prototype.setYear", "Date.prototype.toJSON",
	"Date.prototype.toLocaleString", "Date.prototype.toLocaleDateString",
	"Date.prototype.toLocaleTimeString", "Date.now", "Date.parse", "Date.UTC", "RegExp.prototype.toString",
	"get RegExp.input", "set RegExp.input", "get RegExp.$_", "set RegExp.$_", "get RegExp.lastMatch",
	"set RegExp.lastMatch", "get RegExp.$&", "set RegExp.$&", "get RegExp.lastParen",
	"set RegExp.lastParen", "get RegExp.$+", "set RegExp.$+", "get RegExp.leftContext",
	"set RegExp.leftContext", "get RegExp.$`", "set RegExp.$`", "get RegExp.rightContext",
	"set RegExp.rightContext", "get RegExp.$'", "set RegExp.$'", "get RegExp.$1", "set RegExp.$1",
	"get RegExp.$2", "set RegExp.$2", "get RegExp.$3", "set RegExp.$3", "get RegExp.$4", "set RegExp.$4",
	"get RegExp.$5", "set RegExp.$5", "get RegExp.$6", "set RegExp.$6", "get RegExp.$7", "set RegExp.$7",
	"get RegExp.$8", "set RegExp.$8", "get RegExp.$9", "set RegExp.$9", "Error",
	"Error.prototype.toString", "Error.captureStackTrace", "EvalError", "RangeError", "ReferenceError",
	"SyntaxError", "TypeError", "URIError", "JSON.parse", "JSON.stringify", "JSON.rawJSON",
	"JSON.isRawJSON", "Intl.getCanonicalLocales", "Intl.supportedValuesOf", "Intl.DateTimeFormat",
	"Intl.DateTimeFormat.prototype.resolvedOptions", "Intl.DateTimeFormat.prototype.formatToParts",
	"get Intl.DateTimeFormat.prototype.format", "Intl.DateTimeFormat.prototype.formatRange",
	"Intl.DateTimeFormat.prototype.formatRangeToParts", "Intl.DateTimeFormat.supportedLocalesOf",
	"Intl.NumberFormat", "Intl.NumberFormat.prototype.resolvedOptions",
	"Intl.NumberFormat.prototype.formatToParts", "get Intl.NumberFormat.prototype.format",
	"Intl.NumberFormat.prototype.formatRange", "Intl.NumberFormat.prototype.formatRangeToParts",
	"Intl.NumberFormat.supportedLocalesOf", "Intl.Collator", "Intl.Collator.prototype.resolvedOptions",
	"get Intl.Collator.prototype.compare", "Intl.Collator.supportedLocalesOf", "Intl.PluralRules",
	"Intl.PluralRules.prototype.resolvedOptions", "Intl.PluralRules.prototype.select",
	"Intl.PluralRules.prototype.selectRange", "Intl.PluralRules.supportedLocalesOf",
	"Intl.RelativeTimeFormat", "Intl.RelativeTimeFormat.prototype.resolvedOptions",
	"Intl.RelativeTimeFormat.prototype.format", "Intl.RelativeTimeFormat.prototype.formatToParts",
	"Intl.RelativeTimeFormat.supportedLocalesOf", "Intl.ListFormat",
	"Intl.ListFormat.prototype.resolvedOptions", "Intl.ListFormat.supportedLocalesOf", "Intl.Locale",
	"Intl.Locale.prototype.toString", "Intl.Locale.prototype.maximize", "Intl.Locale.prototype.minimize",
	"get Intl.Locale.prototype.language", "get Intl.Locale.prototype.script",
	"get Intl.Locale.prototype.region", "get Intl.Locale.prototype.baseName",
	"get Intl.Locale.prototype.calendar", "get Intl.Locale.prototype.caseFirst",
	"get Intl.Locale.prototype.collation", "get Intl.Locale.prototype.firstDayOfWeek",
	"get Intl.Locale.prototype.hourCycle", "get Intl.Locale.prototype.numeric",
	"get Intl.Locale.prototype.numberingSystem", "get Intl.Locale.prototype.calendars",
	"get Intl.Locale.prototype.collations", "get Intl.Locale.prototype.hourCycles",
	"get Intl.Locale.prototype.numberingSystems", "get Intl.Locale.prototype.textInfo",
	"get Intl.Locale.prototype.timeZones", "get Intl.Locale.prototype.weekInfo", "Intl.DisplayNames",
	"Intl.DisplayNames.prototype.resolvedOptions", "Intl.DisplayNames.prototype.of",
	"Intl.DisplayNames.supportedLocalesOf", "Intl.Segmenter", "Intl.Segmenter.prototype.resolvedOptions",
	"Intl.Segmenter.prototype.segment", "Intl.Segmenter.supportedLocalesOf", "Intl.DurationFormat",
	"Intl.DurationFormat.prototype.resolvedOptions", "Intl.DurationFormat.prototype.format",
	"Intl.DurationFormat.prototype.formatToParts", "Intl.DurationFormat.supportedLocalesOf", "ArrayBuffer",
	"ArrayBuffer.prototype.slice", "ArrayBuffer.prototype.resize", "ArrayBuffer.prototype.transfer",
	"ArrayBuffer.prototype.transferToFixedLength", "Atomics.isLockFree", "Atomics.wait",
	"Atomics.waitAsync", "Atomics.notify", "DataView", "Map.prototype.clear", "BigInt",
	"BigInt.prototype.toLocaleString", "BigInt.prototype.toString", "BigInt.prototype.valueOf",
	"BigInt.asUintN", "BigInt.asIntN", "Set.prototype.clear", "Reflect.defineProperty", "Reflect.apply",
	"Reflect.construct", "Reflect.ownKeys", "Reflect.set", "FinalizationRegistry.prototype.unregister",
	"decodeURI", "decodeURIComponent", "encodeURI", "encodeURIComponent", "escape", "unescape", "eval",
	"SharedArrayBuffer", "get SharedArrayBuffer.prototype.byteLength", "SharedArrayBuffer.prototype.slice",
	"SharedArrayBuffer.prototype.grow", "get %TypedArray%.prototype.buffer",
	"%TypedArray%.prototype.copyWithin", "%TypedArray%.prototype.fill", "%TypedArray%.prototype.includes",
	"%TypedArray%.prototype.indexOf", "%TypedArray%.prototype.lastIndexOf",
	"%TypedArray%.prototype.reverse", "%GeneratorFunction.prototype%.constructor",
	"%AsyncGeneratorFunction.prototype%.constructor", "%AsyncFunction.prototype%.constructor",
}

// markExitFrameBuiltins flags the running realm's v8ExitFrameBuiltins (FuncFlagExitFrame).
func (vm *VM) markExitFrameBuiltins() error {
	for _, path := range v8ExitFrameBuiltins {
		fn, err := vm.builtinAt(path)
		if err != nil {
			return err
		}
		if !fn.IsFunction() {
			continue
		}
		if cell := vm.objInternal(fn.Ref()); vm.builtinFrameCell(cell) {
			vm.writeU32(cell, value.FuncFlagsOff, vm.readU32(cell, value.FuncFlagsOff)|value.FuncFlagExitFrame)
		}
	}
	return nil
}

// v8StackNames are the builtins V8 names the frame of by Builtins::NameForStackTrace, by path: the
// frame shows that name alone, whatever the receiver.
func v8StackNames() map[string]string {
	names := map[string]string{
		"String.prototype.indexOf":           "String.indexOf",
		"String.prototype.toLowerCase":       "String.toLowerCase",
		"String.prototype.toLocaleLowerCase": "String.toLocaleLowerCase",
	}
	for _, t := range dvTypes {
		for _, verb := range []string{"get", "set"} {
			path := "DataView.prototype." + verb + t.name
			names[path] = path
		}
	}
	return names
}

// nameStackBuiltins notes the names v8StackNames gives builtins, by their host-table entries.
func (vm *VM) nameStackBuiltins() error {
	for path, name := range v8StackNames() {
		fn, err := vm.builtinAt(path)
		if err != nil {
			return err
		}
		if !fn.IsFunction() {
			continue
		}
		if cell := vm.objInternal(fn.Ref()); vm.builtinFrameCell(cell) {
			if vm.hostStackNames == nil {
				vm.hostStackNames = map[uint32]string{}
			}
			vm.hostStackNames[vm.readU32(cell, value.FuncTargetOff)] = name
		}
	}
	return nil
}

// builtinStackName is the name v8StackNames gives the function of builtin frame f.
func (vm *VM) builtinStackName(f traceFrame) (string, bool) {
	if f.flags&frameBuiltin == 0 || !f.fnObj.IsFunction() || len(vm.hostStackNames) == 0 {
		return "", false
	}
	cell := vm.objInternal(f.fnObj.Ref())
	if !vm.builtinFrameCell(cell) {
		return "", false
	}
	name, ok := vm.hostStackNames[vm.readU32(cell, value.FuncTargetOff)]
	return name, ok
}

// builtinAt is the function at path as v8ExitFrameBuiltins names it, undefined when there is none.
func (vm *VM) builtinAt(path string) (value.Value, error) {
	half, rest, accessor := strings.Cut(path, " ")
	if !accessor {
		rest = half
	}
	keys := strings.Split(rest, ".")
	v := value.NewObject(vm.globalObj)
	if strings.HasPrefix(keys[0], "%") {
		root := vm.intrinsicRoot(keys[0])
		if root == 0 {
			return value.Undefined, nil
		}
		v, keys = vm.refValue(root), keys[1:]
	}
	if accessor {
		keys = keys[:len(keys)-1]
	}
	for _, key := range keys {
		if !v.IsObjectLike() {
			return value.Undefined, nil
		}
		var err error
		if v, err = vm.getMember(v.Ref(), key); err != nil {
			return value.Undefined, err
		}
	}
	if !accessor || !v.IsObjectLike() {
		return v, nil
	}
	k, err := vm.internPropKey(rest[strings.LastIndexByte(rest, '.')+1:])
	if err != nil {
		return value.Undefined, err
	}
	eCell, eOff, flags, found := vm.ownEntry(v.Ref(), k)
	if !found || flags&value.PropAccessor == 0 {
		return value.Undefined, nil
	}
	acc := vm.entryPayload(eCell, eOff)
	if half == "get" {
		return vm.accessorGetter(acc), nil
	}
	return vm.accessorSetter(acc), nil
}

// intrinsicRoot is the object a v8ExitFrameBuiltins path names by its %name% root.
func (vm *VM) intrinsicRoot(name string) uint32 {
	switch name {
	case "%TypedArray%":
		return vm.typedArrayCtor
	case "%GeneratorFunction.prototype%":
		return vm.genFuncProto
	case "%AsyncFunction.prototype%":
		return vm.asyncFuncProto
	case "%AsyncGeneratorFunction.prototype%":
		return vm.asyncGenFuncProto
	}
	return 0
}
