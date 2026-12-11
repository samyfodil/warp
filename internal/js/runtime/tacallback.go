package runtime

import "github.com/samyfodil/warp/internal/value"

// The callback-taking %TypedArray%.prototype methods that are the Array methods run on a typed array
// receiver: ValidateTypedArray first, then the shared iteration. Each is a function of its own that
// calls the Array method directly, so that a whole call from machine code (core.go) passes its
// arguments without them escaping.

func hostTAforEach(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "forEach")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayForEach(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAsome(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "some")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArraySome(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAevery(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "every")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayEvery(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAfind(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "find")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayFind(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAfindIndex(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "findIndex")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayFindIndex(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAfindLast(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "findLast")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayFindLast(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAfindLastIndex(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "findLastIndex")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayFindLastIndex(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAreduce(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "reduce")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayReduce(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAreduceRight(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "reduceRight")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayReduceRight(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}
