package runtime

import (
	"sort"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// The site of a throw is where V8's message of it puts it (Isolate::Throw's ComputeLocation): the
// innermost JS frame's position as the value is thrown -- the throw statement, the instruction that
// raised an engine error, the call of a builtin that threw -- or the place in a JSON text that
// JSON.parse rejected. A throw goes on until a catch takes it: through a builtin that raises it again,
// and out of the tail of a finally, which V8 resumes with the message it saved, so it keeps its site;
// a throw statement starts a new one. A rejected promise is reported at its error's first frame
// instead (V8's CreateMessage), which is ErrorSite.

// A ThrowSite is a line of a script and a place on it.
type ThrowSite struct {
	// Script is the script's sourceURL, else its name, as V8's message names it (GetNameOrSourceURL):
	// "" for one with neither: eval code, a Function's body, a JSON text.
	Script string
	Line   int    // the line, numbered as a stack trace numbers it
	Text   string // the line's text
	Start  int    // the place in Text, in UTF-16 code units from its start
	// SourceMappingURL is the script's sourceMappingURL magic comment, "" for none (V8's message
	// GetScriptOrigin().SourceMapUrl()).
	SourceMappingURL string
}

// throwSite is a throw that no catch has taken, at instruction ip of flat function fn, in the frame
// state flags (frameEvalResolve), or at byte offset off of the JSON text src (a string). seq orders
// them; 0 marks a free entry. detail is the stack trace its message keeps (messagestack.go), when it
// keeps one of the throw's own.
type throwSite struct {
	v      value.Value
	fn     uint32
	ip     int32
	flags  uint32
	src    value.Value
	off    int
	seq    uint64
	detail value.Value
}

// throwSiteRing is how many throws keep their sites: the throws going on at once -- one per finally
// a throw has paused in, and the one unwinding -- and those Go caught, which only age out.
const throwSiteRing = 8

// noteThrow records the site of te, raised at instruction ip of flat function fn, the first time a
// catch sees it: a new site for a throw statement, else the site of the throw it goes on with. A
// frame of a host's internal helper script (InternalScriptName) is no site, as V8 locates a throw in
// a frame with a script: the frame below it takes the throw.
func (vm *VM) noteThrow(te *ThrownError, fn uint32, ip int32) {
	if te.sited || int(fn) < len(vm.fnMid) && vm.modules[vm.fnRefMid(fn)].art.SourceName == InternalScriptName {
		return
	}
	te.sited = true
	if !vm.throwStmtAt(fn, ip) && vm.liveThrow(te.Value) >= 0 {
		return
	}
	vm.noteNewThrow(te, fn, ip)
}

// noteNewThrow records te as a throw of its own at instruction ip of flat function fn.
func (vm *VM) noteNewThrow(te *ThrownError, fn uint32, ip int32) {
	te.sited = true
	var flags uint32
	if te.inResolve {
		flags = frameEvalResolve
	}
	vm.pushThrowSite(throwSite{v: te.Value, fn: fn, ip: ip, flags: flags, src: value.Undefined, detail: vm.throwDetail(te.Value, fn, ip, flags)})
}

// noteTextThrow records v as thrown at byte offset off of the JSON text src.
func (vm *VM) noteTextThrow(v, src value.Value, off int) {
	vm.pushThrowSite(throwSite{v: v, src: src, off: off})
}

// caughtThrow frees the site of v, which a catch clause took.
func (vm *VM) caughtThrow(v value.Value) {
	if i := vm.liveThrow(v); i >= 0 {
		vm.throwSites[i] = throwSite{v: value.Undefined, src: value.Undefined}
	}
}

func (vm *VM) pushThrowSite(s throwSite) {
	slot := 0
	for i := range vm.throwSites {
		if vm.throwSites[i].seq < vm.throwSites[slot].seq {
			slot = i
		}
	}
	vm.throwSeq++
	s.seq = vm.throwSeq
	vm.throwSites[slot] = s
}

// liveThrow is the entry of the latest throw of v no catch has taken, -1 when there is none.
func (vm *VM) liveThrow(v value.Value) int {
	at := -1
	for i := range vm.throwSites {
		if s := &vm.throwSites[i]; s.seq != 0 && s.v == v && (at < 0 || s.seq > vm.throwSites[at].seq) {
			at = i
		}
	}
	return at
}

// throwStmtAt reports whether instruction ip of flat function fn is a throw statement's.
func (vm *VM) throwStmtAt(fn uint32, ip int32) bool {
	if int(fn) >= len(vm.fnMid) {
		return false
	}
	p := vm.protoRef(fn)
	if ip < 0 || uint32(ip)*bytecode.InstrSize >= p.Length {
		return false
	}
	op, _, rethrow, _ := bytecode.DecodeAt(vm.modules[vm.fnRefMid(fn)].art.Code, int(p.Entry)+int(ip)*bytecode.InstrSize)
	return op == bytecode.OpThrow && rethrow == 0
}

func (vm *VM) markThrowSites() {
	for i := range vm.throwSites {
		if s := &vm.throwSites[i]; s.seq != 0 {
			vm.markReachable(s.v)
			vm.markReachable(s.src)
			vm.markReachable(s.detail)
		}
	}
}

// ThrowSite is where v was thrown, when v is a throw no catch has taken.
func (vm *VM) ThrowSite(v value.Value) (ThrowSite, bool) {
	i := vm.liveThrow(v)
	if i < 0 {
		return ThrowSite{}, false
	}
	s := vm.throwSites[i]
	if s.src.IsString() {
		flat, err := vm.flattenStr(s.src.Ref())
		if err != nil {
			return ThrowSite{}, false
		}
		line, text, start := lineAt(vm.mem.ViewString(flat), s.off)
		return ThrowSite{Line: line, Text: strings.Clone(text), Start: start}, true
	}
	if s.fn&hostFrameBit != 0 {
		return vm.hostSite(s.fn)
	}
	var site ThrowSite
	found := false
	vm.emitInlined(traceFrame{fn: s.fn, ip: s.ip, flags: s.flags}, func(f traceFrame) bool {
		site, found = vm.frameSite(f)
		return !found
	})
	return site, found
}

// ErrorSite is where the error v's message goes when nothing threw it (V8's
// ComputeLocationFromSimpleStackTrace): the first frame of its stack trace with a script -- the trace
// Error.captureStackTrace last took for it, else the one it was created with -- while its stack is
// neither read nor set, as V8 keeps an error's frames or its formatted stack, not both.
func (vm *VM) ErrorSite(v value.Value) (ThrowSite, bool) {
	if !v.IsObjectLike() {
		return ThrowSite{}, false
	}
	o := v.Ref()
	trace, _, found := vm.privateSlot(o, errorDataKey)
	if !found {
		return ThrowSite{}, false
	}
	if t, _, ok := vm.privateSlot(o, capturedTraceKey); ok {
		trace = t
	}
	if !trace.IsObjectLike() {
		return ThrowSite{}, false
	}
	if _, ok := vm.capturedStack(o, trace); ok {
		return ThrowSite{}, false
	}
	if _, _, ok := vm.privateSlot(o, errorStackKey); ok {
		return ThrowSite{}, false
	}
	for _, f := range vm.traceFrames(trace) {
		if s, ok := vm.frameSite(f); ok {
			return s, true
		}
	}
	return ThrowSite{}, false
}

// CurrentSite is where a message made now points when neither a throw nor the value's own frames
// place it (V8's ComputeLocation): the innermost frame a trace shows, past a builtin's.
func (vm *VM) CurrentSite() (ThrowSite, bool) {
	f, ok := vm.topScriptFrame()
	if !ok {
		return ThrowSite{}, false
	}
	return vm.frameSite(f)
}

// frameSite is the site of frame f, false for a frame with no script (a builtin's), and for a host
// frame whose script's source the host does not give.
func (vm *VM) frameSite(f traceFrame) (ThrowSite, bool) {
	if f.fn&hostFrameBit != 0 {
		return vm.hostSite(f.fn)
	}
	m, _ := vm.frameProto(f)
	if f.ip < 0 || m.art.Source == "" {
		return ThrowSite{}, false
	}
	pos, ok := vm.frameSourcePos(f)
	if !ok {
		return ThrowSite{}, false
	}
	line, text, start := m.lineText(int(pos) - 1)
	s := ThrowSite{Script: m.art.SourceURL, Line: line, Text: text, Start: start, SourceMappingURL: m.art.SourceMappingURL}
	if s.Script == "" {
		switch s.Script = m.resourceName(); s.Script {
		case "<eval>", "<Function>", "<ShadowRealm>":
			s.Script = ""
		}
	}
	return s, true
}

// lineText is the line of the module's source holding byte offset off: its number as lineCol numbers
// it, its text, and where off is in it in UTF-16 code units.
func (m *module) lineText(off int) (line int, text string, start int) {
	src := m.art.Source
	if off < 0 || off > len(src) {
		return 0, "", 0
	}
	if m.lineStarts == nil {
		m.buildPositions(src)
	}
	l := sort.Search(len(m.lineStarts), func(i int) bool { return m.lineStarts[i] > off }) - 1
	lo, hi := m.lineStarts[l], len(src)
	if l+1 < len(m.lineStarts) {
		hi = m.lineStarts[l+1]
	}
	return l + 1 + m.lineOffset, trimLineEnd(src[lo:hi]), m.u16Offset(src, off) - m.u16Offset(src, lo)
}

// lineAt is lineText for text with no line table: the line of byte offset off, from 1.
func lineAt(text string, off int) (line int, s string, start int) {
	off = min(max(off, 0), len(text))
	line, lo := 1, 0
	for i := 0; i < len(text); i++ {
		end := i
		switch c := text[i]; {
		case c == '\r':
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
		case c == '\n':
		case c == 0xE2 && i+2 < len(text) && text[i+1] == 0x80 && (text[i+2] == 0xA8 || text[i+2] == 0xA9):
			i += 2
		default:
			continue
		}
		if end >= off {
			return line, text[lo:end], utf16Length(text[lo:off])
		}
		line, lo = line+1, i+1
	}
	return line, text[lo:], utf16Length(text[lo:off])
}

// trimLineEnd is a line without its line terminator.
func trimLineEnd(s string) string {
	for _, t := range []string{"\r\n", "\n", "\r", " ", " "} {
		if strings.HasSuffix(s, t) {
			return s[:len(s)-len(t)]
		}
	}
	return s
}
