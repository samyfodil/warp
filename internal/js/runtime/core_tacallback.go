//go:build amd64 || arm64

package runtime

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// coreTACall makes callback c of a typed array method whose operands are region: the callback and
// thisArg are its first two arguments, the index is the call's state (the index plus two).
func (vm *VM) coreTACall(c coreout.Call, x, y value.Value, region []value.Value) (value.Value, error) {
	if c == coreout.CallTANumeric {
		f, err := vm.toNumberErr(y)
		return value.Number(f), err
	}
	if c == coreout.CallTAFilterTail {
		aux := vm.mem.ReadUint64(mem.HdrCoreArgs + 8)
		this := region[0]
		return vm.taFilterFrom(this, vm.typedArrayParts(this.Ref()), region[2], arg(region[2:], 1), uint32(y.Number()), uint32(aux),
			vm.typedArrayParts(x.Ref()), uint32(aux>>32))
	}
	if err := vm.poll(); err != nil {
		return value.Undefined, err
	}
	index := value.Number(float64(uint32(vm.mem.ReadUint64(mem.HdrCoreArgs)) - 2))
	cb, this := region[2], region[0]
	if c == coreout.CallTAReduce {
		argv, mark := vm.argTake(4)
		argv[0], argv[1], argv[2], argv[3] = x, y, index, this
		r, err := vm.Call(cb, value.Undefined, argv)
		vm.argRelease(mark)
		return r, err
	}
	r, err := vm.call3(cb, arg(region[2:], 1), y, index, this)
	if err != nil || c == coreout.CallTAEach {
		return r, err
	}
	if !vm.toBoolean(r) {
		if c == coreout.CallTAFilter {
			return value.Missing(0), nil
		}
		return value.False, nil
	}
	if c == coreout.CallTAFilter {
		return y, nil
	}
	return value.True, nil
}
