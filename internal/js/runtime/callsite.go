package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// V8's stack trace API (v8.dev/docs/stack-trace-api). An error keeps the frames it was made on (its
// trace: per frame, a flat function id, an instruction, flags, the receiver and the function object)
// and its stack is formatted the first time it is read: by the host's prepareStackTrace callback when
// one is installed (node's is), else by Error.prepareStackTrace when that is a function, each given a
// CallSite per frame, else V8's default text. The result is kept: a later read returns it unchanged.
//
// A CallSite answers as V8's CallSiteInfo does; its text is the default stack's line for its frame.

const (
	errorStackKey    = "\x00error.stack"    // an error's formatted stack
	capturedTraceKey = "\x00captured.trace" // the trace Error.captureStackTrace took for its target
	capturedStackKey = "\x00captured.stack" // and that target's stack once read or set
	callSiteKey      = "\x00CallSite"       // a CallSite's frame, as a trace of one
)

// traceFrameValues is how many values a trace keeps per frame.
const traceFrameValues = 5

// newTrace is frames as a trace: an array of [fn, ip, flags, receiver, function] per frame.
func (vm *VM) newTrace(frames []traceFrame) (value.Value, error) {
	vals := make([]value.Value, 0, traceFrameValues*len(frames))
	for _, f := range frames {
		vals = append(vals, value.Number(float64(f.fn)), value.Number(float64(f.ip)), value.Number(float64(f.flags)), f.recv, f.fnObj)
	}
	return vm.newArrayFromValues(vals)
}

// newArrayFromValues is CreateArrayFromList(vals): each element defined on the new array, so an
// inherited index (a non-writable or setter Object.prototype[0]) is never consulted.
func (vm *VM) newArrayFromValues(vals []value.Value) (value.Value, error) {
	if len(vals) <= maxDenseElems {
		return vm.denseArrayOf(vals)
	}
	arr, err := vm.newArray(uint32(len(vals)))
	if err != nil {
		return value.Undefined, err
	}
	for i, v := range vals {
		if err := vm.defineIndexValue(arr, value.Number(float64(i)), v); err != nil {
			return value.Undefined, err
		}
	}
	return arr, nil
}

// traceFrames reads a trace back.
func (vm *VM) traceFrames(trace value.Value) []traceFrame {
	if !trace.IsObjectLike() {
		return nil
	}
	vals := vm.arrayToValues(trace)
	frames := make([]traceFrame, 0, len(vals)/traceFrameValues)
	for i := 0; i+traceFrameValues <= len(vals); i += traceFrameValues {
		frames = append(frames, traceFrame{fn: uint32(vals[i].Number()), ip: int32(vals[i+1].Number()),
			flags: uint32(vals[i+2].Number()), recv: vals[i+3], fnObj: vals[i+4]})
	}
	return frames
}

// privateSlot reads objRef's private slot key: its value and box, ok false when absent.
func (vm *VM) privateSlot(objRef uint32, key string) (v value.Value, box uint32, ok bool) {
	k, err := vm.internPropKey(key)
	if err != nil {
		return value.Undefined, 0, false
	}
	if box, ok = vm.privateEntry(objRef, k); !ok {
		return value.Undefined, 0, false
	}
	return vm.readBox(box), box, true
}

// setPrivateSlot sets objRef's private slot key to v.
func (vm *VM) setPrivateSlot(objRef uint32, key string, v value.Value) error {
	k, err := vm.internPropKey(key)
	if err != nil {
		return err
	}
	return vm.setPrivateRef(objRef, k, v)
}

// setPrivateRef sets objRef's private slot k, an interned key, to v.
func (vm *VM) setPrivateRef(objRef, k uint32, v value.Value) error {
	if box, ok := vm.privateEntry(objRef, k); ok {
		vm.writeBox(box, v)
		return nil
	}
	return vm.addPrivate(objRef, k, v)
}

// errorStack is an error's stack: the one formatted, or formatted now from trace.
func (vm *VM) errorStack(holder value.Value, trace value.Value, stackKey string) (value.Value, error) {
	if v, _, ok := vm.privateSlot(holder.Ref(), stackKey); ok {
		return v, nil
	}
	s, err := vm.formatStack(holder, trace)
	if err != nil {
		return value.Undefined, err
	}
	return s, vm.setPrivateSlot(holder.Ref(), stackKey, s)
}

