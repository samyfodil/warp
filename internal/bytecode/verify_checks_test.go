package bytecode

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

type checkCase struct {
	name string
	edit func(a *Artifact)
	want string
}

// checkArtifact is a two-function artifact of lang that Verify accepts: a main function with room
// for one instruction to be replaced at pc 0 and a child taking one parameter. Each case edits it
// into one that breaks a single check.
func checkArtifact(lang Lang) *Artifact {
	code := make([]byte, 3*InstrSize)
	EncodeInto(code[0:], OpLoadConst, 0, 0, 0)
	EncodeInto(code[8:], OpReturn, 0, 0, 0)
	EncodeInto(code[16:], OpReturn, 0, 0, 0)
	a := &Artifact{Lang: lang, Code: code, Constants: []value.Value{value.Number(1)},
		Funcs: []FuncProto{{NumRegs: 8, Length: 2 * InstrSize}, {Entry: 2 * InstrSize, NumParams: 1, NumRegs: 8, Length: InstrSize}}}
	if lang == LangPy {
		a.Constants = []value.Value{{Kind: value.KindNull}}
		a.Strings = []string{"x"}
		a.PyFuncs = []PyFunc{{}, {Params: []string{"x"}}}
	}
	return a
}

func putInstr(a *Artifact, op Op, x, y, z uint16) { EncodeInto(a.Code[0:], op, x, y, z) }

func runChecks(t *testing.T, lang Lang, cases []checkCase) {
	if err := Verify(checkArtifact(lang)); err != nil {
		t.Fatalf("the base artifact: %v", err)
	}
	for _, c := range cases {
		a := checkArtifact(lang)
		c.edit(a)
		err := Verify(a)
		if err == nil {
			t.Errorf("%s: Verify accepted it", c.name)
		} else if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: refused for another reason: %v (want %q)", c.name, err, c.want)
		}
	}
}

