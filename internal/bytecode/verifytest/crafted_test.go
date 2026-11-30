package verifytest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func cloneArt(a *bytecode.Artifact) *bytecode.Artifact {
	m := *a
	m.Code = append([]byte(nil), a.Code...)
	m.Funcs = append([]bytecode.FuncProto(nil), a.Funcs...)
	m.PyFuncs = append([]bytecode.PyFunc(nil), a.PyFuncs...)
	m.Constants = append(m.Constants[:0:0], a.Constants...)
	return &m
}

func findOp(a *bytecode.Artifact, fi int, op bytecode.Op) int {
	f := a.Funcs[fi]
	for pc := int(f.Entry); pc < int(f.Entry+f.Length); pc += bytecode.InstrSize {
		if o, _, _, _ := bytecode.DecodeAt(a.Code, pc); o == op {
			return pc
		}
	}
	return -1
}

func setField(a *bytecode.Artifact, pc, field int, v uint16) {
	a.Code[pc+2+2*field], a.Code[pc+3+2*field] = byte(v), byte(v>>8)
}

func setOp(a *bytecode.Artifact, pc int, op bytecode.Op) {
	hi := a.Code[pc+1] &^ byte(bytecode.OpMask>>8)
	a.Code[pc], a.Code[pc+1] = byte(op), byte(op>>8)|hi
}

type crafted struct {
	name string
	art  *bytecode.Artifact
}

