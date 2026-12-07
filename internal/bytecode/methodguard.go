package bytecode

import "github.com/samyfodil/warp/internal/value"

// The method-guard registry. Every inline fold (`Math.round(x)`, `s.charCodeAt(i)`, `arr.push(x)`,
// `o.hasOwnProperty(k)`, ...) compiles to
//
//	MOV     fn, this
//	GETPROP fn, fn, "<method>"      <- the per-call method resolution
//	<foldop> base, base
//
// and every fold op's guard 0 is `fn === the registered intrinsic`, so the fold needs only the fact
// that the GETPROP would yield the intrinsic, not the value. That GETPROP is the residual cost: a
// handful of dependent loads through an inline cache per iteration, for a loop-invariant receiver.
//
// This registry is the protector that removes it, in the shape of OpArrayMethodGuard /
// installForOfGuardTable. A row names a (holder, method) pair; installMethodGuardTable records the
// holder object, the address of the holder's own entry for that method, the method's interned key
// and the intrinsic function's ref; OpMethodGuard proves, without performing the [[Get]], that a
// receiver's lookup would land on that entry and yield that function: four hoistable loads plus a
// receiver-class test. See internal/compile/lower_methodguard.go for the emitted chain and
// internal/js/runtime/methodguard.go for the tier oracle.
//
// A miss yields `undefined` and the compiler falls through to the original MOV + GETPROP pair, so a
// monkeypatched method, a subclass receiver, a Proxy, a getter and a second realm behave as they
// do without the guard.
//
// It hoists because installMethodGuardTable sets value.ObjWatched on every holder, which makes the
// lowered in-place property store refuse that receiver and take the service: every writer of a
// holder's entry words is an excluded block, so the hoist clone is left before a stale read can be
// used (internal/compile/hoist.go's memWatchedEntry; the argument memSweepGen and memGlobalGen
// rest on).

// MGRecv is a row's receiver class: how the probe proves that the receiver's lookup of the method
// name reaches the holder's own entry and nothing else. The holder-side half is shared by all.
type MGRecv uint8

const (
	// MGRecvSelf: the receiver IS the holder object — `Math.round`, `Array.isArray`,
	// `Number.isInteger`. One ref compare against the recorded holder proves it, because a mem cell
	// ref identifies a cell uniquely and the holder is an immortal intrinsic. The row's Kind is the
	// value kind that holder is seen as (%Math% is a KindObject, %Array%/%Number% are KindFunction),
	// compared alongside so a value carrying that payload under any other kind cannot pass.
	MGRecvSelf MGRecv = iota
	// MGRecvProto: an OBJECT whose [[Prototype]] is exactly the holder and which has NO own named
	// property at all (ObjCountOff == 0), so no own entry can shadow the method — the proof
	// lowerArrayMethodGuard already uses for `recv.forEach`. The row's InternalTag says what the
	// receiver's [[internal]] cell must be, which is what excludes a Proxy (whose [[Get]] runs a
	// trap), a dict array, a typed array and a wrapper.
	MGRecvProto
	// MGRecvProtoScan: an OBJECT that MAY own properties — the `o.hasOwnProperty(k)` shape, where
	// requiring none would disarm the row outright. Own-absence is proved by a scan of the whole
	// direct block (the cell's capacity), gated on ObjCountOff <= that capacity so there is no
	// extension cell holding an entry the scan cannot see. The receiver must be a plain
	// object (no internal cell) and not a Module Namespace exotic.
	MGRecvProtoScan
	// MGRecvPrimitive: a PRIMITIVE receiver of the row's Kind — `s.charCodeAt`. A primitive has no
	// own non-exotic property, so there is nothing to scan; the holder is the CURRENT realm's wrapper
	// prototype, read from the realm mirror (value.TagRealmProtos) and identity-compared against the
	// recorded one. That one load is DELIBERATELY left unhoistable — see the lowering.
	MGRecvPrimitive
	// MGRecvFuncScan: a FUNCTION receiver -- `g.apply(t, arr)`, where the method is inherited from
	// %Function.prototype%. A function object is a TagObject cell with a TagFuncCell [[internal]] (a
	// Proxy, a bound function and a wrapper all carry a different internal tag, so one tag test
	// excludes every receiver whose [[Get]] is not an ordinary entry walk), its own entries live in a
	// SMALLER direct block (value.FuncDirectProps), and it may own properties -- length, name, a class's
	// statics, anything a script defined. So: the cell must be the ordinary function-object size (the
	// one whose direct capacity is FuncDirectProps), ObjCountOff <= FuncDirectProps so no own entry can
	// hide in an extension cell, an unrolled scan of that direct block must find no entry named the
	// method, and the [[Prototype]] must be the holder (a function whose length and name are deferred,
	// value.FuncFlagLazyMeta, is the smaller LazyFuncObjBodySize cell, of LazyFuncDirectProps). The
	// lazily materialized tail (prototype, caller, arguments -- value.FuncFlagLazyTail) and the deferred
	// length and name are not in the entries, and name none of the methods a row of this class can take.
	MGRecvFuncScan
	// MGRecvRegExpLit: a regexp LITERAL that has not been materialized -- `/re/.test(s)` and
	// `/re/.exec(s)`, the only sites the compiler emits these rows for. The receiver register holds
	// `undefined` as a marker (the row's Kind), because the object does not exist yet: what the probe
	// proves is that the object the literal WOULD evaluate to resolves the method to the intrinsic.
	// That object is fully known statically -- a fresh ordinary object whose [[Prototype]] is the
	// running realm's %RegExp.prototype% (the holder) and whose only own property is `lastIndex` --
	// so no own entry can shadow the method and the holder half is the whole proof. The running
	// realm is the one the probe's table belongs to: a module's table is the realm it was loaded
	// into, and a call always runs its callee under the callee's realm (calleeRealmSwitch).
	MGRecvRegExpLit
)