// formatStack is the stack of holder (an error, or a captureStackTrace target) on trace: the host's
// callback's result, or Error.prepareStackTrace's, given CallSites; else "Name: message" as holder
// is now and a line per frame. A stack read while a hook runs is formatted the default way, as V8
// does.
func (vm *VM) formatStack(holder, trace value.Value) (value.Value, error) {
	frames := vm.traceFrames(trace)
	if !vm.formattingStack {
		var fn, this value.Value
		var lead []value.Value
		if vm.prepareStackTrace.IsFunction() {
			fn, this, lead = vm.prepareStackTrace, value.Undefined, []value.Value{value.NewObject(vm.globalObj), holder}
		} else if ctor, ok := vm.ownDataValue(vm.errProtos["Error"], "constructor"); ok && ctor.IsFunction() {
			if p, ok := vm.ownDataValue(ctor.Ref(), "prepareStackTrace"); ok && p.IsFunction() {
				fn, this, lead = p, ctor, []value.Value{holder}
			}
		}
		if fn.IsFunction() {
			sites, err := vm.callSites(frames)
			if err != nil {
				return value.Undefined, err
			}
			vm.formattingStack = true
			res, err := vm.Call(fn, this, append(lead, sites))
			vm.formattingStack = false
			return res, err
		}
	}
	head := "Error"
	if h, err := hostErrorToString(vm, holder, nil); err != nil {
		return value.Undefined, err
	} else if h.IsString() {
		head = vm.strContentBE(h.Ref())
	}
	return vm.AllocString(head + vm.renderFrames(frames))
}

// callSites are frames as CallSite objects.
func (vm *VM) callSites(frames []traceFrame) (value.Value, error) {
	proto, err := vm.callSitePrototype()
	if err != nil {
		return value.Undefined, err
	}
	k, err := vm.internPropKey(callSiteKey)
	if err != nil {
		return value.Undefined, err
	}
	sites := make([]value.Value, len(frames))
	for i, f := range frames {
		o, err := vm.newObject()
		if err != nil {
			return value.Undefined, err
		}
		vm.writeU32(o.Ref(), value.ObjProtoOff, proto)
		frame, err := vm.newTrace([]traceFrame{f})
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.addPrivate(o.Ref(), k, frame); err != nil {
			return value.Undefined, err
		}
		sites[i] = o
	}
	return vm.newArrayFromValues(sites)
}

// callSitePrototype is the prototype CallSites share, made on first use.
func (vm *VM) callSitePrototype() (uint32, error) {
	if vm.callSiteProto != 0 {
		return vm.callSiteProto, nil
	}
	proto, err := vm.newObject()
	if err != nil {
		return 0, err
	}
	methods := map[string]HostFunc{}
	for name, f := range callSiteMethods {
		f, name := f, name
		methods[name] = func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
			fr, ok := vm.callSiteFrame(this)
			if !ok {
				return value.Undefined, vm.throwType("CallSite method " + name + " expects CallSite as receiver")
			}
			return f(vm, fr)
		}
	}
	if err := vm.defineMethods(proto, methods); err != nil {
		return 0, err
	}
	vm.callSiteProto = proto.Ref()
	return vm.callSiteProto, nil
}

func (vm *VM) callSiteFrame(this value.Value) (traceFrame, bool) {
	if !this.IsObjectLike() {
		return traceFrame{}, false
	}
	v, _, ok := vm.privateSlot(this.Ref(), callSiteKey)
	if !ok {
		return traceFrame{}, false
	}
	frames := vm.traceFrames(v)
	if len(frames) != 1 {
		return traceFrame{}, false
	}
	return frames[0], true
}

// anonymousUnit reports whether a unit's frames name no script: eval code, new Function, a
// ShadowRealm's evaluate, an unnamed Script.
func anonymousUnit(name string) bool { return scriptDisplayName(name) == "<anonymous>" }

func (vm *VM) frameProto(f traceFrame) (*module, int) {
	if f.fn&hostFrameBit != 0 {
		return vm.hostFrameMods[f.fn&^hostFrameBit], 1
	}
	return vm.modules[vm.fnRefMid(f.fn)], int(vm.fnRefIdx(f.fn))
}

