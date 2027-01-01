// Package tier2 is the hot tier's front end (docs/74 §4): a small SSA form built from one hot
// function's register bytecode and what its sites observed, the cheap passes over it, and an
// interpreter of the form for tests. A backend turns a Func into machine code; this package never
// emits any.
//
// The form keeps values in registers only between safe points. Every instruction the builder does
// not model natively is an OpGeneric: the bytecode instruction itself, run as the baseline tier runs
// it, on a frame that the frame state written back before it makes a baseline frame. A failed guard
// writes its frame state back and continues in baseline code at the state's pc.
package tier2

import (
	"math"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// Rep is how a value is held: the tagged (kind, payload) pair of value.Value, or one unboxed word.
type Rep uint8

const (
	RepNone    Rep = iota // no value: stores, guards with no result, terminators
	RepTagged             // value.Value, two words
	RepInt32              // a JS number that is an int32 (never -0)
	RepFloat64            // a JS number as float64 bits
	RepBool               // 0 or 1
	RepWord               // one 64-bit machine word, a kernel's (docs/76)
)

var repNames = [...]string{"none", "tagged", "i32", "f64", "bool", "word"}

func (r Rep) String() string { return repNames[r] }

// Op is an IR operation. Numbers are not stable across builds; nothing stores them.
type Op uint8

const (
	OpInvalid Op = iota

	// Constants. A tagged constant is AuxV; an int32 is Aux; a float64 is Aux's bits; a bool is Aux 0/1.
	OpConst

	// OpLoadConst is constant Aux of the function's module as the runtime loaded it (a string's or a
	// bigint's heap value): pure, the constant pool never changes.
	OpLoadConst

	// Frame reads. OpLoadReg is register Aux of the function's frame (tagged): at entry the caller's
	// arguments and the window's initial values, after a safe point what the safe point left there.
	// OpThis is the frame's this. OpParam is parameter Aux of an inlined callee: never in a built Func
	// (the inliner substitutes the call's argument).
	OpLoadReg
	OpThis
	OpParam

	// One bytecode instruction (State.Fn's instruction Aux) run as the baseline tier runs it: a safe
	// point. It reads the frame its State writes back; the registers it writes are read back after it
	// with OpLoadReg. OpGenericTest runs a conditional jump that way and is true when it jumped.
	OpGeneric
	OpGenericTest

	// OpReload (tagged) is register Aux of an inlined body's frame after the OpGeneric Args[0] of that
	// body wrote it, read from the frame the back end pushed for it. It follows its OpGeneric.
	OpReload

	// int32 arithmetic. Add, Sub, Mul and Neg are checked: they deopt (State) on an int32 overflow and
	// Mul and Neg on a -0 result. The bitwise ops are total; shift counts are taken mod 32.
	OpAddI32
	OpSubI32
	OpMulI32
	OpNegI32
	OpAndI32
	OpOrI32
	OpXorI32
	OpShlI32
	OpSarI32
	OpNotI32 // ~x
	// OpModI32 is JS % on int32s, the sign of the dividend: it deopts when the divisor is 0 (NaN) or the
	// result is -0.
	OpModI32

	// float64 arithmetic, IEEE with JS semantics (OpModF64 is JS %, the sign of the dividend).
	OpAddF64
	OpSubF64
	OpMulF64
	OpDivF64
	OpModF64
	OpNegF64
	OpShrUF64 // ToUint32(Args[0]) >>> (Args[1] & 31): int32 operands, a float64 result (it may exceed int32)

	// Conversions. OpI32ToF64 widens; OpF64ToI32 is ToInt32 (modular, total). OpCheckI32 (tagged) is
	// the int32 of a Number holding one, and deopts otherwise (State); OpCheckF64 (tagged) is a
	// Number's float64 and deopts on any other kind; OpF64CheckI32 (float64) is the int32 of an
	// integral float64 in range that is not -0 and deopts otherwise. OpBoxI32/OpBoxF64/OpBoxBool make
	// the tagged Number or Bool (canonical NaN). OpCheckBool (tagged) is a Bool's bool and deopts
	// otherwise. OpTruthy (tagged) is ToBoolean: total, it never runs JS.
	OpI32ToF64
	OpF64ToI32
	OpCheckI32
	OpCheckF64
	OpF64CheckI32
	OpBoxI32
	OpBoxF64
	OpBoxBool
	OpCheckBool
	OpTruthy

	// Compares (bool results). The F64 ones are false on NaN except OpNeF64.
	OpLtI32
	OpLeI32
	OpGtI32
	OpGeI32
	OpEqI32
	OpNeI32
	OpLtF64
	OpLeF64
	OpGtF64
	OpGeF64
	OpEqF64
	OpNeF64
	OpNot       // bool
	OpStrictEq  // tagged, tagged: ===, total, never runs JS
	OpIsNullish // tagged: null or undefined
	OpKindIs    // tagged: (1<<Kind) & Aux != 0

	// Property access behind feedback guards (docs/74 §2.2). OpCheckToken (tagged) deopts unless its
	// argument is an object whose receiver token is Aux, and returns that object. OpCheckPlain
	// (tagged) deopts unless its argument is a plain object (an object cell with no internal cell) and
	// returns it. OpLoadField reads an own data property of the plain object its argument (an
	// OpCheckPlain) checked: the name, constant PropKey(Aux), at entry PropOwn(Aux) (past the direct
	// ones, the first extension cell's, with no second), else at direct entry PropOwn2(Aux); it deopts
	// unless one of them holds the name as a data property in place (not an accessor, a private name
	// or a deleted entry, no shared slot and no hole). OpStoreField writes
	// Args[1] to the own data property of the plain object Args[0] (an OpCheckPlain) checked, name
	// PropKey(Aux) at direct entry PropOwn(Aux), with the collector's barrier; it deopts unless the
	// entry holds the name as a writable data property in place of an object neither watched nor a
	// module namespace, and when the barrier needs Go (a ref into an old object not remembered).
	// OpLoadProto reads a prototype's data property for the plain object its argument (an OpCheckPlain)
	// checked: it deopts unless the object's shape is the one in the shape word at arena ref
	// AuxV.Payload, a way of a pinned inline-cache cell whose data word is the prototype (the shape
	// proves the object lacks the name and has that prototype; the collector empties the way when the
	// shape dies), and unless the prototype's direct entry PropOwn(Aux) holds the name PropKey(Aux) as
	// OpLoadField's does.
	// OpCheckShape (none) deopts unless the plain object Args[0] (an OpCheckPlain) checked has the shape
	// Aux, which the shape word at arena ref AuxV.Payload holds while the shape lives (a way of a
	// pinned inline-cache cell). OpLoadSlot (tagged) reads direct entry Aux's value of the object
	// Args[0], whose shape an OpCheckShape before it checked: the shape proves the entry holds the name
	// as a non-shared data property (no pass moves a load). OpStoreSlot writes Args[1] there (entry
	// PropOwn(Aux)), with the collector's barrier; it deopts unless the entry is writable, and when the
	// barrier needs Go.
	// OpCheckEpoch deopts unless the prototype-chain epoch is Aux; OpLoadHolder reads entry Aux of the
	// constant holder AuxV under it.
	OpCheckToken
	OpCheckPlain
	OpLoadField
	OpStoreField
	OpLoadProto
	OpCheckShape
	OpLoadSlot
	OpStoreSlot
	OpCheckEpoch
	OpLoadHolder

	// Globals and builtins. OpLoadGlobal (tagged) reads the free global name const Aux from its
	// module's global box cache, deopting on a stale entry, an accessor or the dead zone.
	// OpCheckIntrinsic (none) deopts unless Args[0] is the builtin Holder and Holder's entry at arena
	// ref uint32(Aux), named Aux>>32, is a data property holding the builtin function Fn
	// (IntrinsicAux): the property read it stands for runs no code.
	OpLoadGlobal
	OpCheckIntrinsic

	// Array and string reads behind their guards. OpLoadLength (int32) is the length of a dense or
	// dictionary array or of a flat ASCII string, and deopts on anything else. OpLoadElem (tagged) is
	// element Args[1] (int32) of the dense array Args[0]: it deopts past the length and on a hole.
	// OpStoreElem writes Args[2] there, with the collector's barrier: it deopts too on an array whose
	// stores need Go and when the barrier does.
	OpLoadLength
	OpLoadElem
	OpStoreElem

	// Math builtins, total. OpMinF64 and OpMaxF64 are Math.min and Math.max of two Numbers,
	// OpRoundF64 Math.round, OpPowHalfF64 x ** 0.5, OpImulI32 Math.imul.
	OpAbsF64
	OpFloorF64
	OpCeilF64
	OpTruncF64
	OpRoundF64
	OpSqrtF64
	OpPowHalfF64
	OpMinF64
	OpMaxF64
	OpImulI32

	// Calls. OpCheckCallee (tagged) deopts unless its argument is a JS function (a function cell of
	// kind JS, not bound, not a proxy) whose code is flat function Aux, and returns it.
	// OpCallDirect calls that JS function: Args = callee, this, arguments; a safe point, tagged result.
	// OpCallKernel calls jitcore kernel Aux with Args: a safe point. An inlined callee has no node:
	// its body is in the graph and its frame states chain to the call's (FrameState.Outer).
	OpCheckCallee
	OpCallDirect
	OpCallKernel

	// Calls with no call protocol (docs/92). OpIsCallee (bool) is whether its argument is a JS
	// function whose code is flat function Aux; OpProvenCallee is its argument, a function a test or
	// an OpCheckBound proved runs flat function Aux. OpCheckBound deopts unless its argument is a
	// bound function of a JS function whose code is flat function uint32(Aux), with Aux>>32 bound
	// arguments, and returns that target; OpBoundThis and OpBoundArg are the bound this and bound
	// argument Aux of such a function, checked by an OpCheckBound before them. OpLoadAccessor is the
	// getter (PropSetter: the setter) of an accessor the prototype of the plain object Args[0] (an
	// OpCheckPlain) checked holds, found as OpLoadProto finds a data property: it deopts unless the
	// object's shape is the way's and the prototype's entry is an accessor of the name.
	OpIsCallee
	OpProvenCallee
	OpCheckBound
	OpBoundThis
	OpBoundArg
	OpLoadAccessor

	// Allocation (Options.Alloc): a fresh plain object born inline at site Aux (Func.Births).
	// OpNewObject is an object literal's, OpNewInstance the instance constructor Args[0], a function
	// an OpCheckCallee proved, makes. Both are guards: a birth Go refuses deopts, and one that needs
	// Go keeps the registers, so neither is a safe point. OpAppendProp adds the data property of name
	// constant PropKey(Aux), value Args[1], at direct entry PropOwn(Aux) of the fresh object Args[0],
	// taking the shape of append AuxV.Payload&0xFF of site AuxV.Payload>>8; it takes no write barrier.
	OpNewObject
	OpNewInstance
	OpAppendProp

	// Virtual objects (Options.Escape, escape). OpCheckBirth is a birth whose object is never made:
	// it checks what the birth of site Aux would (Args[0], for a constructor's, the checked
	// function), guards as it does, and is the prototype, in the object's place. OpCheckBirthShape
	// deopts unless the shape a virtual object of birth Args[0] would have, that of append
	// Aux&0xFF of site Aux>>8, is the one in the shape word at arena ref AuxV.Payload.
	// OpVirtualObject is such an object as a frame state holds it: Args are its prototype (the birth)
	// and its fields in entry order, of the layout of append Aux&0xFF-1 of site Aux>>8; states of one
	// deoptimization naming one birth hold one object. It has no code.
	OpCheckBirth
	OpCheckBirthShape
	OpVirtualObject

	// OpPoll is a loop back edge's check, as baseline code makes it at the jump instruction
	// State.PC: interrupts, deadlines and the collector run there. A safe point.
	OpPoll

	// Closure variables. OpFuncObj is the frame's running function value (tagged). OpUpvalBox is
	// upvalue Aux's box of the closure Args[0] (a tagged KindBox; a closure's upvalues never change).
	// OpLoadBox reads a box's value; OpStoreBox writes Args[1] into box Args[0] (with the collector's
	// barrier). OpCheckInit deopts when its argument is the dead zone's sentinel (value.KindMissing)
	// and returns it otherwise.
	OpFuncObj
	OpUpvalBox
	OpLoadBox
	OpStoreBox
	OpCheckInit

	// Phi: one argument per predecessor, in Block.Preds order; Aux is the bytecode register it
	// merges, of the frame its block's Depth names.
	OpPhi

	// Copy is a value's alias, left by passes and removed by the next cleanup.
	OpCopy

	// The kernel ops (docs/76): a builtin kernel's Func (Func.Kernel) is made of these, OpConst
	// (RepWord), OpPhi and OpCopy, and works on 64-bit words. OpKArgc is the call's argument count;
	// OpKArgKind and OpKArgPayload are word 0 and 1 of the call's operand pair Aux (0 the receiver, 1
	// the function, 2+i argument i). OpKLoad* read the arena at Args[0]+Aux, zero-extended; OpKStore*
	// write Args[1] there. The shifts' count is Aux. The compares are bools, a block's control only.
	// OpKPair is the answer, a BlockReturn's control: the pair (Args[0], Args[1]).
	OpKArgc
	OpKArgKind
	OpKArgPayload
	OpKLoad8
	OpKLoad16
	OpKLoad32
	OpKLoad64
	OpKStore8
	OpKStore32
	OpKStore64
	OpKAdd
	OpKSub
	OpKMul
	OpKMul32 // the low 32 bits of the product of the low 32 bits, zero-extended
	OpKAnd
	OpKOr
	OpKXor
	OpKShl
	OpKShrU
	OpKSar
	OpKNot
	OpKZext32 // the low 32 bits, zero-extended
	OpKI2F    // the float64 bits of the signed word, rounded to nearest
	OpKF2I    // the signed word the float64 bits truncate to; only defined below 2^63 in magnitude
	OpKEq
	OpKNe
	OpKLtU
	OpKLeU
	OpKGtU
	OpKGeU
	OpKLt
	OpKLe
	OpKGt
	OpKGe
	OpKPair
	// OpKArgAt is word Aux (0 the kind, 1 the payload) of argument Args[0] (the operand pair 2+it).
	OpKArgAt
	OpKDivU // the unsigned quotient; the divisor is not 0
	OpKRemU // the unsigned remainder; the divisor is not 0
	// The float ops take and make float64 bits, rounded to nearest.
	OpKFAdd
	OpKFSub
	OpKFMul
	OpKFDiv
	OpKFSqrt
	OpKFMA // Args[0]*Args[1] + Args[2], rounded once
	// The float compares are false when either operand is NaN; the N forms are their negations.
	OpKFEq
	OpKFNe
	OpKFLt
	OpKFNlt
	OpKFLe
	OpKFNle

	numOps
)

var opNames = [...]string{
	OpInvalid: "Invalid", OpConst: "Const", OpLoadConst: "LoadConst", OpLoadReg: "LoadReg", OpThis: "This", OpParam: "Param",
	OpGeneric: "Generic", OpGenericTest: "GenericTest", OpReload: "Reload",
	OpAddI32: "AddI32", OpSubI32: "SubI32", OpMulI32: "MulI32", OpNegI32: "NegI32", OpAndI32: "AndI32",
	OpOrI32: "OrI32", OpXorI32: "XorI32", OpShlI32: "ShlI32", OpSarI32: "SarI32", OpNotI32: "NotI32", OpModI32: "ModI32",
	OpAddF64: "AddF64", OpSubF64: "SubF64", OpMulF64: "MulF64", OpDivF64: "DivF64", OpModF64: "ModF64",
	OpNegF64: "NegF64", OpShrUF64: "ShrUF64",
	OpI32ToF64: "I32ToF64", OpF64ToI32: "F64ToI32", OpCheckI32: "CheckI32", OpCheckF64: "CheckF64",
	OpF64CheckI32: "F64CheckI32", OpBoxI32: "BoxI32", OpBoxF64: "BoxF64", OpBoxBool: "BoxBool",
	OpCheckBool: "CheckBool", OpTruthy: "Truthy",
	OpLtI32: "LtI32", OpLeI32: "LeI32", OpGtI32: "GtI32", OpGeI32: "GeI32", OpEqI32: "EqI32", OpNeI32: "NeI32",
	OpLtF64: "LtF64", OpLeF64: "LeF64", OpGtF64: "GtF64", OpGeF64: "GeF64", OpEqF64: "EqF64", OpNeF64: "NeF64",
	OpNot: "Not", OpStrictEq: "StrictEq", OpIsNullish: "IsNullish", OpKindIs: "KindIs",
	OpCheckToken: "CheckToken", OpCheckPlain: "CheckPlain", OpLoadField: "LoadField", OpStoreField: "StoreField", OpLoadProto: "LoadProto", OpCheckShape: "CheckShape", OpLoadSlot: "LoadSlot",
	OpStoreSlot: "StoreSlot", OpCheckEpoch: "CheckEpoch",
	OpLoadHolder: "LoadHolder", OpLoadGlobal: "LoadGlobal", OpCheckIntrinsic: "CheckIntrinsic",
	OpLoadLength: "LoadLength", OpLoadElem: "LoadElem", OpStoreElem: "StoreElem",
	OpAbsF64: "AbsF64", OpFloorF64: "FloorF64", OpCeilF64: "CeilF64", OpTruncF64: "TruncF64", OpRoundF64: "RoundF64",
	OpSqrtF64: "SqrtF64", OpPowHalfF64: "PowHalfF64", OpMinF64: "MinF64", OpMaxF64: "MaxF64", OpImulI32: "ImulI32",
	OpCheckCallee: "CheckCallee", OpCallDirect: "CallDirect", OpCallKernel: "CallKernel",
	OpIsCallee: "IsCallee", OpProvenCallee: "ProvenCallee", OpCheckBound: "CheckBound", OpBoundThis: "BoundThis",
	OpBoundArg: "BoundArg", OpLoadAccessor: "LoadAccessor",
	OpNewObject: "NewObject", OpNewInstance: "NewInstance", OpAppendProp: "AppendProp",
	OpCheckBirth: "CheckBirth", OpCheckBirthShape: "CheckBirthShape", OpVirtualObject: "VirtualObject", OpPoll: "Poll", OpFuncObj: "FuncObj", OpUpvalBox: "UpvalBox", OpLoadBox: "LoadBox",
	OpStoreBox: "StoreBox", OpCheckInit: "CheckInit", OpPhi: "Phi", OpCopy: "Copy",
	OpKArgc: "KArgc", OpKArgKind: "KArgKind", OpKArgPayload: "KArgPayload", OpKLoad8: "KLoad8", OpKLoad16: "KLoad16",
	OpKLoad32: "KLoad32", OpKLoad64: "KLoad64", OpKStore8: "KStore8", OpKStore32: "KStore32", OpKStore64: "KStore64",
	OpKAdd: "KAdd", OpKSub: "KSub", OpKMul: "KMul", OpKMul32: "KMul32", OpKAnd: "KAnd", OpKOr: "KOr", OpKXor: "KXor", OpKShl: "KShl",
	OpKShrU: "KShrU", OpKSar: "KSar", OpKNot: "KNot", OpKZext32: "KZext32", OpKI2F: "KI2F", OpKF2I: "KF2I", OpKEq: "KEq", OpKNe: "KNe", OpKLtU: "KLtU", OpKLeU: "KLeU",
	OpKGtU: "KGtU", OpKGeU: "KGeU", OpKLt: "KLt", OpKLe: "KLe", OpKGt: "KGt", OpKGe: "KGe", OpKPair: "KPair", OpKArgAt: "KArgAt", OpKDivU: "KDivU", OpKRemU: "KRemU",
	OpKFAdd: "KFAdd", OpKFSub: "KFSub", OpKFMul: "KFMul", OpKFDiv: "KFDiv", OpKFSqrt: "KFSqrt", OpKFMA: "KFMA", OpKFEq: "KFEq", OpKFNe: "KFNe",
	OpKFLt: "KFLt", OpKFNlt: "KFNlt", OpKFLe: "KFLe", OpKFNle: "KFNle",
}

func (o Op) String() string { return opNames[o] }

// IsGuard reports whether o can deopt: it carries the State it deopts to.
func (o Op) IsGuard() bool {
	switch o {
	case OpAddI32, OpSubI32, OpMulI32, OpNegI32, OpModI32, OpCheckI32, OpCheckF64, OpF64CheckI32, OpCheckBool,
		OpCheckToken, OpCheckPlain, OpLoadField, OpStoreField, OpLoadProto, OpCheckShape, OpStoreSlot, OpCheckEpoch,
		OpCheckCallee, OpCheckInit, OpLoadGlobal, OpCheckIntrinsic, OpLoadLength, OpLoadElem, OpStoreElem,
		OpCheckBound, OpLoadAccessor, OpNewObject, OpNewInstance, OpCheckBirth, OpCheckBirthShape:
		return true
	}
	return false
}

// IsSafePoint reports whether o runs code that can allocate, throw or reenter: every live value is
// written back to the frame (State) before it, and the frame is a baseline frame while it runs.
func (o Op) IsSafePoint() bool {
	switch o {
	case OpGeneric, OpGenericTest, OpCallDirect, OpCallKernel, OpPoll:
		return true
	}
	return false
}

// HasEffect reports whether o must stay even when nothing uses its result: safe points, stores, and
// the guards that stand for an instruction that may be observable on the inputs they reject (an
// unused add of an object still calls its valueOf; an unused read of a dead-zone binding still
// throws) or whose fact the code after them relies on without using their result (an inlined body
// relies on its callee check, a holder load on the chain epoch). The overflow checks of int32
// arithmetic and F64CheckI32 guard instructions with no observable effect on numbers: an unused one
// goes.
func (o Op) HasEffect() bool {
	switch o {
	case OpStoreField, OpStoreBox, OpKStore8, OpKStore32, OpKStore64, OpCheckCallee, OpCheckEpoch, OpCheckToken, OpCheckPlain, OpLoadField, OpLoadProto, OpCheckShape, OpStoreSlot, OpCheckI32,
		OpLoadGlobal, OpCheckIntrinsic, OpLoadLength, OpLoadElem, OpStoreElem, OpCheckBound, OpLoadAccessor,
		OpCheckF64, OpCheckBool, OpCheckInit, OpNewObject, OpNewInstance, OpAppendProp, OpCheckBirth, OpCheckBirthShape:
		return true
	}
	return o.IsSafePoint()
}

// Fn is one function's bytecode: its module's artifact and its index there. Ref is the runtime's
// packed function reference, for the runtime and the backend; for a callee, the flat function id its
// function objects hold, which the front end checks the callee against.
type Fn struct {
	Art   *bytecode.Artifact
	Idx   int
	Ref   uint32
	Proto *bytecode.FuncProto
	// Forwards is, of an inlined callee, the instructions whose baseline code reads an operand from
	// registers the instruction before left it in, with no entry that loads it: no guard of an inlined
	// body deoptimizes into one.
	Forwards []int32
}

// Instr decodes instruction ip (an instruction index) of f.
func (f *Fn) Instr(ip int) (op bytecode.Op, a, b, c uint16) {
	return bytecode.DecodeAt(f.Art.Code, int(f.Proto.Entry)+ip*bytecode.InstrSize)
}

// Target is the instruction index jump instruction ip of f goes to.
func (f *Fn) Target(ip int) int {
	at := int(f.Proto.Entry) + ip*bytecode.InstrSize
	return bytecode.TargetAt(f.Art.Code, at) / bytecode.InstrSize
}

// Len is f's instruction count.
func (f *Fn) Len() int { return int(f.Proto.Length) / bytecode.InstrSize }

// FrameState is the baseline frame a guard deopts into or a safe point runs on: the function, the
// instruction (by index) that runs next, and the value of every register live there (nil when the
// register is dead; the frame's slot is then left as it is). Outer is the caller's state for an
// inlined callee: its PC is the call instruction, whose destination register receives the callee's
// result when the materialized callee frame returns; This and Callee are the callee frame's this and
// function object. The outermost frame (Outer nil) is the tier-2 function's own frame, whose this and
// function object are already in place.
type FrameState struct {
	Fn     *Fn
	PC     int
	Regs   []*Value
	This   *Value
	Callee *Value
	Outer  *FrameState
	// Meta says the code writes the frame's this and function object (This, Callee) into its own
	// slots: no slot of the caller's holds them, as a call's do (an accessor's or a bound function's
	// frame).
	Meta  bool
	visit uint32 // the pass epoch that last visited the state
}

// Root is the state of the function's own frame under s: s itself, or past its Outers.
func (s *FrameState) Root() *FrameState {
	for s.Outer != nil {
		s = s.Outer
	}
	return s
}

// Origin is the instruction of the function's own frame v came from: PC, or the call its body was
// inlined for.
func (v *Value) Origin() int32 {
	if v.Call != 0 {
		return v.Call - 1
	}
	if v.State != nil && v.State.Outer != nil {
		return int32(v.State.Root().PC)
	}
	return v.PC
}

// Depth is the number of inlined frames above the function's own (0 for the outermost).
func (s *FrameState) Depth() int {
	d := 0
	for o := s.Outer; o != nil; o = o.Outer {
		d++
	}
	return d
}

// Value is one SSA value: an operation, its arguments and its representation.
type Value struct {
	ID    int32
	Op    Op
	Rep   Rep
	Args  []*Value
	Aux   int64
	AuxV  value.Value
	Block *Block
	// PC is the bytecode instruction (of the innermost frame) the value came from, -1 for none.
	PC int32
	// Call is, for a value of an inlined body, 1 + the function's own call instruction the body was
	// inlined for, 0 for one of the function's own frame. In is the callee whose code a value of an
	// inlined body came from, nil for the function's own.
	Call int32
	In   *Fn
	// State is the frame a guard deopts to or a safe point runs on; nil otherwise.
	State *FrameState
	// Uses counts the references from other values' Args, frame states and block controls; the
	// passes keep it current.
	Uses int32
}

// BlockKind is how a block ends.
type BlockKind uint8

const (
	BlockPlain   BlockKind = iota // falls into Succs[0]
	BlockIf                       // Control (bool): Succs[0] when true, Succs[1] when false
	BlockReturn                   // returns Control (tagged); State is the frame at the return instruction
	BlockDeopt                    // deopts unconditionally to State
	BlockThrow                    // ends after an OpGeneric that always throws (OpThrow); no successors
	BlockDecline                  // a kernel's: hands the call to the Go builtin, nothing answered
)

var blockKindNames = [...]string{"plain", "if", "return", "deopt", "throw", "decline"}

func (k BlockKind) String() string { return blockKindNames[k] }

// IsKernelCompare reports whether o is a kernel compare (a bool for a block's control).
func (o Op) IsKernelCompare() bool {
	return o >= OpKEq && o <= OpKGe || o.IsFloatCompare()
}

// IsFloatCompare reports whether o is a kernel compare of float64s.
func (o Op) IsFloatCompare() bool { return o >= OpKFEq && o <= OpKFNle }

// Block is a basic block: phis first, then the other values in order, then the end.
type Block struct {
	ID      int32
	Kind    BlockKind
	Values  []*Value
	Control *Value
	State   *FrameState
	Preds   []*Block
	Succs   []*Block
	// PC is the bytecode instruction (of Fn's own frame or an inlined one) the block starts at.
	PC int32
	// Depth is the inlining depth of the code the block starts with (its phis): 0 for the
	// function's own, 1 for a callee inlined into it, 2 for one inlined into that. A phi's Aux is
	// the bytecode register of that frame it merges. (A merged block's later values may belong to
	// another depth; their states say whose.)
	Depth uint8
	// Entry is a loop header's frame state at its first instruction, for the guards Optimize
	// hoists out of the loop; nil elsewhere and after Optimize.
	Entry *FrameState
	// Rechecks is a loop header's shape checks Optimize hoisted out of its loop or a loop around it:
	// an entry into the loop that skips the preheaders (OSR) runs them again.
	Rechecks []*Value
	bs       *bstate
}

// bstate is the builder's state of a block: nil once Build returns.
type bstate struct {
	defs           []*Value // each register's value at the block's current point, nil: not set here
	sealed, filled bool
	pending        int      // predecessors not filled yet
	incomp         []*Value // phis waiting for the block to be sealed
	varPred        *Block   // a continuation's predecessor for register lookup (the call's block)
	// fresh is the objects born since the last safe point on every way here, with the layout each
	// has at the block's current point. Never written in place.
	fresh map[*Value]freshObj
}

func (b *Block) bst() *bstate {
	if b.bs == nil {
		b.bs = &bstate{}
	}
	return b.bs
}

// Func is one function in SSA form. Entry is Blocks[0].
type Func struct {
	Fn     *Fn
	Blocks []*Block
	nextV  int32
	nextB  int32
	// Inlined lists the callees inlined into the function (for the backend's deopt metadata).
	Inlined []*Fn
	// Refused is, per call site built as a generic op, why its callee was not built in.
	Refused []string
	// Births is the sites of OpNewObject, OpNewInstance and OpCheckBirth.
	Births []BirthSite
	// Virtual is how many births made no object (escape), escapes whether the build asks for it.
	Virtual int
	escapes bool
	// Kernel names a builtin kernel's Func (docs/76), which has no Fn, no frame states and only
	// kernel ops; its BlockReturn answers its control (an OpKPair).
	Kernel string
	epoch  uint32
}

// Entry is the function's first block.
func (f *Func) Entry() *Block { return f.Blocks[0] }

// NumValues is one past the largest value ID in f.
func (f *Func) NumValues() int { return int(f.nextV) }

// NewBlock appends an empty block.
func (f *Func) NewBlock(kind BlockKind, pc int) *Block {
	b := &Block{ID: f.nextB, Kind: kind, PC: int32(pc)}
	f.nextB++
	f.Blocks = append(f.Blocks, b)
	return b
}

// NewValue appends a value to b.
func (f *Func) NewValue(b *Block, op Op, rep Rep, pc int, args ...*Value) *Value {
	v := f.newValue(b, op, rep, pc, args)
	b.Values = append(b.Values, v)
	return v
}

// NewValueAtEnd is NewValue for a value made at the end of b: before its control when that is an
// OpGenericTest, which stays b's last value.
func (f *Func) NewValueAtEnd(b *Block, op Op, rep Rep, pc int, args ...*Value) *Value {
	v := f.NewValue(b, op, rep, pc, args...)
	if n := len(b.Values); n >= 2 && b.Values[n-2].Op == OpGenericTest && b.Control == b.Values[n-2] {
		b.Values[n-2], b.Values[n-1] = v, b.Values[n-2]
	}
	return v
}

// NewPhi puts a phi of no arguments yet first in b.
func (f *Func) NewPhi(b *Block, rep Rep) *Value {
	v := f.newValue(b, OpPhi, rep, -1, nil)
	b.Values = append([]*Value{v}, b.Values...)
	return v
}

func (f *Func) newValue(b *Block, op Op, rep Rep, pc int, args []*Value) *Value {
	v := &Value{ID: f.nextV, Op: op, Rep: rep, Block: b, PC: int32(pc)}
	f.nextV++
	if len(args) > 0 {
		v.Args = append([]*Value(nil), args...)
		for _, a := range args {
			a.Uses++
		}
	}
	return v
}

// AddEdge makes to a successor of from.
func AddEdge(from, to *Block) {
	from.Succs = append(from.Succs, to)
	to.Preds = append(to.Preds, from)
}

// SetArg replaces v's argument i.
func (v *Value) SetArg(i int, a *Value) {
	v.Args[i].Uses--
	a.Uses++
	v.Args[i] = a
}

// IsConst reports whether v is a constant.
func (v *Value) IsConst() bool { return v.Op == OpConst }

// Float is a float64 constant's value.
func (v *Value) Float() float64 { return math.Float64frombits(uint64(v.Aux)) }

// PropAux is an OpLoadField's Aux: name constant key, at direct entry own, else at own2 (-1: none).
func PropAux(key uint16, own, own2 int) int64 {
	return int64(key) | int64(own+1)<<32 | int64(own2+1)<<40
}

// PropSetter is set in an OpLoadAccessor's Aux (PropAux) for a setter.
const PropSetter = 1 << 48

// PropKey is the name constant of an OpLoadField's Aux.
func PropKey(aux int64) uint16 { return uint16(aux) }

// PropOwn is the direct entry of an OpLoadField's Aux.
func PropOwn(aux int64) int { return int(aux>>32&0xFF) - 1 }

// PropOwn2 is the second direct entry of an OpLoadField's Aux, -1 for none.
func PropOwn2(aux int64) int { return int(aux>>40&0xFF) - 1 }