// MGInternal is what a MGRecvProto row requires of the receiver's [[internal]] cell.
type MGInternal uint8

const (
	MGInternalNone     MGInternal = iota // no internal cell: a plain object
	MGInternalElements                   // a value.TagElements cell: a genuine dense array
	MGInternalMapTable                   // a value.TagMapTable cell: a genuine Map instance
)

// MethodGuardRow is one row. Holder/Method are resolved ONCE, at InstallBuiltins, into the four
// words MGSlot* names; everything the lowering emits is derived from this struct.
type MethodGuardRow struct {
	ID     int
	Holder string // "Math", "Array", "Number", "Array.prototype", "Object.prototype", "String.prototype"
	Method string
	Recv   MGRecv
	// Kind is the receiver's required value kind, and every row must set it: the lowered probe
	// compares the receiver's kind word first, so a zero Kind silently demands a KindNumber
	// receiver and never hits. init() below rejects it.
	Kind     uint8
	Internal MGInternal // MGRecvProto only
	// Mutates marks a method that mutates its receiver (`push`, `pop`). It changes what the probe
	// proves not at all, only how it is emitted. A loop whose body mutates the receiver stores
	// through memOther, which is hoist.go's killsAll, so nothing in it hoists, this probe included;
	// the merged term tree that makes the hoistable rows fast is then pure loss, so a mutating row
	// emits the short-circuit chain instead.
	Mutates bool
	Doc     string `fp:"-"`
}

// Method-guard row ids. The id is OpMethodGuard's C operand and the key for every per-row lookup.
// It is NEVER a register (see internal/compile/liveness.go).
const (
	MGMathFloor = iota
	MGMathCeil
	MGMathTrunc
	MGMathAbs
	MGMathSqrt
	MGMathRound
	MGMathMax
	MGMathMin
	MGArrayIsArray
	MGNumberIsInteger
	MGNumberIsFinite
	MGNumberIsNaN
	MGArrayPush
	MGStringCharCodeAt
	MGArrayPop
	MGObjectHasOwn
	MGArrayShift
	MGMapGet
	MGMapHas
	MGFunctionApply
	MGArrayIndexOf
	MGMapSet
	MGRegExpLitTest
	MGRegExpLitExec
	MGStringSplit
	NumMethodGuards
)

// Per-row slots in the shared ref cell (value.TagMethodGuards, published at
// Artifact.MethodGuardTableConst). Four u32 per row; MGSlotProbe is the ARMING word — zero means
// the row was not (or could not be) recorded, and the whole row is then written zero, so a single
// non-zero test licenses dereferencing the rest.
const (
	MGSlotHolder  = iota // the holder object's ref
	MGSlotProbe          // the holder's own entry for the method, as cellRef + entryOff (0 = unarmed)
	MGSlotKey            // the method name's canonical interned key ref
	MGSlotFn             // the intrinsic function object's ref
	MGSlotsPerRow        // = 4
)

