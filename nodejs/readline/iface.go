package readline

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

// node 23.11.1's lib/internal/readline/interface.js in Go: InterfaceConstructor, the Interface class
// and the symbols of its internal methods and state. The state is the instance's own properties, as
// node's is, which readline.js and user code read and replace; an internal method calls another
// through the property that holds it, so a replaced one runs.

func init() { builtin.RegisterInternal("internal/readline/interface", loadInterface) }

const ifaceScript = "node:internal/readline/interface"

const (
	kHistorySize          = 30
	kMaxUndoRedoStackSize = 2048
	kMincrlfDelay         = 100
	kMaxLengthOfKillRing  = 32
)

// ifaceMod is internal/readline/interface' state in a Runtime.
type ifaceMod struct {
	r *js.Runtime
	l *rlLib
	f *goutil.Frames
	k ifaceSyms

	eventEmitter                         js.Value
	stringDecoder, kEmptyObject          js.Value
	abortError, addAbortListener         js.Value
	inspect, stripVT, getStringWidth     js.Value
	clearScreenDown, cursorTo, moveCurs  js.Value
	emitKeypressEvents, kFirstEventParam js.Value // required on first use, as node's module does
	kSubstringSearch                     js.Value
	process                              js.Value
	noScope                              js.Value // the scope data of a closure that has none
	prim                                 ifacePrimordials

	// lastIndex is the lastIndex of the module's lineEnding, /\r?\n|\r(?!\n)/g, which a match
	// leaves for the next to start from.
	lastIndex int

	ctor, class, proto js.Value
	methods            map[string]*ifaceMethod // Interface.prototype's, by their key's description
	bodies             []js.Func               // their bodies, by the index methodIndex holds on each

	onerrorT, ondataT, onendT, ontermendT, onkeypressT, onresizeT      *js.FunctionTemplate
	closeWithoutT, closeWithT, onAbortedT, notEmptyT, widthT, sigcontT *js.FunctionTemplate
}

// methodIndex is the index in bodies of a method of Interface.prototype's (or of readline's other
// lib files), on its function.
var methodIndex = js.NewPrivate("readline Interface method")

// addBody notes body as the Go body of fn, a method a body of readline's calls (callFn).
func (m *ifaceMod) addBody(fn js.Value, body js.Func) error {
	if err := fn.SetPrivate(methodIndex, m.r.Number(float64(len(m.bodies)))); err != nil {
		return err
	}
	m.bodies = append(m.bodies, body)
	return nil
}

// ifaceMethod is a method of Interface.prototype: its function and its Go body.
type ifaceMethod struct {
	v    js.Value
	body js.Func
}

type ifacePrimordials struct {
	dateNow, arrayFrom, filter, indexOf, join, mapFn, pop, push, reverse, shift   js.Value
	splice, unshift, mathMaxApply, trim, startsWith, endsWith, codePointAt, slice js.Value
	asyncIterator, dispose, repeat, mathMax                                       js.Value
}

// ifaceSyms are the module's symbols.
type ifaceSyms struct {
	lineObjectStream, questionCancel, question                                   js.Value
	addHistory, beforeEdit, decoder, deleteLeft, deleteLineLeft, deleteLineRight js.Value
	deleteRight, deleteWordLeft, deleteWordRight, getDisplayPos, historyNext     js.Value
	historyPrev, insertString, line, lineBuffer, killRing, killRingCursor        js.Value
	moveCursor, normalWrite, oldPrompt, onLine, previousKey, prompt              js.Value
	pushToKillRing, pushToUndoStack, questionCallback, questionReject, redo      js.Value
	redoStack, refreshLine, sawKeyPress, sawReturnAt, setRawMode, tabComplete    js.Value
	tabCompleter, ttyWrite, undo, undoStack, wordLeft, wordRight, writeToOutput  js.Value
	yank, yanking, yankPop                                                       js.Value
}

type ifaceKey struct{}

func ifaceOf(r *js.Runtime) (*ifaceMod, error) {
	if m, ok := r.Data(ifaceKey{}).(*ifaceMod); ok {
		return m, nil
	}
	if _, err := builtin.Require(r, "internal/readline/interface"); err != nil {
		return nil, err
	}
	return r.Data(ifaceKey{}).(*ifaceMod), nil
}