// TestVerifyChecksJS holds one case per JavaScript-side check of Verify to the check's own error, so
// that dropping any one of them fails a test rather than another check refusing the same artifact.
func TestVerifyChecksJS(t *testing.T) {
	runChecks(t, LangJS, []checkCase{
		{"tagged template site", func(a *Artifact) { putInstr(a, OpTemplateObject, 0, 0, 0) }, "template site 0 outside"},
		{"concat site", func(a *Artifact) { putInstr(a, OpConcatTemplate, 0, 0, 0) }, "template site 0 outside"},
		{"concat without segments", func(a *Artifact) {
			a.Concats = []ConcatSite{{}}
			putInstr(a, OpConcatTemplate, 0, 0, 0)
		}, "no segments"},
		{"concat substitutions", func(a *Artifact) {
			a.Constants = []value.Value{value.StringConst(0)}
			a.Strings = []string{""}
			a.Concats = []ConcatSite{{SegConsts: make([]uint16, 20)}}
			putInstr(a, OpConcatTemplate, 0, 0, 0)
		}, "substitution registers"},
		{"concat segment constant", func(a *Artifact) { a.Concats = []ConcatSite{{SegConsts: []uint16{5}}} }, "segment constant"},
		{"raw and cooked", func(a *Artifact) { a.Templates = []TemplateSite{{Raw: []string{"a"}}} }, "raw"},
		{"makefunc with upvalues", func(a *Artifact) {
			a.Funcs[1].Upvalues = []UpvalSource{{FromParentLocal: true}}
			putInstr(a, OpMakeFunc, 0, 1, 0)
		}, "made with none"},
		{"closure born in a context", func(a *Artifact) { putInstr(a, OpMakeClosure, 0, 1, 1) }, "no compiler emits one"},
		{"captured local", func(a *Artifact) {
			a.Funcs[1].Upvalues = []UpvalSource{{FromParentLocal: true, Index: 9}}
			putInstr(a, OpMakeClosure, 0, 1, 0)
		}, "captured register"},
		{"captured upvalue", func(a *Artifact) {
			a.Funcs[1].Upvalues = []UpvalSource{{Index: 3}}
			putInstr(a, OpMakeClosure, 0, 1, 0)
		}, "captured upvalue"},
		{"env publish shape", func(a *Artifact) { putInstr(a, OpEnvPublish, 0, 0, 0) }, "env shape"},
		{"rest register", func(a *Artifact) { a.Funcs[0].HasRest, a.Funcs[0].RestReg = true, 9 }, "rest register"},
		{"this-box register", func(a *Artifact) { a.Funcs[0].DerivedThisBoxReg = 10 }, "this-box register"},
		{"mapped parameter", func(a *Artifact) { a.Funcs[0].Rare = &FuncRare{MappedParamSlots: []uint16{9}} }, "mapped parameter register"},
		{"env register", func(a *Artifact) { a.EnvShapes = []EnvShape{{Regs: []uint16{9}}} }, "env register"},
		{"wide constant pool", func(a *Artifact) {
			a.WideConstants = []value.Value{{Kind: value.KindObject}}
		}, "of kind"},
		{"for-of region", func(a *Artifact) { a.Funcs[0].Rare = &FuncRare{FastForOf: []FastForOfRegion{{Start: 16, End: 8}}} }, "for-of region"},
		{"for-of source", func(a *Artifact) {
			a.Funcs[0].Rare = &FuncRare{FastForOf: []FastForOfRegion{{Start: 0, End: 8, Src: 9}}}
		}, "for-of register"},
		{"for-of index", func(a *Artifact) {
			a.Funcs[0].Rare = &FuncRare{FastForOf: []FastForOfRegion{{Start: 0, End: 8, Idx: 9}}}
		}, "for-of register"},
		{"closure-context op", func(a *Artifact) { putInstr(a, OpNewCtx, 0, 0, 0) }, "no compiler emits it"},
		{"python op", func(a *Artifact) { putInstr(a, OpPyAdd, 0, 0, 0) }, "in a js artifact"},
		{"wide constant", func(a *Artifact) { putInstr(a, OpLoadWideConst, 0, 0, 0) }, "wide constant"},
		{"constant kind", func(a *Artifact) { a.Constants[0] = value.Value{Kind: value.KindObject} }, "of kind"},
		{"python constant kind", func(a *Artifact) { a.Constants[0] = value.Value{Kind: model.KFloat} }, "of kind"},
		{"top-level upvalues", func(a *Artifact) { a.Funcs[0].Upvalues = []UpvalSource{{}} }, "top-level"},
		{"position row cut short", func(a *Artifact) { a.Funcs[1].Positions = []byte{0x02, 0x04, 0x80} }, "position table"},
		{"position row past 64 bits", func(a *Artifact) {
			a.Funcs[1].Positions = []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
		}, "position table"},
	})
}

