package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/callsite"
	"github.com/samyfodil/warp/internal/value"
)

// errSite is the instruction a TypeError is thrown at, so its message can name the source there as
// V8 does: instruction ip of function idx in art, or, with top, the running frame's instruction,
// looked up only once something fails (a native exit). The zero errSite is no instruction, as for a
// builtin, whose messages name values by type. spread marks a spread element's iteration, async a
// for await's or an async generator's yield*.
type errSite struct {
	art    *bytecode.Artifact
	idx    int
	ip     int
	top    bool
	spread bool
	async  bool
	name   string // the iterable as a host function renders it, for its not-iterable error
}

func (vm *VM) siteAt(idx, pc, entry int) errSite {
	return errSite{art: vm.art, idx: idx, ip: (pc-entry)/bytecode.InstrSize - 1}
}

// notCallableError is the TypeError of a call whose callee v is not callable: V8 names the callee as
// the source has it ("o.f is not a function"), or by its type and value where the call cannot be
// found.
func (vm *VM) notCallableError(v value.Value, s errSite) error {
	return vm.calledNonCallable(v, s, callsite.Call)
}

// notCallableNextError is the TypeError of stepping an iterator whose next method, v, is not
// callable, at s (the zero errSite for a builtin).
func (vm *VM) notCallableNextError(v value.Value, s errSite) error {
	return vm.calledNonCallable(v, s, callsite.Next)
}

// calledNonCallable is V8's kCalledNonCallable for v at s: what CallPrinter finds there may be the
// call, or the iteration (a spread, a for-of, a yield*) the call feeds or the step belongs to, which
// turns the message into one about iterating.
func (vm *VM) calledNonCallable(v value.Value, s errSite, kind callsite.Kind) error {
	name, hint := vm.calleeAt(s, kind)
	switch hint {
	case callsite.NotFound:
		return vm.typeErr(vm.defaultCallSite(v) + " is not a function")
	case callsite.NotIterable:
		return vm.typeErr(name + " is not iterable")
	case callsite.CallNotIterable:
		return vm.typeErr(name + " is not a function or its return value is not iterable")
	case callsite.NotAsync:
		return vm.typeErr(name + " is not async iterable")
	case callsite.CallNotAsync:
		return vm.typeErr(name + " is not a function or its return value is not async iterable")
	}
	return vm.typeErr(name + " is not a function")
}

// notConstructorError is notCallableError for a new whose callee is not a constructor. V8 keeps this
// message whatever iteration CallPrinter finds the new in.
func (vm *VM) notConstructorError(v value.Value, s errSite) error {
	name, hint := vm.calleeAt(s, callsite.Construct)
	if hint == callsite.NotFound {
		name = vm.defaultCallSite(v)
	}
	return vm.typeErr(name + " is not a constructor")
}

// calleeKey is a call site whose callee a TypeError names, and calleeText what it is named there.
type calleeKey struct {
	art     *bytecode.Artifact
	idx, ip int
	kind    callsite.Kind
}

type calleeText struct {
	name string
	hint callsite.Hint
}

// maxCallees bounds the call sites whose callee text is kept, as code made by eval can have any
// number of them.
const maxCallees = 4096

func (vm *VM) calleeAt(s errSite, kind callsite.Kind) (string, callsite.Hint) {
	// Finding the callee re-parses the code around the call: a script that throws there in a loop
	// would pay for it at every throw.
	s = vm.siteOnTop(s)
	if s.art == nil {
		return "", callsite.NotFound
	}
	k := calleeKey{s.art, s.idx, s.ip, kind}
	t, seen := vm.callees[k]
	if !seen {
		if st, ok := vm.siteSource(s); ok {
			t.name, t.hint = callsite.Callee(st.text, st.top, st.module, st.strict, st.off, kind)
		}
		if vm.callees == nil || len(vm.callees) >= maxCallees {
			vm.callees = make(map[calleeKey]calleeText)
		}
		vm.callees[k] = t
	}
	return t.name, t.hint
}

// notIterableError is the TypeError of iterating v, which has no callable @@iterator, at s.
func (vm *VM) notIterableError(v value.Value, s errSite) error {
	if s.name != "" {
		return vm.typeErr(s.name + " is not iterable")
	}
	name, hint := "", callsite.NotFound
	if st, ok := vm.siteSource(s); ok {
		site := callsite.GetIterator
		if s.spread {
			site = callsite.Spread
		}
		name, hint = callsite.Iterable(st.text, st.top, st.module, st.strict, st.off, site)
	}
	switch hint {
	case callsite.NotIterable:
		return vm.typeErr(name + " is not iterable")
	case callsite.CallNotIterable:
		return vm.typeErr(name + " is not a function or its return value is not iterable")
	case callsite.NotAsync:
		return vm.typeErr(name + " is not async iterable")
	case callsite.CallNotAsync:
		return vm.typeErr(name + " is not a function or its return value is not async iterable")
	case callsite.SpreadCall:
		return vm.typeErr("Spread syntax requires ...iterable[Symbol.iterator] to be a function")
	}
	return vm.typeErr(vm.defaultCallSite(v) + " is not iterable (cannot read property Symbol(Symbol.iterator))")
}

