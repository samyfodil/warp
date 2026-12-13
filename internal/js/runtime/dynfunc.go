package runtime

// The dynamic function constructors: Function / GeneratorFunction / AsyncFunction /
// AsyncGeneratorFunction (CreateDynamicFunction). `new Function(p1, …, pN, body)` joins the leading
// arguments as a parameter list and the last as the body, builds synthetic source, and compiles it as
// a function expression evaluated at GLOBAL scope (no access to the caller's locals). The result is a
// fresh function each call. Reuses the eval parse+compile+run path (evalSource returns the expression
// value — here, the function).

import (
	"strings"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// dynamicFunctionSource is the source name of the unit CreateDynamicFunction compiles.
const dynamicFunctionSource = "<Function>"

// createDynamicFunction implements CreateDynamicFunction for a given kind. prefix is the leading
// keywords ("function", "function*", "async function", "async function*").
//
// Step 19-20: "Let realmF be the current Realm Record. Let scope be realmF.[[GlobalEnv]]." The current
// realm inside a built-in is the CONSTRUCTOR's — 10.3.1 sets calleeContext's Realm to F.[[Realm]] —
// which callHost/Call already do via calleeRealmSwitch, so `new otherRealm.Function()` is already
// running with that realm loaded and the body compiles against its global. NOT newTarget's realm:
// newTarget only feeds step 18's GetPrototypeFromConstructor. fallback picks this kind's fallbackProto
// (step 9/10/11/12: %Function.prototype%, %GeneratorFunction.prototype%, %AsyncFunction.prototype%,
// %AsyncGeneratorFunction.prototype%) out of a realm snapshot, for that step.
func (vm *VM) createDynamicFunction(this value.Value, args []value.Value, prefix string, fallback func(realmFields) uint32) (value.Value, error) {
	params, body := "", ""
	if n := len(args); n > 0 {
		parts := make([]string, n-1)
		for i := 0; i < n-1; i++ {
			s, err := vm.toStringErr(args[i])
			if err != nil {
				return value.Undefined, err
			}
			parts[i] = s
		}
		params = strings.Join(parts, ",")
		b, err := vm.toStringErr(args[n-1])
		if err != nil {
			return value.Undefined, err
		}
		body = b
	}
	// The newlines match the spec (and isolate the body/params so neither can terminate the wrapper
	// early). The outer parens make it a function EXPRESSION whose completion value is the function.
	src := "(" + prefix + " anonymous(" + params + "\n) {\n" + body + "\n})"
	if vm.codeGenDisallowed[vm.globalObj] {
		var err error
		if src, err = vm.disallowedFunctionSource(src, args); err != nil {
			return value.Undefined, err
		}
	}
	e, ok := evalCacheGet(evalCacheKey{src: src, disabled: vm.disabled})
	if !ok {
		prog, perr := parser.Parse(dynamicFunctionSource, src, vm.ParseOptions()...)
		if perr != nil {
			return vm.throwSyntaxError(perr.Error()) // a bad params/body is a SyntaxError
		}
		a, cerr := compiler.Compile(prog)
		if cerr != nil {
			return vm.throwSyntaxError(cerr.Error())
		}
		e = &evalCacheEntry{art: a}
		evalCachePut(evalCacheKey{src: src, disabled: vm.disabled}, e)
	}
	// Do NOT re-derive the build realm from `this`.[[Prototype]]: `this` was made by construct() from
	// GetPrototypeFromConstructor(NEWTARGET, …), so its prototype names newTarget's realm, and steps 19-20
	// want the constructor's. With a cross-realm newTarget whose .prototype is not an object the two differ
	// (built-ins/{Function,GeneratorFunction,AsyncGeneratorFunction}/proto-from-ctor-realm-prototype.js).
	// calleeRealmSwitch has already loaded the right one.
	fn, rerr := vm.runArtFresh(e)
	if rerr != nil {
		return value.Undefined, rerr
	}
	if !fn.IsFunction() {
		return value.Undefined, vm.throwType("dynamic function did not produce a function")
	}
	// Step 18: SetPrototypeOf(F, GetPrototypeFromConstructor(newTarget, fallbackProto)). For `new Sub()`
	// (Sub extends Function) the result inherits Sub.prototype; a plain Function() keeps the default.
	if nt := vm.hostNewTarget; nt.IsFunction() {
		proto, perr := vm.getMemberValue(nt, vm.mustKey("prototype"))
		if perr != nil {
			return value.Undefined, perr
		}
		if proto.IsObjectLike() {
			vm.writeU32(fn.Ref(), value.ObjProtoOff, proto.Ref())
		} else {
			// Step 3.a of GetPrototypeFromConstructor: newTarget.prototype is not an Object, so the
			// fallbackProto comes from GetFunctionRealm(newTarget)'s realm. `Reflect.construct(
			// AsyncFunction, [], new other.Function())` with newTarget.prototype = undefined therefore
			// yields the OTHER realm's %AsyncFunction.prototype%, not the running realm's.
			// (built-ins/{AsyncFunction,AsyncGeneratorFunction,GeneratorFunction}/proto-from-ctor-realm.js)
			rp, rerr := vm.realmIntrinsicProto(nt, fallback)
			if rerr != nil {
				return value.Undefined, rerr
			}
			if rp != 0 {
				vm.writeU32(fn.Ref(), value.ObjProtoOff, rp)
			}
		}
	}
	return fn, nil
}

func hostFunctionCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createDynamicFunction(this, args, "function", func(rf realmFields) uint32 { return rf.funcProto })
}

func hostGeneratorFunctionCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createDynamicFunction(this, args, "function*", func(rf realmFields) uint32 { return rf.genFuncProto })
}

func hostAsyncFunctionCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createDynamicFunction(this, args, "async function", func(rf realmFields) uint32 { return rf.asyncFuncProto })
}

func hostAsyncGeneratorFunctionCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.createDynamicFunction(this, args, "async function*", func(rf realmFields) uint32 { return rf.asyncGenFuncProto })
}

// installFunctionFamilies builds the %GeneratorFunction% / %AsyncFunction% / %AsyncGeneratorFunction%
// intrinsic chains: each is a constructor (NOT a global — reachable via Object.getPrototypeOf of a
// function of that kind) whose .prototype is the instance prototype that generator/async/async-gen
// function objects inherit. Run late in InstallBuiltins (needs Function, the generator/async-gen
// prototypes, and the well-known symbols). newFunction reparents instances onto these.
func (vm *VM) installFunctionFamilies() error {
	funcCtor, err := vm.getMember(vm.globalBacking(), "Function")
	if err != nil || !funcCtor.IsFunction() {
		return err
	}
	// kind: ctorName, the %…FunctionPrototype% intrinsic the instances' .prototype inherits (0 = the
	// function kind has no .prototype, i.e. async), the host ctor, and the destination field.
	families := []struct {
		ctorName      string
		instanceProto func() *uint32 // where to store the new %…Function.prototype%
		dotProtoProto uint32         // %GeneratorPrototype% / %AsyncGeneratorPrototype% (0 for AsyncFunction)
		ctor          HostFunc
		tag           string
	}{
		{"GeneratorFunction", func() *uint32 { return &vm.genFuncProto }, vm.generatorProto, hostGeneratorFunctionCtor, "GeneratorFunction"},
		{"AsyncFunction", func() *uint32 { return &vm.asyncFuncProto }, 0, hostAsyncFunctionCtor, "AsyncFunction"},
		{"AsyncGeneratorFunction", func() *uint32 { return &vm.asyncGenFuncProto }, vm.asyncGenProto, hostAsyncGeneratorFunctionCtor, "AsyncGeneratorFunction"},
	}
	for _, f := range families {
		// %…Function.prototype% — the instance prototype. [[Prototype]] = %Function.prototype%.
		fproto, err := vm.newObject()
		if err != nil {
			return err
		}
		vm.writeU32(fproto.Ref(), value.ObjProtoOff, vm.funcProto)
		vm.shapeDemote(fproto.Ref())
		*f.instanceProto() = fproto.Ref()
		// The constructor. [[Prototype]] = %Function% (the Function ctor). name + length 1, not a global.
		ctor, err := vm.DefineHostFunc(f.ctor)
		if err != nil {
			return err
		}
		if err := vm.setFuncName(ctor.Ref(), f.ctorName); err != nil {
			return err
		}
		if err := vm.setFuncLength(ctor.Ref(), 1); err != nil {
			return err
		}
		vm.writeU32(ctor.Ref(), value.ObjProtoOff, funcCtor.Ref())
		// ctor.prototype = fproto. Unlike an ordinary constructor's, these intrinsics' prototype is
		// non-writable, non-enumerable AND non-configurable (flags 0). fproto.constructor = ctor.
		if err := vm.defineOwnProp(ctor.Ref(), vm.mustKey("prototype"), fproto, 0); err != nil {
			return err
		}
		if err := vm.defineOwnProp(fproto.Ref(), vm.mustKey("constructor"), ctor, value.PropConfigurable); err != nil {
			return err
		}
		if err := vm.setToStringTag(fproto.Ref(), f.tag); err != nil {
			return err
		}
		// fproto.prototype = the per-kind %…Prototype% (generator / async-gen instances inherit it);
		// AsyncFunction.prototype has no .prototype.
		if f.dotProtoProto != 0 {
			if err := vm.defineOwnProp(fproto.Ref(), vm.mustKey("prototype"), value.NewObject(f.dotProtoProto), value.PropConfigurable); err != nil {
				return err
			}
		}
	}
	// %GeneratorPrototype% / %AsyncGeneratorPrototype% (the per-instance object prototypes) get their own
	// @@toStringTag and a .constructor pointing at the %Generator% / %AsyncGenerator% intrinsic.
	for _, p := range []struct {
		proto, ctor uint32
		tag         string
	}{
		{vm.generatorProto, vm.genFuncProto, "Generator"},
		{vm.asyncGenProto, vm.asyncGenFuncProto, "AsyncGenerator"},
	} {
		if p.proto == 0 || p.ctor == 0 {
			continue
		}
		if err := vm.setToStringTag(p.proto, p.tag); err != nil {
			return err
		}
		if err := vm.defineOwnProp(p.proto, vm.mustKey("constructor"), value.NewObject(p.ctor), value.PropConfigurable); err != nil {
			return err
		}
	}
	return nil
}

// disallowedFunctionSource asks the code generation hook about src, the source a Function
// constructor built from args while the current realm disallows code generation from strings, as
// V8's CreateDynamicFunction does: code-like when every argument is.
func (vm *VM) disallowedFunctionSource(src string, args []value.Value) (string, error) {
	codeLike := true
	for _, a := range args {
		if !vm.codeLike(a) {
			codeLike = false
			break
		}
	}
	s, err := vm.AllocString(src)
	if err != nil {
		return "", err
	}
	code, ok, err := vm.validateDynamicSource(s, codeLike)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", vm.codeGenError()
	}
	return code, nil
}