func loadInterface(r *js.Runtime, module js.Value) error {
	l, err := libOf(r)
	if err != nil {
		return err
	}
	m := &ifaceMod{r: r, l: l, f: goutil.NewFrames(r, ifaceScript), methods: map[string]*ifaceMethod{}}
	if err := m.loadPrimordials(); err != nil {
		return err
	}
	if err := m.loadRequires(); err != nil {
		return err
	}
	if err := m.makeSymbols(); err != nil {
		return err
	}
	noScope, err := r.NewObject()
	if err := keep(&m.noScope, noScope, err); err != nil {
		return err
	}
	r.SetData(ifaceKey{}, m)
	if err := m.makeClasses(); err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	k := &m.k
	for _, e := range []struct {
		name string
		v    js.Value
	}{
		{"Interface", m.class}, {"InterfaceConstructor", m.ctor}, {"kAddHistory", k.addHistory},
		{"kDecoder", k.decoder}, {"kDeleteLeft", k.deleteLeft}, {"kDeleteLineLeft", k.deleteLineLeft},
		{"kDeleteLineRight", k.deleteLineRight}, {"kDeleteRight", k.deleteRight},
		{"kDeleteWordLeft", k.deleteWordLeft}, {"kDeleteWordRight", k.deleteWordRight},
		{"kGetDisplayPos", k.getDisplayPos}, {"kHistoryNext", k.historyNext}, {"kHistoryPrev", k.historyPrev},
		{"kInsertString", k.insertString}, {"kLine", k.line}, {"kLine_buffer", k.lineBuffer},
		{"kMoveCursor", k.moveCursor}, {"kNormalWrite", k.normalWrite}, {"kOldPrompt", k.oldPrompt},
		{"kOnLine", k.onLine}, {"kPreviousKey", k.previousKey}, {"kPrompt", k.prompt}, {"kQuestion", k.question},
		{"kQuestionCallback", k.questionCallback}, {"kQuestionCancel", k.questionCancel},
		{"kQuestionReject", k.questionReject}, {"kRefreshLine", k.refreshLine}, {"kSawKeyPress", k.sawKeyPress},
		{"kSawReturnAt", k.sawReturnAt}, {"kSetRawMode", k.setRawMode}, {"kTabComplete", k.tabComplete},
		{"kTabCompleter", k.tabCompleter}, {"kTtyWrite", k.ttyWrite}, {"kWordLeft", k.wordLeft},
		{"kWordRight", k.wordRight}, {"kWriteToOutput", k.writeToOutput},
	} {
		if err := l.define(exports, e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

func (m *ifaceMod) loadPrimordials() error {
	p, err := builtin.Primordials(m.r)
	if err != nil {
		return err
	}
	x := &m.prim
	for _, e := range []struct {
		dst  *js.Value
		name string
	}{
		{&x.dateNow, "DateNow"}, {&x.arrayFrom, "ArrayFrom"}, {&x.filter, "ArrayPrototypeFilter"},
		{&x.indexOf, "ArrayPrototypeIndexOf"}, {&x.join, "ArrayPrototypeJoin"}, {&x.mapFn, "ArrayPrototypeMap"},
		{&x.pop, "ArrayPrototypePop"}, {&x.push, "ArrayPrototypePush"}, {&x.reverse, "ArrayPrototypeReverse"},
		{&x.shift, "ArrayPrototypeShift"}, {&x.splice, "ArrayPrototypeSplice"},
		{&x.unshift, "ArrayPrototypeUnshift"}, {&x.mathMaxApply, "MathMaxApply"},
		{&x.trim, "StringPrototypeTrim"}, {&x.startsWith, "StringPrototypeStartsWith"},
		{&x.endsWith, "StringPrototypeEndsWith"}, {&x.codePointAt, "StringPrototypeCodePointAt"},
		{&x.slice, "StringPrototypeSlice"}, {&x.asyncIterator, "SymbolAsyncIterator"}, {&x.dispose, "SymbolDispose"},
		{&x.repeat, "StringPrototypeRepeat"}, {&x.mathMax, "MathMax"},
	} {
		v, err := p.Get(e.name)
		if err := keep(e.dst, v, err); err != nil {
			return err
		}
	}
	return nil
}

// loadRequires takes what node's module requires when it loads.
func (m *ifaceMod) loadRequires() error {
	r, l := m.r, m.l
	for _, q := range []struct {
		mod  string
		name string
		dst  *js.Value
	}{
		{"internal/errors", "AbortError", &m.abortError},
		{"internal/util", "kEmptyObject", &m.kEmptyObject},
		{"internal/util/inspect", "inspect", &m.inspect},
		{"internal/util/inspect", "stripVTControlCharacters", &m.stripVT},
		{"internal/util/inspect", "getStringWidth", &m.getStringWidth},
		{"internal/events/abort_listener", "addAbortListener", &m.addAbortListener},
		{"internal/readline/utils", "kSubstringSearch", &m.kSubstringSearch},
		{"internal/readline/callbacks", "clearScreenDown", &m.clearScreenDown},
		{"internal/readline/callbacks", "cursorTo", &m.cursorTo},
		{"internal/readline/callbacks", "moveCursor", &m.moveCurs},
		{"string_decoder", "StringDecoder", &m.stringDecoder},
	} {
		mod, err := builtin.Require(r, q.mod)
		if err != nil {
			return err
		}
		v, err := l.get(mod, q.name)
		if err := keep(q.dst, v, err); err != nil {
			return err
		}
	}
	ee, err := builtin.Require(r, "events")
	if err := keep(&m.eventEmitter, ee, err); err != nil {
		return err
	}
	process, err := require.Require(r, "process")
	return keep(&m.process, process, err)
}

func (m *ifaceMod) makeSymbols() error {
	k := &m.k
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&k.lineObjectStream, "line object stream"}, {&k.questionCancel, "kQuestionCancel"},
		{&k.question, "kQuestion"}, {&k.addHistory, "_addHistory"}, {&k.beforeEdit, "_beforeEdit"},
		{&k.decoder, "_decoder"}, {&k.deleteLeft, "_deleteLeft"}, {&k.deleteLineLeft, "_deleteLineLeft"},
		{&k.deleteLineRight, "_deleteLineRight"}, {&k.deleteRight, "_deleteRight"},
		{&k.deleteWordLeft, "_deleteWordLeft"}, {&k.deleteWordRight, "_deleteWordRight"},
		{&k.getDisplayPos, "_getDisplayPos"}, {&k.historyNext, "_historyNext"},
		{&k.historyPrev, "_historyPrev"}, {&k.insertString, "_insertString"}, {&k.line, "_line"},
		{&k.lineBuffer, "_line_buffer"}, {&k.killRing, "_killRing"}, {&k.killRingCursor, "_killRingCursor"},
		{&k.moveCursor, "_moveCursor"}, {&k.normalWrite, "_normalWrite"}, {&k.oldPrompt, "_oldPrompt"},
		{&k.onLine, "_onLine"}, {&k.previousKey, "_previousKey"}, {&k.prompt, "_prompt"},
		{&k.pushToKillRing, "_pushToKillRing"}, {&k.pushToUndoStack, "_pushToUndoStack"},
		{&k.questionCallback, "_questionCallback"}, {&k.questionReject, "_questionReject"},
		{&k.redo, "_redo"}, {&k.redoStack, "_redoStack"}, {&k.refreshLine, "_refreshLine"},
		{&k.sawKeyPress, "_sawKeyPress"}, {&k.sawReturnAt, "_sawReturnAt"}, {&k.setRawMode, "_setRawMode"},
		{&k.tabComplete, "_tabComplete"}, {&k.tabCompleter, "_tabCompleter"}, {&k.ttyWrite, "_ttyWrite"},
		{&k.undo, "_undo"}, {&k.undoStack, "_undoStack"}, {&k.wordLeft, "_wordLeft"},
		{&k.wordRight, "_wordRight"}, {&k.writeToOutput, "_writeToOutput"}, {&k.yank, "_yank"},
		{&k.yanking, "_yanking"}, {&k.yankPop, "_yankPop"},
	} {
		v, err := m.r.NewSymbol(s.desc)
		if err := keep(s.dst, v, err); err != nil {
			return err
		}
	}
	return nil
}

// makeClasses makes InterfaceConstructor, a function of EventEmitter's, and the class Interface
// extending it with the methods.
func (m *ifaceMod) makeClasses() error {
	r := m.r
	t, err := r.NewConstructorTemplate("InterfaceConstructor", 4, m.construct)
	if err != nil {
		return err
	}
	data, err := r.NewObject()
	if err != nil {
		return err
	}
	ctor, err := t.New(data)
	if err := keep(&m.ctor, ctor, err); err != nil {
		return err
	}
	if err := goutil.Extends(m.ctor, m.eventEmitter); err != nil {
		return err
	}
	class, err := goutil.Subclass(r, "Interface", 4, m.ctor, r.NewScopedFunction, m.constructClass)
	if err := keep(&m.class, class, err); err != nil {
		return err
	}
	proto, err := m.class.Get("prototype")
	if err := keep(&m.proto, proto, err); err != nil {
		return err
	}
	return m.defineMethods()
}

// constructClass is Interface's constructor: super(input, output, completer, terminal).
func (m *ifaceMod) constructClass(c js.FunctionCall) (out js.Value, err error) {
	args := make([]js.Value, 4)
	for i := range args {
		args[i] = c.Argument(i)
	}
	return out, m.f.Construct("Interface", 350, 5, js.Value{}, func() error {
		out, err = m.r.Construct(m.ctor, c.NewTarget, args...)
		return err
	})
}

func (m *ifaceMod) defineMethods() error {
	r, k := m.r, &m.k
	getter, err := r.NewMethod("get columns", 0, m.columns)
	if err != nil {
		return err
	}
	type def struct {
		key    any
		name   string
		length int
		body   js.Func
		async  bool
	}
	sym := func(key js.Value, desc string, length int, body js.Func) def {
		return def{key, "[" + desc + "]", length, body, false}
	}
	str := func(name string, length int, body js.Func) def { return def{name, name, length, body, false} }
	defs := []def{
		str("setPrompt", 1, m.setPrompt), str("getPrompt", 0, m.getPrompt),
		sym(k.setRawMode, "_setRawMode", 1, m.setRawMode), str("prompt", 1, m.promptFn),
		sym(k.question, "kQuestion", 2, m.questionFn), sym(k.onLine, "_onLine", 1, m.onLineFn),
		sym(k.beforeEdit, "_beforeEdit", 2, m.beforeEdit), sym(k.questionCancel, "kQuestionCancel", 0, m.questionCancelFn),
		sym(k.writeToOutput, "_writeToOutput", 1, m.writeToOutput), sym(k.addHistory, "_addHistory", 0, m.addHistory),
		sym(k.refreshLine, "_refreshLine", 0, m.refreshLine), str("close", 0, m.close), str("pause", 0, m.pause),
		str("resume", 0, m.resume), str("write", 2, m.write), sym(k.normalWrite, "_normalWrite", 1, m.normalWrite),
		sym(k.insertString, "_insertString", 1, m.insertString),
		{k.tabComplete, "[_tabComplete]", 1, m.tabComplete, true},
		sym(k.tabCompleter, "_tabCompleter", 2, m.tabCompleter), sym(k.wordLeft, "_wordLeft", 0, m.wordLeft),
		sym(k.wordRight, "_wordRight", 0, m.wordRight), sym(k.deleteLeft, "_deleteLeft", 0, m.deleteLeft),
		sym(k.deleteRight, "_deleteRight", 0, m.deleteRight), sym(k.deleteWordLeft, "_deleteWordLeft", 0, m.deleteWordLeft),
		sym(k.deleteWordRight, "_deleteWordRight", 0, m.deleteWordRight),
		sym(k.deleteLineLeft, "_deleteLineLeft", 0, m.deleteLineLeft),
		sym(k.deleteLineRight, "_deleteLineRight", 0, m.deleteLineRight),
		sym(k.pushToKillRing, "_pushToKillRing", 1, m.pushToKillRing), sym(k.yank, "_yank", 0, m.yank),
		sym(k.yankPop, "_yankPop", 0, m.yankPop), str("clearLine", 0, m.clearLine), sym(k.line, "_line", 0, m.lineFn),
		sym(k.pushToUndoStack, "_pushToUndoStack", 2, m.pushToUndoStack), sym(k.undo, "_undo", 0, m.undo),
		sym(k.redo, "_redo", 0, m.redo), sym(k.historyNext, "_historyNext", 0, m.historyNext),
		sym(k.historyPrev, "_historyPrev", 0, m.historyPrev), sym(k.getDisplayPos, "_getDisplayPos", 1, m.getDisplayPos),
		str("getCursorPos", 0, m.getCursorPos), sym(k.moveCursor, "_moveCursor", 1, m.moveCursorFn),
		sym(k.ttyWrite, "_ttyWrite", 2, m.ttyWrite), sym(m.prim.asyncIterator, "Symbol.asyncIterator", 0, m.asyncIterator),
	}
	if err := m.proto.DefineAccessorProperty("columns", getter, js.Value{}, false, true); err != nil {
		return err
	}
	for _, d := range defs {
		var fn js.Value
		if d.async {
			fn, err = goutil.AsyncFunction(r, d.name, d.length, d.body)
		} else {
			fn, err = r.NewMethod(d.name, d.length, d.body)
		}
		if err != nil {
			return err
		}
		fn = fn.Keep()
		m.methods[d.name] = &ifaceMethod{fn, d.body}
		if err := m.addBody(fn, d.body); err != nil {
			return err
		}
		if err := m.proto.DefineDataProperty(d.key, fn, true, false, true); err != nil {
			return err
		}
	}
	return goutil.Set(r, m.proto, m.prim.dispose, m.methods["close"].v)
}
