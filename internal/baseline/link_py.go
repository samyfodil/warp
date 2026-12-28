//go:build arm64 || amd64

package baseline

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
)

// PyCode is a Python function's baseline code (docs/75): its machine code, each instruction's offset
// in it and the code's end, whether each instruction has a template of its own rather than a
// handoff, and the offset of the call templates' entry (Linked.PyEntry).
type PyCode struct {
	Code    *load.CompiledFn
	Offsets []int32
	Native  []bool
	Entry   int32
}

// pyLink is what a LangPy link (LinkPy) knows besides the artifact: the temporaries the interpreter
// releases after each instruction, and which instructions got templates.
type pyLink struct {
	deaths [][]uint16
	sites  []uint32
	names  []uint32
	glob   PyGlobals
	native []bool
	// defs is, per constant, whether a def makes it: its load is that def, which Go runs.
	defs []bool
	// handlers is set when the function's handler stacks are static (bytecode.HandlerStacks): its
	// push and pop templates are no code, as the driver gives exec the stack at each exit.
	handlers bool
	// loop is, per instruction, whether it lies in a loop: between a back edge's target and the back
	// edge. Its templates count inline in place of calling the shared kernels.
	loop []bool
	// gen is set for a plain generator's code (not a coroutine's or an async generator's), whose
	// yields park where the handler stack is empty (parks) and whose return ends a resume machine code
	// made (jitcore's HandPyGenResume).
	gen   bool
	parks []bool
}

// PyGlobals is what a Python function's global loads read: the arena offsets of the globals and the
// builtins dicts every frame the code runs in has, and of the word that mirrors the watched-dict
// epoch (py/runtime dictEpoch); or, for the program's code, the arena offset of the first slot of the
// program's globals (Program), a slot per name. Zero Dict and Program link no global load.
type PyGlobals struct{ Dict, Builtins, Epoch, Program uint32 }

// LinkPy links Python function fi of art, a LangPy artifact, through the link loop JS functions take,
// each instruction from Python's own template (pyTemplate) or a handoff, and makes its code
// executable. deaths is, per instruction, the temporaries the interpreter releases after it (where
// CPython's value stack pops them): an instruction with any hands off, the step releasing them. sites
// is, per instruction, the arena offset of its attribute or global cache entry (value.PyIC*), 0 for
// none; names is, per attribute load, the interned key of its name, 0 for none; glob is what its
// global loads read; defs is, per constant, whether it is a def's function, which each load of it
// makes.
func (k *Linker) LinkPy(art *bytecode.Artifact, fi int, deaths [][]uint16, sites, names []uint32, glob PyGlobals, defs []bool) (*PyCode, error) {
	fn := &art.Funcs[fi]
	n := int(fn.Length) / bytecode.InstrSize
	words := bytecode.Words(art.Code[fn.Entry : fn.Entry+fn.Length])
	hmap := bytecode.HandlerStacks(words)
	k.py = pyLink{deaths: deaths, sites: sites, names: names, glob: glob, defs: defs, native: make([]bool, n), handlers: hmap != nil, loop: pyLoops(art.Code[fn.Entry:fn.Entry+fn.Length], n)}
	if fi < len(art.PyFuncs) && art.PyFuncs[fi].Generator && !art.PyFuncs[fi].Coroutine {
		k.py.gen, k.py.parks = true, pyParks(words, hmap)
	}
	defer func() { k.py = pyLink{} }()
	l, err := k.link(art, fi, fi, nil, false)
	if err != nil {
		return nil, err
	}
	code, err := newCode(l, k.tb.Kernels())
	if placedFar(err) {
		// Placed out of a direct jump's reach of the kernels: this function and every one after enter
		// them through the kernel table.
		k.SetIndirect(true)
		clear(k.py.native)
		if l, err = k.link(art, fi, fi, nil, false); err == nil {
			code, err = newCode(l, k.tb.Kernels())
		}
	}
	if err != nil {
		return nil, err
	}
	return &PyCode{Code: code, Offsets: l.Offsets, Native: k.py.native, Entry: l.PyEntry}, nil
}