// notAsyncIterableError is the TypeError of iterating v asynchronously at s when m, the
// @@asyncIterator or else the @@iterator v has, is not callable: a for await names v as V8 does, and
// V8's yield* calls m.
func (vm *VM) notAsyncIterableError(v value.Value, s errSite, m value.Value) error {
	if st, ok := vm.siteSource(s); ok {
		switch name, hint := callsite.Iterable(st.text, st.top, st.module, st.strict, st.off, callsite.GetIterator); hint {
		case callsite.NotAsync:
			return vm.typeErr(name + " is not async iterable")
		case callsite.CallNotAsync:
			return vm.typeErr(name + " is not a function or its return value is not async iterable")
		}
	}
	return vm.typeErr(vm.defaultCallSite(m) + " is not a function")
}

// destructureError is the TypeError of an object pattern at s destructuring v, null or undefined.
func (vm *VM) destructureError(v value.Value, s errSite) error {
	var d callsite.Destructuring
	if st, ok := vm.siteSource(s); ok {
		d, _ = callsite.Destructure(st.text, st.top, st.module, st.strict, st.off)
	}
	what := nullishName(v)
	if !d.Found {
		if d.HasKey {
			return vm.typeErr("Cannot read properties of " + what + " (reading '" + d.Key + "')")
		}
		return vm.typeErr("Cannot read properties of " + what)
	}
	src := d.Source
	if src == "" {
		src = vm.defaultCallSite(v)
	}
	if d.HasKey {
		return vm.typeErr("Cannot destructure property '" + d.Key + "' of '" + src + "' as it is " + what + ".")
	}
	return vm.typeErr("Cannot destructure '" + src + "' as it is " + what + ".")
}

// siteSource locates s in the source: the text to re-parse (the function's own, or its unit's for
// top-level code) and the offset of the instruction's position in it. ok is false without a source.
func (vm *VM) siteSource(s errSite) (codeAt, bool) {
	s = vm.siteOnTop(s)
	art := s.art
	if art == nil || art.Source == "" || s.idx < 0 || s.idx >= len(art.Funcs) || s.ip < 0 {
		return codeAt{}, false
	}
	f := &art.Funcs[s.idx]
	pos, found := f.PosAt(s.ip)
	if !found || pos < 1 || int(pos)-1 > len(art.Source) {
		return codeAt{}, false
	}
	off := int(pos) - 1
	if s.idx == 0 {
		return codeAt{text: art.Source, top: true, module: art.ModuleRecord != nil, strict: f.Strict, off: off}, true
	}
	start, found := sourceStart(art.Source, f.SourceText, off)
	if !found {
		// A CompileFunction body, whose function's text is V8's "function (params) {\n<source>\n}".
		if i := strings.Index(f.SourceText, art.Source); i >= 0 {
			return codeAt{text: f.SourceText, strict: f.Strict, off: off + i}, true
		}
		return codeAt{}, false
	}
	return codeAt{text: f.SourceText, strict: f.Strict, off: off - start}, true
}

// codeAt is the code a site is in as callsite reads it: the text of its function, or of its unit's
// top-level code when top (a module's when module), whether that is strict mode code, and the offset
// of the site's position in it.
type codeAt struct {
	text                string
	top, module, strict bool
	off                 int
}

// siteOnTop is s with the running frame's instruction in place of top, or no instruction if there is
// no frame there.
func (vm *VM) siteOnTop(s errSite) errSite {
	if !s.top {
		return s
	}
	f, ok := vm.topScriptFrame()
	if !ok || f.ip < 0 {
		return errSite{}
	}
	m, idx := vm.frameProto(f)
	return errSite{art: m.art, idx: idx, ip: int(f.ip), spread: s.spread}
}

// sourceStart is where text, a function's source, occurs in src around offset off.
func sourceStart(src, text string, off int) (int, bool) {
	if text == "" {
		return 0, false
	}
	for start := 0; ; {
		i := strings.Index(src[start:], text)
		if i < 0 {
			return 0, false
		}
		i += start
		if i <= off && off <= i+len(text) {
			return i, true
		}
		if i > off {
			return 0, false
		}
		start = i + 1
	}
}

// defaultCallSite is V8's BuildDefaultCallSite: how a TypeError names a value it has no source for,
// by its type and, for a primitive, its value ("number 1", "object null", `string "x"`).
func (vm *VM) defaultCallSite(v value.Value) string {
	switch {
	case v == value.Undefined:
		return "undefined"
	case v == value.Null:
		return "object null"
	case v == value.True:
		return "boolean true"
	case v == value.False:
		return "boolean false"
	case v.IsNumber():
		return "number " + vm.toString(v)
	case v.IsString():
		return `string "` + vm.toString(v) + `"`
	case v.IsSymbol():
		return "symbol"
	case v.IsBigInt():
		return "bigint"
	case v.IsFunction():
		return "function"
	}
	return "object"
}