// methodGuardRows is THE table.
var methodGuardRows = [NumMethodGuards]MethodGuardRow{
	MGMathFloor: {ID: MGMathFloor, Holder: "Math", Method: "floor", Recv: MGRecvSelf, Kind: value.KindObject,
		Doc: "Math.floor(x) — the namespace itself is the receiver"},
	MGMathCeil: {ID: MGMathCeil, Holder: "Math", Method: "ceil", Recv: MGRecvSelf, Kind: value.KindObject,
		Doc: "Math.ceil(x)"},
	MGMathTrunc: {ID: MGMathTrunc, Holder: "Math", Method: "trunc", Recv: MGRecvSelf, Kind: value.KindObject,
		Doc: "Math.trunc(x)"},
	MGMathAbs: {ID: MGMathAbs, Holder: "Math", Method: "abs", Recv: MGRecvSelf, Kind: value.KindObject,
		Doc: "Math.abs(x)"},
	MGMathSqrt: {ID: MGMathSqrt, Holder: "Math", Method: "sqrt", Recv: MGRecvSelf, Kind: value.KindObject,
		Doc: "Math.sqrt(x)"},
	MGMathRound: {ID: MGMathRound, Holder: "Math", Method: "round", Recv: MGRecvSelf, Kind: value.KindObject,
		Doc: "Math.round(x) — the math_round_call gap-map shape"},
	MGMathMax: {ID: MGMathMax, Holder: "Math", Method: "max", Recv: MGRecvSelf, Kind: value.KindObject,
		Doc: "Math.max(a,b)"},
	MGMathMin: {ID: MGMathMin, Holder: "Math", Method: "min", Recv: MGRecvSelf, Kind: value.KindObject,
		Doc: "Math.min(a,b)"},
	MGArrayIsArray: {ID: MGArrayIsArray, Holder: "Array", Method: "isArray", Recv: MGRecvSelf, Kind: value.KindFunction,
		Doc: "Array.isArray(x) — %Array% is a constructor, i.e. a KindFunction receiver"},
	MGNumberIsInteger: {ID: MGNumberIsInteger, Holder: "Number", Method: "isInteger", Recv: MGRecvSelf, Kind: value.KindFunction,
		Doc: "Number.isInteger(x)"},
	MGNumberIsFinite: {ID: MGNumberIsFinite, Holder: "Number", Method: "isFinite", Recv: MGRecvSelf, Kind: value.KindFunction,
		Doc: "Number.isFinite(x)"},
	MGNumberIsNaN: {ID: MGNumberIsNaN, Holder: "Number", Method: "isNaN", Recv: MGRecvSelf, Kind: value.KindFunction,
		Doc: "Number.isNaN(x)"},
	MGArrayPush: {ID: MGArrayPush, Holder: "Array.prototype", Method: "push", Recv: MGRecvProto, Kind: value.KindObject, Internal: MGInternalElements,
		Mutates: true, Doc: "arr.push(x) over a dense array with no own named property"},
	MGStringCharCodeAt: {ID: MGStringCharCodeAt, Holder: "String.prototype", Method: "charCodeAt",
		Recv: MGRecvPrimitive, Kind: value.KindString,
		Doc: "s.charCodeAt(i) — the charcodeat_fold gap-map shape"},
	MGArrayPop: {ID: MGArrayPop, Holder: "Array.prototype", Method: "pop", Recv: MGRecvProto, Kind: value.KindObject, Internal: MGInternalElements,
		Mutates: true, Doc: "arr.pop() over a dense array with no own named property"},
	MGObjectHasOwn: {ID: MGObjectHasOwn, Holder: "Object.prototype", Method: "hasOwnProperty", Recv: MGRecvProtoScan, Kind: value.KindObject,
		Doc: "o.hasOwnProperty(k) over a plain object that may own properties"},
	MGArrayShift: {ID: MGArrayShift, Holder: "Array.prototype", Method: "shift", Recv: MGRecvProto, Kind: value.KindObject, Internal: MGInternalElements,
		Mutates: true, Doc: "arr.shift() over a dense array with no own named property"},
	MGMapGet: {ID: MGMapGet, Holder: "Map.prototype", Method: "get", Recv: MGRecvProto, Kind: value.KindObject, Internal: MGInternalMapTable,
		Doc: "m.get(k) over a genuine Map with no own named property — read-only, does not need the short-circuit chain"},
	MGMapHas: {ID: MGMapHas, Holder: "Map.prototype", Method: "has", Recv: MGRecvProto, Kind: value.KindObject, Internal: MGInternalMapTable,
		Doc: "m.has(k) over a genuine Map with no own named property — read-only, does not need the short-circuit chain"},
	MGMapSet: {ID: MGMapSet, Holder: "Map.prototype", Method: "set", Recv: MGRecvProto, Kind: value.KindObject, Internal: MGInternalMapTable,
		Mutates: true, Doc: "m.set(k, v) over a genuine Map with no own named property — the FoldMapSet site's method GET"},
	MGFunctionApply: {ID: MGFunctionApply, Holder: "Function.prototype", Method: "apply", Recv: MGRecvFuncScan, Kind: value.KindFunction,
		Doc: "g.apply(t, arr) — the apply fold's method GET; the apply_hostbuiltin gap-map shape"},
	// The Array arm of the `x.indexOf(n)` site (bytecode.FoldArrayIndexOf, chained on the String row).
	// The chain head (String.prototype.indexOf) has no row, so the compiler takes the first arm that
	// has one (MethodGuardForFold). A string receiver fails this probe's kind test and takes the
	// original GET.
	MGArrayIndexOf: {ID: MGArrayIndexOf, Holder: "Array.prototype", Method: "indexOf", Recv: MGRecvProto, Kind: value.KindObject, Internal: MGInternalElements,
		Doc: "a.indexOf(x) over a dense array with no own named property — read-only, so the probe hoists out of a loop that does not store"},
	// `/re/.test(s)` and `/re/.exec(s)` on a regexp LITERAL: the probe runs BEFORE the literal is
	// evaluated, and on a hit the compiler's code never builds the object at all (OpRegExpLitTest /
	// OpRegExpLitExec run the method's steps without it). See MGRecvRegExpLit.
	MGRegExpLitTest: {ID: MGRegExpLitTest, Holder: "RegExp.prototype", Method: "test", Recv: MGRecvRegExpLit, Kind: value.KindUndefined,
		Doc: "/re/.test(s) — the re_test_* / re_anchored / re_alternation gap-map shapes"},
	MGRegExpLitExec: {ID: MGRegExpLitExec, Holder: "RegExp.prototype", Method: "exec", Recv: MGRecvRegExpLit, Kind: value.KindUndefined,
		Doc: "/re/.exec(s) — the re_exec_groups gap-map shape"},
	// `s.split(/re/)` with a regexp-literal separator (OpRegExpLitSplit): a String receiver whose
	// `split` is the intrinsic, proved before the literal is evaluated. Unlike the charCodeAt row the
	// probe guards a whole builtin call (the realm-mirror load it cannot hoist is noise beside it), and
	// what a hit removes is the literal's birth, the separator's @@split lookup and the host call.
	MGStringSplit: {ID: MGStringSplit, Holder: "String.prototype", Method: "split", Recv: MGRecvPrimitive, Kind: value.KindString,
		Doc: "s.split(/re/) — the re_split gap-map shape"},
}