// craftedCases are artifacts edited past what a compiler writes, each one that ran unsafely
// before Verify refused it.
func craftedCases(t *testing.T) []crafted {
	var out []crafted
	py := func(src string) *bytecode.Artifact {
		a, err := compilePy("r.py", src)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	cjs := func(src string) *bytecode.Artifact {
		a, err := compileJS("r.js", src, false)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	closure := "import gc\ndef f():\n    x = 1\n    def g():\n        nonlocal x\n        x = [i for i in range(50)]\n        return x\n    return g\nfor i in range(300):\n    f()()\n    gc.collect()\nprint('ok', f()()[:3])\n"
	inner := func(a *bytecode.Artifact) int {
		for i, p := range a.PyFuncs {
			if p.Frees > 0 && len(a.Funcs[i].Upvalues) > 0 {
				return i
			}
		}
		t.Fatal("no closure")
		return -1
	}
	// P1: a Python closure whose upvalue descriptors are dropped while Frees stays: PyMakeFunc builds no
	// upvalue array (ref 0) and GetUpval/SetUpval 0 < Frees passes Verify.
	{
		a := cloneArt(py(closure))
		g := inner(a)
		a.Funcs[g].Upvalues = nil
		out = append(out, crafted{"py-upvals-dropped", a})
	}
	// P2: Frees raised past the descriptors; GetUpval/SetUpval index 7 of a one-entry upvalue array.
	{
		a := cloneArt(py(closure))
		g := inner(a)
		a.PyFuncs[g].Frees = 8
		for _, op := range []bytecode.Op{bytecode.OpGetUpval} {
			if pc := findOp(a, g, op); pc >= 0 {
				setField(a, pc, 1, 7)
			}
		}
		if pc := findOp(a, g, bytecode.OpSetUpval); pc >= 0 {
			setField(a, pc, 0, 7)
		}
		out = append(out, crafted{"py-frees-past-upvals", a})
	}
	// P4: a function constant (made with no captures) of a function with free variables.
	{
		a := cloneArt(py(closure))
		a.Constants = append(a.Constants, value.Value{Kind: model.KFunc, Payload: uint64(inner(a))})
		out = append(out, crafted{"py-kfunc-with-frees", a})
	}
	// P5: free variables on the module function, which nothing makes with captures.
	{
		a := cloneArt(py(closure))
		a.PyFuncs[0].Frees, a.PyFuncs[0].ClosureReg = 1, a.Funcs[0].NumRegs
		a.Funcs[0].NumRegs++
		a.Funcs[0].Upvalues = []bytecode.UpvalSource{{Index: 0}}
		out = append(out, crafted{"py-module-frees", a})
	}
	// Immediates outside their kind's values.
	for _, kc := range []struct {
		name    string
		py      bool
		kind    uint64
		payload uint64
	}{
		{"py-const-int-big", true, model.KInt, 1 << 63},
		{"py-const-bool-7", true, model.KBool, 7},
		{"js-const-bool-7", false, value.KindBool, 7},
		{"js-const-undefined-payload", false, value.KindUndefined, 9},
	} {
		var a *bytecode.Artifact
		if kc.py {
			a = cloneArt(py("x = 1\n"))
		} else {
			a = cloneArt(cjs("var x = 1; x"))
		}
		a.Constants = append(a.Constants, value.Value{Kind: kc.kind, Payload: kc.payload})
		out = append(out, crafted{kc.name, a})
	}
	// J1: a JS closure made with MakeFunc (no captures) though its proto has upvalues.
	{
		src := "var mk = function(){ let x = 1; return function(){ x = {a: [1,2,3]}; return x }; }; var s = 0; for (var i = 0; i < 3000; i++) s += mk()().a.length; s"
		a := cloneArt(cjs(src))
		done := false
		for fi := range a.Funcs {
			if pc := findOp(a, fi, bytecode.OpMakeClosure); pc >= 0 {
				_, _, b, _ := bytecode.DecodeAt(a.Code, pc)
				if len(a.Funcs[b].Upvalues) > 0 {
					setOp(a, pc, bytecode.OpMakeFunc)
					setField(a, pc, 2, 0)
					done = true
					break
				}
			}
		}
		if !done {
			t.Fatal("no MakeClosure")
		}
		out = append(out, crafted{"js-makefunc-with-upvals", a})
	}
	// J2: two MakeFunc'd closures of different calls: a write through one is read through the other.
	{
		src := "var mk = function(){ let x = 1; return [function(v){ x = v }, function(){ return x }]; }; var p = mk(), q = mk(); p[0]('from-p'); String(q[1]())"
		a := cloneArt(cjs(src))
		for fi := range a.Funcs {
			f := a.Funcs[fi]
			for pc := int(f.Entry); pc < int(f.Entry+f.Length); pc += bytecode.InstrSize {
				if o, _, b, _ := bytecode.DecodeAt(a.Code, pc); o == bytecode.OpMakeClosure && len(a.Funcs[b].Upvalues) > 0 {
					setOp(a, pc, bytecode.OpMakeFunc)
					setField(a, pc, 2, 0)
				}
			}
		}
		out = append(out, crafted{"js-alias", a})
	}
	// Constant kinds: a constant whose kind the pool check does not know, loaded as is.
	addConst := func(a *bytecode.Artifact, kind, payload uint64) uint16 {
		a.Constants = append(a.Constants, value.Value{Kind: kind, Payload: payload})
		return uint16(len(a.Constants) - 1)
	}
	retarget := func(a *bytecode.Artifact, op bytecode.Op, field int, k uint16) bool {
		hit := false
		for fi := range a.Funcs {
			f := a.Funcs[fi]
			for pc := int(f.Entry); pc < int(f.Entry+f.Length); pc += bytecode.InstrSize {
				if o, _, _, _ := bytecode.DecodeAt(a.Code, pc); o == op {
					setField(a, pc, field, k)
					hit = true
				}
			}
		}
		return hit
	}
	pyConst := "x = 12345\ny = [x]\nprint(len(y), x)\n"
	for _, kc := range []struct {
		name    string
		kind    uint64
		payload uint64
	}{
		{"py-const-bytes-index", model.KBytesConst, 1 << 20},
		{"py-const-complex-index", model.KComplexConst, 1 << 20},
		{"py-const-forged-list", model.KList, 0x10},
		{"py-const-forged-list-far", model.KList, 0xF0000000},
	} {
		a := cloneArt(py(pyConst))
		k := addConst(a, kc.kind, kc.payload)
		// point the LoadConst of 12345 at the new constant
		for fi := range a.Funcs {
			f := a.Funcs[fi]
			for pc := int(f.Entry); pc < int(f.Entry+f.Length); pc += bytecode.InstrSize {
				if o, _, b, _ := bytecode.DecodeAt(a.Code, pc); o == bytecode.OpLoadConst && int(b) < len(a.Constants)-1 && a.Constants[b].Kind != value.KindStringConst {
					setField(a, pc, 1, k)
				}
			}
		}
		out = append(out, crafted{kc.name, a})
	}
	jsConst := "var x = 1.25e300; var r = /ab+c/g; var o = {p: x}; String(r.test('xabbcx')) + String(/ab+c/.test('xabbcx')) + typeof x + String(Object.keys(x).length) + o.p"
	for _, kc := range []struct {
		name    string
		kind    uint64
		payload uint64
		op      bytecode.Op
		field   int
	}{
		{"js-const-forged-object", value.KindObject, 0x40, bytecode.OpLoadConst, 1},
		{"js-const-forged-object-far", value.KindObject, 0xF0000000, bytecode.OpLoadConst, 1},
		{"js-regexp-number-source", value.KindNumber, 0x3FB999999999999A, bytecode.OpNewRegExp, 1},
		{"js-regexplit-number-source", value.KindNumber, 0x3FB999999999999A, bytecode.OpRegExpLitTest, 1},
	} {
		a := cloneArt(cjs(jsConst))
		k := addConst(a, kc.kind, kc.payload)
		if kc.op == bytecode.OpLoadConst {
			for fi := range a.Funcs {
				f := a.Funcs[fi]
				for pc := int(f.Entry); pc < int(f.Entry+f.Length); pc += bytecode.InstrSize {
					if o, _, b, _ := bytecode.DecodeAt(a.Code, pc); o == bytecode.OpLoadConst && int(b) < len(a.Constants)-1 && a.Constants[b].IsNumber() {
						setField(a, pc, 1, k)
					}
				}
			}
		} else if !retarget(a, kc.op, kc.field, k) {
			t.Fatalf("%s: no %v in the artifact", kc.name, kc.op)
		}
		out = append(out, crafted{kc.name, a})
	}
	// Python side tables that index the frame or the body.
	sideSrc := "def f(a):\n    b = a + 1\n    for i in range(2):\n        b += i\n    try:\n        1 / 0\n    except ZeroDivisionError as e:\n        b += 1\n    c = [x for x in range(3)]\n    return sorted(locals())\nfor _ in range(3):\n    print(f(1))\n"
	sides := []struct {
		name string
		f    func(*bytecode.PyFunc, *bytecode.FuncProto)
	}{
		{"locals-long", func(p *bytecode.PyFunc, fn *bytecode.FuncProto) {
			for i := 0; i < 600; i++ {
				p.Locals = append(p.Locals, fmt.Sprintf("v%d", i))
			}
		}},
		{"complocal-reg", func(p *bytecode.PyFunc, fn *bytecode.FuncProto) {
			p.CompLocals = append(p.CompLocals, bytecode.CompLocal{Reg: 60000, Name: "q", Lo: 0, Hi: 1 << 20})
		}},
		{"loops-lo", func(p *bytecode.PyFunc, fn *bytecode.FuncProto) {
			p.Loops = append(p.Loops, bytecode.LoopRange{Lo: 1 << 20, Hi: 1<<20 + 1})
		}},
		{"handlers-reg", func(p *bytecode.PyFunc, fn *bytecode.FuncProto) {
			p.Handlers = append(p.Handlers, bytecode.HandlerRange{Lo: 0, Hi: 1 << 20, Reg: 60000})
		}},
		{"liveregs", func(p *bytecode.PyFunc, fn *bytecode.FuncProto) { p.LiveRegs = append(p.LiveRegs, 60000) }},
		{"stmts", func(p *bytecode.PyFunc, fn *bytecode.FuncProto) { p.Stmts = append(p.Stmts, 1<<30) }},
	}
	for _, sd := range sides {
		a := cloneArt(py(sideSrc))
		for fi := range a.PyFuncs {
			sd.f(&a.PyFuncs[fi], &a.Funcs[fi])
		}
		out = append(out, crafted{"pyside-" + sd.name, a})
	}
	// P3: PyDictMerge with A < 2: the interpreter reads the callee at register A-2, below the frame.
	{
		a := cloneArt(py("def h(**k):\n    return k\ndef t(D):\n    return h(**D, **D)\nprint(t({'x': 1}))\n"))
		for fi := range a.Funcs {
			if pc := findOp(a, fi, bytecode.OpPyDictMerge); pc >= 0 {
				_, x, _, _ := bytecode.DecodeAt(a.Code, pc)
				// move the dict being built down to register 0 so A-2 = -2
				for p := int(a.Funcs[fi].Entry); p < int(a.Funcs[fi].Entry+a.Funcs[fi].Length); p += bytecode.InstrSize {
					o, pa, pb, pc2 := bytecode.DecodeAt(a.Code, p)
					spec, _ := bytecode.OperandKinds(bytecode.LangPy, o)
					fs := [3]uint16{pa, pb, pc2}
					for k := 0; k < 3; k++ {
						if spec[k] == bytecode.OperandReg && fs[k] == x {
							setField(a, p, k, 0)
						} else if spec[k] == bytecode.OperandReg && fs[k] == 0 {
							setField(a, p, k, x)
						}
					}
				}
			}
		}
		out = append(out, crafted{"py-dictmerge-a-lt-2", a})
	}
	// K: the producer of a cell an op dereferences is dropped, so the register holds whatever it held
	// before (an int, None, undefined) where the op takes its payload as a box, list, set or dict ref.
	for _, k := range []struct {
		name string
		art  *bytecode.Artifact
		def  bytecode.Op
	}{
		{"js-box", cjs("function f() { return () => this }\nf()()\n"), bytecode.OpBoxLocal},
		{"py-cell", py("def f():\n    x = 1\n    def g():\n        return x\n    x = 2\n    return g\nf()()\n"), bytecode.OpBoxLocal},
		{"py-list", py("a = [1]\nb = [*a, *a]\n"), bytecode.OpPyBuildList},
		{"py-set", py("a = [1]\nb = {*a, *a}\n"), bytecode.OpPyBuildSet},
		{"py-dict", py("a = {1: 2}\nb = {**a, **a}\n"), bytecode.OpPyBuildDict},
		{"py-kwargs", py("def f(**k): pass\na = {'x': 1}\nf(**a, y=2)\n"), bytecode.OpPyBuildDict},
	} {
		dropped := 0
		for _, f := range k.art.Funcs {
			for pc := int(f.Entry); pc < int(f.Entry+f.Length); pc += bytecode.InstrSize {
				if o, _, _, _ := bytecode.DecodeAt(k.art.Code, pc); o == k.def {
					setOp(k.art, pc, bytecode.OpNop)
					dropped++
				}
			}
		}
		if dropped == 0 {
			t.Fatalf("%s: no %v", k.name, k.def)
		}
		out = append(out, crafted{"kind-" + k.name, k.art})
	}
	// K2: the box of a cell is overwritten inside a try body; only the except clause, reached by the
	// handler edge, stores through it again.
	{
		a := py("def f():\n    x = 1\n    def g():\n        return x\n    try:\n        x = 2\n    except Exception:\n        x = 3\n    return g\nf()\n")
		done := false
		for _, f := range a.Funcs {
			push := -1
			for pc := int(f.Entry); pc < int(f.Entry+f.Length) && !done; pc += bytecode.InstrSize {
				switch o, _, _, _ := bytecode.DecodeAt(a.Code, pc); {
				case o == bytecode.OpPushHandler:
					push = pc
				case o == bytecode.OpSetBox && push >= 0:
					setOp(a, pc, bytecode.OpMov)
					done = true
				}
			}
		}
		if !done {
			t.Fatal("no store in a try body")
		}
		out = append(out, crafted{"kind-handler-edge", a})
	}
	// K3: the box of a cell is overwritten on one arm of an if only; the store after the merge holds a
	// box on the other arm alone.
	{
		a := py("def f(c):\n    x = 1\n    def g():\n        return x\n    if c:\n        x = 2\n    x = 3\n    return g\nf(1)\n")
		done := false
		for _, f := range a.Funcs {
			n := 0
			for pc := int(f.Entry); pc < int(f.Entry+f.Length) && !done; pc += bytecode.InstrSize {
				if o, _, _, _ := bytecode.DecodeAt(a.Code, pc); o == bytecode.OpSetBox {
					if n++; n == 2 {
						setOp(a, pc, bytecode.OpMov)
						done = true
					}
				}
			}
		}
		if !done {
			t.Fatal("no store on an if arm")
		}
		out = append(out, crafted{"kind-join", a})
	}
	// K5: a GETITERATOR that also loads the next method (C bit 2) writes A+1, here a box a store
	// then goes through.
	{
		a := cjs("function f(p) { var x = 1; var g = function () { return x }; x = p + 1; return g }\nf(1)\n")
		done := false
		for _, f := range a.Funcs {
			for pc := int(f.Entry) + bytecode.InstrSize; pc < int(f.Entry+f.Length) && !done; pc += bytecode.InstrSize {
				if o, x, _, _ := bytecode.DecodeAt(a.Code, pc); o == bytecode.OpSetBox && x >= 1 {
					at := pc - bytecode.InstrSize
					setOp(a, at, bytecode.OpGetIterator)
					setField(a, at, 0, x-1)
					setField(a, at, 1, x-1)
					setField(a, at, 2, 2)
					done = true
				}
			}
		}
		if !done {
			t.Fatal("no store through a box past register 0")
		}
		out = append(out, crafted{"kind-getiterator-next", a})
	}
	// K4: an ALIASIMPORT on a register that never held a box keeps no box.
	{
		a := cjs("function f() { return () => this }\nf()()\n")
		done := false
		for _, f := range a.Funcs {
			for pc := int(f.Entry); pc < int(f.Entry+f.Length); pc += bytecode.InstrSize {
				if o, _, _, _ := bytecode.DecodeAt(a.Code, pc); o == bytecode.OpBoxLocal {
					setOp(a, pc, bytecode.OpAliasImport)
					done = true
				}
			}
		}
		if !done {
			t.Fatal("no BOXLOCAL")
		}
		out = append(out, crafted{"kind-alias-import", a})
	}
	// C: a closure-context op, which no compiler emits: GETCTX takes R[0]'s payload as a context.
	{
		a := cloneArt(cjs("function f() { var u; return u }\nf()\n"))
		pc := findOp(a, 1, bytecode.OpLoadUndef)
		if pc < 0 {
			t.Fatal("no LOADUNDEF")
		}
		setOp(a, pc, bytecode.OpGetCtx)
		out = append(out, crafted{"ctx-op", a})
	}
	// C2: a closure born in a context: its function cell keeps R[C-1]'s payload where its upvalues go.
	{
		a := cloneArt(cjs("function f() { var x = 1; return () => x }\nf()()\n"))
		done := false
		for fi := range a.Funcs {
			if pc := findOp(a, fi, bytecode.OpMakeClosure); pc >= 0 {
				setField(a, pc, 2, 1)
				done = true
			}
		}
		if !done {
			t.Fatal("no MAKECLOSURE")
		}
		out = append(out, crafted{"makeclosure-ctx", a})
	}
	// R: a top-level function given an upvalue, which it runs with no closure to read it from.
	{
		a := cloneArt(cjs("var x = 1\nx\n"))
		a.Funcs[0].Upvalues = []bytecode.UpvalSource{{FromParentLocal: true, Index: 0}}
		out = append(out, crafted{"js-root-upvalues", a})
	}
	// M: a function naming a module past the artifact's module functions, which tracebacks index.
	{
		a := cloneArt(py("def f():\n    return 1\nf()\n"))
		a.PyFuncs[1].ModuleOf = 40000
		out = append(out, crafted{"py-moduleof", a})
	}
	return out
}

// TestVerifyRefusesCrafted checks Verify refuses each crafted artifact: forged constant kinds,
// constants of the wrong kind, upvalues a function is not given, side tables past the frame or
// the body, and a keyword merge with no callee register.
func TestVerifyRefusesCrafted(t *testing.T) {
	for _, c := range craftedCases(t) {
		err := bytecode.Verify(c.art)
		if err == nil {
			t.Errorf("%s: Verify accepts it", c.name)
		} else if strings.HasPrefix(c.name, "kind-") && !strings.Contains(err.Error(), "is not proven to hold") {
			t.Errorf("%s: Verify refuses it for another reason: %v", c.name, err)
		}
	}
}
