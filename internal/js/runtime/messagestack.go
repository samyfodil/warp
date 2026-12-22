package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The stack trace of a message (V8's Message::GetStackTrace). With
// SetCaptureStackTraceForUncaughtExceptions on, the message of a throw keeps a detailed stack trace
// of up to its frame limit (Isolate::CreateMessage): an error's own, which
// Isolate::CaptureAndSetErrorStack takes as the error is made and Error.captureStackTrace retakes
// (for any object it is given), else the stack the value is thrown on.
//
// An error's comes from the frames its simple trace is captured with, which then reach at least the
// limit (ErrorStackData::EnsureStackFrameInfos): those up to the first async frame, without the
// frames of no script. When Error.stackTraceLimit is not a Number, so that it has no simple trace, it
// is the stack's as the error is made. Both keep the frames as captured, so that the throw-site fix
// (stackFix) applies to them as to the simple trace.

const errorDetailKey = "\x00error.detail" // the frames an error's detailed trace comes from

// SetCaptureStackTraceForUncaughtExceptions is V8's Isolate::SetCaptureStackTraceForUncaughtExceptions:
// with capture, the messages of the throws and the errors from now on keep a stack trace of up to
// limit frames (MessageStack).
func (vm *VM) SetCaptureStackTraceForUncaughtExceptions(capture bool, limit int) {
	vm.captureDetail, vm.detailLimit = capture, max(limit, 0)
}

// MessageStack is the stack trace of V8's message of v (Message::GetStackTrace), false when
// SetCaptureStackTraceForUncaughtExceptions has messages keep none: an error's own, or the one
// Error.captureStackTrace took for an object; else, when v is thrown, that of its throw no catch has
// taken; else the stack running now, as
// Exception::CreateMessage makes a message of a value nothing threw.
func (vm *VM) MessageStack(v value.Value, thrown bool) ([]StackFrame, bool) {
	if !vm.captureDetail {
		return nil, false
	}
	if trace, ok := vm.errorDetail(v); ok {
		return vm.detailFrames(trace), true
	}
	if thrown {
		if i := vm.liveThrow(v); i >= 0 && vm.throwSites[i].detail.IsObjectLike() {
			return vm.detailFrames(vm.throwSites[i].detail), true
		}
	}
	frames, _ := vm.liveFrames(vm.detailLimit)
	return vm.stackFrames(frames), true
}

// errorDetail is the frames of the detailed trace of v (V8's GetDetailedStackTrace): an error's, or
// an object's that Error.captureStackTrace took.
func (vm *VM) errorDetail(v value.Value) (value.Value, bool) {
	if !v.IsObjectLike() {
		return value.Undefined, false
	}
	trace, _, ok := vm.privateSlot(v.Ref(), errorDetailKey)
	return trace, ok
}

// throwDetail is what a throw of v at instruction ip of flat function fn, in frame state flags, keeps
// for its message (V8's CaptureDetailedStackTrace in CreateMessage): the stack, its top frame at ip,
// unless v is an error with a trace of its own.
func (vm *VM) throwDetail(v value.Value, fn uint32, ip int32, flags uint32) value.Value {
	if !vm.captureDetail {
		return value.Undefined
	}
	if _, ok := vm.errorDetail(v); ok {
		return value.Undefined
	}
	frames, openTop := vm.liveFrames(vm.detailLimit)
	if len(frames) > 0 && frames[0].fn == fn {
		if openTop != 0 {
			frames = vm.atInstr(frames, ip)
		}
		frames[0].flags |= flags
	}
	trace, err := vm.newTrace(frames)
	if err != nil {
		return value.Undefined
	}
	return trace
}

// detailCapture is the frames a simple trace of limit frames is captured with: also those a
// detailed one needs.
func (vm *VM) detailCapture(limit int) int {
	if vm.captureDetail {
		return max(limit, vm.detailLimit)
	}
	return limit
}

// keepDetail makes frames, as captured, the frames of the detailed trace of obj.
func (vm *VM) keepDetail(obj uint32, frames []traceFrame) error {
	trace, err := vm.newTrace(frames)
	if err != nil {
		return err
	}
	return vm.setPrivateSlot(obj, errorDetailKey, trace)
}

// fixDetail is applyStackFix for the detailed trace of the error obj: its top frame, of activation
// frame, at ip.
func (vm *VM) fixDetail(obj uint32, frame mem.Ref, ip int32) {
	trace, _, ok := vm.privateSlot(obj, errorDetailKey)
	if !ok {
		return
	}
	frames := vm.traceFrames(trace)
	if len(frames) == 0 {
		return
	}
	frames[0].frame = frame
	if t, err := vm.newTrace(vm.atInstr(frames, ip)); err == nil {
		vm.setPrivateSlot(obj, errorDetailKey, t)
	}
}

// detailFrames is the detailed trace that the frames of trace give: those up to the first async one,
// without those of no script, at most the limit.
func (vm *VM) detailFrames(trace value.Value) []StackFrame {
	var out []StackFrame
	for _, f := range vm.traceFrames(trace) {
		if f.flags&frameAsync != 0 || len(out) >= vm.detailLimit {
			break
		}
		if vm.debuggable(f) {
			out = append(out, vm.stackFrame(f))
		}
	}
	return out
}

// debuggable reports whether frame f is one a detailed trace shows: of a function with a script
// (V8's IsSubjectToDebugging), not a builtin's nor a host's internal helper's.
func (vm *VM) debuggable(f traceFrame) bool {
	return f.flags&frameBuiltin == 0 && (f.fn&hostFrameBit != 0 || vm.frameVisible(f.fn, f.ip))
}

// liveFrames are the frames of the stack running now that a detailed trace shows, innermost first,
// at most limit of them (V8's CaptureDetailedStackTrace), and walkStack's open top frame when it is
// the first of them.
func (vm *VM) liveFrames(limit int) (frames []traceFrame, openTop mem.Ref) {
	first := true
	topKept := false
	openTop = vm.walkStack(func(f traceFrame) bool {
		top := first
		first = false
		if !vm.debuggable(f) {
			return true
		}
		if len(frames) >= limit {
			return false
		}
		topKept = topKept || top
		frames = append(frames, f)
		return true
	})
	if !topKept {
		openTop = 0
	}
	return frames, openTop
}

// stackFrames is frames as StackFrames.
func (vm *VM) stackFrames(frames []traceFrame) []StackFrame {
	out := make([]StackFrame, len(frames))
	for i, f := range frames {
		out[i] = vm.stackFrame(f)
	}
	return out
}

// stackFrame is frame f as V8's StackFrame shows it: a script with no name (eval code, a Function's
// body) has ScriptName "".
func (vm *VM) stackFrame(f traceFrame) StackFrame {
	sf := vm.frameInfo(f)
	m, _ := vm.frameProto(f)
	if anonymousUnit(m.resourceName()) {
		sf.ScriptName = ""
	}
	sf.IsEval = m.isEval()
	return sf
}
