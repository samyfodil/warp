package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// hostRegExpCompile is Annex B's RegExp.prototype.compile(pattern, flags) (B.2.4.1), as V8 runs it:
// any RegExp receiver, a subclass's or another realm's too. The receiver gets the new pattern and
// flags, then lastIndex 0 through a [[Set]] that throws when it fails.
func hostRegExpCompile(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if _, ok := vm.regExpInternal(this); !ok {
		return value.Undefined, vm.throwType("Method RegExp.prototype.compile called on incompatible receiver " + vm.NoSideEffectsToString(this))
	}
	pattern, flagsArg := arg(args, 0), arg(args, 1)
	var source, flags string
	if cell, ok := vm.regExpInternal(pattern); ok {
		if flagsArg != value.Undefined {
			return value.Undefined, vm.throwType("Cannot supply flags when constructing one RegExp from another")
		}
		source = vm.strContentBE(vm.readU32(cell, value.ReSourceOff))
		flags = regExpFlagsString(vm.readU32(cell, value.ReFlagsOff))
	} else {
		var err error
		if pattern != value.Undefined {
			if source, err = vm.toStringInline(pattern); err != nil {
				return value.Undefined, err
			}
		}
		if flagsArg != value.Undefined {
			if flags, err = vm.toStringInline(flagsArg); err != nil {
				return value.Undefined, err
			}
		}
	}
	bits, slot, err := vm.regExpValidate(source, flags)
	if err != nil {
		return value.Undefined, err
	}
	cell, err := vm.mem.Alloc(value.TagRegExp, value.ReBodySize) // a fresh cell: another RegExp may share the old one
	if err != nil {
		return value.Undefined, err
	}
	sv, err := vm.AllocString(source)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(uint32(cell), value.ReSourceOff, sv.Ref())
	vm.writeU32(uint32(cell), value.ReFlagsOff, bits)
	vm.writeU32(uint32(cell), value.ReProgOff, slot)
	vm.setObjInternal(this.Ref(), uint32(mem.Ref(cell)))
	return this, vm.setRegExpLastIndex(this, value.Number(0))
}
