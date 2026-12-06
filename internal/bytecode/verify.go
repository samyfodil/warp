package bytecode

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Operand is what one 16-bit operand field of an instruction holds.
type Operand uint8

const (
	OperandNone     Operand = iota // unused
	OperandReg                     // a register of the frame, or the base of a register range
	OperandConst                   // a constant-pool index
	OperandName                    // a property or binding name: a string constant (JS) or a string-pool index (Python)
	OperandString                  // a string-pool index
	OperandFunc                    // a function-proto index
	OperandUpval                   // an upvalue of the running function
	OperandTarget                  // a branch target inside the running function
	OperandTemplate                // a tagged-template site
	OperandConcat                  // an untagged-template site
	OperandRow                     // a row of one of the fixed bytecode tables (folds, guards, intrinsics)
	OperandEnvShape                // an environment shape
	OperandImm                     // an immediate the op interprets itself (a count, a flag, a small int)
	numOperandKinds
)

var operandNames = [numOperandKinds]string{"-", "reg", "const", "name", "string", "func", "upval", "target", "template", "concat", "row", "envshape", "imm"}

func (k Operand) String() string { return operandNames[k] }

// regSpan is a register range an instruction reads or writes: it starts at field's value plus off and
// holds n registers, n = n0 + nA*A + nB*B + nC*C (one register when the span has no count).
type regSpan struct {
	field          uint8
	off            int
	n0, nA, nB, nC int
	write          bool
}

// opSpec is an opcode's operand table entry: the kind of each field and the registers it touches.
type opSpec struct {
	kinds [3]Operand
	regs  []regSpan
	rows  int // the row count of an OperandRow field

	// The hot loop's form of the entry (compile): names has bit f set when field f is a name, row is
	// the field of the table-row operand or -1, target whether A is a branch target, and single
	// whether every register span is one register.
	names  uint8
	row    int8
	target bool
	single bool
}

// compile fills the hot loop's form of s.
func (s *opSpec) compile() *opSpec {
	s.names, s.row, s.target, s.single = 0, -1, s.kinds[fieldA] == OperandTarget, true
	for f, k := range s.kinds {
		switch k {
		case OperandName:
			s.names |= 1 << f
		case OperandRow:
			s.row = int8(f)
		}
	}
	for _, sp := range s.regs {
		if sp.n0 != 1 || sp.nA != 0 || sp.nB != 0 || sp.nC != 0 {
			s.single = false
		}
	}
	return s
}

const (
	fieldA = iota
	fieldB
	fieldC
)