func (vm *VM) allocStr(s string) (value.Value, error) { return vm.AllocString(s) }

func (vm *VM) optStr(s string) (value.Value, error) {
	if s == "" {
		return value.Null, nil
	}
	return vm.AllocString(s)
}

func optNum(n int) value.Value {
	if n <= 0 {
		return value.Null
	}
	return value.Number(float64(n))
}

// callSiteMethods is set in init: formatting a stack makes CallSites, which reach back to it.
var callSiteMethods map[string]func(vm *VM, f traceFrame) (value.Value, error)

func init() { callSiteMethods = callSiteMethodTable() }

func callSiteMethodTable() map[string]func(vm *VM, f traceFrame) (value.Value, error) {
	return map[string]func(vm *VM, f traceFrame) (value.Value, error){
		// A strict frame, and every frame below one, keeps its receiver and function to itself.
		"getThis": func(_ *VM, f traceFrame) (value.Value, error) {
			if f.flags&frameStrict != 0 {
				return value.Undefined, nil
			}
			return f.recv, nil
		},
		"getFunction": func(vm *VM, f traceFrame) (value.Value, error) {
			if f.flags&frameStrict != 0 || f.fn&hostFrameBit != 0 || vm.fnRefIdx(f.fn) == 0 {
				return value.Undefined, nil
			}
			return f.fnObj, nil
		},
		"getTypeName": func(vm *VM, f traceFrame) (value.Value, error) {
			return vm.optStr(vm.frameTypeName(f))
		},
		"getMethodName": func(vm *VM, f traceFrame) (value.Value, error) {
			return vm.optStr(vm.frameMethodName(f))
		},
		"getFunctionName": func(vm *VM, f traceFrame) (value.Value, error) {
			return vm.optStr(vm.frameFunctionName(f))
		},
		"getFileName": func(vm *VM, f traceFrame) (value.Value, error) {
			m, _ := vm.frameProto(f)
			if anonymousUnit(m.resourceName()) {
				return value.Undefined, nil
			}
			return vm.allocStr(vm.frameInfo(f).ScriptName)
		},
		"getScriptNameOrSourceURL": func(vm *VM, f traceFrame) (value.Value, error) {
			m, _ := vm.frameProto(f)
			if u := m.art.SourceURL; u != "" {
				return vm.allocStr(u)
			}
			if anonymousUnit(m.resourceName()) {
				return value.Undefined, nil
			}
			return vm.allocStr(vm.frameInfo(f).ScriptName)
		},
		// getScriptHash is the SHA-256 of the script's source, as the host gave it.
		"getScriptHash": func(vm *VM, f traceFrame) (value.Value, error) {
			m, _ := vm.frameProto(f)
			sum := sha256.Sum256([]byte(m.art.Source))
			return vm.allocStr(hex.EncodeToString(sum[:]))
		},
		"getLineNumber": func(vm *VM, f traceFrame) (value.Value, error) {
			return optNum(vm.frameInfo(f).Line), nil
		},
		"getColumnNumber": func(vm *VM, f traceFrame) (value.Value, error) {
			return optNum(vm.frameInfo(f).Column), nil
		},
		"getPosition": func(vm *VM, f traceFrame) (value.Value, error) {
			off, ok := vm.framePos(f)
			if !ok {
				return value.Number(0), nil
			}
			m, _ := vm.frameProto(f)
			return value.Number(float64(utf16Len(m.art.Source[:off]))), nil
		},
		"getEnclosingLineNumber": func(vm *VM, f traceFrame) (value.Value, error) {
			line, _ := vm.enclosingPos(f)
			return optNum(line), nil
		},
		"getEnclosingColumnNumber": func(vm *VM, f traceFrame) (value.Value, error) {
			_, col := vm.enclosingPos(f)
			return optNum(col), nil
		},
		"getEvalOrigin": func(vm *VM, f traceFrame) (value.Value, error) {
			m, _ := vm.frameProto(f)
			if m.evalSite == "" {
				return value.Undefined, nil
			}
			return vm.allocStr(m.evalOrigin())
		},
		"isToplevel": func(vm *VM, f traceFrame) (value.Value, error) {
			return value.Bool(vm.frameToplevel(f)), nil
		},
		"isEval": func(vm *VM, f traceFrame) (value.Value, error) {
			return value.Bool(vm.frameEval(f)), nil
		},
		"isNative": func(*VM, traceFrame) (value.Value, error) { return value.False, nil },
		"isConstructor": func(_ *VM, f traceFrame) (value.Value, error) {
			return value.Bool(f.flags&frameConstruct != 0), nil
		},
		"isAsync": func(_ *VM, f traceFrame) (value.Value, error) {
			return value.Bool(f.flags&frameAsync != 0), nil
		},
		"isPromiseAll": func(vm *VM, f traceFrame) (value.Value, error) {
			return value.Bool(vm.combinatorName(f) == "all"), nil
		},
		"getPromiseIndex": func(vm *VM, f traceFrame) (value.Value, error) {
			if vm.combinatorName(f) == "" {
				return value.Null, nil
			}
			return value.Number(float64(f.ip)), nil
		},
		"toString": func(vm *VM, f traceFrame) (value.Value, error) {
			return vm.allocStr(vm.renderFrame(f))
		},
	}
}

