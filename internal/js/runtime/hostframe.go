package runtime

import (
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A host frame stands in a stack trace for host code that implements a JS function of the host's
// own (node's lib functions written in Go), as V8 shows the frame of a function of an embedder's
// script: a trace taken while it runs shows "at Type.name (script:line:column)" where the host's JS
// would have had its frame, at the call the function makes there (its site) and with the type of its
// receiver. It sits above every JS frame running when it was pushed and below every JS frame entered
// after.

// hostFrameBit marks a traceFrame whose fn indexes vm.hostFrameMods rather than a flat function.
const hostFrameBit = 1 << 31

// frameHostCall marks a pushed host frame: a call of the host's function, a method call when its
// receiver is not top-level.
const frameHostCall uint32 = 1 << 8

type hostFrame struct {
	fn    uint32      // hostFrameBit | its site's vm.hostFrameMods index
	level int         // len(vm.stackSegs) when it was pushed, with the pending host call's made
	this  value.Value // the function's receiver, Undefined for none; a GC root
	fnObj value.Value // the function object, Undefined when not known; a GC root
	gen   uint32      // a parked async function's generator cell (pushAsyncFrame), fn then 0
}

// pushAsyncFrame shows the async function frame parked in generator gen, at its await, as the
// newest frame while the Go that V8 runs inside that frame runs outside it: an await's
// PromiseResolve and the promises V8's Await makes. PopHostFrame pops it.
func (vm *VM) pushAsyncFrame(gen uint32) {
	vm.PushHostFrame(0, value.Undefined, value.Undefined)
	vm.hostFrames[len(vm.hostFrames)-1].gen = gen
}

// HostSite is the site of a call function name of script makes at line and column (1-based; 0 for a
// frame that shows no position), for PushHostFrame.
func (vm *VM) HostSite(name, script string, line, column int) uint32 {
	return hostFrameBit | vm.hostFrameUnit(name, "", script, line, column, 0)
}

// HostMethodSite is HostSite for a function installed as method: its method calls show as
// "Type.name [as method]".
func (vm *VM) HostMethodSite(name, method, script string, line, column int) uint32 {
	return hostFrameBit | vm.hostFrameUnit(name, method, script, line, column, 0)
}

// HostConstructSite is HostSite for a constructor new called: its frames show as "new name", as V8
// shows a construct frame (CallSiteInfo::IsConstructor).
func (vm *VM) HostConstructSite(name, script string, line, column int) uint32 {
	return hostFrameBit | vm.hostFrameUnit(name, "", script, line, column, hostUnitConstruct)
}

// PushHostFrame pushes a frame of the host function at site (HostSite) with receiver this, its
// function object being fnObj (Undefined when not known); PopHostFrame pops it. A pending host call
// is left pending: the frame's level counts the segment making it adds (makeHost), which a trace and
// every call into JS make first, so a host function whose frame only ever calls Go costs no
// activation.
func (vm *VM) PushHostFrame(site uint32, this, fnObj value.Value) {
	level := len(vm.stackSegs)
	if vm.pendHost.set {
		level++
	}
	vm.hostFrames = append(vm.hostFrames, hostFrame{fn: site, level: level, this: this, fnObj: fnObj})
}

// MoveHostFrame moves the newest host frame to site, another call its function makes.
func (vm *VM) MoveHostFrame(site uint32) { vm.hostFrames[len(vm.hostFrames)-1].fn = site }

// WithScriptSource gives the VM the source of the scripts its host frames name, which V8 would hold
// as the scripts of the functions the host wrote in Go: source(script) is its text, false for a
// script the host has none of. The line of a host frame's site is then where a throw from it is
// (V8's message location), as a throw from a function of a script is at its line.
func WithScriptSource(source func(script string) (string, bool)) Option {
	return func(vm *VM) { vm.scriptSource = source }
}

// NoteHostThrow records v, which the host function of the newest host frame throws from there, as
// thrown at that frame's site, as V8 locates a throw in the innermost frame with a script: a frame
// whose script the host gives no source of has none, and the JS frame below takes the throw. A throw
// of v already going on keeps its own site: one JS made, which the host passes on.
func (vm *VM) NoteHostThrow(v value.Value) {
	if len(vm.hostFrames) == 0 || vm.liveThrow(v) >= 0 || vm.hostFrames[len(vm.hostFrames)-1].gen != 0 {
		return
	}
	fn := vm.hostFrames[len(vm.hostFrames)-1].fn
	if _, ok := vm.hostSite(fn); ok {
		vm.pushThrowSite(throwSite{v: v, fn: fn, ip: -1, src: value.Undefined, detail: vm.throwDetail(v, fn, -1, 0)})
	}
}

// hostSiteEntry is a host frame site's ThrowSite, and whether it has one (hostSite).
type hostSiteEntry struct {
	site ThrowSite
	ok   bool
}

// hostSite is the site of host frame site fn: its line of its script, from the host's source of it
// (WithScriptSource); false without the source, or for a frame that shows no position. Each site's
// is found once.
func (vm *VM) hostSite(fn uint32) (ThrowSite, bool) {
	i := fn &^ hostFrameBit
	if e, ok := vm.hostSites[i]; ok {
		return e.site, e.ok
	}
	var e hostSiteEntry
	if m := vm.hostFrameMods[i]; m.hostLine > 0 && vm.scriptSource != nil {
		if src, ok := vm.scriptSource(m.art.SourceName); ok {
			if text, ok := nthLine(src, m.hostLine); ok {
				e = hostSiteEntry{ThrowSite{Script: m.art.SourceName, Line: m.hostLine, Text: strings.Clone(text),
					Start: max(m.hostColumn-1, 0)}, true}
			}
		}
	}
	if vm.hostSites == nil {
		vm.hostSites = map[uint32]hostSiteEntry{}
	}
	vm.hostSites[i] = e
	return e.site, e.ok
}

// nthLine is line n (from 1) of text, its lines ending as a script's do: at "\n", "\r\n", "\r",
// U+2028 and U+2029.
func nthLine(text string, n int) (string, bool) {
	line, lo := 1, 0
	for i := 0; i <= len(text); i++ {
		end := i
		switch {
		case i == len(text):
		case text[i] == '\r':
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
		case text[i] == '\n':
		case text[i] == 0xE2 && i+2 < len(text) && text[i+1] == 0x80 && (text[i+2] == 0xA8 || text[i+2] == 0xA9):
			i += 2
		default:
			continue
		}
		if line == n {
			return text[lo:end], true
		}
		line, lo = line+1, i+1
	}
	return "", false
}

// PopHostFrame pops the newest host frame.
func (vm *VM) PopHostFrame() { vm.hostFrames = vm.hostFrames[:len(vm.hostFrames)-1] }

// HostFrameCount is the number of host frames pushed.
func (vm *VM) HostFrameCount() int { return len(vm.hostFrames) }

// TruncateHostFrames pops the host frames past the first n.
func (vm *VM) TruncateHostFrames(n int) { vm.hostFrames = vm.hostFrames[:n] }

// SetCallFrame gives host function fn, whose fast path calls a function in place as
// Function.prototype.call's does, the host frame site of that call: a trace shows it, with the call's
// receiver, between the called function's frame and its caller's, as it shows the frame of fn's Go
// making the call in a host frame.
func (vm *VM) SetCallFrame(fn value.Value, site uint32) {
	if vm.callFrames == nil {
		vm.callFrames = map[uint32]uint32{}
	}
	vm.callFrames[fn.Ref()] = site
}

// callFrame is the host frame of a call by instruction ip of flat function fn, running in caller, of a
// host function with a call frame (SetCallFrame): the frame whose caller that call is was entered by
// the host function's fast path, since its Go enters a function as a frame of its own.
func (vm *VM) callFrame(caller mem.Ref, fn uint32, ip int32) (traceFrame, bool) {
	if len(vm.callFrames) == 0 {
		return traceFrame{}, false
	}
	p := vm.protoRef(fn)
	if ip < 0 || uint32(ip)*bytecode.InstrSize >= p.Length {
		return traceFrame{}, false
	}
	op, _, b, _ := bytecode.DecodeAt(vm.modules[vm.fnRefMid(fn)].art.Code, int(p.Entry)+int(ip)*bytecode.InstrSize)
	if op != bytecode.OpCall && op != bytecode.OpCallSpread {
		return traceFrame{}, false
	}
	callee := vm.getReg(caller, b+1)
	if !callee.IsFunction() {
		return traceFrame{}, false
	}
	site, ok := vm.callFrames[callee.Ref()]
	if !ok {
		return traceFrame{}, false
	}
	return traceFrame{fn: site, ip: -1, recv: vm.getReg(caller, b), fnObj: callee, flags: frameHostCall}, true
}

// hostFrameModule is the vm.hostFrameMods index of the unit whose function 1 is name in script.
func (vm *VM) hostFrameModule(name, script string) uint32 {
	return vm.hostFrameUnit(name, "", script, 0, 0, 0)
}

// hostUnitConstruct and hostUnitCallee are kinds of host frame unit: one whose frames are a
// [[Construct]] of its function ("new name"), one whose frames are named by their function object.
const (
	hostUnitConstruct = 1 << iota
	hostUnitCallee
)

// HostCalleeSite is HostSite for a function whose frames V8 names as it names a JS function's, by
// the function object itself (JSFunction::GetDebugName: its "name" when a script set one to a
// string), which PushHostFrame hands it; construct makes them a [[Construct]] of it.
func (vm *VM) HostCalleeSite(script string, line, column int, construct bool) uint32 {
	kind := hostUnitCallee
	if construct {
		kind |= hostUnitConstruct
	}
	return hostFrameBit | vm.hostFrameUnit("", "", script, line, column, kind)
}

// hostFrameUnit is the vm.hostFrameMods index of the unit whose function 1 is name in script,
// installed as method ("" for its name), its frames at line and column, of kind (hostUnitConstruct,
// hostUnitCallee).
func (vm *VM) hostFrameUnit(name, method, script string, line, column, kind int) uint32 {
	key := script + "\x00" + name
	if method != "" {
		key += "\x00as " + method
	}
	if kind&hostUnitConstruct != 0 {
		key += "\x00new"
	}
	if kind&hostUnitCallee != 0 {
		key += "\x00callee"
	}
	if line != 0 {
		key += "\x00" + strconv.Itoa(line) + ":" + strconv.Itoa(column)
	}
	i, ok := vm.hostFrameIdx[key]
	if !ok {
		i = uint32(len(vm.hostFrameMods))
		id, ok := vm.hostScriptIDs[script]
		if !ok {
			vm.scriptIDs++
			id = vm.scriptIDs
			if vm.hostScriptIDs == nil {
				vm.hostScriptIDs = map[string]int{}
			}
			vm.hostScriptIDs[script] = id
		}
		vm.hostFrameMods = append(vm.hostFrameMods, &module{art: &bytecode.Artifact{SourceName: script,
			Funcs: []bytecode.FuncProto{{}, {Name: name}}}, scriptID: id, hostLine: line, hostColumn: column,
			hostMethod: method, hostConstruct: kind&hostUnitConstruct != 0, hostCallee: kind&hostUnitCallee != 0})
		if vm.hostFrameIdx == nil {
			vm.hostFrameIdx = map[string]uint32{}
		}
		vm.hostFrameIdx[key] = i
	}
	return i
}