// opOperands is the operand table, written as one line per group of opcodes with the same operands.
// A token is a kind letter and a field: r/w a register read/written (rB+1 a register past B, rB..C+2
// the C+2 registers from B, rA+2..3 three registers from A+2), k a constant, n a name, s a string,
// f a function, u an upvalue, t a branch target, T a tagged-template site, S an untagged-template
// site, o a table row, e an environment shape, i an immediate. The conditional and artifact-dependent
// operands of a few opcodes are checked by special on top of their line.
var opOperands = []struct {
	line string
	ops  []Op
}{
	{"", []Op{OpNop, OpPopHandler, OpGenStart, OpAwaitModuleDeps, OpEnvPublish, OpExitParamScope, OpPopBlockEnv}},
	{"tA", []Op{OpJump}},
	{"nA", []Op{OpThrowTypeError, OpThrowReferenceError}},
	{"kB wA", []Op{OpLoadConst}},
	{"wA", []Op{OpLoadUndef, OpLoadHole, OpLoadTDZ, OpNewObject, OpLoadThis, OpLoadFuncObj,
		OpLoadClosureCtx, OpLoadUpvals, OpArrayChainInert, OpImportMeta, OpLoadNewTarget, OpSuperBase,
		OpModuleDepPending, OpSaveLexEnv}},
	{"wA iB", []Op{OpLoadSmallInt, OpNewArrayRes}},
	{"wA fB", []Op{OpMakeFunc}},
	{"wA fB iC", []Op{OpMakeClosure}},
	{"wA nB", []Op{OpGetGlobal, OpGetGlobalLex, OpDeleteGlobal, OpFreshPrivateKey, OpPyImport}},
	{"wA nB iC", []Op{OpGetEnvName, OpGetEnvRef, OpDeleteName}},
	{"wA wA+1 nB iC", []Op{OpGetEnvNameForCall}},
	{"nA rB iC", []Op{OpSetEnvName}},
	{"nA rB", []Op{OpSetGlobal, OpSetGlobalLex, OpEnvDefine}},
	{"uA rB", []Op{OpSetUpval}},
	{"wA uB", []Op{OpGetUpval, OpLoadUpvalBox}},
	{"wA nB nC", []Op{OpNewRegExp}},
	{"wA TB", []Op{OpTemplateObject}},
	{"wA SB", []Op{OpConcatTemplate}},
	{"wA rB", []Op{OpMov, OpNeg, OpNot, OpBitNot, OpToNum, OpTypeof, OpToNumeric, OpToString, OpToStringLength,
		OpToObject, OpToPropertyKey, OpGetBox, OpEnumKeys, OpCopyCtx, OpCtxParent, OpIterInit,
		OpForOfFastGuard, OpForOfMapGuard, OpArrayPlainLen, OpArrayLen, OpArrayCreate, OpRestArray,
		OpSuperCallSpread}},
	{"wA rB iC", []Op{OpInc, OpNewCtx, OpGetCtx, OpNullishTest, OpDisposeMethod, OpRequireModule, OpYield,
		OpClosureUpvalBox, OpGetIterator}},
	{"wA rB nC", []Op{OpStrCallLen, OpStrCall, OpNumCall, OpNsRawGet, OpGetProp, OpDeleteProp, OpAliasImport}},
	{"wA rB sC", []Op{OpTypeofIs}},
	{"wA rB oC", []Op{OpArrayMethodGuard, OpIntrinsicIs, OpMethodGuard}},
	{"wA rB fC", []Op{OpFuncIs}},
	{"wA rB rC", []Op{OpAdd, OpSub, OpMul, OpDiv, OpMod, OpPow, OpBitAnd, OpBitOr, OpBitXor, OpShl, OpShr, OpUShr,
		OpEq, OpNeq, OpStrictEq, OpStrictNeq, OpLt, OpLte, OpGt, OpGte, OpInstanceof, OpIn, OpArrayHas,
		OpArrayNumGet, OpGetIndex, OpCtorResult, OpAddStrLength, OpGetPrivate, OpHasPrivate,
		OpGetPrivateMethod, OpHasPrivateMethod, OpMapIterNext, OpDeleteIndex, OpIterNext, OpForInAlive,
		OpImport, OpImportSource, OpImportDefer, OpSuperGetB, OpWithHas, OpWithGet}},
	{"wA wA+1 rB rC", []Op{OpMapEntryKV}},
	{"wA iC", []Op{OpSuperGet}},
	{"rA nB rC", []Op{OpSetProp, OpDefineProp, OpDefineMethod, OpDefineGetter, OpDefineSetter}},
	{"rA nB", []Op{OpClearEnum, OpCheckTDZ}},
	{"rA rB rC", []Op{OpSetIndex, OpDefineIndex, OpDefineGetterIndex, OpDefineSetterIndex, OpSetPrivate,
		OpAddPrivate, OpSetPrivateMethod, OpDefinePrivateGetter, OpDefinePrivateSetter, OpSuperSetB, OpWithSet}},
	{"rA rB", []Op{OpClearEnumIndex, OpSetProto, OpSetProtoObj, OpSetHome, OpSetFnName, OpSetBox, OpAppendElem,
		OpAppendSpread, OpSpread, OpForOfFastClose, OpMarkPrivate, OpReexportStar}},
	{"rA rB iC", []Op{OpSetCtx, OpIterClose}},
	{"rA", []Op{OpReturn, OpCheckCoercible, OpFinishNamespace, OpInheritHome, OpCheckSuperCtor, OpAsyncCloseCheck,
		OpIterResultCheck, OpPushWithEnv, OpRestoreLexEnv}},
	{"eA", []Op{OpPushBlockEnv, OpEnterBodyEnv, OpEnterLexEnv}},
	{"rA rB nC", []Op{OpSetEnvRef}},
	{"rA iB", []Op{OpThrow}},
	{"tA rB", []Op{OpJumpIfTrue, OpJumpIfFalse, OpJumpIfNotNullish}},
	{"tA rB rC", []Op{OpJumpIfNotLt, OpJumpIfNotLte, OpJumpIfNotGt, OpJumpIfNotGte, OpJumpIfStrictEq, OpJumpIfStrictNeq}},
	{"tA wB iC", []Op{OpPushHandler}},
	{"rA wA", []Op{OpBoxLocal}},
	{"rA..B wA..B", []Op{OpBoxLocals}},
	{"wA wC rB rB+1 rC", []Op{OpIterStep, OpIterToArray}},
	{"wA rB..C+2", []Op{OpCall, OpConstruct}},
	{"wA rB..C", []Op{OpNewArray, OpSuperCall}},
	{"wA rB..3", []Op{OpMathFloor, OpMathCeil, OpMathTrunc, OpMathAbs, OpMathSqrt, OpMathRound, OpIsArray,
		OpIsInteger, OpIsFinite, OpIsNaN, OpArrayPush, OpStrCharCodeAt, OpCallSpread, OpConstructSpread}},
	{"wA rB..4", []Op{OpMathMax, OpMathMin, OpSuperCallT}},
	{"wA rB..2 oC", []Op{OpBuiltinFold}},
	{"wA..3 nB nC", []Op{OpRegExpLitTest, OpRegExpLitExec}},
	{"rA wA nB nC", []Op{OpRegExpLitSplit}},
	{"wA rB..5", []Op{OpMapReduce}},
	{"wA wA+1 rB", []Op{OpYieldStar}},
	{"wA wA+1 rB rB+1 rC rC+1", []Op{OpYieldStarResume}},
	{"rA rA+1 wA wA+1 rB", []Op{OpDisposeMerge}},
	{"wA rB wC", []Op{OpAsyncCloseCall}},
	{"rB iC", []Op{OpSuperSet}},
	{"rA rB rC rC+1", []Op{OpInstallPrivAccessor}},
	{"wA rA..C+2", []Op{OpDirectEval}},
	{"wA rA..3", []Op{OpDirectEvalSpread}},

	// Python.
	{"wA rB rC", []Op{OpPyAdd, OpPySub, OpPyMul, OpPyTrueDiv, OpPyFloorDiv, OpPyMod, OpPyLt, OpPyLe, OpPyGt, OpPyGe,
		OpPyEq, OpPyNe, OpPyInPlaceAdd, OpPyInPlaceSub, OpPyInPlaceMul, OpPyInPlaceTrueDiv, OpPyInPlaceFloorDiv,
		OpPyInPlaceMod, OpPyLShift, OpPyRShift, OpPyAnd, OpPyOr, OpPyXor, OpPyInPlaceLShift, OpPyInPlaceRShift,
		OpPyInPlaceAnd, OpPyInPlaceOr, OpPyInPlaceXor, OpPyPow, OpPyMatMul, OpPyInPlacePow, OpPyInPlaceMatMul,
		OpPyExcMatch, OpPyGetItem, OpPyContains, OpPyIs, OpPyAWithExc}},
	{"wA rB", []Op{OpPyNeg, OpPyPos, OpPyNot, OpPyGetIter, OpPyInvert, OpPyToTuple, OpPyAwaitable, OpPyGetAIter,
		OpPyGetANext, OpPyAWithExit, OpPyYield}},
	{"wA rB iC", []Op{OpPyMatchSeq}},
	{"wA rB rC rC+1", []Op{OpPyMatchMap}},
	{"wA rB nC", []Op{OpPyGetAttr, OpPyClassGet, OpPyImportFrom}},
	{"wA wA+1 rB nC", []Op{OpPyLoadMethod}},
	{"wA wA+1 rB..3 nC", []Op{OpPySuperMethod}},
	{"wA nB iC", []Op{OpPyGetGlobal}},
	{"rA nB", []Op{OpPyCheckBound}},
	{"tA rB", []Op{OpPyJumpIfTrue, OpPyJumpIfFalse}},
	{"tA rB..3", []Op{OpPyRangeGuard}},
	{"tA rB wC", []Op{OpPyForIter}},
	{"wA rB..C+1", []Op{OpPyCall, OpPyCallMethod}},
	{"wA rB..C", []Op{OpPyBuildList, OpPyBuildTuple, OpPyBuildString}},
	{"wA rB..2C", []Op{OpPyBuildDict, OpPyNamespace}},
	{"wA iC", []Op{OpPyBuildSet, OpPyCallKw, OpPyFormat, OpPyIntrinsic}},
	{"rA nB rC", []Op{OpPySetAttr}},
	{"rA nB", []Op{OpPyDelAttr}},
	{"rA rB rC", []Op{OpPySetItem}},
	{"rA rB", []Op{OpPyDelItem, OpPyListAppend, OpPySetAdd, OpPyListExtend, OpPySetUpdate, OpPyDictUpdate,
		OpPyWithExc, OpPyReraise, OpPyDictMerge}},
	{"rA rB iC", []Op{OpPyRaise}},
	{"nA rB iC", []Op{OpPySetGlobal}},
	{"nA", []Op{OpPyDelGlobal, OpPySetupAnnotations}},
	{"wA iB iC", []Op{OpPyClassNS, OpPyLoadConstW, OpLoadWideConst}},
	{"wA uB nC", []Op{OpPyClassDeref}},
	{"wA..C rB", []Op{OpPyUnpack}},
	{"rA wA..B+C+1", []Op{OpPyUnpackEx}},
	{"wA rB rC..3", []Op{OpPyGetSlice}},
	{"rA rB..3 rC", []Op{OpPySetSlice}},
	{"rA rB..3", []Op{OpPyDelSlice}},
	{"wA rB..3", []Op{OpPyBuildSlice, OpPyCallEx, OpPySuper}},
	{"wA rB..4", []Op{OpPyMatchClass}},
	{"wA rB..3 iC", []Op{OpPyMakeClass}},
	{"wA fB rC rC+1", []Op{OpPyMakeFunc}},
	{"iA", []Op{OpPyAssertFail}},
	{"rA", []Op{OpPyWithExit, OpPyImportStar}},
	{"wA wC rB", []Op{OpPyWithEnter, OpPyAWithEnter}},
	{"rA wA rB", []Op{OpPyYieldFrom}},
}

