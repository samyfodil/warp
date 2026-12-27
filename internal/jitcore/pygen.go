package jitcore

import "github.com/samyfodil/warp/internal/mem"

// HandPyGenResume's constants (docs/89 §4.1): the Python function table entry's words it reads, the
// call record it writes for the generator's frame and the parked generator's words.
const (
	hkPyDepth     = mem.HdrPyDepth
	hkPyTabCode   = mem.PyTabCodeOff
	hkPyTabSlots  = mem.PyTabSlotsOff
	hkPyRecCaller = mem.PyRecCallerOff
	hkPyRecResume = mem.PyRecResumeOff
	hkPyRecPC     = mem.PyRecPCOff
	hkPyRecConsts = mem.PyRecConstsOff
	hkPyRecFunc   = mem.PyRecFuncOff
	hkPyRecGen    = mem.PyRecGenOff
)