// framePos is frame f's byte offset in its unit's source.
func (vm *VM) framePos(f traceFrame) (int, bool) {
	m, _ := vm.frameProto(f)
	if f.ip < 0 || m.art.Source == "" {
		return 0, false
	}
	pos, ok := vm.frameSourcePos(f)
	if !ok || int(pos) < 1 || int(pos)-1 > len(m.art.Source) {
		return 0, false
	}
	return int(pos) - 1, true
}

// enclosingPos is the line and column where frame f's function starts: its own source text found
// around the frame's position, or the unit's start for top-level code.
func (vm *VM) enclosingPos(f traceFrame) (line, col int) {
	m, idx := vm.frameProto(f)
	if idx == 0 {
		return 1, 1
	}
	text := m.art.Funcs[idx].SourceText
	off, ok := vm.framePos(f)
	if !ok || text == "" {
		return 0, 0
	}
	src := m.art.Source
	for start := 0; ; {
		i := strings.Index(src[start:], text)
		if i < 0 {
			return 0, 0
		}
		i += start
		if i <= off && off <= i+len(text) {
			return m.lineCol(i)
		}
		if i > off {
			return 0, 0
		}
		start = i + 1
	}
}

// evalSiteOf is V8's FormatEvalOrigin for code the running frame evaluates: "eval at name (where)",
// where being the caller's own origin when it is eval code, else its script's name and position. The
// caller is named by its debug name, which eval code's top level has none of.
func (vm *VM) evalSiteOf() string {
	f, ok := vm.topScriptFrame()
	if !ok {
		return ""
	}
	sf := vm.frameInfo(f)
	name := vm.frameDebugName(f)
	if name == "" {
		name = "<anonymous>"
	}
	if m, _ := vm.frameProto(f); m.evalSite != "" {
		return "eval at " + name + " (" + m.evalOrigin() + ")"
	}
	return "eval at " + name + " (" + sf.ScriptName + linePos(sf) + ")"
}

// evalOrigin is V8's FormatEvalOrigin of m, eval code: its sourceURL, else where it was made.
func (m *module) evalOrigin() string {
	if m.art.SourceURL != "" {
		return m.art.SourceURL
	}
	return m.evalSite
}

// frameLocation is where frame f is, as a stack line shows it (V8's AppendFileLocation):
// "file:line:col", the file named by the script's sourceURL when it has one, and eval code with no
// sourceURL led by its origin.
func (vm *VM) frameLocation(f traceFrame, sf StackFrame) string {
	m, _ := vm.frameProto(f)
	if u := m.art.SourceURL; u != "" {
		return u + linePos(sf)
	}
	loc := sf.ScriptName + linePos(sf)
	if m.evalSite != "" {
		loc = m.evalSite + ", " + loc
	}
	return loc
}

// linePos is ":line:col" of sf, "" when its position is unknown.
func linePos(sf StackFrame) string {
	if sf.Line <= 0 {
		return ""
	}
	return ":" + strconv.Itoa(sf.Line) + ":" + strconv.Itoa(sf.Column)
}