// pyTemplate puts in k.t the template of instruction pc (op, a, b, c) of the Python function k.at
// names; false for an instruction that hands off. A Python template does what vm.go's case does,
// reference counts and the temporaries' deaths after it included, or exits to its handoff before it
// changes anything (docs/75). NOP and JUMP link their JS templates, whose Python meaning is the same,
// when nothing dies after them, PyTemplate's when something does; every other op links the Python
// template the backend has for it (PyTemplate), which releases the deaths itself.
func (k *Linker) pyTemplate(pc int, op bytecode.Op, a, b, c uint16) bool {
	var deaths []uint16
	if pc < len(k.py.deaths) {
		deaths = k.py.deaths[pc]
	}
	k.tb.SetInline(pc < len(k.py.loop) && k.py.loop[pc])
	defer k.tb.SetInline(false)
	var t template
	ok := false
	switch op {
	case bytecode.OpNop, bytecode.OpJump:
		// A back edge is the interpreter's safe point: the interrupt, the GIL's switch request and a
		// due collection. The back-edge check before it takes the interrupt and yields to Go, where
		// the driver hands a switch request to the interpreter; no collection comes due in machine
		// code, which the driver enters only with none due and whose templates allocate only under
		// the paced ceiling (mem.HdrPrefixLimit) and into a births log of bounded room, missing to Go
		// past either.
		if len(deaths) == 0 {
			t, ok = k.tb.Template(op, a, b, c, 0, k.at.fn.NumRegs, k.at.unit)
		} else {
			t, ok = k.tb.PyTemplate(op, a, b, c, deaths)
		}
	case bytecode.OpPyGetAttr, bytecode.OpPyLoadMethod, bytecode.OpPySetAttr, bytecode.OpPySuperMethod:
		if pc < len(k.py.sites) && k.py.sites[pc] != 0 {
			var name uint32
			if pc < len(k.py.names) {
				name = k.py.names[pc]
			}
			t, ok = k.tb.PyAttrTemplate(op, a, b, c, deaths, k.py.sites[pc], uint32(pc), name)
		}
	case bytecode.OpPyGetItem, bytecode.OpPySetItem, bytecode.OpPyContains:
		var site uint32
		if pc < len(k.py.sites) {
			site = k.py.sites[pc]
		}
		t, ok = k.tb.PySubscrTemplate(op, a, b, c, deaths, site, uint32(pc))
	case bytecode.OpPushHandler, bytecode.OpPopHandler:
		if k.py.handlers && len(deaths) == 0 {
			t, ok = k.tb.Template(bytecode.OpNop, 0, 0, 0, 0, k.at.fn.NumRegs, k.at.unit)
		}
	case bytecode.OpPyCall, bytecode.OpPyCallMethod:
		nlocals := 0
		if k.at.fi < len(k.at.art.PyFuncs) {
			nlocals = len(k.at.art.PyFuncs[k.at.fi].Locals)
		}
		t, ok = k.tb.PyCallTemplate(op, a, b, c, uint32(pc), uint16(nlocals), deaths)
	case bytecode.OpPyCallKw:
		if pc < len(k.py.sites) && k.py.sites[pc] != 0 && k.at.fi < len(k.at.art.PyFuncs) {
			t, ok = k.tb.PyCallKwTemplate(a, b, c, uint32(pc), uint16(len(k.at.art.PyFuncs[k.at.fi].Locals)), deaths, k.py.sites[pc])
		}
	case bytecode.OpGetBox:
		t, ok = k.tb.PyGetBoxTemplate(a, b, deaths)
	case bytecode.OpGetUpval:
		if k.at.fi < len(k.at.art.PyFuncs) {
			t, ok = k.tb.PyGetUpvalTemplate(a, k.at.art.PyFuncs[k.at.fi].ClosureReg, int(b), deaths)
		}
	case bytecode.OpLoadConst:
		if int(b) < len(k.py.defs) && !k.py.defs[b] {
			t, ok = k.tb.PyTemplate(op, a, b, c, deaths)
		}
	case bytecode.OpPyForIter:
		t, ok = k.tb.PyForIterTemplate(a, b, c, deaths, uint32(pc))
	case bytecode.OpPyYield:
		t, ok = k.tb.PyYieldTemplate(a, b, c, uint32(pc), k.at.fn.NumRegs, k.py.gen && pc < len(k.py.parks) && k.py.parks[pc])
	case bytecode.OpReturn:
		t, ok = k.tb.PyReturnTemplate(a, k.at.fn.NumRegs, k.py.gen)
	case bytecode.OpPyGetGlobal:
		switch g := k.py.glob; {
		case pc < len(k.py.sites) && k.py.sites[pc] != 0 && g.Dict != 0:
			t, ok = k.tb.PyGlobalTemplate(a, deaths, k.py.sites[pc], g.Dict, g.Builtins, g.Epoch)
		case g.Program != 0 && int(b) < len(k.at.art.Strings):
			var site uint32
			if pc < len(k.py.sites) {
				site = k.py.sites[pc]
			}
			t, ok = k.tb.PyProgGlobalTemplate(a, deaths, g.Program+uint32(b)*mem.SlotSize, site, g.Builtins)
		}
	default:
		t, ok = k.tb.PyTemplate(op, a, b, c, deaths)
	}
	if !ok || slices.Contains(t.Exits, 0) {
		return false // no template, or one that is its handoff alone
	}
	k.t = t
	k.py.native[pc] = true
	return true
}

// pyOps is the first Python op: core and JS ops sit below it.
const pyOps = bytecode.OpPyAdd

// pyBackEdge reports whether instruction pc of body, op, is a Python branch to itself or back, which
// the back-edge check precedes as JS's jumps (isJump): machine code looping on one runs Go's
// preemption and the interrupt there. So does a call, whose template may enter its callee's code:
// recursion in machine code takes them on each call, its yield resuming at the call.
func pyBackEdge(body []byte, pc int, op bytecode.Op) bool {
	if op == bytecode.OpPyCall || op == bytecode.OpPyCallMethod || op == bytecode.OpPyCallKw {
		return true
	}
	return op >= pyOps && op.HasTarget() && bytecode.TargetAt(body, pc*bytecode.InstrSize) <= pc*bytecode.InstrSize
}

// pyLoops is, per instruction of body, which has n, whether it lies between a back branch's target
// and the branch.
func pyLoops(body []byte, n int) []bool {
	loop := make([]bool, n)
	for pc := range n {
		op, _, _, _ := bytecode.DecodeAt(body, pc*bytecode.InstrSize)
		if !op.HasTarget() {
			continue
		}
		if to := bytecode.TargetAt(body, pc*bytecode.InstrSize) / bytecode.InstrSize; to <= pc {
			for i := to; i <= pc; i++ {
				loop[i] = true
			}
		}
	}
	return loop
}

// pyParks is, per instruction of words, whether it runs with no handler installed: always in a
// function that installs none, else where its static stack (hmap) is empty.
func pyParks(words []uint64, hmap *bytecode.HandlerMap) []bool {
	parks := make([]bool, len(words))
	none := !slices.ContainsFunc(words, func(w uint64) bool { return bytecode.WordOp(w) == bytecode.OpPushHandler })
	var sites [8]bytecode.HandlerSite
	for pc := range words {
		parks[pc] = none || hmap != nil && len(hmap.Stack(sites[:0], pc)) == 0
	}
	return parks
}