// pyCoreOperands overrides the line of a core opcode whose operands differ in a Python artifact.
var pyCoreOperands = map[Op]string{
	OpGetUpval:    "wA uB nC",
	OpPushHandler: "tA wB",
	OpGetBox:      "wA rB sC",
}

// unemitted are the ops no compiler emits: the closure-context ops (docs/72), whose context kind and
// slot count Verify does not prove. It refuses them until a compiler emits them and it proves them.
var unemitted = [OpMask + 1]bool{OpNewCtx: true, OpCopyCtx: true, OpCtxParent: true, OpLoadClosureCtx: true,
	OpGetCtx: true, OpSetCtx: true}

var (
	specs [OpMask + 1]*opSpec
	// langSpecs is the table each artifact language may use: its own ops and the core ones, with the
	// core ones' overrides applied. A nil entry is an op the language has not.
	langSpecs [LangPy + 1][OpMask + 1]*opSpec
)

func init() {
	for _, l := range opOperands {
		s := parseSpec(l.line)
		for _, op := range l.ops {
			if _, ok := ops[op]; !ok {
				panic(fmt.Sprintf("bytecode: operand table names undefined %v", op))
			}
			if specs[op] != nil {
				panic(fmt.Sprintf("bytecode: operand table lists %v twice", op))
			}
			specs[op] = s
		}
	}
	specs[OpArrayMethodGuard] = withRows(specs[OpArrayMethodGuard], int(NumArrayMethods))
	specs[OpIntrinsicIs] = withRows(specs[OpIntrinsicIs], value.PushTableSlots)
	specs[OpMethodGuard] = withRows(specs[OpMethodGuard], NumMethodGuards)
	specs[OpBuiltinFold] = withRows(specs[OpBuiltinFold], NumBuiltinFolds)
	for op, s := range specs {
		if s == nil {
			continue
		}
		for _, lang := range []Lang{LangJS, LangPy} {
			if l := Op(op).Lang(); l == LangCore || l == lang {
				langSpecs[lang][op] = s
			}
		}
	}
	for op, line := range pyCoreOperands {
		langSpecs[LangPy][op] = parseSpec(line)
	}
}