// TestVerifyChecksPython is TestVerifyChecksJS for the Python side: the signature, side tables,
// constants and the Python-only operand forms.
func TestVerifyChecksPython(t *testing.T) {
	runChecks(t, LangPy, []checkCase{
		{"method call without a receiver", func(a *Artifact) { putInstr(a, OpPyCallMethod, 0, 0, 0) }, "no receiver"},
		{"intrinsic", func(a *Artifact) { putInstr(a, OpPyIntrinsic, 0, 0, 0xFFFF) }, "not defined"},
		{"keyword merge callee", func(a *Artifact) { putInstr(a, OpPyDictMerge, 1, 0, 0) }, "no callee register"},
		{"wide python constant", func(a *Artifact) { putInstr(a, OpPyLoadConstW, 0, 5, 0) }, "outside the pool"},
		{"signature", func(a *Artifact) { a.PyFuncs[1].Params = nil }, "signature"},
		{"module of", func(a *Artifact) { a.PyFuncs[1].ModuleOf = 3 }, "code of module"},
		{"module function with free variables", func(a *Artifact) {
			a.Funcs[0].Upvalues = []UpvalSource{{}}
			a.PyFuncs[0].Frees, a.PyFuncs[0].ClosureReg = 1, 1
		}, "module function"},
		{"free variables and upvalues", func(a *Artifact) { a.PyFuncs[1].Frees = 1 }, "free variables for"},
		{"default constant", func(a *Artifact) { a.PyFuncs[1].Defaults = []int32{5} }, "default constant"},
		{"local names", func(a *Artifact) { a.PyFuncs[0].Locals = make([]string, 9) }, "local names"},
		{"loop range", func(a *Artifact) { a.PyFuncs[0].Loops = []LoopRange{{Lo: 1, Hi: 9}} }, "loop range"},
		{"loop start", func(a *Artifact) { a.PyFuncs[0].Loops = []LoopRange{{Lo: 2, Hi: 2}} }, "loop instruction"},
		{"handler range", func(a *Artifact) { a.PyFuncs[0].Handlers = []HandlerRange{{Lo: 1, Hi: 9}} }, "handler range"},
		{"handler register", func(a *Artifact) { a.PyFuncs[0].Handlers = []HandlerRange{{Reg: 9}} }, "handler register"},
		{"comprehension range", func(a *Artifact) { a.PyFuncs[0].CompLocals = []CompLocal{{Lo: 1, Hi: 9}} }, "comprehension range"},
		{"comprehension register", func(a *Artifact) { a.PyFuncs[0].CompLocals = []CompLocal{{Reg: 9}} }, "comprehension register"},
		{"statement", func(a *Artifact) { a.PyFuncs[0].Stmts = []uint32{2} }, "statement instruction"},
		{"live bounds count", func(a *Artifact) { a.PyFuncs[0].LiveRegs = make([]uint16, 3) }, "live-register bounds"},
		{"live bound", func(a *Artifact) { a.PyFuncs[0].LiveRegs = []uint16{9} }, "live-register bound"},
		{"constant kind", func(a *Artifact) { a.Constants[0] = value.Value{Kind: value.KindObject} }, "of kind"},
		{"small int", func(a *Artifact) { a.Constants[0] = value.Value{Kind: model.KInt, Payload: 1 << 62} }, "small range"},
		{"function constant with free variables", func(a *Artifact) {
			a.Funcs[1].Upvalues = []UpvalSource{{}}
			a.PyFuncs[1].Frees, a.PyFuncs[1].ClosureReg = 1, 1
			a.Constants[0] = value.Value{Kind: model.KFunc, Payload: 1}
		}, "has free variables"},
		{"closure register", func(a *Artifact) {
			a.Funcs[1].Upvalues = []UpvalSource{{}}
			a.PyFuncs[1].Frees, a.PyFuncs[1].ClosureReg = 1, 9
		}, "closure register"},
		{"function constant", func(a *Artifact) { a.Constants[0] = value.Value{Kind: model.KFunc, Payload: 9} }, "function 9 outside"},
		{"python signatures", func(a *Artifact) { a.PyFuncs = a.PyFuncs[:1] }, "Python signatures"},
		{"javascript op", func(a *Artifact) { putInstr(a, OpTemplateObject, 0, 0, 0) }, "in a py artifact"},
	})
}

// foldRowWithArgc is a builtin fold row of at least n arguments.
func foldRowWithArgc(t *testing.T, n int) uint16 {
	t.Helper()
	for id := range NumBuiltinFolds {
		if BuiltinFoldRowOf(id).Argc >= n {
			return uint16(id)
		}
	}
	t.Fatalf("no builtin fold takes %d arguments", n)
	return 0
}

