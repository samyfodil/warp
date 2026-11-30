package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// An osrFrame is a bytecode activation a hot loop moved onto baseline code (osrEnter), and the call
// record the native sentinel in its frame stands in for.
type osrFrame struct {
	frame mem.Ref
	rec   [2]uint64
}

// backEdgeHot counts a loop back edge of the current module's function fn under WithJIT and reports
// whether that made the function hot.
func (vm *VM) backEdgeHot(fn int) bool {
	return vm.jitTick(int(vm.modules[vm.curMid].fnBase) + fn)
}

// osrEnter moves the activation of the current module's function fn, in frame, the top frame, onto
// its baseline code at instruction ip, the target of a hot loop's back edge, and runs it there until
// it returns or throws past the frame. The frames share one layout: the move grows the frame to the
// code's size and puts a native sentinel in place of its call record, which it restores after. It
// reports false, running nothing, when the function has no baseline code or the frame cannot take it:
// a generator's heap frame stays, and the generators born after the link run the code.
func (vm *VM) osrEnter(frame mem.Ref, fn, ip int) (value.Value, bool, error) {
	idx := int(vm.fnRef(vm.curMid, uint32(fn)))
	f := vm.nativeFn(idx)
	if f == nil {
		f = vm.baselineLink(idx)
	}
	if f == nil || !vm.inStack(frame) || !vm.mem.GrowTopFrame(frame, f.Code.FrameSlots()) {
		return value.Undefined, false, nil
	}
	recAt := frame + regBase + mem.Ref(f.NumRegs)*mem.SlotSize
	vm.osrFrames = append(vm.osrFrames, osrFrame{frame: frame, rec: vm.mem.ReadSlot(recAt)})
	vm.writeNativeSentinelRecord(frame, f.NumRegs)
	hbase := vm.frameHandlerBase(frame)
	vm.lastRanNative = true
	vm.osrEntries++
	res, err := vm.driveNativeFrom(frame, frame, idx, hbase, int(f.Offsets[ip]))
	vm.mem.WriteSlot(recAt, vm.osrFrames[len(vm.osrFrames)-1].rec)
	vm.osrFrames = vm.osrFrames[:len(vm.osrFrames)-1]
	vm.setHandlerSP(hbase)
	return res, true, err
}

// frameHandlerBase is the handler stack's depth below the records of frame, the top frame.
func (vm *VM) frameHandlerBase(frame mem.Ref) uint32 {
	sp := vm.handlerSP()
	for sp > 0 && mem.Ref(vm.handlerFrameAt(sp-1)) == frame {
		sp--
	}
	return sp
}

// osrRecord is the bytecode call record of frame when a hot loop moved it onto baseline code.
func (vm *VM) osrRecord(frame mem.Ref) ([2]uint64, bool) {
	for i := len(vm.osrFrames) - 1; i >= 0; i-- {
		if vm.osrFrames[i].frame == frame {
			return vm.osrFrames[i].rec, true
		}
	}
	return [2]uint64{}, false
}

// bytecodeCallRecord is readCallRecord for fn's activation at frame, which reads the record a move
// onto baseline code set aside (osrEnter).
func (vm *VM) bytecodeCallRecord(frame mem.Ref, fn uint32) (caller mem.Ref, retFunc, retPC uint32, dst uint16) {
	if w, ok := vm.osrRecord(frame); ok {
		return mem.Ref(uint32(w[0])), uint32(w[0] >> 32), uint32(w[1]), uint16(w[1] >> 32)
	}
	return vm.readCallRecord(frame, vm.protoRef(fn).NumRegs)
}