func withRows(s *opSpec, n int) *opSpec {
	c := *s
	c.rows = n
	return c.compile()
}

func parseSpec(line string) *opSpec {
	s := &opSpec{}
	for _, tok := range strings.Fields(line) {
		f := strings.IndexByte("ABC", tok[1])
		if f < 0 {
			panic("bytecode: operand token " + tok)
		}
		kind, ok := map[byte]Operand{'r': OperandReg, 'w': OperandReg, 'k': OperandConst, 'n': OperandName,
			's': OperandString, 'f': OperandFunc, 'u': OperandUpval, 't': OperandTarget, 'T': OperandTemplate,
			'S': OperandConcat, 'o': OperandRow, 'e': OperandEnvShape, 'i': OperandImm}[tok[0]]
		if !ok {
			panic("bytecode: operand token " + tok)
		}
		if kind != OperandReg {
			s.kinds[f] = kind
			continue
		}
		sp := regSpan{field: uint8(f), n0: 1, write: tok[0] == 'w'}
		rest := tok[2:]
		if i := strings.Index(rest, ".."); i >= 0 {
			sp.n0 = 0
			for _, term := range strings.Split(rest[i+2:], "+") {
				mul, fld := 1, -1
				if j := len(term) - 1; j >= 0 && term[j] >= 'A' && term[j] <= 'C' {
					fld = int(term[j] - 'A')
					term = term[:j]
				}
				if term != "" {
					n, err := strconv.Atoi(term)
					if err != nil {
						panic("bytecode: operand token " + tok)
					}
					mul = n
				}
				switch fld {
				case -1:
					sp.n0 += mul
				case fieldA:
					sp.nA += mul
				case fieldB:
					sp.nB += mul
				case fieldC:
					sp.nC += mul
				}
			}
			rest = rest[:i]
		}
		if rest != "" {
			n, err := strconv.Atoi(strings.TrimPrefix(rest, "+"))
			if err != nil {
				panic("bytecode: operand token " + tok)
			}
			sp.off = n
		}
		if sp.off == 0 && s.kinds[f] == OperandNone {
			s.kinds[f] = OperandReg
		}
		s.regs = append(s.regs, sp)
	}
	return s.compile()
}

func specFor(lang Lang, op Op) *opSpec {
	if lang > LangPy {
		return nil
	}
	return langSpecs[lang][op&OpMask]
}

// OperandKinds reports the kind of each operand field of op in an artifact of lang, and whether the
// operand table covers op.
func OperandKinds(lang Lang, op Op) (kinds [3]Operand, ok bool) {
	s := specFor(lang, op)
	if s == nil {
		return kinds, false
	}
	return s.kinds, true
}

// verifier holds what one function's instructions are checked against.
type verifier struct {
	art    *Artifact
	fi     int
	fn     *FuncProto
	upvals int
	// modules is the number of the artifact's Python module functions, which ModuleOf counts.
	modules int
	// fixed is a register no instruction may write, or -1: a Python function's closure register,
	// which its upvalue ops read as the cells tuple the binder put there.
	fixed int
	kinds *kindScratch
	// lim is, per operand kind, the bound of the index an operand of it names: its pool's length, or
	// no bound for registers, immediates, targets and names (checked apart).
	lim [numOperandKinds]int
}

// limits fills lim for the running function.
func (v *verifier) limits() {
	art := v.art
	for k := range v.lim {
		v.lim[k] = int(^uint(0) >> 1)
	}
	v.lim[OperandConst] = len(art.Constants)
	v.lim[OperandString] = len(art.Strings)
	v.lim[OperandFunc] = len(art.Funcs)
	v.lim[OperandUpval] = v.upvals
	v.lim[OperandTemplate] = len(art.Templates)
	v.lim[OperandConcat] = len(art.Concats)
	v.lim[OperandEnvShape] = len(art.EnvShapes)
}

func (v *verifier) reg(r int, what string) error {
	if r < 0 || r >= int(v.fn.NumRegs) {
		return fmt.Errorf("%s register %d outside the frame of %d", what, r, v.fn.NumRegs)
	}
	return nil
}