// MethodGuardForFold is the method-guard row for a builtin-fold call site: the first arm of the
// site's chain (FoldArms, head first) whose (holder, method) has a row. For a single-arm row this is
// exactly MethodGuardFor(its holder, its method).
func MethodGuardForFold(id int) (int, bool) {
	for _, arm := range FoldArms(id) {
		r := BuiltinFoldRowOf(arm).Refs[0]
		if mg, ok := MethodGuardFor(r.Holder, r.Name); ok {
			return mg, true
		}
	}
	return 0, false
}

// There is no row for String.prototype.slice / indexOf, for the reason OpStrCharCodeAt is absent
// from MethodGuardForOp: both are primitive-receiver folds (MGRecvPrimitive), and the probe only
// adds guards and code size to a site whose method GET already hoists through lowerGetProp's
// primitive holder IC. A row for either owes the same two-binary A/B before it goes in.

// MethodGuardRows exposes the table for iteration (the VM's install loop).
func MethodGuardRows() []MethodGuardRow { return methodGuardRows[:] }

// MethodGuardRowOf returns row id. Panics on an out-of-range id — every caller holds an id from
// this file.
func MethodGuardRowOf(id int) MethodGuardRow { return methodGuardRows[id] }

// MethodGuardFor returns the row for a (holder, method) pair, or false. The ONE place a fold's
// compile site asks "is there a probe for this method".
func MethodGuardFor(holder, method string) (int, bool) {
	for id := range methodGuardRows {
		if methodGuardRows[id].Holder == holder && methodGuardRows[id].Method == method {
			return id, true
		}
	}
	return 0, false
}

