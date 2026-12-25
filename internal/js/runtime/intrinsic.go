package runtime

import "github.com/samyfodil/warp/internal/value"

// Intrinsic is the current realm's intrinsic name (V8's v8::Intrinsic): "ArrayPrototype",
// "AsyncIteratorPrototype", "ErrorPrototype", "IteratorPrototype" or "ArrayProto_values"; and
// "AsyncFunctionPrototype", "AsyncGeneratorFunctionPrototype", "GeneratorFunctionPrototype" and
// "GeneratorPrototype", %AsyncFunction.prototype%, %AsyncGeneratorFunction.prototype%,
// %GeneratorFunction.prototype% and %GeneratorPrototype%, which V8 keeps in its native context.
func (vm *VM) Intrinsic(name string) (value.Value, bool) {
	var ref uint32
	switch name {
	case "ArrayPrototype":
		ref = vm.arrayProto
	case "AsyncIteratorPrototype":
		ref = vm.asyncIteratorProto
	case "ErrorPrototype":
		ref = vm.errProtos["Error"]
	case "IteratorPrototype":
		ref = vm.iteratorProto
	case "AsyncFunctionPrototype":
		ref = vm.asyncFuncProto
	case "AsyncGeneratorFunctionPrototype":
		ref = vm.asyncGenFuncProto
	case "GeneratorFunctionPrototype":
		ref = vm.genFuncProto
	case "GeneratorPrototype":
		ref = vm.generatorProto
	case "ArrayProto_values":
		return vm.arrayValuesFn, vm.arrayValuesFn.IsObjectLike()
	}
	if ref == 0 {
		return value.Undefined, false
	}
	return value.NewObject(ref), true
}