func (v *verifier) regs(lo, n int, what string) error {
	if n < 0 || lo < 0 || lo+n > int(v.fn.NumRegs) {
		return fmt.Errorf("%s registers [%d, %d) outside the frame of %d", what, lo, lo+n, v.fn.NumRegs)
	}
	return nil
}

func (v *verifier) stringConst(k int) error {
	if k >= len(v.art.Constants) || v.art.Constants[k].Kind != value.KindStringConst {
		return fmt.Errorf("constant %d is not a string", k)
	}
	return nil
}

func (v *verifier) name(k int) error {
	if v.art.Lang == LangPy {
		if k >= len(v.art.Strings) {
			return fmt.Errorf("name %d outside the string pool of %d", k, len(v.art.Strings))
		}
		return nil
	}
	return v.stringConst(k)
}

// operand checks one field of kind k holding x.
func (v *verifier) operand(k Operand, x int, s *opSpec) error {
	switch k {
	case OperandConst:
		if x >= len(v.art.Constants) {
			return fmt.Errorf("constant %d outside the pool of %d", x, len(v.art.Constants))
		}
	case OperandName:
		return v.name(x)
	case OperandString:
		if x >= len(v.art.Strings) {
			return fmt.Errorf("string %d outside the pool of %d", x, len(v.art.Strings))
		}
	case OperandFunc:
		if x >= len(v.art.Funcs) {
			return fmt.Errorf("function %d outside the %d functions", x, len(v.art.Funcs))
		}
	case OperandUpval:
		if x >= v.upvals {
			return fmt.Errorf("upvalue %d outside the function's %d", x, v.upvals)
		}
	case OperandTemplate:
		if x >= len(v.art.Templates) {
			return fmt.Errorf("template site %d outside the %d sites", x, len(v.art.Templates))
		}
	case OperandConcat:
		if x >= len(v.art.Concats) {
			return fmt.Errorf("template site %d outside the %d sites", x, len(v.art.Concats))
		}
	case OperandEnvShape:
		if x >= len(v.art.EnvShapes) {
			return fmt.Errorf("env shape %d outside the %d shapes", x, len(v.art.EnvShapes))
		}
	case OperandRow:
		if x >= s.rows {
			return fmt.Errorf("row %d outside the table of %d", x, s.rows)
		}
	}
	return nil
}

// instr checks one instruction. Its common case is the table's: each operand below its kind's
// bound and each register span one register in the frame; anything else, and any failure, is
// instrFull's, which says what is wrong.
func (v *verifier) instr(s *opSpec, op Op, pc int, f [3]int) error {
	if !s.single || v.fixed >= 0 || f[0] >= v.lim[s.kinds[0]] || f[1] >= v.lim[s.kinds[1]] || f[2] >= v.lim[s.kinds[2]] ||
		s.target && TargetAt(v.art.Code, pc) >= int(v.fn.Length) || s.row >= 0 && f[s.row] >= s.rows {
		return v.instrFull(s, op, pc, f)
	}
	for i := range f {
		if s.names&(1<<i) == 0 {
			continue
		}
		k := f[i]
		if v.art.Lang == LangPy {
			if k >= len(v.art.Strings) {
				return v.instrFull(s, op, pc, f)
			}
		} else if k >= len(v.art.Constants) || v.art.Constants[k].Kind != value.KindStringConst {
			return v.instrFull(s, op, pc, f)
		}
	}
	n := int(v.fn.NumRegs)
	for _, sp := range s.regs {
		if f[sp.field]+sp.off >= n {
			return v.instrFull(s, op, pc, f)
		}
	}
	return v.special(op, f[0], f[1], f[2])
}

// instrFull is instr's check of every operand, which names the first that fails.
func (v *verifier) instrFull(s *opSpec, op Op, pc int, f [3]int) error {
	code := v.art.Code
	for i, k := range s.kinds {
		if k == OperandTarget {
			t := TargetAt(code, pc)
			if t >= int(v.fn.Length) {
				return fmt.Errorf("branch target %d outside the function's %d instructions", t/InstrSize, v.fn.Length/InstrSize)
			}
			continue
		}
		if err := v.operand(k, f[i], s); err != nil {
			return err
		}
	}
	for _, sp := range s.regs {
		lo := f[sp.field] + sp.off
		n := sp.n0 + sp.nA*f[0] + sp.nB*f[1] + sp.nC*f[2]
		if err := v.regs(lo, n, "operand"); err != nil {
			return err
		}
		if sp.write && lo <= v.fixed && v.fixed < lo+n {
			return fmt.Errorf("writes the closure register %d", v.fixed)
		}
	}
	return v.special(op, f[0], f[1], f[2])
}

