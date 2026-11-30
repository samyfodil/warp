package jitcore

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The jobs drainMore takes, past the .then reactions drainJobs runs itself.
const (
	hkReactResolveThenable = value.ReactResolveThenable
	hkReactBound           = value.ReactBound
	hkReactBoundOne        = value.ReactBoundOne
	hkHandPromiseThen      = HandPromiseThen
	hkFuncPromiseResolve   = value.FuncFlagPromiseResolve
	hkFuncPromiseReject    = value.FuncFlagPromiseReject
	hkFuncFinallyValue     = value.FuncFlagFinallyValue
	hkDrainThen            = unsafe.Offsetof(DrainState{}.Then)
	hkDrainThenKey         = unsafe.Offsetof(DrainState{}.ThenKey)
	hkPromObj              = mem.CellHeaderSize + value.PromObjOff
)