// TestVerifyChecksConditionalOperands covers the operands whose kind depends on another operand or on
// the artifact, which Verify checks past its operand table.
func TestVerifyChecksConditionalOperands(t *testing.T) {
	fold := foldRowWithArgc(t, 2)
	runChecks(t, LangJS, []checkCase{
		{"super get key", func(a *Artifact) { putInstr(a, OpSuperGet, 0, 9, 1) }, "key register"},
		{"super get name", func(a *Artifact) { putInstr(a, OpSuperGet, 0, 0, 0) }, "not a string"},
		{"super set key", func(a *Artifact) { putInstr(a, OpSuperSet, 9, 0, 1) }, "key register"},
		{"super set name", func(a *Artifact) { putInstr(a, OpSuperSet, 0, 0, 0) }, "not a string"},
		{"builtin fold arguments", func(a *Artifact) { putInstr(a, OpBuiltinFold, 0, 5, fold) }, "argument registers"},
		{"finally register", func(a *Artifact) { putInstr(a, OpPushHandler, 0, 7, 1) }, "finally register"},
		{"next-method register", func(a *Artifact) { putInstr(a, OpGetIterator, 7, 0, 2) }, "next-method register"},
		{"global name", func(a *Artifact) { putInstr(a, OpGetGlobal, 0, 0, 0) }, "not a string"},
	})
	runChecks(t, LangPy, []checkCase{
		{"make function capture", func(a *Artifact) {
			a.Funcs[1].Upvalues = []UpvalSource{{FromParentLocal: true, Index: 9}}
			a.PyFuncs[1].Frees, a.PyFuncs[1].ClosureReg = 1, 1
			putInstr(a, OpPyMakeFunc, 0, 1, 2)
		}, "captured register"},
		{"keyword call arguments", func(a *Artifact) { putInstr(a, OpPyCallKw, 0, 9, 0) }, "argument registers"},
		{"set items", func(a *Artifact) { putInstr(a, OpPyBuildSet, 0, 6, 5) }, "item registers"},
		{"format operand", func(a *Artifact) { putInstr(a, OpPyFormat, 0, 9, 0) }, "operand register"},
		{"format operands", func(a *Artifact) { putInstr(a, OpPyFormat, 0, 7, 4) }, "operand registers"},
		{"intrinsic arguments", func(a *Artifact) { putInstr(a, OpPyIntrinsic, 0, 7, PyIntrTypeVar) }, "argument registers"},
		{"class keywords", func(a *Artifact) { putInstr(a, OpPyMakeClass, 0, 5, 1) }, "keywords register"},
		{"assert message", func(a *Artifact) { putInstr(a, OpPyAssertFail, 9, 1, 0) }, "message register"},
	})
}

const wideInstrs, wideFuncs = 70000, 70000

// wideArtifact is a function of wideInstrs instructions, past what a 16-bit operand reaches, that
// jumps to target and makes function fn with op, among wideFuncs functions.
func wideArtifact(target, fn int, op Op) *Artifact {
	code := make([]byte, wideInstrs*InstrSize)
	for pc := 0; pc < len(code); pc += InstrSize {
		EncodeInto(code[pc:], OpLoadUndef, 0, 0, 0)
	}
	EncodeInto(code[0:], OpJump, 0, 0, 0)
	encodeTarget(code[0:], target)
	EncodeInto(code[InstrSize:], op, 0, uint16(fn), 0)
	code[InstrSize+1] |= byte(fn>>16) << 2
	last := len(code) - InstrSize
	EncodeInto(code[last:], OpReturn, 0, 0, 0)
	a := &Artifact{Lang: LangJS, Code: code, Funcs: make([]FuncProto, wideFuncs)}
	a.Funcs[0] = FuncProto{NumRegs: 1, Length: uint32(len(code))}
	for i := 1; i < wideFuncs; i++ {
		a.Funcs[i] = FuncProto{Entry: uint32(last), NumRegs: 1, Length: InstrSize}
	}
	return a
}

// TestVerifyWideOperands checks the two operands wider than 16 bits, a branch target and a function
// index, are read whole: a target or index whose low 16 bits are in range but whose high bits are
// not must be refused.
func TestVerifyWideOperands(t *testing.T) {
	build := func(target, fn int) *Artifact { return wideArtifact(target, fn, OpMakeFunc) }
	if err := Verify(build(wideInstrs-1, wideFuncs-1)); err != nil {
		t.Fatalf("the last target and function: %v", err)
	}
	if err := Verify(build(wideInstrs+10, wideFuncs-1)); err == nil {
		t.Error("Verify accepted a target past the function whose low 16 bits are inside it")
	}
	if err := Verify(build(wideInstrs-1, wideFuncs+10)); err == nil {
		t.Error("Verify accepted a function index past the functions whose low 16 bits are inside them")
	}
}

// TestVerifyWideClosureCapture checks the kind pass reads a wide function index too: a closure of
// function wideFuncs-1 captures a register no op made a box.
func TestVerifyWideClosureCapture(t *testing.T) {
	a := wideArtifact(1, wideFuncs-1, OpMakeClosure)
	a.Funcs[wideFuncs-1].Upvalues = []UpvalSource{{FromParentLocal: true, Index: 0}}
	if err := Verify(a); err == nil {
		t.Error("Verify accepted a closure capturing a register that holds no box")
	}
}