// special checks the operands the table cannot state: those whose kind depends on another operand,
// and those whose count lives in the artifact.
func (v *verifier) special(op Op, a, b, c int) error {
	switch op {
	case OpSuperGet:
		if c == 1 {
			return v.reg(b, "key")
		}
		return v.name(b)
	case OpSuperSet:
		if c == 1 {
			return v.reg(a, "key")
		}
		return v.name(a)
	case OpConcatTemplate:
		segs := v.art.Concats[b].SegConsts
		if len(segs) == 0 {
			return fmt.Errorf("template site %d has no segments", b)
		}
		return v.regs(c, len(segs)-1, "substitution")
	case OpMakeFunc:
		if len(v.art.Funcs[b].Upvalues) != 0 {
			return fmt.Errorf("function %d takes %d upvalues but is made with none", b, len(v.art.Funcs[b].Upvalues))
		}
	case OpMakeClosure:
		if err := v.capture(b); err != nil {
			return err
		}
		if c != 0 {
			return fmt.Errorf("a closure born in context register %d: no compiler emits one", c-1)
		}
	case OpPyMakeFunc:
		return v.capture(b)
	case OpBuiltinFold:
		return v.regs(b+2, BuiltinFoldRowOf(c).Argc, "argument")
	case OpPushHandler:
		if c == 1 && v.art.Lang == LangJS {
			return v.reg(b+1, "finally")
		}
	case OpGetIterator:
		if c&2 != 0 {
			return v.reg(a+1, "next-method")
		}
	case OpPyCallMethod:
		if c == 0 {
			return fmt.Errorf("a method call of no receiver or arguments")
		}
	case OpPyCallKw:
		return v.regs(b, 1+c&0xFF+2*(c>>8&0x7F), "argument")
	case OpPyBuildSet:
		return v.regs(b, c&^0x8000, "item")
	case OpPyFormat:
		if c&4 != 0 {
			return v.regs(b, 2, "operand")
		}
		return v.reg(b, "operand")
	case OpPyIntrinsic:
		in, ok := PyIntrinsics[uint16(c)]
		if !ok {
			return fmt.Errorf("intrinsic %d is not defined", c)
		}
		return v.regs(b, in.Argc, "argument")
	case OpPyMakeClass:
		if c == 1 {
			return v.reg(b+3, "keywords")
		}
	case OpPyAssertFail:
		if b == 1 {
			return v.reg(a, "message")
		}
	case OpPyDictMerge:
		if a < 2 {
			return fmt.Errorf("a keyword merge into register %d has no callee register", a)
		}
	case OpPyLoadConstW:
		if k := b | c<<16; k >= len(v.art.Constants) {
			return fmt.Errorf("constant %d outside the pool of %d", k, len(v.art.Constants))
		}
	case OpLoadWideConst:
		if k := b | c<<16; k >= len(v.art.WideConstants) {
			return fmt.Errorf("wide constant %d outside the %d", k, len(v.art.WideConstants))
		}
	case OpEnvPublish:
		if int(v.fn.EnvShapeIdx) >= len(v.art.EnvShapes) {
			return fmt.Errorf("env shape %d outside the %d shapes", v.fn.EnvShapeIdx, len(v.art.EnvShapes))
		}
	}
	return nil
}

// capture checks the upvalues function child takes from the running function: a parent local is
// one of its registers, a transitive capture one of its upvalues.
func (v *verifier) capture(child int) error {
	for _, uv := range v.art.Funcs[child].Upvalues {
		if uv.FromParentLocal {
			if err := v.reg(int(uv.Index), "captured"); err != nil {
				return err
			}
		} else if int(uv.Index) >= v.upvals {
			return fmt.Errorf("captured upvalue %d outside the function's %d", uv.Index, v.upvals)
		}
	}
	return nil
}

