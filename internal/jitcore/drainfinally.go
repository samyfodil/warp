package jitcore

import "unsafe"

// The cells drainFinally bumps in one block for thenFinally / catchFinally past onFinally, at these
// offsets from its start: p (PromiseResolve(%Promise%, onFinally's result), fulfilled), the value
// thunk's object, bound cell and bound arguments (the value, isCatch), the then's derived promise and
// its reaction on p.
const (
	hkPfstPCell      = hkExoObjTotal
	hkPfstThunk      = hkPfstPCell + hkPromTotal
	hkPfstThunkBound = hkPfstThunk + hkFnObjTotal
	hkPfstThunkArgs  = hkPfstThunkBound + hkPctorBoundTotal
	hkPfstD          = hkPfstThunkArgs + hkPctorArgsTotal
	hkPfstDCell      = hkPfstD + hkExoObjTotal
	hkPfstReact      = hkPfstDCell + hkPromTotal
	hkPfstTotal      = hkPfstReact + hkReactTotal
	hkDrainFinally   = unsafe.Offsetof(DrainState{}.Finally)
	hkDrainFinData   = unsafe.Offsetof(DrainState{}.FinData)
)