// MethodGuardForOp maps a FOLD OPCODE to its row. compileNsMethod1/compileNsMethod2 funnel every
// namespace/receiver fold in the compiler, and the opcode is the only thing that distinguishes
// them there, so this is the whole wiring for six families.
func MethodGuardForOp(op Op) (int, bool) {
	switch op {
	case OpMathFloor:
		return MGMathFloor, true
	case OpMathCeil:
		return MGMathCeil, true
	case OpMathTrunc:
		return MGMathTrunc, true
	case OpMathAbs:
		return MGMathAbs, true
	case OpMathSqrt:
		return MGMathSqrt, true
	case OpMathRound:
		return MGMathRound, true
	case OpMathMax:
		return MGMathMax, true
	case OpMathMin:
		return MGMathMin, true
	case OpIsArray:
		return MGArrayIsArray, true
	case OpIsInteger:
		return MGNumberIsInteger, true
	case OpIsFinite:
		return MGNumberIsFinite, true
	case OpIsNaN:
		return MGNumberIsNaN, true
	case OpArrayPush:
		return MGArrayPush, true
	}
	return 0, false
}

// OpStrCharCodeAt is deliberately absent from the switch above. `s.charCodeAt(i)` is the one fold
// whose method GET already hoists without this probe: lowerGetProp's primitive holder IC resolves
// it through the ext-slot IC, whose loads are not killed in such a loop, leaving only the
// realm-mirror load, which the probe also has to do and cannot hoist. The probe measured
// slower there, against large wins on the other rows.
//
// The MGRecvPrimitive class, its lowering arm and vm.methodGuardResolveRow's primitive terms are
// kept and exercised by TestMethodGuardRealmSwitch; re-enabling the row is this one case, and
// owes a re-measurement of charcodeat_fold.

// MethodGuardSlot is row id's slot i inside the shared ref cell — a u32 at
// mem.CellHeaderSize + slot*4.
func MethodGuardSlot(id, i int) int { return id*MGSlotsPerRow + i }

// MethodGuardTableSlots / MethodGuardTableBodySize size the shared cell. Derived, never
// hand-maintained.
func MethodGuardTableSlots() int    { return NumMethodGuards * MGSlotsPerRow }
func MethodGuardTableBodySize() int { return MethodGuardTableSlots() * 4 }

func init() {
	for id := range methodGuardRows {
		r := &methodGuardRows[id]
		if r.ID != id {
			panic("bytecode: method-guard row ID does not match its index")
		}
		if r.Holder == "" || r.Method == "" {
			panic("bytecode: method-guard row has no holder or method")
		}
		// A zero Kind is a build error, not a default: KindNumber is 0, so an unset Kind reads as
		// "the receiver must be a number", which makes the lowered probe miss forever while the Go
		// oracle keeps answering correctly, a silent tier-agreeing loss of the fast path.
		switch r.Recv {
		case MGRecvSelf, MGRecvPrimitive:
			if r.Kind == 0 {
				panic("bytecode: method-guard row " + r.Holder + "." + r.Method + " has no receiver Kind")
			}
		case MGRecvProto, MGRecvProtoScan:
			if r.Kind != value.KindObject {
				panic("bytecode: method-guard row " + r.Holder + "." + r.Method + " must take a KindObject receiver")
			}
		case MGRecvFuncScan:
			if r.Kind != value.KindFunction {
				panic("bytecode: method-guard row " + r.Holder + "." + r.Method + " must take a KindFunction receiver")
			}
		case MGRecvRegExpLit:
			if r.Kind != value.KindUndefined {
				panic("bytecode: method-guard row " + r.Holder + "." + r.Method + " must take the undefined literal marker")
			}
		}
	}
}