// verifyFunc checks function fi's header and every instruction's operands.
func (v *verifier) verifyFunc() error {
	fn, art := v.fn, v.art
	if fn.Entry%InstrSize != 0 || fn.Length%InstrSize != 0 || fn.Length == 0 ||
		uint64(fn.Entry)+uint64(fn.Length) > uint64(len(art.Code)) {
		return fmt.Errorf("body [%d, +%d) outside the code of %d bytes", fn.Entry, fn.Length, len(art.Code))
	}
	if fn.NumParams > fn.NumRegs {
		return fmt.Errorf("%d parameters in a frame of %d", fn.NumParams, fn.NumRegs)
	}
	for b := fn.Positions; len(b) > 0; {
		_, _, rest, ok := posRow(b)
		if !ok {
			return fmt.Errorf("position table cut short at byte %d of %d", len(fn.Positions)-len(b), len(fn.Positions))
		}
		b = rest
	}
	if fn.UsesArguments {
		if err := v.reg(int(fn.ArgumentsReg), "arguments"); err != nil {
			return err
		}
	}
	if fn.HasRest {
		if err := v.reg(int(fn.RestReg), "rest"); err != nil {
			return err
		}
	}
	if fn.DerivedThisBoxReg != 0 {
		if err := v.reg(int(fn.DerivedThisBoxReg)-1, "this-box"); err != nil {
			return err
		}
	}
	for _, r := range fn.MappedParamSlots() {
		if r != ArgUnmapped {
			if err := v.reg(int(r), "mapped parameter"); err != nil {
				return err
			}
		}
	}
	for _, rg := range fn.FastForOf() {
		if rg.Start > rg.End || rg.End > fn.Length {
			return fmt.Errorf("for-of region [%d, %d) outside the body", rg.Start, rg.End)
		}
		if err := v.reg(int(rg.Src), "for-of"); err != nil {
			return err
		}
		if err := v.reg(int(rg.Idx), "for-of"); err != nil {
			return err
		}
	}
	if int(fn.EnvShapeIdx) < len(art.EnvShapes) {
		for _, r := range art.EnvShapes[fn.EnvShapeIdx].Regs {
			if err := v.reg(int(r), "env"); err != nil {
				return err
			}
		}
	}
	if art.Lang == LangPy {
		pf := &art.PyFuncs[v.fi]
		slots := int(fn.NumParams) + int(pf.KwOnly)
		if pf.VarArgs {
			slots++
		}
		if pf.VarKw {
			slots++
		}
		if len(pf.Params) != slots || slots > int(fn.NumRegs) || pf.PosOnly > fn.NumParams ||
			len(pf.Defaults) > int(fn.NumParams) || len(pf.KwDefaults) > int(pf.KwOnly) {
			return fmt.Errorf("signature of %d names for %d positional, %d keyword-only parameters in a frame of %d",
				len(pf.Params), fn.NumParams, pf.KwOnly, fn.NumRegs)
		}
		if int(pf.ModuleOf) > v.modules {
			return fmt.Errorf("code of module %d of the %d", pf.ModuleOf, v.modules)
		}
		if pf.Frees != 0 && (v.fi == 0 || pf.Module != "") {
			return fmt.Errorf("a module function with %d free variables", pf.Frees)
		}
		if int(pf.Frees) != len(fn.Upvalues) {
			return fmt.Errorf("%d free variables for %d upvalues", pf.Frees, len(fn.Upvalues))
		}
		if pf.Frees != 0 {
			if err := v.reg(int(pf.ClosureReg), "closure"); err != nil {
				return err
			}
		}
		if err := v.pySideTables(pf); err != nil {
			return err
		}
		for _, defs := range [2][]int32{pf.Defaults, pf.KwDefaults} {
			for _, d := range defs {
				if d >= 0 && int(d) >= len(art.Constants) {
					return fmt.Errorf("default constant %d outside the pool of %d", d, len(art.Constants))
				}
			}
		}
	}
	end := int(fn.Entry + fn.Length)
	table := &langSpecs[art.Lang]
	v.limits()
	v.kinds.start(int(fn.Length/InstrSize), int(fn.NumRegs))
	var last Op
	for pc := int(fn.Entry); pc < end; pc += InstrSize {
		op, a, b, c := DecodeAt(art.Code, pc)
		s := table[op]
		if s == nil {
			if _, ok := ops[op]; ok && op.Lang() != art.Lang && op.Lang() != LangCore {
				return fmt.Errorf("%v op %v in a %v artifact", op.Lang(), op, art.Lang)
			}
			return fmt.Errorf("unknown opcode %v at %d", op, (pc-int(fn.Entry))/InstrSize)
		}
		if unemitted[op] {
			return fmt.Errorf("%v at %d: no compiler emits it", op, (pc-int(fn.Entry))/InstrSize)
		}
		f := [3]int{int(a), int(b), int(c)}
		if op.WideFunc() {
			f[fieldB] = FuncAt(art.Code, pc)
		}
		if err := v.instr(s, op, pc, f); err != nil {
			return fmt.Errorf("%v at %d: %w", op, (pc-int(fn.Entry))/InstrSize, err)
		}
		if kindNote[art.Lang][op] {
			target := 0
			if s.kinds[fieldA] == OperandTarget {
				target = TargetAt(art.Code, pc)
			}
			v.kinds.note(art, s, (pc-int(fn.Entry))/InstrSize, op, f, target)
		}
		last = op
	}
	if !last.EndsBlock() {
		return fmt.Errorf("the last instruction %v falls off the end", last)
	}
	return v.kindFlow()
}

// pySideTables checks the Python side tables that index the frame or the body: the registers
// locals(), the handlers and the comprehension targets name, the loop, handler, comprehension and
// statement instructions, and the live-register bounds.
func (v *verifier) pySideTables(pf *PyFunc) error {
	regs, n := int(v.fn.NumRegs), int(v.fn.Length/InstrSize)
	if len(pf.Locals) > regs {
		return fmt.Errorf("%d local names for a frame of %d", len(pf.Locals), regs)
	}
	span := func(what string, lo, hi uint32) error {
		if lo > hi || int(hi) > n {
			return fmt.Errorf("%s range [%d, %d) outside the %d instructions", what, lo, hi, n)
		}
		return nil
	}
	for _, l := range pf.Loops {
		if err := span("loop", l.Lo, l.Hi); err != nil {
			return err
		}
		if int(l.Lo) >= n {
			return fmt.Errorf("loop instruction %d outside the %d instructions", l.Lo, n)
		}
	}
	for _, h := range pf.Handlers {
		if err := span("handler", h.Lo, h.Hi); err != nil {
			return err
		}
		if err := v.reg(int(h.Reg), "handler"); err != nil {
			return err
		}
	}
	for _, c := range pf.CompLocals {
		if err := span("comprehension", c.Lo, c.Hi); err != nil {
			return err
		}
		if err := v.reg(int(c.Reg), "comprehension"); err != nil {
			return err
		}
	}
	for _, s := range pf.Stmts {
		if int(s) >= n {
			return fmt.Errorf("statement instruction %d outside the %d instructions", s, n)
		}
	}
	if len(pf.LiveRegs) > n {
		return fmt.Errorf("%d live-register bounds for %d instructions", len(pf.LiveRegs), n)
	}
	for _, r := range pf.LiveRegs {
		if int(r) > regs {
			return fmt.Errorf("live-register bound %d past the frame of %d", r, regs)
		}
	}
	return nil
}

// constKind checks constant i: an immediate, or an index into a pool of the artifact. No constant
// is a heap reference: the runtime makes those cells when it loads the pool.
func constKind(art *Artifact, i int, k value.Value) error {
	pool := func(what string, n int) error {
		if k.Payload >= uint64(n) {
			return fmt.Errorf("constant %d: %s %d outside the pool of %d", i, what, k.Payload, n)
		}
		return nil
	}
	switch k.Kind {
	case value.KindStringConst:
		return pool("string", len(art.Strings))
	case value.KindBigIntConst:
		return pool("bigint", len(art.BigInts))
	case value.KindBool:
		return pool("boolean", 2)
	case value.KindNull:
		return pool("null payload", 1)
	}
	if art.Lang == LangJS {
		switch k.Kind {
		case value.KindNumber:
			return nil
		case value.KindUndefined:
			return pool("undefined payload", 1)
		}
		return fmt.Errorf("constant %d of kind %#x", i, k.Kind)
	}
	switch k.Kind {
	case model.KInt:
		if !model.IsSmall(int64(k.Payload)) {
			return fmt.Errorf("constant %d: int %d outside the small range", i, int64(k.Payload))
		}
	case model.KUnbound, model.KFloat, model.KImagConst:
	case model.KLiveConst:
		// It indexes the objects that come with the unit (a tree compiled from node objects, a
		// marshalled code object), bounded where they are attached to it.
	case model.KEllipsis:
		return pool("ellipsis payload", 1)
	case model.KFunc:
		if err := pool("function", len(art.Funcs)); err != nil {
			return err
		}
		if art.PyFuncs[k.Payload].Frees != 0 {
			return fmt.Errorf("constant %d: function %d has free variables", i, k.Payload)
		}
	case model.KBytesConst, model.KComplexConst, model.KTupleConst, model.KFrozenSetConst:
		return pool("string", len(art.Strings))
	default:
		return fmt.Errorf("constant %d of kind %#x", i, k.Kind)
	}
	return nil
}

// verifyPools checks the artifact-level tables the instructions index into.
func verifyPools(art *Artifact) error {
	if art.Lang == LangPy && len(art.PyFuncs) != len(art.Funcs) {
		return fmt.Errorf("%d Python signatures for %d functions", len(art.PyFuncs), len(art.Funcs))
	}
	for i, k := range art.Constants {
		if err := constKind(art, i, k); err != nil {
			return err
		}
	}
	for i, k := range art.WideConstants {
		if err := constKind(art, art.WideConstBase()+i, k); err != nil {
			return err
		}
	}

	for i, site := range art.Concats {
		for _, k := range site.SegConsts {
			if int(k) >= len(art.Constants) || art.Constants[k].Kind != value.KindStringConst {
				return fmt.Errorf("template site %d: segment constant %d is not a string", i, k)
			}
		}
	}
	for i, site := range art.Templates {
		if len(site.Raw) != len(site.Cooked) || len(site.CookedValid) != 0 && len(site.CookedValid) != len(site.Cooked) {
			return fmt.Errorf("template site %d: %d raw, %d cooked, %d valid strings", i, len(site.Raw), len(site.Cooked), len(site.CookedValid))
		}
	}
	return nil
}

// Verify checks that an artifact is safe to run whatever bytes it was decoded from: every instruction
// of every function names a defined op of the core set or of the artifact's own language, so a
// decoded file cannot hand one language's runtime the other's ops; every register an instruction
// reads or writes, ranges included, lies in its function's frame; every constant, name, string,
// function, upvalue, template-site and table-row operand indexes an entry that exists; every branch
// target lies inside its function; no function's body falls off its end; every register an op
// dereferences as a box, list, set or dict holds one on every path to it (kindFlow); no op no compiler
// emits appears (the closure-context ops); and the top-level JavaScript function, which runs with no
// closure, takes no upvalues. The function headers and the pools the instructions index are checked too.
func Verify(art *Artifact) error {
	if art.Lang != LangJS && art.Lang != LangPy {
		return fmt.Errorf("bytecode: artifact language %v", art.Lang)
	}
	if err := verifyPools(art); err != nil {
		return fmt.Errorf("bytecode: %w", err)
	}
	if art.Lang == LangJS && len(art.Funcs) != 0 && len(art.Funcs[0].Upvalues) != 0 {
		return fmt.Errorf("bytecode: the top-level function takes %d upvalues", len(art.Funcs[0].Upvalues))
	}
	modules := 0
	for _, pf := range art.PyFuncs {
		if pf.Module != "" {
			modules++
		}
	}
	kinds := kindPool.Get().(*kindScratch)
	defer kindPool.Put(kinds)
	for fi := range art.Funcs {
		v := &verifier{art: art, fi: fi, fn: &art.Funcs[fi], upvals: len(art.Funcs[fi].Upvalues), modules: modules, fixed: -1, kinds: kinds}
		if art.Lang == LangPy {
			v.upvals = int(art.PyFuncs[fi].Frees)
			if v.upvals != 0 {
				v.fixed = int(art.PyFuncs[fi].ClosureReg)
			}
		}
		if err := v.verifyFunc(); err != nil {
			return fmt.Errorf("bytecode: function %d: %w", fi, err)
		}
	}
	return nil
}
