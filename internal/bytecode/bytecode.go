// Package bytecode defines warp's register bytecode and the program artifact it lives in.
//
// The bytecode is a flat instruction stream over a per-function register window. Each
// instruction is a fixed 8 bytes:
//
//	bytes 0-1  one little-endian word: bits 0-9 the opcode (Op), bits 10-15 the branch-target
//	           high bits (0 on every op that does not take a target)
//	bytes 2-3  operand A  (uint16, little-endian)
//	bytes 4-5  operand B  (uint16, little-endian)
//	bytes 6-7  operand C  (uint16, little-endian)
//
// Operands are register indices, constant-pool indices, or jump targets depending on the
// opcode. A branch target (see MaxTarget/TargetAt) is the one operand that does not fit a
// 16-bit slot: it rides operand A plus the top 6 bits of the opcode word, and counts INSTRUCTIONS
// rather than bytes.
// The whole program compiles to one Artifact: every function's body is concatenated into Code and
// addressed by a FuncProto's [Entry, Entry+Length) range, and constants are shared in one pool.
// Opcode numbers are append-only and grouped by family, with gaps reserved so related ops cluster;
// a value, once assigned, never changes, so previously-encoded bytecode keeps decoding.
package bytecode

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// InstrSize is the fixed width, in bytes, of one encoded instruction.
const InstrSize = 8

// Op is an instruction opcode. One table numbers the ops of every language (docs/56): core and JS
// ops sit below 0x100, Python ops at 0x100 and up.
type Op uint16

// OpMask selects the opcode from an instruction's first word; the bits above it carry a branch
// target's high bits.
const OpMask = 1<<10 - 1

// NumOps is the size of the opcode space.
const NumOps = OpMask + 1

// Opcodes. Numbers are append-only and grouped by family, with gaps reserved for later ops; a
// value, once assigned, never changes.
const (
	OpNop       Op = 0 // —              no operation
	OpLoadConst Op = 1 // A=dst B=const  R[A] = Constants[B]
	OpLoadUndef Op = 2 // A=dst          R[A] = undefined
	OpMov       Op = 3 // A=dst B=src    R[A] = R[B]   (register copy: var read/write)
	// OpLoadWideConst loads a constant of a program too large for its constants to fit an operand,
	// one no other instruction names (Artifact.WideConstants).
	OpLoadWideConst Op = 6 // A=dst B=low C=high  R[A] = WideConstants[B | C<<16]
	// Global environment. The name is a Strings-pool index (not a constant): GETGLOBAL
	// reads a binding (throwing a ReferenceError when unbound), SETGLOBAL writes one
	// (creating it when absent — sloppy-mode global assignment).
	OpGetGlobal Op = 4 // A=dst B=name    R[A] = globals[Strings[B]]  (throw if unbound)
	OpSetGlobal Op = 5 // A=name B=src C=mode  globals[Strings[A]] = R[B]; C=0 define/hoist (always set), C=1 user assignment (strict: ReferenceError if unresolvable, TypeError if non-writable)
	// Unary.
	OpNeg    Op = 7 // A=dst B=src    R[A] = -ToNumber(R[B])
	OpNot    Op = 8 // A=dst B=src    R[A] = !ToBoolean(R[B])
	OpBitNot Op = 9 // A=dst B=src    R[A] = ~ToInt32(R[B])
	// Binary arithmetic.
	OpAdd Op = 10 // A=dst B=lhs C=rhs  R[A] = R[B] + R[C]
	OpSub Op = 11 // A=dst B=lhs C=rhs  R[A] = R[B] - R[C]
	OpMul Op = 12 // A=dst B=lhs C=rhs  R[A] = R[B] * R[C]
	OpDiv Op = 13 // A=dst B=lhs C=rhs  R[A] = R[B] / R[C]
	OpMod Op = 14 // A=dst B=lhs C=rhs  R[A] = R[B] % R[C]
	OpPow Op = 15 // A=dst B=lhs C=rhs  R[A] = R[B] ** R[C]
	// Bitwise binary (operands ToInt32 / ToUint32, result a number).
	OpBitAnd Op = 16 // A=dst B=lhs C=rhs  R[A] = R[B] & R[C]
	OpBitOr  Op = 17 // A=dst B=lhs C=rhs  R[A] = R[B] | R[C]
	OpBitXor Op = 18 // A=dst B=lhs C=rhs  R[A] = R[B] ^ R[C]
	OpShl    Op = 19 // A=dst B=lhs C=rhs  R[A] = R[B] << R[C]
	OpShr    Op = 20 // A=dst B=lhs C=rhs  R[A] = R[B] >> R[C]  (arithmetic)
	OpUShr   Op = 21 // A=dst B=lhs C=rhs  R[A] = R[B] >>> R[C] (logical)
	// Coercion / inspection unary.
	OpToNum  Op = 22 // A=dst B=src    R[A] = ToNumber(R[B])   (unary +)
	OpTypeof Op = 23 // A=dst B=src    R[A] = typeof R[B]      (a string)
	// Control flow. A jump's target is a function-entry-relative INSTRUCTION INDEX split
	// across operand A and the opcode word's top bits (TargetAt reassembles it, as a byte offset); a conditional
	// jump also tests register B. Targets are produced by the compiler via backpatching: Emit
	// the jump with a placeholder target, then Emitter.PatchTarget once the destination
	// instruction's index is known — or EmitJump when it is already known (a back-edge).
	OpJump             Op = 24 // A=target          pc = target
	OpJumpIfTrue       Op = 25 // A=target B=cond    if ToBoolean(R[B]):  pc = target
	OpJumpIfFalse      Op = 26 // A=target B=cond    if !ToBoolean(R[B]): pc = target
	OpReturn           Op = 27 // A=src             return R[A]
	OpJumpIfNotNullish Op = 28 // A=target B=cond    if R[B] not null/undefined: pc = target  (??)
	OpThrow            Op = 29 // A=src B=rethrow   throw R[A] (unwinds to the runtime as a thrown value); B=1 rethrows, the frame left at the instruction that raised it (V8's ReThrow; Python: at the one that entered the handler, CPython's RERAISE 1)
	// Comparison (result a boolean).
	OpEq        Op = 30 // A=dst B=lhs C=rhs  R[A] = R[B] == R[C]
	OpNeq       Op = 31 // A=dst B=lhs C=rhs  R[A] = R[B] != R[C]
	OpStrictEq  Op = 32 // A=dst B=lhs C=rhs  R[A] = R[B] === R[C]
	OpStrictNeq Op = 33 // A=dst B=lhs C=rhs  R[A] = R[B] !== R[C]
	OpLt        Op = 34 // A=dst B=lhs C=rhs  R[A] = R[B] < R[C]
	OpLte       Op = 35 // A=dst B=lhs C=rhs  R[A] = R[B] <= R[C]
	OpGt        Op = 36 // A=dst B=lhs C=rhs  R[A] = R[B] > R[C]
	OpGte       Op = 37 // A=dst B=lhs C=rhs  R[A] = R[B] >= R[C]
	// Objects / properties. A property name is a Strings-pool index (like a global name).
	OpNewObject Op = 40 // A=dst B=props      R[A] = new empty object, its cell sized for B properties (value.PlainCap)
	OpGetProp   Op = 41 // A=dst B=obj C=name  R[A] = R[B][Strings[C]]  (TypeError if R[B] nullish)
	OpSetProp   Op = 42 // A=obj B=name C=val  R[A][Strings[B]] = R[C]
	// Calls. The call frame is laid out in consecutive registers starting at B:
	// R[B]=this, R[B+1]=function, R[B+2..B+1+C]=the C arguments. R[A] = the result.
	OpCall Op = 43 // A=dst B=base C=argc  R[A] = R[B+1](this=R[B], args R[B+2..])
	// OpMakeFunc materializes a function value from a compiled FuncProto: R[A] = a fresh JS
	// function cell whose target is Funcs[B]. Function declarations and expressions emit it.
	OpMakeFunc Op = 44 // A=dst B=funcIdx  R[A] = function value for Funcs[B]
	// OpLoadThis reads the current frame's bound `this` receiver (set by the caller at OpCall,
	// undefined for a plain call, the new object for a constructor call). `this` lives in a
	// frame metadata slot, not a register, so it is addressed by this op rather than by index.
	OpLoadThis Op = 45 // A=dst            R[A] = this
	// Arrays and computed member access. OpNewArray collects R[B..B+C) into a fresh array;
	// the index ops read/write R[obj][R[key]] with a dynamic key value, vs OpGetProp's
	// constant name. An integer key on an array hits the dense element store; other keys are
	// ordinary properties.
	OpNewArray Op = 46 // A=dst B=base C=count  R[A] = [R[B], …, R[B+C-1]]
	OpGetIndex Op = 47 // A=dst B=obj  C=key    R[A] = R[B][R[C]]
	OpSetIndex Op = 48 // A=obj B=key  C=val    R[A][R[B]] = R[C]
	// try/catch/finally. OpPushHandler installs an exception handler for the enclosing try; a throw
	// while it is active transfers to its block at @A. C selects the kind: C=0 a CATCH (binds the
	// thrown value into R[B]); C=1 a FINALLY (R[B]=completion kind 0/1/2 normal/throw/return, R[B+1]=
	// the thrown value or return value — set by the runtime on a throw / return that unwinds through
	// it, by the compiler on normal completion). OpPopHandler removes it when the try completes normally.
	OpPushHandler Op = 49 // A=blockPC B=reg C=isFinally  install a handler -> @A
	OpPopHandler  Op = 50 // —                      remove the innermost handler
	// OpSpread copies R[B]'s own enumerable properties (and array elements) into the object
	// R[A] — the object-literal spread `{ ...src }`.
	OpSpread Op = 51 // A=dst B=src   copy src's own properties into R[A]
	// Prototypes. OpSetProto links a fresh instance's [[Prototype]] to its constructor's
	// .prototype (the `new` operator); OpInstanceof walks the prototype chain.
	OpSetProto   Op = 52 // A=obj B=ctor          R[A].[[Prototype]] = R[B].prototype
	OpInstanceof Op = 53 // A=dst B=obj C=ctor     R[A] = R[B] instanceof R[C]
	// 54 is retired (a constructor's result select); not reused.
	// Property deletion (the `delete` operator). Both yield a boolean: with no property
	// descriptors every own property is configurable, so a delete of an existing or absent
	// property succeeds (true); a nullish base is a TypeError. OpDeleteProp's name is a
	// constant (like OpGetProp); OpDeleteIndex's key is a register value (like OpGetIndex).
	OpDeleteProp  Op = 55 // A=dst B=obj C=name     R[A] = delete R[B][Strings[C]]
	OpDeleteIndex Op = 56 // A=dst B=obj C=key      R[A] = delete R[B][R[C]]
	// OpEnumKeys materializes the for-in key set: a fresh array of R[B]'s enumerable string
	// property names (own then inherited, deduped with own/derived shadowing). A non-object
	// yields an empty array. The for-in loop then indexes this array.
	OpEnumKeys Op = 57 // A=dst B=obj            R[A] = [enumerable keys of R[B]]
	// Object-literal accessors. Each installs (or updates) keyed accessor property Strings[B] on
	// the object R[A], setting the getter (OpDefineGetter) or setter (OpDefineSetter) half to the
	// function R[C] and preserving the other half. Object-literal accessors are enumerable +
	// configurable.
	OpDefineGetter Op = 58 // A=obj B=name C=fn   R[A][Strings[B]] get = R[C]
	OpDefineSetter Op = 59 // A=obj B=name C=fn   R[A][Strings[B]] set = R[C]
	// Computed-key variants ({ get [k]() {} }): the key is the register value R[B] (ToString'd to a
	// name), not a constant — DefineGetterIndex's key is a register (like OpGetIndex), DefineGetter's
	// is a string constant (like OpGetProp).
	OpDefineGetterIndex Op = 60 // A=obj B=keyReg C=fn   R[A][R[B]] get = R[C]
	OpDefineSetterIndex Op = 61 // A=obj B=keyReg C=fn   R[A][R[B]] set = R[C]
	// Spread (array-only). A spread-bearing array literal or argument list is built incrementally
	// into a fresh array: OpAppendElem adds one value, OpAppendSpread appends every element of a
	// source ARRAY (a non-array source is a TypeError). OpCallSpread then calls with that array as
	// the argument list.
	OpAppendElem   Op = 62 // A=arr B=src    R[A].push(R[B])
	OpAppendSpread Op = 63 // A=arr B=src    append array R[B]'s elements to R[A] (TypeError if not an array)
	OpCallSpread   Op = 64 // A=dst B=base   R[A] = R[B+1](this=R[B], args = elements of array R[B+2])
	// 65 is retired (an array-only for-of start); not reused.
	// Non-enumerable property finalize (the class-member install). A class method/accessor is put
	// in place with the ordinary define op (OpSetProp / OpDefineGetter / ...), which creates it
	// enumerable like an object-literal member; OpClearEnum then clears the [[Enumerable]] bit of
	// that own property in place, so class members are non-enumerable (writable + configurable)
	// while object-literal members stay enumerable. A no-op if the property is absent. OpClearEnum's
	// name is a string constant (like OpGetProp); OpClearEnumIndex's key is a register value
	// ToString'd to a name (like OpGetIndex) — the computed-key `[expr]` member case.
	OpClearEnum      Op = 66 // A=obj B=name     clear [[Enumerable]] of own R[A][Strings[B]]
	OpClearEnumIndex Op = 67 // A=obj B=keyReg   clear [[Enumerable]] of own R[A][ToString(R[B])]
	// Classes — extends / super (the construct protocol). OpConstruct runs [[Construct]]: it builds
	// (or, for a derived class, lets super() build) an instance of R[B+1] with the args at R[B+2..],
	// new.target = R[B+1]; it supersedes the old new-as-bytecode dance. OpSetProtoObj links a
	// constructor's own [[Prototype]] to another constructor OBJECT (static inheritance, vs OpSetProto
	// which uses the .prototype). OpSetHome stamps a method/constructor's [[HomeObject]] so super.x
	// resolves. OpSuperCall(Spread) is `super(args)` / `super(...arr)` in a derived constructor.
	// OpSuperGet/OpSuperSet are `super.name` read/write (computed super[expr] is not lowered yet).
	OpConstruct       Op = 68 // A=dst B=base C=argc  R[A] = new R[B+1](args R[B+2..])
	OpSetProtoObj     Op = 69 // A=obj B=src          R[A].[[Prototype]] = R[B]   (the object itself)
	OpSetHome         Op = 70 // A=fn  B=home         R[A].[[HomeObject]] = R[B]
	OpSuperCall       Op = 71 // A=dst B=base C=argc  super(args R[B..B+C-1]); R[A] = undefined
	OpSuperCallSpread Op = 72 // A=dst B=argsArr      super(...R[B]); R[A] = undefined
	OpSuperGet        Op = 73 // A=dst B=name C=cmp    R[A] = super[Strings[B] | ToKey(R[B]) if C]  (this = current this)
	OpSuperSet        Op = 74 // A=name B=val C=cmp    super[Strings[A] | ToKey(R[A]) if C] = R[B]   (this = current this)
	// Class private members (`#x`). A private element rides the normal entry chain flagged
	// PropPrivate, keyed by an unforgeable compile-time-mangled name (per declaring class); public
	// operations never see it. OpAddPrivate installs one at construction (the field's initial value);
	// OpGetPrivate / OpSetPrivate read/write it, throwing a TypeError when the object lacks it (the
	// brand check — it was not constructed by the declaring class); OpHasPrivate is `#x in obj`.
	OpAddPrivate Op = 75 // A=obj B=name C=val   install own private R[A].#Strings[B] = R[C]
	OpGetPrivate Op = 76 // A=dst B=obj C=name   R[A] = R[B].#Strings[C]  (TypeError if absent)
	OpSetPrivate Op = 77 // A=obj B=name C=val   R[A].#Strings[B] = R[C]  (TypeError if absent)
	OpHasPrivate Op = 78 // A=dst B=obj C=name   R[A] = #Strings[C] in R[B]
	// 79 is retired (an array-only destructuring rest); not reused.
	// OpYield suspends the running heap frame: it hands R[B] to the driver and, on resume, writes the
	// resume value into R[A] before continuing. C distinguishes the two suspensions that share this op:
	// C=0 is `yield` (resumed by .next(v); v lands in R[A]); C=1 is `await` (the driver resumes from the
	// awaited promise's fulfillment). Only ever reached inside a generator / async / async-generator
	// body (the dispatch parks the heap frame and returns to its driver). See vm/generator.go, promise.go, asyncgen.go.
	OpYield Op = 80 // A=dst B=src C=isAwait   suspend yielding/awaiting R[B]; on resume R[A] = the resume value
	// The iterator protocol (for-of, spread, yield* over any iterable). OpGetIterator turns a source
	// into an iterator — an array becomes a fresh array iterator, an object with a callable .next is
	// its own iterator (a generator, a manual iterator), anything else is a TypeError. OpIterNext
	// calls iter.next(R[C]) and yields the result object { value, done } (R[C] is the value sent into
	// .next — undefined for for-of, the resume value for yield*).
	OpGetIterator Op = 81 // A=dst B=src           R[A] = GetIterator(R[B])
	OpIterNext    Op = 82 // A=dst B=iter C=arg     R[A] = R[B].next(R[C])  (the { value, done } object)
	// Private methods (`#m`). Unlike a private field (an own per-instance slot — OpGetPrivate), a
	// private method lives on the class prototype, so it is resolved by a prototype-chain walk for the
	// private key. OpGetPrivateMethod reads it (TypeError if the receiver carries no such private
	// member); OpHasPrivateMethod is the `#m in obj` brand test.
	OpGetPrivateMethod Op = 83 // A=dst B=obj C=name   R[A] = R[B].#Strings[C] method (TypeError if absent)
	OpHasPrivateMethod Op = 84 // A=dst B=obj C=name   R[A] = #Strings[C] (method) in R[B]
	// Private accessors (`get #x` / `set #x`): a read goes through OpGetPrivateMethod (accessor-aware);
	// a write is OpSetPrivateMethod. 85 is retired (a private-accessor mark); not reused.
	OpSetPrivateMethod Op = 86 // A=obj B=name C=val   R[A].#Strings[B] = R[C] via the private setter
	// OpIn is the `in` operator: R[A] = ToPropertyKey(R[B]) is an own-or-inherited property of R[C].
	// A non-object right-hand side is a TypeError.
	OpIn Op = 87 // A=dst B=key C=obj    R[A] = R[B] in R[C]
	// OpLoadNewTarget reads the current frame's new.target metadata slot (the constructor a `new`
	// invoked, or undefined for a plain call). Only emitted in a function that references new.target,
	// which makes the frame reserve the slot (see frameSlots / FuncProto.UsesNewTarget).
	OpLoadNewTarget Op = 88 // A=dst            R[A] = new.target

	// Destructuring support. OpCheckCoercible is RequireObjectCoercible at the head of an object
	// binding/assignment pattern — `{} = null` / `{...x} = undefined` must throw even with no property
	// accessed (a non-empty pattern would throw incidentally on the first OpGetProp, an empty one would
	// not). The iterator-driven array-pattern ops: OpIterStep performs one
	// IteratorBindingInitialization step (respecting/maintaining a done flag in R[C], so an exhausted
	// iterator yields undefined without another next() call); OpIterToArray drains the rest of the
	// iterator into a fresh array (the `[a, ...r]` tail); OpIterClose performs a (non-abrupt)
	// IteratorClose — calling iter.return() when the iterator was not exhausted.
	OpCheckCoercible Op = 89 // A=val            throw TypeError if R[A] is null/undefined
	OpIterStep       Op = 90 // A=dst B=iter C=doneReg   R[A] = next value (or undefined if done); updates R[C]
	OpIterToArray    Op = 91 // A=dst B=iter C=doneReg   R[A] = [remaining iterator values]; sets R[C]=true
	OpIterClose      Op = 92 // A=iter B=doneReg          if !R[B]: call R[A].return()

	// OpGenStart marks the boundary between a suspendable function's parameter-instantiation entry code
	// (defaults, destructuring, local hoists — run EAGERLY at call time, like the spec's
	// FunctionDeclarationInstantiation) and its body. The generator/async machinery runs the frame to
	// this point when the function is CALLED (so a parameter error throws/rejects at the call, not on
	// the first .next()/await), then parks here; the first resume continues into the body. Emitted only
	// for generator/async/async-generator functions; ordinary functions never see it.
	OpGenStart Op = 93 // (no operands)   park after eager parameter instantiation

	// OpToObject is ToObject(R[B]): an object passes through, a primitive becomes its wrapper object
	// (Number/String/Boolean/Symbol/BigInt), null/undefined throw a TypeError. Used for the `with`
	// statement's binding object (`with (2) {…}` boxes 2 so member resolution works).
	OpToObject Op = 94 // A=dst B=src    R[A] = ToObject(R[B])

	// Closures (flat-closure / upvalue model). A captured local lives in a TagBox so a closure can share
	// it; OpBoxLocal boxes one at entry (R[A] = box wrapping R[A]'s current value), OpGetBox/OpSetBox
	// dereference it in the body. OpMakeClosure is OpMakeFunc that also fills the function's upvalue
	// array from the building frame (per FuncProto.Upvalues). OpGetUpval/OpSetUpval read/write the i-th
	// captured box through the running closure's upvalue array.
	OpBoxLocal    Op = 95  // A=slot            R[A] = box(R[A])
	OpGetBox      Op = 96  // A=dst B=boxReg     R[A] = *R[B]
	OpSetBox      Op = 97  // A=boxReg B=src     *R[A] = R[B]
	OpMakeClosure Op = 98  // A=dst B=fnProto C=1+ctx  R[A] = closure(FuncProto[B]) capturing per its Upvalues, or context R[C-1] (UsesContext)
	OpGetUpval    Op = 99  // A=dst B=upvalIdx   R[A] = *upvalues[B]
	OpSetUpval    Op = 100 // A=upvalIdx B=src   *upvalues[A] = R[B]

	// OpLoadFuncObj reads the running function value from the frame's funcObj metadata slot. A named
	// function expression binds its own name to itself at entry with it (`var x = function f(){…f…}`),
	// so the inner `f` resolves to the function. The slot is reserved (frameSlots) and filled by the
	// caller for any function that needs it (super / upvalues / a self-binding name).
	OpLoadFuncObj Op = 101 // A=dst   R[A] = the running function value

	// OpDefineMethod installs a class data method via [[DefineOwnProperty]] (not [[Set]]) with the
	// method attributes {writable, configurable, non-enumerable}. Define-own (unlike OpSetProp) is
	// what a class member needs: it overrides a non-writable own property — e.g. a `static name(){}`
	// must replace the constructor's auto-created non-writable `.name`. Replaces the
	// OpSetProp+OpClearEnum pair for non-computed class methods (object literals keep OpSetProp,
	// whose members stay enumerable).
	OpDefineMethod Op = 102 // A=obj B=name C=fn   defineOwn R[A][Strings[B]] = R[C] {w,c,!e}

	// OpImport is dynamic `import(specifier)`: R[A] = a Promise for the module namespace object of
	// the module the resolver maps R[B] (ToString'd) to. The load runs through the VM's import
	// resolver hook; a resolver/coercion failure rejects the promise. Bytecode tier only (not
	// lowerable), like calls and eval.
	OpImport Op = 103 // A=dst B=specReg   R[A] = import(ToString(R[B])) promise

	// OpLoadTDZ / OpCheckTDZ implement the let/const temporal dead zone. A lexical binding's slot
	// (or global) starts holding the KindMissing sentinel; reading it before its declaration runs is
	// a ReferenceError. OpLoadTDZ writes the sentinel at scope entry; OpCheckTDZ guards a non-boxed
	// local read (the boxed/upvalue/global read paths throw on the sentinel directly). Bytecode tier.
	OpLoadTDZ  Op = 104 // A=dst   R[A] = uninitialized-lexical sentinel (TDZ)
	OpCheckTDZ Op = 105 // A=src B=nameConst   ReferenceError if R[A] is the TDZ sentinel

	// OpThrowTypeError throws a TypeError with a fixed message — a statically-known runtime error the
	// compiler emits inline (e.g. assignment to a `const` binding, which is always a TypeError). A is
	// the message string constant. Bytecode tier (a throw, like OpThrow).
	OpThrowTypeError Op = 106 // A=msgConst   throw new TypeError(Strings[A])

	// OpFinishNamespace converts the plain object in R[A] — just built by <main>'s namespace trailer
	// (exports set in any order) — into a Module Namespace exotic: own export entries sorted by name
	// and made non-configurable, null prototype, a non-enumerable Symbol.toStringTag "Module", and
	// non-extensible. Thereafter [[Set]]/[[DefineOwnProperty]] fail and the object reports as a module namespace.
	OpFinishNamespace Op = 107 // A=obj   make R[A] a Module Namespace exotic

	// OpRequireModule synchronously resolves+evaluates the module named by the string in R[B] and puts
	// its namespace in R[A] — the static-link primitive `export … from` / `export *` builds on. A module
	// being evaluated (a circular/self re-export) yields its live scope object instead. Throws on a
	// resolve/evaluation failure (becomes a rejection if the importing module was itself dynamically imported).
	//
	// C selects the ModuleRequest's [[Phase]]: 0 = evaluation (the normal import), 1 = source, the
	// `import source x from "mod"` declaration, 2 = defer, the `import defer * as ns from "mod"`
	// declaration, 3 = evaluation-trigger (PhaseEvaluationTrigger — same evaluation as 0, but R[A] is
	// never read: a side-effect-only `import "mod"` or a re-export's dependency, which may skip waiting
	// for an async dependency to settle since nothing here reads the settled value). The source phase
	// LOADS the module (so a host resolution failure still throws that host error) but never links or
	// evaluates it, then throws the SyntaxError a Source Text Module Record's GetModuleSource always
	// produces (16.2.1.7.2). The defer phase loads and links the whole requested graph — a resolution or
	// parse failure anywhere in it still throws here — and puts the module's DEFERRED namespace in R[A]
	// without evaluating anything; the first access to one of that namespace's properties evaluates the
	// module synchronously, at that access point.
	OpRequireModule Op = 108 // A=dst B=specReg C=phase   R[A] = namespace of module R[B]

	// OpReexportStar copies every string export of the source namespace in R[B] — except "default", and
	// except names already own on R[A] — into the namespace-under-construction in R[A] (`export *`).
	OpReexportStar Op = 109 // A=ns B=srcNs   copy R[B]'s exports (minus default) into R[A]
	// OpAsyncCloseCall is the synchronous half of AsyncIteratorClose (for-await close): GetMethod(R[B],
	// "return") then, if present and callable, Call(return, iter). R[A] = the returned value to await;
	// R[C] = true when the return method is nullish (no call — the caller skips the await). A throwing
	// `return` getter / a non-callable return / a throwing return() propagates.
	OpAsyncCloseCall Op = 110 // A=dst B=iter C=skipFlag
	// OpAsyncCloseCheck is the post-Await half of the same close: AsyncIteratorClose step 6, "If
	// innerResult.[[Value]] is not an Object, throw a TypeError exception". R[A] is the value the
	// OpYield(await) after OpAsyncCloseCall resumed with. Split from OpAsyncCloseCall because step 3.d
	// awaits BETWEEN the call and this test, and an await is a suspension the VM cannot perform inside
	// one instruction. Not emitted on the nullish-return path (step 3.b returned before the call), and
	// on a THROW completion the emitted sequence runs it under a handler that discards the error — step
	// 4 ("If completion is a throw completion, return ? completion") precedes step 6.
	OpAsyncCloseCheck Op = 200 // A=awaited   TypeError unless R[A] is an Object
	// OpIterResultCheck is the post-Await re-test of an ASYNC iterator STEP result: ForIn/OfBodyEvaluation
	// 7.b–7.c ("If iteratorKind is async, set nextResult to ? Await(nextResult). If nextResult is not an
	// Object, throw a TypeError exception") and the same pair in each resumption arm of `yield *`
	// (15.5.5 7.a.ii–iii, 7.b.iii.4–6, 7.c.viii–ix). R[A] is the value the OpYield(await) resumed with.
	//
	// A separate instruction for the same reason OpAsyncCloseCheck is one: the Await sits BETWEEN the
	// call and the test, and an await is a suspension no single instruction can perform. It is NOT the
	// same test as the pre-await one every step already runs (vm.iterStep / OpYieldStarResume): those
	// see what next() RETURNED, and an async next() returns a promise — an Object — so a settled
	// primitive reaches `.done`/`.value` unvalidated, reads undefined off it, and the loop spins.
	// A sync for-of's step is followed by one too: OpIterNext is the call of next() alone, which this
	// test completes.
	OpIterResultCheck Op = 201 // A=awaited   TypeError unless R[A] is an Object

	// UnassignedOp is the top of the opcode space, kept permanently free: no `ops` entry, no VM
	// dispatch case, no lowering. Tests that need "an opcode that does not exist" (Op.String's fallback,
	// UnassignedOp is the top of the opcode space, kept permanently free: no `ops` entry, no VM
	// dispatch case, no lowering. Tests that need "an opcode that does not exist" (Op.String's fallback,
	// the VM's ErrUnknownOpcode path) must use THIS and not a bare literal. Ids are handed out from
	// the low end, so this one stays reachable-but-unassigned however many are added. Do not
	// allocate it.
	UnassignedOp Op = OpMask
	// OpGetGlobal/OpSetGlobal but on a SEPARATE backing object (vm.globalLexicalObj) that is NOT visible
	// as a property of globalThis — so `this.hasOwnProperty('myLet')` is false and `let Array` shadows
	// the bare name without touching the builtin Array on the global object. The compiler emits these for
	// names it knows are script-level lexicals; everything else stays on OpGet/SetGlobal.
	OpGetGlobalLex Op = 111 // A=dst B=name            R[A] = lex[Strings[B]]  (TDZ/unbound throw)
	OpSetGlobalLex Op = 112 // A=name B=val C=mode      lex[Strings[A]] = R[B]  (C=0 define, C=1 assign)

	// Explicit resource management (`using` / `await using`). OpDisposeMethod captures a resource's
	// dispose method at declaration time (spec GetDisposeMethod against the *intrinsic* @@dispose /
	// @@asyncDispose, so a shadowed Symbol.dispose is not observed): R[B] null/undefined → R[A]=undefined
	// (skipped at disposal); an object whose method is missing or not callable → TypeError; otherwise
	// R[A] = the captured method. C=0 sync (@@dispose), C=1 async (@@asyncDispose, falling back to
	// @@dispose). OpDisposeMerge folds a dispose error R[B] into the scope's pending completion held in
	// R[A] (kind: 0 normal / 1 throw / 2 return) and R[A+1] (value): if already throwing, R[A+1] becomes
	// `new SuppressedError(R[B], R[A+1])`; otherwise the completion becomes a throw of R[B]. Both are
	// emitted only by the compiler's using-scope lowering; see compiler/using.go.
	OpDisposeMethod Op = 113 // A=dst B=src C=async    R[A] = GetDisposeMethod(R[B], C)
	OpDisposeMerge  Op = 114 // A=kindReg B=errReg     fold dispose error R[B] into completion R[A]/R[A+1]

	// OpLoadHole loads the array-hole sentinel (a true empty slot) into R[A]. Emitted by the array-
	// literal lowering for an elision; stored into a dense slot it makes that index a hole (read as
	// undefined, skipped by HasProperty/enumeration).
	OpLoadHole Op = 115 // A=dst          R[A] = <hole>

	// OpNewRegExp builds a fresh RegExp object from two string constants (a regex literal evaluates to a
	// new object each time — lastIndex is mutable per-object). B/C are constant-pool indices of the
	// pattern and flags strings; the VM compiles/looks-up the matcher and links a TagRegExp cell.
	OpNewRegExp Op = 116 // A=dst B=patternConst C=flagsConst   R[A] = RegExpCreate(K[B], K[C])

	// OpToString is ToString(R[B]) with the spec's string hint: an object is coerced via
	// ToPrimitive(string) (toString before valueOf). Emitted for each `${expr}` substitution of an
	// untagged template literal, where the substitution must stringify (not go through `+`'s default
	// hint, which would call valueOf and wrongly throw for e.g. a Temporal value).
	OpToString Op = 117 // A=dst B=src    R[A] = ToString(R[B])

	// `yield* src` delegation. OpYieldStar is a DELEGATING yield: it parks like OpYield but on resume —
	// for ANY resume mode (.next / .throw / .return) — it writes the resume value to R[A] and the resume
	// mode (0=next, 1=throw, 2=return) to R[A+1], then continues at the yield's continuation (it never
	// auto-injects a throw / runs a finally). The yield* loop branches on R[A+1] to forward the
	// completion to the inner iterator. OpYieldStarResume performs the inner next/throw/return dispatch
	// for one step: B is the inner iterator, R[C] is the value to forward and R[C+1] the mode; it writes
	// the inner result (a promise in an async generator) to R[A] and a status to R[A+1] (0 = normal
	// result, 1 = "return with no inner return method" → R[A] is the pass-through value to return).
	OpYieldStar       Op = 118 // A=dst B=src           delegating yield of R[B]; on resume R[A]=value, R[A+1]=mode
	OpYieldStarResume Op = 119 // A=dst B=iter C=argBase R[A]=innerResult, R[A+1]=status (forward R[C] in mode R[C+1])

	// ToNumeric / increment for ++ and -- — unlike OpToNum (unary +) these preserve BigInt.
	OpToNumeric Op = 120 // A=dst B=src        R[A] = ToNumeric(R[B])           (BigInt passes through)
	OpInc       Op = 121 // A=dst B=src C=dir  R[A] = ToNumeric(R[B]) ± 1 typed (C=0 ++, C=1 --)

	// OpWithHas resolves a `with`-environment HasBinding: R[A] = (R[B] in R[C]) and the name is not
	// blocked by R[C][@@unscopables] (an object whose R[B] property is truthy). Like OpIn but honors
	// Symbol.unscopables, so a bare identifier in a `with` body skips an unscopable property.
	OpWithHas Op = 122 // A=dst B=name C=obj

	// OpToPropertyKey coerces R[B] to a property key ONCE: R[A] = ToPropertyKey(R[B]) (a symbol or a
	// primitive — for an object key this runs @@toPrimitive/toString/valueOf exactly once). Used so a
	// computed compound/update target `o[k] op= v` does not coerce the key twice (get + set).
	OpToPropertyKey Op = 123 // A=dst B=key

	// OpThrowReferenceError throws a ReferenceError with a fixed message — a statically-known runtime
	// error (e.g. `delete super.x`, which is always a ReferenceError). Mirrors OpThrowTypeError.
	OpThrowReferenceError Op = 124 // A=msgConst   throw new ReferenceError(Strings[A])

	// OpEnvPublish (direct-eval subsystem) publishes an env-mode function's function-scope bindings into
	// its activation Environment Record: for each slot in the running function's EnvShape, the env slot
	// takes the box ref of the binding's register (already a KindBox — env-mode forces box-all). Emitted
	// once at the end of an env-mode function's prologue. No operands; reads the running function's shape
	// and the frame's lexEnv. So a direct eval / an env-resolved descendant can resolve those bindings by
	// name through the env chain. A no-op-shaped read for a shape with no slots.
	OpEnvPublish Op = 125 // (no operands)   env.slots[i] = box(R[shape.Regs[i]]) for each shape slot

	// OpGetEnvName resolves a free name through the Environment Record chain (direct-eval subsystem):
	// emitted in an EnvResolved function in place of OpGetGlobal, so a name an enclosing eval introduced
	// (into an ancestor env's static slots or dict) is found by walking the lexEnv chain; an unresolved
	// name falls back to the ordinary global resolution at the chain top (so behaviour is unchanged when
	// no eval ran). C=1 is the typeof-mode read (an unresolvable name is undefined, not a ReferenceError).
	OpGetEnvName Op = 126 // A=dst B=nameConst C=typeofFlag   R[A] = ResolveBinding(Strings[B]) over the env chain

	// OpSetEnvName is the store counterpart of OpGetEnvName (direct-eval subsystem): it writes R[B] to
	// the binding `Strings[A]` resolves to over the env chain — a matching static slot box (const → a
	// TypeError) or an eval-introduced dict binding — falling back to an ordinary global assignment at
	// the chain top. Emitted in an EnvResolved function (incl. an eval'd unit's <main>) where the
	// ordinary store would go to the global, so an eval-introduced name is written in the right scope.
	// C=SetEnvVarEnv skips the LEXICAL chain and writes the frame's VariableEnvironment record directly
	// (see that constant); C=0 is the ordinary chain walk.
	OpSetEnvName Op = 127 // A=nameConst B=src C=mode   PutValue(ResolveBinding(Strings[A]), R[B]) over the env chain

	// OpDirectEval performs a direct `eval(...)` call (direct-eval subsystem). Same register layout as
	// OpCall (R[A]=this, R[A+1]=callee, R[A+2..]=args; C=arg count): if the callee is the %eval%
	// intrinsic, the source argument is compiled in the caller's environment and run against the
	// caller's lexical/variable environments (so it sees and extends the caller's bindings); any other
	// callee is an ordinary call. Emitted for a bare `eval(...)` in an EnvResolved function.
	OpDirectEval Op = 128 // A=base B=base C=argCount   R[A] = DirectEval(R[A+1], R[A+2..]) or an ordinary call

	// OpExitParamScope ends a split-parameter-environment function's parameter scope: it sets the
	// frame's lexEnv to its varEnv (the body env), so the body — and any direct eval in it — no longer
	// sees the parameter environment. Emitted once after the parameter-entry code, before the body, in
	// the functions whose prologue pushed a parameter env (an OpEnterLexEnv over the param bindings —
	// see compiler.enterParamEnv). No operands.
	OpExitParamScope Op = 129 // (no operands)   lexEnv = varEnv

	// OpPushBlockEnv pushes a block (or catch) Declarative Environment Record onto the running frame's
	// lexEnv chain (direct-eval subsystem): it allocates an env sized by EnvShapes[A], parent = the current
	// lexEnv, aliases each of the block's lexical bindings' boxes (shape.Regs[i]) into the env slots, and
	// sets lexEnv to it. So a direct eval inside the block resolves the block's let/const/class by name and
	// the EvalDeclarationInstantiation conflict walk sees them. Emitted only in env-mode functions, paired
	// with OpPopBlockEnv. A=shapeIdx.
	OpPushBlockEnv Op = 130 // A=shapeIdx   push a block declarative env aliasing the block lexicals

	// OpPopBlockEnv pops the innermost block env pushed by OpPushBlockEnv: lexEnv = its [[OuterEnv]].
	OpPopBlockEnv Op = 131 // (no operands)   lexEnv = lexEnv.parent

	// OpPushWithEnv pushes an Object Environment Record for a `with (obj)` onto the lexEnv chain (direct-
	// eval subsystem): the env's backing object is R[A] (already ToObject'd), parent = the current lexEnv.
	// So a direct eval in the with body resolves a bare name against the with object's properties. Emitted
	// only in env-mode functions whose with body contains an eval; paired with OpPopBlockEnv. A=objReg.
	OpPushWithEnv Op = 132 // A=objReg   push a `with` object env

	// OpEnterBodyEnv enters a split-parameter function's body variable environment (direct-eval subsystem,
	// the FunctionDeclarationInstantiation bodyVarEnv): it allocates a Function Environment Record sized by
	// EnvShapes[A] (the body's var/function names), parent = the current lexEnv (the param env after the
	// param scope), aliases each body-var binding's box into the env, and sets lexEnv AND varEnv to it. So
	// a body `var x` is a SEPARATE binding from a same-named one a param-default eval (or a nested arrow)
	// bound in the function env — `(p=eval("var arguments='param'"), q=()=>arguments)=>{var arguments=...}`
	// keeps q's `arguments` distinct from the body's. Replaces OpExitParamScope for a split function whose
	// body has its own var declarations. A=bodyVarShapeIdx.
	OpEnterBodyEnv Op = 133 // A=bodyVarShapeIdx   lexEnv = varEnv = a new body var env aliasing the body vars

	// OpDeleteName implements `delete <identifier>` in an EnvResolved function (direct-eval subsystem):
	// it deletes the binding the name resolves to through the Environment Record chain. An eval-introduced
	// dict binding is deletable (→ true); a declared static-slot binding (let/const/var/param) is not
	// (→ false); a `with` object property deletes per [[Delete]]; falling off the chain deletes a global
	// (a global lexical → false, a configurable global property → true, a non-configurable one → false, an
	// absent name → true). A=dst B=nameConst.
	OpDeleteName Op = 134 // A=dst B=nameConst   R[A] = delete <Strings[B]> through the env chain

	// OpDeleteGlobal implements `delete <identifier>` for a free / global name in a non-env function: it
	// performs [[Delete]] at the global environment — a global lexical (let/const) → false, a configurable
	// global-object property → true, a non-configurable one (a declared var/function, undefined/NaN/Infinity)
	// → false, an absent name → true. The compiler emits this only for a name that is NOT a declared local
	// binding (those are not deletable and compile to a constant false). A=dst B=nameConst.
	OpDeleteGlobal Op = 135 // A=dst B=nameConst   R[A] = delete <Strings[B]> at the global environment

	// OpFreshPrivateKey mints a fresh, NON-interned heap string whose content copies Strings[B] (the
	// readable mangled #name, for debugging/enumeration-skip) — its IDENTITY (ref) is what matters: each
	// class evaluation gets a distinct private-name key, so two evaluations of one class expression have
	// distinct private elements (per-evaluation private identity). Held in a boxed local the class's
	// functions capture, then used as the register key of the private-element ops. A=dst B=nameConst.
	OpFreshPrivateKey Op = 136 // A=dst B=nameConst   R[A] = a fresh (uninterned) string == Strings[B]

	// OpDefinePrivateGetter / OpDefinePrivateSetter install a private accessor half on R[A] keyed by the
	// string in register R[B] — using that value's REF directly (NOT ToPropertyKey, which would intern by
	// content and collapse per-evaluation keys), then marking the entry PropPrivate. R[C] is the
	// getter/setter function. A=target B=keyReg C=fn.
	OpDefinePrivateGetter Op = 137 // A=target B=keyReg C=fn   define private getter R[A][R[B]] = R[C]
	OpDefinePrivateSetter Op = 138 // A=target B=keyReg C=fn   define private setter R[A][R[B]] = R[C]

	// OpEnvDefine defines name Strings[A] = R[B] as a binding in the CURRENT lexical Environment Record's
	// dict (creating the dict if absent). Used to publish a class's per-evaluation private keys into the
	// env-mode enclosing scope so a direct eval (in a member) resolves `this.#x` to the same key via
	// OpGetEnvName — the key is otherwise only reachable as a captured upvalue, invisible to the eval.
	OpEnvDefine Op = 139 // A=nameConst B=valReg   define Strings[A] = R[B] in the current env

	// OpInheritHome stamps R[A]'s (a just-created arrow's) [[HomeObject]] = the running function's
	// [[HomeObject]], so super.x/super[e] inside the arrow resolves against the enclosing method's home
	// (super is lexical). Emitted right after the arrow's closure is built; chains through nested arrows.
	OpInheritHome Op = 140 // A=arrowFn   R[A].[[HomeObject]] = homeObject(running funcObj)

	// OpSuperCallT runs super(args) from inside an ARROW in a derived constructor (super() is lexical):
	// the enclosing constructor's bits travel as captured values rather than the arrow's own frame slots.
	// R[B] = the enclosing constructor funcObj (super-constructor = its [[Prototype]]; its field-init runs
	// after binding); R[B+1] = the shared `this` box (BindThisValue writes it, a ReferenceError if already
	// bound); R[B+2] = new.target; R[B+3] = the arguments array. R[A] = undefined.
	OpSuperCallT Op = 141 // A=dst B=base   super(R[B+3]...) via captured ctorFunc R[B] / this-box R[B+1] / new.target R[B+2]

	// OpLoadUpvalBox loads the raw box of upvalue B into R[A] (a KindBox value), as opposed to OpGetUpval
	// which reads through it. Used to hand an arrow's captured `this` box to OpSuperCallT so super() binds
	// the enclosing constructor's shared `this` rather than a copy.
	OpLoadUpvalBox Op = 142 // A=dst B=upvalIdx   R[A] = box(upvalue B)

	// OpCheckSuperCtor validates a class's heritage value R[A] (`class C extends R[A]`): it must be null
	// or a constructor (IsConstructor), else a TypeError. Per ClassDefinitionEvaluation this happens
	// BEFORE reading superclass.prototype, so extending a non-constructor never observes a .prototype get.
	OpCheckSuperCtor Op = 143 // A=superclass   TypeError unless R[A] is null or a constructor

	// OpSetFnName performs Named Evaluation for a COMPUTED property key: it sets R[A]'s (an anonymous
	// function/class) .name to the name derived from the property key R[B] (already ToPropertyKey'd) —
	// a string key as-is, a symbol key as "[description]" (or "" if it has none) — with an accessor
	// prefix per C (0 none, 1 "get ", 2 "set "). The .name stays {writable:false, enum:false, config:true}.
	OpSetFnName Op = 144 // A=fn B=propKey C=prefix(0/1/2)

	// OpDefineIndex is CreateDataPropertyOrThrow(R[A], R[B], R[C]) — a [[DefineOwnProperty]] with a
	// fresh {value, writable, enumerable, configurable} descriptor, NOT [[Set]]. Object literals use it
	// for a computed key (and for a static "__proto__" that is NOT the prototype-setter colon form) so an
	// inherited setter — notably %Object.prototype%'s __proto__ — is not triggered and the result is an
	// own data property.
	OpDefineIndex Op = 145 // A=obj B=key C=val   defineOwn R[A][R[B]] = R[C] {w,e,c}

	// OpTemplateObject builds a tagged template's frozen `strings` array (with a frozen `.raw`) for
	// site Templates[B], returning the SAME object on every evaluation of that site (the realm caches
	// it — GetTemplateObject). R[A] = the template object.
	OpTemplateObject Op = 146 // A=dst B=siteIdx

	// OpDefineProp is CreateDataPropertyOrThrow(R[A], Strings[B], R[C]) — a [[DefineOwnProperty]] with a
	// fresh {value, writable, enumerable, configurable} descriptor, NOT [[Set]]. Object-literal data
	// properties with a static identifier key use it (PropertyDefinitionEvaluation), so an inherited
	// read-only or accessor "k" on the prototype neither blocks the definition nor fires a setter. Same
	// operand shape as OpSetProp; on a fresh object literal the native lowering is identical to OpSetProp's
	// direct append (which already writes default data attrs, i.e. CreateDataProperty semantics).
	OpDefineProp Op = 147 // A=obj B=name C=val   defineOwn R[A][Strings[B]] = R[C] {w,e,c}

	// OpImportMeta is the `import.meta` meta-property (module code only): R[A] = the running module's
	// import-meta object — an ordinary, extensible object with a null [[Prototype]], created lazily and
	// the SAME object on every evaluation within one module (HostGetImportMetaProperties).
	OpImportMeta Op = 148 // A=dst

	// OpConstructSpread is `new R[B+1](...R[B+2])`: [[Construct]] with new.target = the constructor and
	// the argument list taken from the spread array R[B+2] (same register layout as OpCallSpread). Used
	// whenever a NewExpression has a spread argument, where the static argc of OpConstruct can't apply.
	OpConstructSpread Op = 149 // A=dst B=base   R[A] = new R[B+1](args = elements of array R[B+2])
	// OpAliasImport makes a module import binding LIVE: R[A] (the local's boxed register) is rebound to
	// the box backing export Strings[C] of the namespace in R[B], so a later write to that export in the
	// exporting module is observed through the imported name. The local's Module Environment Record slot
	// is rebound too. A no-op if the namespace has no such box (the caller's snapshot store stands).
	OpAliasImport Op = 150 // A=localBoxReg B=nsReg gC=importName   R[A] ← R[B]'s box for Strings[C]

	// OpInstallPrivAccessor installs a per-instance private ACCESSOR element on R[A] keyed by R[B]'s
	// value-ref (a per-evaluation private key, like OpDefinePrivateGetter). The getter is R[C] and the
	// setter R[C+1] (either may be undefined). Used by the field-init closure to add a class's instance
	// private accessors during InitializeInstanceElements; a key already present is the double-install
	// TypeError (PrivateMethodOrAccessorAdd's assert). The getter+setter merge into one shared cell.
	OpInstallPrivAccessor Op = 151 // A=obj B=keyReg C=getterReg (setter = R[C+1])

	// OpGetEnvNameForCall resolves a free name as a CALL callee through the Environment Record chain,
	// writing the function to R[A+1] and the call's `this` to R[A]: `this` is the with object when the
	// name resolves through a `with` env (GetThisValue), else undefined. Used for `name(args)` in an
	// EnvResolved unit so `with(o){ m() }` binds this = o.
	OpGetEnvNameForCall Op = 152 // A=base (this), A+1=fn, gB=nameConst

	// OpEnterLexEnv pushes the function body's LEXICAL Environment Record (a Declarative env, shape A)
	// onto the lexEnv chain ONLY (not varEnv), aliasing each let/const binding's box. So a direct eval's
	// EvalDeclarationInstantiation conflict walk (lexEnv → varEnv exclusive) sees the body let/const,
	// `eval("var x")` collides with a body `let x` (SyntaxError), and a nested fn in the eval resolves
	// them + observes TDZ. A sloppy eval `var` still hoists past it (nearestFunctionEnv skips declarative).
	OpEnterLexEnv Op = 153 // A=lexShapeIdx

	// OpDirectEvalSpread is OpCallSpread for a `eval(...spread)` callee that is the %eval% intrinsic: a
	// DIRECT eval whose argument list comes from the spread array R[base+2] (so the first element is the
	// source). Same register layout as OpCallSpread; runs in the caller's environment like OpDirectEval,
	// falling back to an ordinary spread call when eval is shadowed.
	OpDirectEvalSpread Op = 154 // A=base   R[A] = eval(elements of array R[base+2]) in the caller's env

	// OpForInAlive guards a for-in loop body against a key deleted mid-enumeration: R[A] = whether key
	// R[B] still names an (own-or-inherited) property of the source object R[C]. The for-in key set is a
	// snapshot (OpEnumKeys); the spec's EnumerateObjectProperties does not visit a property deleted before
	// it is reached, so the loop skips a key this reports false for. A Proxy source is exempted (returns
	// true) to avoid extra [[HasProperty]] trap calls the snapshot didn't make; a primitive source never
	// yields keys, so R[C] here is always an ordinary object or a proxy.
	OpForInAlive Op = 155 // A=dst B=key C=obj   R[A] = R[B] still a property of R[C] (proxy → true)

	// OpJumpIfNotLt..OpJumpIfNotGte fuse a relational test with the conditional branch that
	// consumes it — the `if (a < b)` / loop-condition shape, which OpLt+OpJumpIfFalse spent two
	// dispatches and a bool temp on every iteration. Semantics are exactly the two-op sequence:
	// evaluate the abstract relational comparison (strings lexicographic, else ToNumber both —
	// which can run user ToPrimitive and throw), then jump to the target when it is FALSE (NaN
	// compares false, so a NaN operand always jumps). Only the false-polarity family exists: it is
	// the loop-exit/if-skip direction; a jump-on-true (do-while back-edge) is NOT the inverse
	// operator (NaN breaks that) and stays unfused.
	OpJumpIfNotLt  Op = 156 // A=target B=lhs C=rhs   if !(R[B] <  R[C]): pc = target
	OpJumpIfNotLte Op = 157 // A=target B=lhs C=rhs   if !(R[B] <= R[C]): pc = target
	OpJumpIfNotGt  Op = 158 // A=target B=lhs C=rhs   if !(R[B] >  R[C]): pc = target
	OpJumpIfNotGte Op = 159 // A=target B=lhs C=rhs   if !(R[B] >= R[C]): pc = target

	// OpLoadSmallInt loads a small integer directly from the instruction word — no constant-pool
	// slot, no pool read per execution. The compiler emits it for any integral number literal (or
	// folded constant) in [-32768, 32767]; everything else stays OpLoadConst.
	OpLoadSmallInt Op = 160 // A=dst B=imm   R[A] = Number(int16(B))

	// OpConcatTemplate builds an untagged template literal `seg0${R[C]}seg1${R[C+1]}…segN` in one shot.
	// The N substitution values (already ToString'd — the compiler emits OpToString per `${…}` in
	// source order, so a side-effecting toString runs interleaved with evaluation, per spec) sit in
	// consecutive registers R[C..C+N). The N+1 literal segments are constant-pool StringConst indices
	// in Concats[B].SegConsts (so N == len(SegConsts)-1). R[A] = the concatenated string.
	OpConcatTemplate Op = 161 // A=dst B=siteIdx C=subsBase

	// OpToStringLength computes ToString(R[B]).length (the UTF-16 code-unit count of R[B]'s string
	// coercion) as a JS Number, WITHOUT materializing the concatenated string. Emitted for the fold
	// `(`…${x}…`).length` where a template literal is the direct, non-computed operand of `.length`:
	// the anonymous template temporary can never escape, so only its length is observed. Runs
	// ToString(R[B])'s observable side effects (an object's user toString/valueOf can run / throw) —
	// identical side-effect profile to OpToString. For Number/String/Boolean/Null/Undefined it is
	// side-effect-free.
	OpToStringLength Op = 162 // A=dst B=src   R[A] = Number(len_utf16(ToString(R[B])))

	// OpAddStrLength computes length-of(R[B] + R[C]) — the `.length` of a `+`-expression that is the
	// direct, non-computed operand of `.length` (`(a + b).length`). It runs `+`'s FULL JS semantics
	// (ToPrimitive/ToString of objects, in source order, observably): compute v = R[B] + R[C], then if
	// v is a String → Number(len_utf16(v)) (the concat is never kept), else (v is a Number/BigInt) →
	// undefined (`.length` of a Number is undefined — NOT a sum). Emitted for the anonymous, single-use
	// `(a+b)` temporary that can never escape; only the outer `+` folds (a nested `a+b+c`'s inner `+`
	// compiles normally). Same observable side-effect profile as OpAdd followed by `.length`.
	OpAddStrLength Op = 163 // A=dst B=lhs C=rhs   R[A] = length-of(R[B] + R[C])  (undefined if numeric)

	// OpStrCallLen computes `String(R[B]).length` — the length of `String(x)` WITHOUT building the
	// string — but ONLY when the global binding named Strings[C] is still the intrinsic %String% AND
	// R[B] is not a Symbol. `String(x).length == ToString(x).length` (= OpToStringLength) exactly
	// under those two conditions: the intrinsic String coerces via ToString, and ToString(x).length is
	// the code-unit count with no observable difference. It resolves the CURRENT value of the global
	// named Strings[C]; if that === %String% and R[B] is not a Symbol → Number(len_utf16(ToString(R[B])))
	// (no call, no alloc); ELSE it runs the REAL `String_binding(R[B])` call (a user-reassigned String
	// returns anything) and reads its `.length` as an ordinary property get — String(Symbol) legally
	// returns the description (whereas ToString(Symbol) THROWS), and a user String may return a
	// non-string whose `.length` is any value. Emitted for `String(x)` as the direct, non-computed
	// operand of `.length` when `String` resolves to a free global (not lexically shadowed). C is a
	// NAME constant (a global-resolution index into Strings), not a register.
	OpStrCallLen Op = 164 // A=dst B=x C=nameConst("String")   R[A] = String_binding(R[B]).length

	// OpTypeofIs folds `typeof R[B] === Strings[C]` (and the mirror, plus loose ==) to a single integer
	// KIND comparison: `typeof x` is a TOTAL function of the value's kind word and each type-name maps
	// to a fixed kind SET known at compile time, so `typeof x === "string"` ⟺ kind(x) == KindString —
	// no type-name string is ever materialized and no string compare runs. Result is the Boolean
	// `TypeofNameForKind(kind(R[B])) == Strings[C]` (Strings[C] the target type-name literal). A literal
	// that is not one of the 8 typeof names can never equal `typeof x`, so the result is constant false.
	// Cannot throw (typeof is pure/total; no user code). The compiler emits the negation via OpNot for
	// `!==` / `!=` — both operands of the `===`/`==` are strings, so loose and strict compare alike.
	OpTypeofIs Op = 165 // A=dst B=x C=nameConst(type-name literal)   R[A] = Bool(typeof R[B] === Strings[C])

	// OpNullishTest folds `R[B] === null`, `R[B] === undefined`, and the loose `R[B] == null` /
	// `R[B] == undefined` (and their negations) to a single KIND test: the value's kind word is looked
	// up in the immediate kind-bitmask in C — bit k set ⟺ value KIND k satisfies the comparison. `=== null`
	// → mask {KindNull}; `=== undefined` → mask {KindUndefined}; loose `== null`/`== undefined` → mask
	// {KindNull, KindUndefined, value.KindBitUndetectable} (null == undefined, and both are == only to
	// each other and an undetectable object, which tests as that bit: docs/81). No
	// null/undefined operand is materialized and no equality service runs. Cannot throw (a kind read is
	// pure/total). The compiler emits the negation via OpNot for `!==` / `!=`.
	OpNullishTest Op = 166 // A=dst B=x C=kindMask   R[A] = Bool((1<<kind(R[B])) & C != 0)

	// OpStrCall computes `String(R[B])` used AS A VALUE (a call whose result is consumed directly, not
	// as the operand of `.length`) — but folds it to `ToString(R[B])` (skipping the constructor CALL
	// frame) ONLY when the global binding named Strings[C] is still the intrinsic %String% AND R[B] is
	// not a Symbol. `String(x) === ToString(x)` exactly under those two conditions: the intrinsic String
	// coerces a non-Symbol primitive/object via ToString. It resolves the CURRENT value of the global
	// named Strings[C]; if that === %String% and R[B] is not a Symbol → ToString(R[B]) (a string value,
	// no call frame — the string is still MATERIALIZED, so this is NOT alloc-free, unlike OpStrCallLen);
	// ELSE it runs the REAL `String_binding(R[B])` call (a user-reassigned String returns anything;
	// String(Symbol) legally returns the description while ToString(Symbol) THROWS). Same op shape as
	// OpStrCallLen but returns String(x) itself, not its length. C is a NAME constant (a global-
	// resolution index into Strings), not a register.
	OpStrCall Op = 167 // A=dst B=x C=nameConst("String")   R[A] = String_binding(R[B])

	// OpMath<M> folds a single-argument `Math.<m>(x)` call (m ∈ {floor,ceil,trunc,abs,sqrt} — the five
	// unary methods that map EXACTLY to one IEEE-754 SSE instruction) to an inline SSE op, behind a
	// runtime guard that the resolved method is still the intrinsic. The compiler emits these ONLY when
	// `Math` is a plain FREE GLOBAL (unshadowed) and the call is non-computed, non-optional, with exactly
	// one non-spread argument. It compiles a method-call FRAME [this=R[base], fn=R[base+1], x=R[base+2]]
	// (this = the Math object, fn = R[base].<m> read the normal inline-IC way, x = the arg) exactly like
	// an ordinary member call, then runs the fold: if fn is still the intrinsic %Math.<m>% (ref-equal) AND
	// x is a Number → R[base] = <sse>(x) (roundsd/andpd/sqrtsd; no call); ELSE the REAL call fn(x) with
	// this=Math (a user-patched `Math.floor` gets the right receiver; a non-Number x is coerced by the
	// real method). A=dst=base, B=base (the frame base). max/min fold through OpMathMax/OpMathMin and
	// round through OpMathRound (a sequence, not one SSE op — see there). The op IDENTITY is the method.
	OpMathFloor Op = 168 // A=dst=base B=base   R[base] = Math.floor(R[base+2])  intrinsic-guarded, frame [Math, Math.floor, x]
	OpMathCeil  Op = 169 // A=dst=base B=base   R[base] = Math.ceil(R[base+2])
	OpMathTrunc Op = 170 // A=dst=base B=base   R[base] = Math.trunc(R[base+2])
	OpMathAbs   Op = 171 // A=dst=base B=base   R[base] = Math.abs(R[base+2])
	OpMathSqrt  Op = 172 // A=dst=base B=base   R[base] = Math.sqrt(R[base+2])

	// OpIsArray / OpIsInteger fold a single-argument predicate call — `Array.isArray(x)` and
	// `Number.isInteger(x)` — to inline native, behind a runtime guard that the resolved method is
	// still the intrinsic. Exactly the OpMath<M> shape: the compiler emits these ONLY when the namespace
	// (`Array` / `Number`) is a plain FREE GLOBAL (unshadowed) and the call is non-computed, non-optional,
	// with exactly one non-spread argument. It compiles a method-call FRAME [this=R[base], fn=R[base+1],
	// x=R[base+2]] (this = the namespace object, fn = R[base].<method> read the normal inline-IC way,
	// x = the arg), then folds: if fn is still the intrinsic (ref-equal) AND the fast-path predicate can
	// be decided inline → R[base] = a canonical Boolean {KindBool, int 0/1}; ELSE the REAL call fn(x) with
	// this=namespace (a user-patched method / an exotic x that needs the real predicate). A=dst=base,
	// B=base (the frame base). The op reads base..base+2 before writing base; the result is a Boolean.
	OpIsArray   Op = 173 // A=dst=base B=base   R[base] = Array.isArray(R[base+2])    intrinsic-guarded, frame [Array, Array.isArray, x]
	OpIsInteger Op = 174 // A=dst=base B=base   R[base] = Number.isInteger(R[base+2]) intrinsic-guarded, frame [Number, Number.isInteger, x]
	OpIsFinite  Op = 175 // A=dst=base B=base   R[base] = Number.isFinite(R[base+2])  intrinsic-guarded, frame [Number, Number.isFinite, x]
	OpIsNaN     Op = 176 // A=dst=base B=base   R[base] = Number.isNaN(R[base+2])     intrinsic-guarded, frame [Number, Number.isNaN, x]

	// OpNumCall folds `Number(x)` used AS A VALUE to inline ToNumber(x) — skipping the constructor call
	// frame — behind a runtime guard that the resolved global `Number` is still %Number% AND x is not a
	// BigInt. `Number(x) == ToNumber(x)` under those two conditions (Number(symbol) throws exactly as
	// ToNumber(symbol) does; only BigInt differs — Number(bigint) coerces without throwing). Otherwise
	// (Number reassigned/shadowed, or x a BigInt) it runs the REAL Number(x) call. The compiler emits it
	// ONLY when `Number` is a plain FREE GLOBAL (unshadowed) and the call is non-optional with EXACTLY one
	// non-spread argument (0-arg `Number()` is +0, NOT ToNumber(undefined)=NaN, so it never folds). The op
	// reads x (reg B) before writing dst, so A==B (fold onto x's temp) is safe; C is the "Number" name
	// const (a global-resolution index). Mirrors OpStrCall.
	OpNumCall Op = 177 // A=dst B=x C=nameConst("Number")   R[A] = Number_binding(R[B])

	// OpMathMax / OpMathMin fold the 2-arg `Math.max(a,b)` / `Math.min(a,b)` over the method-call frame
	// [this=R[base], fn=R[base+1], a=R[base+2], b=R[base+3]] (A=dst=base, B=base). When fn is STILL the
	// intrinsic %Math.max%/%Math.min% AND both a,b are Numbers, the result equals the spec-exact float
	// max/min (NaN if either is NaN; +0 wins for max/-0 wins for min on the ±0 pair) — no call. Else it
	// runs the REAL fn(a,b) with this=Math. The op reads base..base+3 before writing base; result → base.
	OpMathMax Op = 178 // A=dst=base B=base   R[base] = Math.max(R[base+2], R[base+3])  intrinsic-guarded
	OpMathMin Op = 179 // A=dst=base B=base   R[base] = Math.min(R[base+2], R[base+3])  intrinsic-guarded

	// OpArrayPush folds the 1-arg `arr.push(x)` over the ordinary method-call frame [this=R[base],
	// fn=R[base+1], x=R[base+2]] (A=dst=base, B=base). When fn is STILL %Array.prototype.push%, `this` is a
	// dense (TagElements) array with a growth-free slot (len<cap), an unmutated/clean prototype chain, and
	// the append needs no GC write barrier, the op appends x into slot[len], bumps length, and yields the
	// new length (a Number) — no call, no proto scan. Any guard miss runs the REAL fn(x) with this=arr (the
	// full hostArrayPush semantics). The op reads base..base+2 before writing base; the result folds → base.
	OpArrayPush Op = 180 // A=dst=base B=base   R[base] = arr.push(R[base+2])  intrinsic-guarded, frame [arr, arr.push, x]

	// OpStrCharCodeAt folds the 1-arg `s.charCodeAt(i)` over the ordinary method-call frame [this=R[base],
	// fn=R[base+1], i=R[base+2]] (A=dst=base, B=base). When fn is STILL %String.prototype.charCodeAt%, `this`
	// is a KindString whose flat cell is cached ALL-ASCII (value.StrAsciiYes in the cell's Aux — computed
	// lazily on the first call), and `i` is a canonical in-range u32 index, the op loads content[i] as a
	// byte and yields it as a Number (byte == UTF-16 unit for ASCII) — no call, no whole-string copy, no
	// WTF-8 scan. Any guard miss (non-intrinsic fn, non-string this, unknown/non-ASCII cell, non-canonical
	// or out-of-range index) runs the REAL fn(i) with this=s → the full hostStringCharCodeAt (which also
	// ARMS the Aux flag on its first read). The op reads base..base+2 before writing base; result → base.
	OpStrCharCodeAt Op = 181 // A=dst=base B=base   R[base] = s.charCodeAt(R[base+2])  intrinsic-guarded, frame [s, s.charCodeAt, i]

	// OpMapReduce fuses the exact 2-call chain `a.map(f).reduce(h, init)` into a single op that
	// DEFORESTATES the intermediate mapped array — over the 5-register frame [a=R[base], fnMap=R[base+1]
	// (a.map read the normal inline-IC way), f=R[base+2], h=R[base+3], init=R[base+4]] (A=dst=base,
	// B=base). The handler (vm.mapReduceFold) preserves the EXACT observable behavior of the unfused
	// chain — call order f(0)..f(n-1) THEN h(...), call count, and the throw element/phase — by running
	// TWO PASSES (pass 1: every f into a raw scratch buffer, holes = value.Missing; pass 2: reduce's h
	// over the scratch), never building the array OBJECT. It folds only behind a run-time guard chain
	// (fnMap===%Array.prototype.map%, %Array.prototype.reduce% pristine, a dense pristine-proto array,
	// species pristine, f/h plain strict-or-arrow JS fns that cannot observe the elided array). R[A] is
	// whether it folded; ANY miss leaves the frame alone for the REAL chain the compiler emits after it
	// (r=fnMap.call(a,[f]); r.reduce(h,init)), which a JUMPIFTRUE on R[A] skips when it folded. C is the
	// offsets from the op of that chain's map call (low byte) and reduce call (high byte): while pass 1
	// runs, the frame stands at the map call, under an Array.map frame, and while pass 2 runs at the
	// reduce call, under an Array.reduce frame, as the unfused chain's would. The compiler emits it ONLY
	// when h AND init are syntactically effect-free-and-value-stable (a function/arrow literal or a
	// primitive literal) — the op evaluates all 5 operands up front, but the spec evaluates h/init AFTER
	// the map call, so a side-effecting or map-mutable h/init would reorder. The op reads base..base+4,
	// then writes R[A] and, when it folded, base. NOT lowerable (a loop over arbitrary JS): a function
	// containing it stays on the bytecode register VM tier, where the whole deforestation win lives.
	OpMapReduce Op = 182 // A=folded B=base C=chain offsets   R[base] = a.map(f).reduce(h,init)  intrinsic-guarded, frame [a, a.map, f, h, init]

	// OpForOfFastGuard is the entry-only runtime guard for the for-of→indexed-loop optimization
	// OpForOfFastGuard is the entry-only runtime guard for the for-of to indexed-loop optimization.
	// R[A] = Bool(fast-eligible(R[B])): true iff `for (x of R[B])` over R[B] is exactly
	// the pristine intrinsic Array-values protocol — a genuine Array whose own @@iterator is
	// un-overridden, whose [[Prototype]] is the pristine %Array.prototype% with an unpatched @@iterator,
	// and whose %ArrayIteratorPrototype%.next is unpatched (vm.forOfArrayFastEligible; a non-invoking
	// data-property peek that never throws). When true the compiler's guarded fast path runs a plain
	// indexed loop (i<R[B].length; R[B][i]) — no iterator object, no PushHandler, no IteratorClose —
	// which is observably identical to the protocol (spec ForIn/OfHeadEvaluation caches @@iterator/next
	// ONCE at entry; the Array iterator's return is undefined so IteratorClose is a no-op). When false
	// the loop falls back to the full GetIterator desugar. The op reads B, writes A, and cannot throw.
	OpForOfFastGuard Op = 183 // A=dst B=src C=1 for a for-of statement's loop-entry guard (0: spread/apply)   R[A] = Bool(for-of over R[B] is the pristine Array-values protocol)

	// OpGetEnvRef creates the Reference Record for a free name WITHOUT reading its value (direct-eval
	// subsystem). It walks the Environment Record chain exactly as OpGetEnvName does and yields the
	// resolution's [[Base]] as the chain DEPTH of the record that binds the name — 0 = the current
	// lexical env, 1 = its parent, … — or -1 when the name is unbound on the chain (the base is the
	// global object). A depth is a plain number, so the captured reference needs no GC rooting and no
	// new value kind; the frame's lexical env is pushed once in the prologue (OpEnterLexEnv), so a
	// depth stays valid for the whole body.
	//
	// This exists because PutValue must use the reference created BEFORE the right-hand side ran: in
	// `x op= (eval("var x = 2"), 4)` the eval introduces a NEARER binding, and the write still belongs
	// to the outer one. OpSetEnvName re-walks and hits the new binding. Resolving through a `with`
	// object level can run a proxy `has` trap / an @@unscopables getter and throw, exactly as the
	// reference creation does per spec. A TDZ or const binding still RESOLVES here — the throw is
	// GetValue's / PutValue's job, not the reference's.
	OpGetEnvRef Op = 184 // A=dst B=nameConst   R[A] = chain depth of the env binding Strings[B], -1 = global

	// OpSetEnvRef is PutValue through a reference captured by OpGetEnvRef: it walks R[A] parents from
	// the current lexical env and writes Strings[C] = R[B] in THAT record only — no chain walk, so a
	// binding introduced nearer since the capture is ignored. Depth -1 assigns the global (strict-
	// checked). const / a named-fn self-binding throw exactly as OpSetEnvName does. If the captured
	// record no longer binds the name (a `delete` of an eval binding between capture and write) it
	// falls back to the ordinary full-chain assignment.
	OpSetEnvRef Op = 185 // A=depthReg B=src C=nameConst   PutValue(ref at depth R[A], R[B])

	// OpWithGet is ObjectEnvRec.GetBindingValue on a `with` object whose OpWithHas already said yes. It
	// is NOT a plain OpGetProp: the spec re-runs HasProperty (step 2) before the Get (step 4), because
	// the @@unscopables getter OpWithHas ran can have deleted the property in between. Missing then ⇒
	// strict code throws a ReferenceError, sloppy code reads undefined. Observable in its own right: a
	// proxy `with` object logs `has` TWICE per read.
	OpWithGet Op = 188 // A=dst B=nameReg C=withObj   R[A] = GetBindingValue(R[C], R[B])

	// OpWithSet is ObjectEnvRec.SetMutableBinding on a `with` object whose OpWithHas already said yes:
	// HasProperty again (step 2, in BOTH modes — a proxy env must see the trap), a ReferenceError for
	// STRICT code if the property has since vanished (step 3), then the Set REGARDLESS (step 4). A plain
	// OpSetProp skips the re-check, so a getter that deleted the property made the write miss.
	OpWithSet Op = 189 // A=withObj B=nameReg C=src   SetMutableBinding(R[A], R[B], R[C])

	// Super property REFERENCES that outlive a single access: `super.x op= v`, `super[e]++`. A
	// compound assignment / update evaluates its LeftHandSideExpression ONCE and then does GetValue
	// and PutValue against that one Reference Record, so the super base captured by
	// MakeSuperPropertyReference must be reused by the write — OpSuperGet/OpSuperSet each recompute
	// it (and each re-run ToPropertyKey), which is exactly what a Reference must not do.
	//
	// OpSuperBase materializes the reference's [[Base]]: GetThisBinding (a derived constructor's
	// `this` in its TDZ throws a ReferenceError) then GetSuperBase, as Null when the home object has
	// no prototype. OpSuperGetB / OpSuperSetB are GetValue / PutValue over that captured base with
	// the current `this` as [[ThisValue]]; ToObject(base) precedes ToPropertyKey in both, and the key
	// register holds the ALREADY-coerced key (the caller runs OpToPropertyKey once between the two).
	// OpNsRawGet reads an export off a Module Namespace WITHOUT running its [[Get]]: the raw own-entry
	// value, or undefined when the name is absent. An indirect ExportEntry (`export {x} from "mod"`) is
	// a ResolvedBinding — an alias, not a property read — so the namespace trailer that materializes it
	// must not observe [[Get]]'s ReferenceError for a source export still in its TDZ. (OpReexportStar,
	// the `export * from` counterpart, already reads entries raw for the same reason.)
	OpNsRawGet Op = 193 // A=dst B=srcNs C=nameConst   R[A] = own R[B][Strings[C]], raw

	OpSuperBase Op = 190 // A=dst                 R[A] = GetSuperBase()  (Null if none)
	OpSuperGetB Op = 191 // A=dst B=base C=keyReg R[A] = R[B].[[Get]](R[C], this)
	OpSuperSetB Op = 192 // A=base B=keyReg C=val R[A].[[Set]](R[B], R[C], this)

	// OpImportSource is `import.source(specifier [, options])` — OpImport's source-phase sibling
	// (EvaluateImportCall with phase = source). It returns a Promise the same way, and settles it with
	// the resolved module's ModuleSource object. Every module this engine can load is a Source Text
	// Module Record, whose GetModuleSource always throws a SyntaxError (16.2.1.7.2), so the promise
	// resolves only far enough to LOAD the module — a resolution failure rejects with the host error,
	// a successful load then rejects with that SyntaxError. The module is never evaluated: the source
	// phase settles before Link, so a source-phase import has no side effects on the target module.
	// Bytecode tier only (not lowerable), like OpImport.
	OpImportSource Op = 194 // A=dst B=specReg C=optsReg   R[A] = import.source(ToString(R[B]), R[C]) promise

	// OpImportDefer is `import.defer(specifier [, options])` — OpImport's defer-phase sibling
	// (EvaluateImportCall with phase = defer). It returns a Promise the same way and settles it with
	// the module's DEFERRED namespace object: the whole requested graph is LOADED and LINKED (so a
	// resolution or parse failure anywhere in it still rejects the promise), but nothing is evaluated
	// until the first access to one of that namespace's properties. A deferred namespace's "then" is
	// deliberately invisible (see the Module Namespace exotic), so resolving the promise with it does
	// not itself count as an access. Bytecode tier only (not lowerable), like OpImport.
	OpImportDefer Op = 195 // A=dst B=specReg C=optsReg   R[A] = import.defer(ToString(R[B]), R[C]) promise

	// 196 is retired (a blocking module-dependency drain, superseded by OpModuleDepPending); not reused.

	// OpModuleDepPending writes into R[A] the evaluation promise of the FIRST still-pending async
	// dependency of the running module (vm.curMid) — walking its [[RequestedModules]] in source order,
	// cycle-aware ([[CycleRoot]]: a dependency inside a cycle is pending while ANY member of its
	// strongly-connected component is) — or undefined when none is pending. The compiler emits it as
	// the head of a small check/await LOOP right after the module <main>'s OpGenStart:
	//
	//	L: r = MODDEPPEND            ; first pending dep promise, or undefined
	//	   if r == undefined goto D  ; nothing pending: fall through to hoists + body
	//	   await r                   ; OpYield C=1 — SUSPENDS this module's evaluation frame
	//	   goto L                    ; re-check (another dep may still be pending)
	//	D: ...
	//
	// so a module whose dependency is still suspended past a top-level await parks as a real, separately
	// resumable continuation (a ReactAsync reaction on the dependency's evaluation promise) instead of
	// draining the microtask queue nested in the waiter's Go stack. Modules awaiting the same
	// dependency resume in the order they suspended — which equals discovery order, the observable core
	// of the spec's [[AsyncEvaluationOrder]] sorting (AsyncModuleExecutionFulfilled steps 9-12;
	// module-code/top-level-await/unobservable-global-async-evaluation-count-reset.js is the probe).
	// A dependency whose promise already REJECTED is deliberately NOT returned (not pending): the body
	// proceeds and the namespace trailer's plain-phase re-require surfaces the rejection synchronously,
	// exactly as before. Only a pending promise that rejects DURING the await turns into a resume-throw
	// (the module's evaluation promise rejects with the same value — AsyncModuleExecutionRejected).
	// Bytecode tier only (not lowerable), like every module-linking opcode.
	OpModuleDepPending Op = 197 // A=dst   R[A] = first pending dep's evaluation promise, or undefined

	// OpSaveLexEnv / OpRestoreLexEnv copy the running frame's lexEnv metadata slot to and from an ORDINARY
	// frame register (direct-eval subsystem). They are how an ABRUPT exit puts the Environment Record chain
	// back where it belongs: OpPopBlockEnv can only unwind the depths the compiler counted, and a THROW
	// leaves from an unknown depth — the handler record (4 x u32) carries no lexEnv and cannot be
	// widened without a mem-layout change. So the compiler reserves one register beside a handler's
	// kindReg/valReg, saves the chain there immediately before OpPushHandler, and restores it as the first
	// instruction of every landing pad that handler can resume at (catch entry, finally entry — reached by
	// a throw, a return through returnThroughFinally, AND normal fall-through — and a for-of's Lclose).
	//
	// The saved value is an ordinary KindEnv tagged Value in a live register, so the collector traces it
	// exactly like any other slot (markRoots' WalkFrames walk / markGeneratorFrame) — no new root protocol
	// — and it rides a generator/async suspension in the heap frame like every other register.
	//
	// A=reg. Emitted only in a frame that OWNS a lexEnv slot (env-mode, or a top-level-eval <main>) AND
	// actually pushes something onto the chain; dropUnusedEnvSaves rewrites them to OpNop otherwise, so a
	// frame that never moves its lexEnv keeps its exact pre-existing instruction stream (and lowerability).
	OpSaveLexEnv    Op = 198 // A=reg   R[A] = frame lexEnv
	OpRestoreLexEnv Op = 199 // A=reg   frame lexEnv = R[A]

	// OpForOfFastClose runs IteratorClose for a for-of whose array iterator the compiler's indexed fast
	// path ELIDED, at an abrupt exit the compiler can see (a break out of the loop, a labeled
	// break/continue past it, a return from inside it). A=the source array, B=the index of the element
	// being processed; the iterator it stands in for would have [[ArrayLikeNextIndex]] = B+1.
	//
	// The fast path skips IteratorClose because its entry guard proved no `return` is reachable from an
	// Array iterator -- but the spec looks `return` up at CLOSE time, and the loop body can define one
	// (on %ArrayIteratorPrototype%, %IteratorPrototype% or Object.prototype) after the guard passed.
	// This op is a no-op unless the sticky vm.iterReturnDefined latch is set; when it is, it builds a
	// real ArrayIterator at the right index and closes it with a normal completion.
	OpForOfFastClose Op = 202 // A=src B=idx   IteratorClose(ArrayIterator(src, next=idx+1)) iff a return became reachable

	// OpArrayMethodGuard is the entry guard of an inlined Array.prototype method call (the compiler's
	// `recv.forEach(cb)` / `recv.reduce(cb, init)` desugar): R[A] = Bool(reading method C (an
	// ArrayMethod* id) off R[B] provably yields the intrinsic with no observable effect) -- a genuine
	// Array whose [[Prototype]] is %Array.prototype%, with no own property of that name, and the
	// prototype's entry still the intrinsic data value. When true the loop the compiler emitted IS the
	// method, so the [[Get]] and the call are both skipped. For map and filter it also proves the
	// species default (ArraySpeciesCreate is ArrayCreate). Cannot throw.
	OpArrayMethodGuard Op = 203 // A=dst B=recv C=method id   R[A] = Bool(R[B].<method> is the pristine intrinsic)
	// OpArrayHas is HasProperty(R[B], ToString(R[C])) for a Number index: `C in B` with the operands in
	// read order, a separate op so the lowering can answer a dense array inline (OpIn is always a service).
	OpArrayHas Op = 204 // A=dst B=obj C=idx   R[A] = Bool(HasProperty(R[B], R[C]))
	// OpFuncIs: R[A] = Bool(R[B] is an ordinary JS function whose code is this unit's FuncProto C) -- the
	// guard of a loop that splices a declared function's body instead of calling the function value.
	OpFuncIs Op = 205 // A=dst B=fn C=FuncProto index   R[A] = Bool(R[B] runs FuncProto C)
	// OpArrayPlainLen: R[A] = Number(R[B].length) when reading every element of the genuine Array R[B]
	// in [0, length) runs no code -- each slot present and plain, no hole, no accessor -- else -1. Past
	// the for-of entry guard, that is when spreading R[B] yields exactly those elements, a count fixed
	// before the first read: the compiler's fixed-arity spread-call dispatch reads it.
	OpArrayPlainLen Op = 206 // A=dst B=arr   R[A] = plain length or -1
	// OpIntrinsicIs: R[A] = Bool(R[B] is the intrinsic function in slot C of the push-table intrinsics
	// (value.PushTable*: value.ApplyMethodID for the `f.apply(t, arr)` fold). Cannot throw.
	OpIntrinsicIs Op = 207 // A=dst B=v C=push-table slot   R[A] = Bool(R[B] === intrinsic C)
	// OpMathRound folds `Math.round(x)` exactly like OpMathFloor and friends, but its fast path is a
	// OpMathRound folds `Math.round(x)` like OpMathFloor and friends, but its fast path is a
	// sequence: JS rounds half UP (2.5 -> 3, -2.5 -> -2), which no roundsd mode does.
	// `r = ceil(x); r - (r-0.5 > x)` is half-up by construction, and exact where `floor(x+0.5)`
	// is not (0.49999999999999994 rounds to 0, not 1). Its method id is value.MathRoundID, NOT its
	// distance from OpMathFloor.
	// from OpMathFloor.
	OpMathRound Op = 208 // A=dst=base B=base   R[base] = Math.round(R[base+2])  intrinsic-guarded, frame [Math, Math.round, x]
	// OpBuiltinFold is THE GENERIC fold op — one opcode for every row of the builtin fold table
	// (builtinfold.go), not one opcode per builtin. It runs over the ordinary method-call frame
	// [this=R[base], fn=R[base+1], args…=R[base+2…]] that a non-computed member call already
	// builds, and C names the ROW, which fixes the argument count (BuiltinFoldRowOf(C).Argc).
	//
	// C IS A BUILTIN ID, NEVER A REGISTER (internal/compile/liveness.go's case reads
	// B..B+1+Argc and writes A; it must not read C as a register).
	//
	// Semantics, identically in all three tiers: if the RESOLVED method R[base+1] is still the
	// intrinsic the row registered AND the row's own operand predicate holds, the result is the
	// row's fast path; otherwise it is the REAL call R[base+1](args…) with this=R[base]. The
	// bytecode tier keeps running the Go builtin on a miss, which makes it the ORACLE: a wrong
	// fast path shows up as a tier divergence, not as a silent miscompile.
	OpBuiltinFold Op = 209 // A=dst=base B=base C=builtin id   R[base] = fold(C) over [this, fn, args…]
	// OpMethodGuard is the METHOD-GUARD PROBE (methodguard.go): it answers "would R[B].<method>
	// resolve to the intrinsic %Holder.Method% this row registered?" WITHOUT performing the [[Get]].
	// A proof yields that intrinsic function value; anything unproven yields `undefined`, and the
	// compiler's fall-through then performs the real MOV+GETPROP pair, byte for byte as before.
	//
	// C IS A METHOD-GUARD ROW ID, NEVER A REGISTER (internal/compile/liveness.go reads B, writes A).
	//
	// It is NON-OBSERVABLE and cannot throw: every term is a side-effect-free read of the receiver's
	// header words, of the holder's recorded entry, or of the registry cell, and a receiver the probe
	// cannot classify simply misses. That is what lets it stand in for the [[Get]] in source order —
	// the same argument OpArrayMethodGuard makes for `recv.forEach`.
	OpMethodGuard Op = 210 // A=dst B=recv C=method-guard row   R[A] = %Holder.Method% if provable, else undefined
	// OpArrayCreate is ArrayCreate(R[B]) in the current realm: a fresh Array whose [[Prototype]] is
	// %Array.prototype%, with length R[B] and every index below it absent -- vm.newArrayLen, the array
	// ArraySpeciesCreate returns for the default species, which is what the inlined `recv.map(cb)`
	// allocates once OpArrayMethodGuard has proved the species default. R[B] must be a Number holding
	// a canonical uint32; anything else throws ArrayCreate's RangeError. It runs no user code.
	OpArrayCreate Op = 211 // A=dst B=len   R[A] = ArrayCreate(R[B])

	// OpForOfMapGuard is the Map twin of OpForOfFastGuard: R[A] = Bool(`for (x of R[B])` over R[B] is
	// exactly the pristine intrinsic Map-entries protocol) -- a genuine Map (its internal cell a
	// TagMapTable) with no own @@iterator, whose [[Prototype]] is the recorded %Map.prototype%, whose
	// @@iterator is still %Map.prototype.entries%, whose iterator's next is still the intrinsic
	// %MapIteratorPrototype%.next, and from whose iterator no `return` is reachable
	// (vm.forOfMapFastEligible; the same sticky latches the array guard reads). When true the compiler's
	// guarded loop over the table (OpMapIterNext / OpMapEntryKV) IS the protocol, so no MapIterator is
	// built and next() is never called. The op reads B, writes A, and cannot throw.
	OpForOfMapGuard Op = 212 // A=dst B=src   R[A] = Bool(for-of over R[B] is the pristine Map-entries protocol)
	// OpMapIterNext is one %MapIteratorPrototype%.next step over the Map R[B] from data index R[C] (a
	// Number, the [[MapNextIndex]] of the elided iterator): R[A] = 1 + the first index >= R[C] below
	// the table's LIVE `used` whose key is not a tombstone -- the iterator's [[MapNextIndex]] after that
	// step -- or 0 when there is none (done). The table is re-read from R[B] on every execution, so an
	// entry added, deleted or cleared by the loop body, and a table a grow replaced, are seen exactly as
	// vm.collectionIteratorNext sees them. R[B] not a Map answers 0. Reads B and C, writes A (A may be
	// C). Cannot throw, runs no code.
	OpMapIterNext Op = 213 // A=dst B=map C=from   R[A] = 1 + next live index >= R[C], or 0
	// OpMapEntryKV reads the Map R[B]'s entry at data index R[C]-1 (R[C] an OpMapIterNext answer >= 1):
	// R[A] = its key, R[A+1] = its value. Out of range, a tombstone, or R[B] not a Map: both undefined.
	// Writes TWO registers. Cannot throw, runs no code.
	OpMapEntryKV Op = 214 // A=dst,dst+1 B=map C=next   R[A],R[A+1] = key, value of entry R[C]-1

	// OpClosureUpvalBox reads the BOX of upvalue C of the closure in R[B] (a KindBox value), as
	// OpLoadUpvalBox does for the running function's own upvalue. Emitted only by the closure splice
	// (internal/compiler/closuresplice.go), always dominated by an OpFuncIs proving R[B] runs the
	// FuncProto whose upvalue C it names -- the spliced body then reads and writes that variable
	// through OpGetBox/OpSetBox with C=1 (an UNKEYED box: see the lowering).
	OpClosureUpvalBox Op = 215 // A=dst B=fn C=upvalIdx   R[A] = box(upvalue C of closure R[B])
	// OpArrayLen reads R[B]'s length when R[B] is backed by a dense elements store in a PACKED NUMBER
	// format (value.ElemFmtPacked or ElemFmtDouble: every slot in [0, length) a present plain Number), 0
	// otherwise -- never a getter, never a service, so its value is a proven u32 the int spine can bound
	// a loop by. Emitted only by the fused map/reduce chain, which takes the ordinary path on 0.
	OpArrayLen Op = 216 // A=dst B=arr   R[A] = packed-number length of R[B], else 0
	// OpArrayNumGet reads element R[C] of R[B] as a Number with no check at all: it is emitted only
	// where an OpArrayLen of R[B] answered n > R[C] (a canonical index) and nothing has run since, so
	// the store is in a packed number format and the slot is present. The VM tier checks anyway and
	// answers NaN if that contract is broken.
	OpArrayNumGet Op = 217 // A=dst B=arr C=idx   R[A] = R[B][R[C]] (a Number, by the dominating OpArrayLen)
	// OpArrayChainInert: R[A] = Bool(the array prototype chain holds no indexed property) -- the chain
	// is [%Array.prototype% -> %Object.prototype% -> null], %Array.prototype% has no element and
	// %Object.prototype% has never gained a named index. Then a store into a hole of a fresh array is
	// its own-data-property creation and consults nothing inherited: the guard of a scalar-replaced
	// `new Array(n)` (internal/compiler/sralocal.go). Reads no register, cannot throw.
	OpArrayChainInert Op = 218 // A=dst   R[A] = Bool(no inherited indexed property on the array chain)
	// OpRegExpLitTest / OpRegExpLitExec are `/re/.test(s)` and `/re/.exec(s)` on a regexp LITERAL whose
	// receiver was never materialized: the compiler emits them only on the arm where OpMethodGuard
	// (row MGRegExpLitTest / MGRegExpLitExec) proved, BEFORE the argument was evaluated, that the
	// fresh literal's method GET would yield the intrinsic. The frame is the ordinary method-call one
	// [this, fn, arg] at base, with `this` left undefined (the unmaterialized marker); B and C are the
	// literal's pattern and flags string constants, as OpNewRegExp's. The op runs the intrinsic's
	// steps from ToString(arg) on -- see vm.regExpLitCall, which materializes the object only when a
	// patched exec makes it observable.
	OpRegExpLitTest Op = 219 // A=dst=base B=patternConst C=flagsConst   R[base] = /K[B]/K[C].test(R[base+2])
	OpRegExpLitExec Op = 220 // A=dst=base B=patternConst C=flagsConst   R[base] = /K[B]/K[C].exec(R[base+2])
	// OpNewArrayRes is an empty array literal `[]` whose elements cell is born with B spare slots
	// (holes past length 0) instead of none: the compiler emits it only at a birth whose array a
	// following loop pushes onto (internal/compiler/arrayreserve.go), so the first pushes fill
	// capacity that is already there instead of growing the cell 0 -> 4 -> 8. Capacity is not
	// observable, so it is exactly `[]` to JS. B is an immediate slot count, not a register; the
	// runtime clamps it and births the exact (empty) cell instead near the memory cap.
	OpNewArrayRes Op = 221 // A=dst B=reserve   R[A] = [] with B spare element slots
	// OpRegExpLitSplit is `x.split(/re/)` -- one argument, a regexp LITERAL -- on the arm where
	// OpMethodGuard (row MGStringSplit) proved that x is a String whose `split` resolves to the
	// intrinsic: the literal is never materialized unless a patched RegExp.prototype makes it
	// observable. The frame is the ordinary method-call one [this, fn, arg] at base with the receiver
	// at R[base]; B and C are the literal's pattern and flags string constants, as OpNewRegExp's. The
	// op runs String.prototype.split's steps from the separator on (vm.regExpLitSplit).
	OpRegExpLitSplit Op = 222 // A=dst=base B=patternConst C=flagsConst   R[base] = R[base].split(/K[B]/K[C])
	// OpJumpIfStrictEq and OpJumpIfStrictNeq fuse a strict equality with the branch that consumes it:
	// a switch's case test and an `if (a === b)` / `if (a !== b)` condition, which OpStrictEq and a
	// conditional jump spent two instructions and a bool temp on. Unlike the relational family both
	// polarities exist: strict equality has no NaN asymmetry, so `!(a === b)` is exactly `a !== b`.
	OpJumpIfStrictEq  Op = 223 // A=target B=lhs C=rhs   if R[B] === R[C]: pc = target
	OpJumpIfStrictNeq Op = 224 // A=target B=lhs C=rhs   if R[B] !== R[C]: pc = target

	// Closure contexts (docs/72). A scope whose bindings a nested function captures keeps them in one
	// context cell (value.TagContext) held in a register as a KindContext; a closure keeps the context
	// it was born in (OpMakeClosure with C = 1 + the context register), and its body loads it with
	// OpLoadClosureCtx. Every access is a slot of a context in a register: the compiler hoists the
	// parent hops (OpCtxParent) to the function's entry. A slot holding the hole is a lexical binding in
	// its dead zone: OpGetCtx throws on it; OpSetCtx does not check.
	OpNewCtx         Op = 240 // A=dst B=parent C=slots   R[A] = context(parent R[B] if a context, C undefined slots)
	OpCopyCtx        Op = 241 // A=dst B=src              R[A] = a copy of context R[B] (a per-iteration binding)
	OpCtxParent      Op = 242 // A=dst B=src              R[A] = the parent of context R[B] (undefined at the outermost)
	OpLoadClosureCtx Op = 243 // A=dst                    R[A] = the running closure's context (undefined if none)
	OpGetCtx         Op = 244 // A=dst B=ctx C=slot       R[A] = slot C of context R[B]; the hole throws
	OpSetCtx         Op = 245 // A=ctx B=src C=slot       slot C of context R[A] = R[B]

	// OpLoadUpvals, a closure's first instruction, keeps the running closure's upvalue array for its
	// OpGetUpval / OpSetUpval: the array's ref in the payload of a Number (0 when it has none), so machine
	// code reads a box from the register instead of walking the function object and its cell. The
	// compiler reserves R[A] for it; the bytecode tier reads upvalues as before.
	OpLoadUpvals Op = 250 // A=dst                         R[A] = the running closure's upvalue array, raw
	// OpBoxLocals boxes registers A .. A+B-1 as OpBoxLocal boxes each: a scope entry's run of captured
	// locals, one kernel call and one check of the allocation buffer in machine code.
	OpBoxLocals Op = 251 // A=first B=count               R[A+i] = a box holding R[A+i] (a box stays)
)

// Python opcodes (docs/56), from PyBase up. Containers are docs/56 §7.1, sequences §7.2. They run on the Python runtime (internal/py/runtime) over
// its own object model; the core ops (Op.Lang) are shared. Arithmetic follows Python's number tower:
// ints are unbounded, / is true division, // and % floor.
const (
	OpPyAdd         Op = 0x100 // A=dst B=lhs C=rhs  R[A] = R[B] + R[C]
	OpPySub         Op = 0x101 // A=dst B=lhs C=rhs  R[A] = R[B] - R[C]
	OpPyMul         Op = 0x102 // A=dst B=lhs C=rhs  R[A] = R[B] * R[C]
	OpPyTrueDiv     Op = 0x103 // A=dst B=lhs C=rhs  R[A] = R[B] / R[C]
	OpPyFloorDiv    Op = 0x104 // A=dst B=lhs C=rhs  R[A] = R[B] // R[C]
	OpPyMod         Op = 0x105 // A=dst B=lhs C=rhs  R[A] = R[B] % R[C]
	OpPyLt          Op = 0x106 // A=dst B=lhs C=rhs  R[A] = R[B] < R[C]
	OpPyLe          Op = 0x107 // A=dst B=lhs C=rhs  R[A] = R[B] <= R[C]
	OpPyGt          Op = 0x108 // A=dst B=lhs C=rhs  R[A] = R[B] > R[C]
	OpPyGe          Op = 0x109 // A=dst B=lhs C=rhs  R[A] = R[B] >= R[C]
	OpPyEq          Op = 0x10A // A=dst B=lhs C=rhs  R[A] = R[B] == R[C]
	OpPyNe          Op = 0x10B // A=dst B=lhs C=rhs  R[A] = R[B] != R[C]
	OpPyNeg         Op = 0x10C // A=dst B=src        R[A] = -R[B]
	OpPyNot         Op = 0x10D // A=dst B=src        R[A] = not R[B]
	OpPyJumpIfTrue  Op = 0x10E // A=target B=cond    if R[B] is true: pc = target
	OpPyJumpIfFalse Op = 0x10F // A=target B=cond    if R[B] is false: pc = target
	OpPyGetGlobal   Op = 0x110 // A=dst B=name       R[A] = module or builtin Strings[B] (NameError if unbound)
	OpPySetGlobal   Op = 0x111 // A=name B=src       module Strings[A] = R[B]
	OpPyCall        Op = 0x112 // A=dst B=base C=argc  R[A] = R[B](R[B+1], ..., R[B+C])
	OpPyCheckBound  Op = 0x114 // A=src B=name       UnboundLocalError if local R[A] (named Strings[B]) is unbound
	OpPyBuildList   Op = 0x115 // A=dst B=base C=count  R[A] = [R[B], ..., R[B+C-1]]
	OpPyBuildTuple  Op = 0x116 // A=dst B=base C=count  R[A] = (R[B], ..., R[B+C-1])
	OpPyBuildDict   Op = 0x117 // A=dst B=base C=pairs  R[A] = {R[B]: R[B+1], ...}
	OpPyGetItem     Op = 0x118 // A=dst B=obj C=key     R[A] = R[B][R[C]]
	OpPySetItem     Op = 0x119 // A=obj B=key C=val     R[A][R[B]] = R[C]
	OpPyGetIter     Op = 0x11A // A=dst B=src           R[A] = iter(R[B])
	OpPyForIter     Op = 0x11B // A=target B=iter C=dst R[C] = next(R[B]), or pc = target when exhausted
	OpPyUnpack      Op = 0x11C // A=base B=src C=n      R[A..A+C-1] = the n items of R[B]
	OpPyContains    Op = 0x11D // A=dst B=item C=coll   R[A] = R[B] in R[C]
	OpPyLoadMethod  Op = 0x11E // A=base B=obj C=name   R[A] = R[B].Strings[C] unbound, R[A+1] = R[B]
	OpPyIs          Op = 0x11F // A=dst B=lhs C=rhs     R[A] = R[B] is R[C]
	OpPyGetSlice    Op = 0x120 // A=dst B=obj C=base    R[A] = R[B][R[C]:R[C+1]:R[C+2]]
	OpPySetSlice    Op = 0x121 // A=obj B=base C=val    R[A][R[B]:R[B+1]:R[B+2]] = R[C]
	OpPyInPlaceAdd  Op = 0x122 // A=dst B=lhs C=rhs     R[A] = R[B] += R[C] (a list extends in place)
	OpPyInPlaceMul  Op = 0x123 // A=dst B=lhs C=rhs     R[A] = R[B] *= R[C] (a list repeats in place)
	OpPyPow         Op = 0x124 // A=dst B=lhs C=rhs     R[A] = R[B] ** R[C]
	OpPyLShift      Op = 0x125 // A=dst B=lhs C=rhs     R[A] = R[B] << R[C]
	OpPyRShift      Op = 0x126 // A=dst B=lhs C=rhs     R[A] = R[B] >> R[C]
	OpPyAnd         Op = 0x127 // A=dst B=lhs C=rhs     R[A] = R[B] & R[C]
	OpPyOr          Op = 0x128 // A=dst B=lhs C=rhs     R[A] = R[B] | R[C]
	OpPyXor         Op = 0x129 // A=dst B=lhs C=rhs     R[A] = R[B] ^ R[C]
	OpPyInvert      Op = 0x12A // A=dst B=src           R[A] = ~R[B]
	OpPyBuildSet    Op = 0x12B // A=dst B=base C=count  R[A] = {R[B], ..., R[B+C-1]}; C|0x8000: a constant display
	OpPySetAdd      Op = 0x12C // A=set B=val           R[A].add(R[B])
	OpPyListAppend  Op = 0x12D // A=list B=val          R[A].append(R[B])
	OpPyInPlaceSub  Op = 0x12E // A=dst B=lhs C=rhs     R[A] = R[B] -= R[C] (a set in place)
	OpPyInPlaceOr   Op = 0x12F // A=dst B=lhs C=rhs     R[A] = R[B] |= R[C] (a set or dict in place)
	OpPyInPlaceAnd  Op = 0x130 // A=dst B=lhs C=rhs     R[A] = R[B] &= R[C] (a set in place)
	OpPyInPlaceXor  Op = 0x131 // A=dst B=lhs C=rhs     R[A] = R[B] ^= R[C] (a set in place)
	OpPyExcMatch    Op = 0x132 // A=dst B=exc C=type    R[A] = R[B] matches except clause R[C]
	OpPyRaise       Op = 0x133 // A=exc B=cause C=flag  raise R[A] (from R[B] when C=1)
	OpPyGetAttr     Op = 0x134 // A=dst B=obj C=name    R[A] = R[B].Strings[C]
	OpPyAssertFail  Op = 0x135 // A=msg B=hasMsg        raise AssertionError(R[A]), or with no argument when B=0
	OpPySetAttr     Op = 0x136 // A=obj B=name C=val    R[A].Strings[B] = R[C]
	OpPyMakeClass   Op = 0x137 // A=dst B=base C=kw     R[A] = class named R[B], bases R[B+1], body function R[B+2], keywords R[B+3] when C=1
	OpPyNamespace   Op = 0x138 // A=dst B=base C=pairs  R[A] = {R[B]: R[B+1], ...} skipping unbound values (a class body's names)
	OpPyClassGet    Op = 0x139 // A=dst B=local C=name  R[A] = R[B] if bound, else global Strings[C] (a class body read)
	OpPySuper       Op = 0x13A // A=dst B=base C=hasArg R[A] = super() called through R[B]: R[B+1] the code's first argument (when C), R[B+2] its __class__ cell (None without one)
	OpPyCallMethod  Op = 0x13B // A=dst B=base C=argc   like OpPyCall, but R[B+1] unbound means no self: R[B](R[B+2], ...)
	OpPyCallKw      Op = 0x13C // A=dst B=base C=npos|nkw<<8|method<<15  R[B](positionals, then keywords named by the registers after them)
	OpPyCallEx      Op = 0x13D // A=dst B=base          R[B](*R[B+1], **R[B+2]); R[B+2] None when there are no keywords
	OpPyMakeFunc    Op = 0x13E // A=dst B=func C=base   R[A] = function Funcs[B] with defaults R[C] and keyword-only defaults R[C+1]
	OpPyListExtend  Op = 0x13F // A=list B=iterable     R[A].extend(R[B]) (a call's *x)
	OpPyDictMerge   Op = 0x140 // A=dict B=mapping      R[A] gets R[B]'s items, TypeError on a repeated key (a call's **x; R[A-2] is the callee, for the message)
	OpPyFormat      Op = 0x141 // A=dst B=value C=conv|hasSpec<<2  R[A] = format(conversion(R[B]), R[B+1] when hasSpec)
	OpPyBuildString Op = 0x142 // A=dst B=base C=count  R[A] = R[B] + ... + R[B+C-1], all strs
	OpPyDelItem     Op = 0x143 // A=obj B=key           del R[A][R[B]]
	OpPyDelSlice    Op = 0x144 // A=obj B=base          del R[A][R[B]:R[B+1]:R[B+2]]
	OpPyDelAttr     Op = 0x145 // A=obj B=name          del R[A].Strings[B]
	OpPyDelGlobal   Op = 0x146 // A=name                del module Strings[A] (NameError if unbound)
	OpPyWithEnter   Op = 0x147 // A=value B=mgr C=exit  R[C] = R[B].__exit__ bound, R[A] = R[B].__enter__()
	OpPyWithExit    Op = 0x148 // A=exit                R[A](None, None, None)
	OpPyWithExc     Op = 0x149 // A=exit B=exc          unless R[A](type(R[B]), R[B], None) is true: raise R[B]
	OpPyYield       Op = 0x14A // A=dst B=value         suspend, handing out R[B]; R[A] = the value sent at resume; C = PyYield flags
	OpPyYieldFrom   Op = 0x14B // A=dst B=iter          delegate to R[B], sending R[A]; R[A] = its return value
	OpPyImport      Op = 0x14C // A=dst B=name          R[A] = the module Strings[B]
	OpPyImportFrom  Op = 0x14D // A=dst B=module C=name R[A] = R[B].Strings[C] (ImportError if absent)
	OpPyImportStar  Op = 0x14E // A=module              every public name of R[A] the module code names, bound as a global
	OpPyMatchSeq    Op = 0x14F // A=dst B=subject C=before|after<<7|mode<<14 (py/runtime seqUnpack and kin)  R[A] = the items as a list, or None
	OpPyMatchMap    Op = 0x150 // A=dst B=subject C=base  R[A] = the values of keys R[C] (and the rest when R[C+1]), or None
	OpPyMatchClass  Op = 0x151 // A=dst B=base          R[A] = the attributes a class pattern names, or None
	OpPyUnpackEx    Op = 0x152 // A=base B=after C=before  R[A..] = R[A]'s before items, a list of the middle, after items
	OpPyToTuple     Op = 0x153 // A=dst B=list          R[A] = tuple(R[B])
	OpPySetUpdate   Op = 0x154 // A=set B=iterable      R[A].update(R[B]) (a display's *x)
	OpPyDictUpdate  Op = 0x155 // A=dict B=mapping      R[A].update(R[B]) (a display's **x)
	OpPyAwaitable   Op = 0x156 // A=dst B=src           R[A] = the iterator `await R[B]` delegates to
	OpPyGetAIter    Op = 0x157 // A=dst B=src           R[A] = R[B].__aiter__()
	OpPyGetANext    Op = 0x158 // A=dst B=aiter         R[A] = the awaitable of R[B].__anext__()
	OpPyAWithEnter  Op = 0x159 // A=dst B=mgr C=exit    R[C] = bound __aexit__, R[A] = the awaitable of __aenter__()
	OpPyAWithExit   Op = 0x15A // A=dst B=exit          R[A] = the awaitable of R[B](None, None, None)
	OpPyAWithExc    Op = 0x15B // A=dst B=exit C=exc    R[A] = the awaitable of R[B](type(R[C]), R[C], None); R[C+1] = the instruction that entered the handler
	OpPyReraise     Op = 0x15C // A=result B=exc        unless R[A] is true, raise R[B] again, the frame left at instruction R[B+1]
	OpPyMatMul      Op = 0x15D // A=dst B=lhs C=rhs     R[A] = R[B] @ R[C]

	// The in-place forms of the remaining operators: each tries the left operand's __ixxx__ first.
	OpPyInPlaceMatMul   Op = 0x15E // A=dst B=lhs C=rhs  R[A] = R[B] @= R[C]
	OpPyInPlaceTrueDiv  Op = 0x15F // A=dst B=lhs C=rhs  R[A] = R[B] /= R[C]
	OpPyInPlaceFloorDiv Op = 0x160 // A=dst B=lhs C=rhs  R[A] = R[B] //= R[C]
	OpPyInPlaceMod      Op = 0x161 // A=dst B=lhs C=rhs  R[A] = R[B] %= R[C]
	OpPyInPlacePow      Op = 0x162 // A=dst B=lhs C=rhs  R[A] = R[B] **= R[C]
	OpPyInPlaceLShift   Op = 0x163 // A=dst B=lhs C=rhs  R[A] = R[B] <<= R[C]
	OpPyInPlaceRShift   Op = 0x164 // A=dst B=lhs C=rhs  R[A] = R[B] >>= R[C]

	OpPyIntrinsic Op = 0x165 // A=dst B=base C=which  R[A] = the PEP 695 helper which (PyIntr*) of R[B], ...
	// OpPyClassDeref is a class body's read of a free name it does not bind: its namespace's, else
	// the enclosing function's cell (CPython's LOAD_FROM_DICT_OR_DEREF).
	OpPyClassDeref Op = 0x166 // A=dst B=upvalIdx C=name
	// OpPyClassNS is a class body's namespace itself, which its annotation scopes read live
	// (CPython's __classdict__).
	OpPyClassNS Op = 0x167 // A=dst
	// OpPyPos is unary +: __pos__, which a bool answers with its int (docs/56 §7.62).
	OpPyPos Op = 0x168 // A=dst B=src        R[A] = +R[B]
	// OpPyRangeGuard starts a `for ... in range(...)` loop the compiler counts itself: it falls through
	// when R[B] is the builtin range and R[B+1] and R[B+2], the bounds, are ints, and jumps to the
	// loop over what calling R[B] gives otherwise.
	OpPyRangeGuard Op = 0x169 // A=target B=base  unless R[B] is range and R[B+1], R[B+2] ints: pc = target
	// OpPyBuildSlice is BUILD_SLICE: a slice object, for a slice that is not a subscript's whole index
	// (a[1:2, 3]).
	OpPyBuildSlice Op = 0x16a // A=dst B=base    R[A] = slice(R[B], R[B+1], R[B+2])
	// OpPySetupAnnotations is SETUP_ANNOTATIONS: the running module or class body's namespace gets an
	// empty dict as Strings[A] (__annotations__) unless it holds one.
	OpPySetupAnnotations Op = 0x16b // A=name
	// OpPyLoadConstW is LOADCONST of a constant past the first 65,536 of the unit's pool.
	OpPyLoadConstW Op = 0x16c // A=dst B=low C=high  R[A] = Constants[B | C<<16]
	// OpPySpecCheck exists only inside the lowering (docs/60), never in an artifact: it precedes an
	// integer operator in the speculative copy of a function and branches to the operator's generic
	// copy unless the operator, over small ints, stays small.
	OpPySpecCheck Op = 0x16d // A=target B=lhs C=rhs
	// OpPyRebase, also lowering-only, moves a register from the speculative copy into the generic
	// copy, whose registers are the speculative copy's shifted up by B.
	OpPyRebase Op = 0x16e // A=src B=shift  R[A+B] = R[A]
	// OpPySpecKind, also lowering-only, starts the speculative copy: it branches to the generic copy
	// unless parameter R[B] has kind C.
	OpPySpecKind Op = 0x16f // A=target B=reg C=kind
	// OpPySuperMethod is super().name for a method call, CPython's LOAD_SUPER_ATTR with its method bit:
	// R[B..B+3) as OpPySuper reads them, R[A] and R[A+1] what OpPyLoadMethod of name C on that super
	// object leaves, with no super object made when R[B] is the builtin super.
	OpPySuperMethod Op = 0x170 // A=base B=super C=name
)

// The OpPyIntrinsic helpers, each a function of the _typing module (docs/56 §7.48), and how many
// arguments it takes.
const (
	PyIntrTypeVar          = 1 // _make_typevar(name, bound function or None, constraints function or None)
	PyIntrParamSpec        = 2 // _make_paramspec(name)
	PyIntrTypeVarTuple     = 3 // _make_typevartuple(name)
	PyIntrSubscriptGeneric = 4 // _subscript_generic(type params)
	PyIntrTypeAlias        = 5 // _make_typealias(name, type params, value function)
	// PyIntrFrozenSet is the frozenset constant of a set display (a tree built from node objects
	// holds one); the runtime retags the set rather than calling a helper.
	PyIntrFrozenSet = 6
	// The except* protocol a try/except* lowers to (docs/56 §7.33), the runtime's own helpers, and
	// BaseException, which its one handler catches: no name the program can shadow.
	PyIntrExceptStarBegin   = 7
	PyIntrExceptStarMatched = 8
	PyIntrExceptStarRaised  = 9
	PyIntrExceptStarMatch   = 10
	PyIntrExceptStarEnd     = 11
	PyIntrBaseException     = 12
)

// OpPyYield's C operand.
const (
	PyYieldWrapped = 1 // an async generator's yield, not an await's suspension
	PyYieldHandled = 2 // inside a try block: closing the generator here runs its frame
)

// PyIntrinsics names each OpPyIntrinsic helper and its argument count.
var PyIntrinsics = map[uint16]struct {
	Name string
	Argc int
}{
	PyIntrTypeVar: {"_make_typevar", 3}, PyIntrParamSpec: {"_make_paramspec", 1}, PyIntrTypeVarTuple: {"_make_typevartuple", 1},
	PyIntrSubscriptGeneric: {"_subscript_generic", 1}, PyIntrTypeAlias: {"_make_typealias", 3},
	PyIntrFrozenSet:       {"frozenset", 1},
	PyIntrExceptStarBegin: {"__exceptstar_begin", 1}, PyIntrExceptStarMatched: {"__exceptstar_matched", 1},
	PyIntrExceptStarRaised: {"__exceptstar_raised", 2}, PyIntrExceptStarMatch: {"__exceptstar_match", 2},
	PyIntrExceptStarEnd: {"__exceptstar_end", 1}, PyIntrBaseException: {"BaseException", 0},
}

// PyInPlaceBinary maps each in-place operator to its binary one, which it is on every type but a
// mutable container.
var PyInPlaceBinary = map[Op]Op{
	OpPyInPlaceAdd: OpPyAdd, OpPyInPlaceMul: OpPyMul, OpPyInPlaceSub: OpPySub,
	OpPyInPlaceOr: OpPyOr, OpPyInPlaceAnd: OpPyAnd, OpPyInPlaceXor: OpPyXor,
	OpPyInPlaceMatMul: OpPyMatMul, OpPyInPlaceTrueDiv: OpPyTrueDiv, OpPyInPlaceFloorDiv: OpPyFloorDiv,
	OpPyInPlaceMod: OpPyMod, OpPyInPlacePow: OpPyPow, OpPyInPlaceLShift: OpPyLShift, OpPyInPlaceRShift: OpPyRShift,
}

// MaxArrayReserve bounds OpNewArrayRes's B: the most spare slots an empty array literal is ever born
// with (8 slots = 128 bytes of 16-byte elements). The compiler emits no more and the runtime clamps
// to it, so the speculative memory per birth is bounded whatever the artifact says.
const MaxArrayReserve = 8

// The method ids OpArrayMethodGuard's C operand names.
const (
	ArrayMethodForEach uint16 = iota
	ArrayMethodReduce
	// ArrayMethodMap's guard also proves ArraySpeciesCreate(recv, len) is ArrayCreate(len): see
	// vm.arrayMethodPristine.
	ArrayMethodMap
	ArrayMethodFind
	// ArrayMethodFilter's guard proves the species default as map's does (ArraySpeciesCreate(recv, 0)).
	ArrayMethodFilter
	ArrayMethodSome
	ArrayMethodEvery
	ArrayMethodFindIndex
	NumArrayMethods
)

// ArrayMethodNames are the property names of the ArrayMethod* ids, in id order.
var ArrayMethodNames = [NumArrayMethods]string{"forEach", "reduce", "map", "find", "filter", "some", "every", "findIndex"}

// ArrayMethodSpecies reports whether method id's guard also proves the species default.
func ArrayMethodSpecies(id uint16) bool { return id == ArrayMethodMap || id == ArrayMethodFilter }

// ImportPhase is a ModuleRequest's [[Phase]] — how far along its lifecycle the requested module is
// carried. It is the C operand of OpRequireModule, and the phase the three ImportCall opcodes
// (OpImport / OpImportSource / OpImportDefer) each stand for.
type ImportPhase = uint16

const (
	PhaseEvaluation ImportPhase = 0 // the ordinary import: load, link, evaluate
	PhaseSource     ImportPhase = 1 // `import source` / `import.source()`: load only
	PhaseDefer      ImportPhase = 2 // `import defer` / `import.defer()`: load and link, evaluate on first touch
	// PhaseEvaluationTrigger is PhaseEvaluation for a caller that discards OpRequireModule's result — a
	// side-effect-only `import "m"` (no Namespace/Default/Named) or a re-export's dependency
	// (emitRequireModuleDiscard). It evaluates the SAME way; the only difference is that
	// vm.opRequireModule may skip waiting for an async dependency to settle before returning, since
	// nothing here reads the value that wait would produce. See resolveModuleTrigger's doc.
	PhaseEvaluationTrigger ImportPhase = 3
)

// opForm describes how an opcode's operands are rendered by Disassemble.
type opForm uint8

const (
	formNone        opForm = iota // no operands
	formA                         // rA
	formThrow                     // rA, or rA, rethrow
	formAB                        // rA, rB
	formABC                       // rA, rB, rC
	formLoadConst                 // rA, kB
	formJump                      // @target
	formCondJump                  // rCond, @target
	formCmpJump                   // rB, rC, @target (fused compare-and-branch)
	formSmallInt                  // rA, #imm (B = signed 16-bit immediate)
	formGetGlobal                 // rA, gB   (B = name string index)
	formSetGlobal                 // gA, rB   (A = name string index)
	formGetProp                   // rA, rB, gC   (C = name string index)
	formSetProp                   // rA, gB, rC   (B = name string index)
	formCall                      // rA, rB, #C   (C = argument count)
	formMakeFunc                  // rA, fnB  (B = FuncProto index)
	formPushHandler               // @A, rB   (A = catch target, B = catch register)
	formClearEnum                 // rA, kB   (B = name string index)
	formMsgConst                  // kA       (A = message string index)
)

type opInfo struct {
	name string
	form opForm
}

// opForms is each opcode's form from ops, formNone for an unassigned one: indexed rather than hashed
// for the checks that run per instruction.
var opForms = func() (f [NumOps]opForm) {
	for op, info := range ops {
		f[op] = info.form
	}
	return f
}()

var ops = map[Op]opInfo{
	OpNop:                 {"NOP", formNone},
	OpLoadConst:           {"LOADCONST", formLoadConst},
	OpLoadWideConst:       {"LOADWIDECONST", formABC},
	OpLoadUndef:           {"LOADUNDEF", formA},
	OpLoadHole:            {"LOADHOLE", formA},
	OpMov:                 {"MOV", formAB},
	OpGetGlobal:           {"GETGLOBAL", formGetGlobal},
	OpSetGlobal:           {"SETGLOBAL", formSetGlobal},
	OpToString:            {"TOSTRING", formAB},
	OpYieldStar:           {"YIELDSTAR", formAB},
	OpYieldStarResume:     {"YIELDSTARRESUME", formABC},
	OpToNumeric:           {"TONUMERIC", formAB},
	OpInc:                 {"INC", formABC},
	OpWithHas:             {"WITHHAS", formABC},
	OpToPropertyKey:       {"TOPROPKEY", formAB},
	OpNeg:                 {"NEG", formAB},
	OpNot:                 {"NOT", formAB},
	OpBitNot:              {"BITNOT", formAB},
	OpAdd:                 {"ADD", formABC},
	OpSub:                 {"SUB", formABC},
	OpMul:                 {"MUL", formABC},
	OpDiv:                 {"DIV", formABC},
	OpMod:                 {"MOD", formABC},
	OpPow:                 {"POW", formABC},
	OpBitAnd:              {"BITAND", formABC},
	OpBitOr:               {"BITOR", formABC},
	OpBitXor:              {"BITXOR", formABC},
	OpShl:                 {"SHL", formABC},
	OpShr:                 {"SHR", formABC},
	OpUShr:                {"USHR", formABC},
	OpToNum:               {"TONUM", formAB},
	OpTypeof:              {"TYPEOF", formAB},
	OpJump:                {"JUMP", formJump},
	OpJumpIfTrue:          {"JUMPIFTRUE", formCondJump},
	OpJumpIfFalse:         {"JUMPIFFALSE", formCondJump},
	OpJumpIfNotNullish:    {"JUMPIFNOTNULLISH", formCondJump},
	OpThrow:               {"THROW", formThrow},
	OpReturn:              {"RETURN", formA},
	OpEq:                  {"EQ", formABC},
	OpNeq:                 {"NEQ", formABC},
	OpStrictEq:            {"STRICTEQ", formABC},
	OpStrictNeq:           {"STRICTNEQ", formABC},
	OpLt:                  {"LT", formABC},
	OpLte:                 {"LTE", formABC},
	OpGt:                  {"GT", formABC},
	OpGte:                 {"GTE", formABC},
	OpNewObject:           {"NEWOBJECT", formA},
	OpAliasImport:         {"ALIASIMPORT", formGetProp},
	OpGetProp:             {"GETPROP", formGetProp},
	OpSetProp:             {"SETPROP", formSetProp},
	OpCall:                {"CALL", formCall},
	OpMakeFunc:            {"MAKEFUNC", formMakeFunc},
	OpLoadThis:            {"LOADTHIS", formA},
	OpLoadNewTarget:       {"LOADNEWTARGET", formA},
	OpNewArray:            {"NEWARRAY", formCall}, // rA, rB, #C (dst, base, element count)
	OpGetIndex:            {"GETINDEX", formABC},
	OpSetIndex:            {"SETINDEX", formABC},
	OpPushHandler:         {"PUSHHANDLER", formPushHandler},
	OpPopHandler:          {"POPHANDLER", formNone},
	OpSpread:              {"SPREAD", formAB},
	OpSetProto:            {"SETPROTO", formAB},
	OpInstanceof:          {"INSTANCEOF", formABC},
	OpDeleteProp:          {"DELETEPROP", formGetProp}, // rA, rB, gC (C = name string index)
	OpDeleteIndex:         {"DELETEINDEX", formABC},
	OpEnumKeys:            {"ENUMKEYS", formAB},
	OpDefineGetter:        {"DEFINEGETTER", formSetProp}, // rA, gB, rC (B = name string index)
	OpDefineSetter:        {"DEFINESETTER", formSetProp},
	OpDefineGetterIndex:   {"DEFINEGETTERINDEX", formABC},
	OpDefineSetterIndex:   {"DEFINESETTERINDEX", formABC},
	OpAppendElem:          {"APPENDELEM", formAB},
	OpAppendSpread:        {"APPENDSPREAD", formAB},
	OpCallSpread:          {"CALLSPREAD", formAB},
	OpClearEnum:           {"CLEARENUM", formClearEnum},
	OpClearEnumIndex:      {"CLEARENUMINDEX", formAB},
	OpConstruct:           {"CONSTRUCT", formCall},
	OpSetProtoObj:         {"SETPROTOOBJ", formAB},
	OpSetHome:             {"SETHOME", formAB},
	OpSuperCall:           {"SUPERCALL", formCall},
	OpSuperCallSpread:     {"SUPERCALLSPREAD", formAB},
	OpSuperGet:            {"SUPERGET", formClearEnum}, // rA, kB (B = name string index)
	OpSuperSet:            {"SUPERSET", formSetGlobal}, // gA, rB (A = name string index)
	OpAddPrivate:          {"ADDPRIVATE", formSetProp}, // rA, kB, rC (B = name string index)
	OpGetPrivate:          {"GETPRIVATE", formGetProp}, // rA, rB, kC (C = name string index)
	OpSetPrivate:          {"SETPRIVATE", formSetProp}, // rA, kB, rC (B = name string index)
	OpHasPrivate:          {"HASPRIVATE", formGetProp}, // rA, rB, kC (C = name string index)
	OpYield:               {"YIELD", formAB},           // rA (resume dst), rB (yielded value)
	OpGetIterator:         {"GETITERATOR", formAB},
	OpIterNext:            {"ITERNEXT", formABC},
	OpGetPrivateMethod:    {"GETPRIVATEMETHOD", formGetProp}, // rA, rB, kC (C = name string index)
	OpHasPrivateMethod:    {"HASPRIVATEMETHOD", formGetProp}, // rA, rB, kC (C = name string index)
	OpSetPrivateMethod:    {"SETPRIVATEMETHOD", formSetProp}, // rA, kB, rC (B = name string index)
	OpIn:                  {"IN", formABC},
	OpCheckCoercible:      {"CHECKCOERCIBLE", formA},
	OpIterStep:            {"ITERSTEP", formABC},
	OpIterToArray:         {"ITERTOARRAY", formABC},
	OpIterClose:           {"ITERCLOSE", formAB},
	OpGenStart:            {"GENSTART", formNone},
	OpToObject:            {"TOOBJECT", formAB},
	OpBoxLocal:            {"BOXLOCAL", formA},
	OpGetBox:              {"GETBOX", formAB},
	OpSetBox:              {"SETBOX", formAB},
	OpMakeClosure:         {"MAKECLOSURE", formMakeFunc},
	OpGetUpval:            {"GETUPVAL", formAB},
	OpSetUpval:            {"SETUPVAL", formAB},
	OpLoadFuncObj:         {"LOADFUNCOBJ", formA},
	OpDefineMethod:        {"DEFINEMETHOD", formSetProp}, // rA, kB, rC (B = name string index)
	OpImport:              {"IMPORT", formAB},
	OpImportSource:        {"IMPORTSOURCE", formAB},
	OpImportDefer:         {"IMPORTDEFER", formAB},
	OpModuleDepPending:    {"MODDEPPEND", formA},
	OpLoadTDZ:             {"LOADTDZ", formA},
	OpCheckTDZ:            {"CHECKTDZ", formClearEnum},      // rA, kB (B = name string index)
	OpThrowTypeError:      {"THROWTYPEERROR", formMsgConst}, // kA (A = message string index)
	OpThrowReferenceError: {"THROWREFERENCEERROR", formMsgConst},
	OpEnvPublish:          {"ENVPUBLISH", formNone},
	OpGetEnvName:          {"GETENVNAME", formGetGlobal},
	OpSetEnvName:          {"SETENVNAME", formSetGlobal},
	OpGetEnvRef:           {"GETENVREF", formGetGlobal},
	OpSetEnvRef:           {"SETENVREF", formGetProp}, // rA (depth), rB (src), gC (name)
	OpWithGet:             {"WITHGET", formABC},
	OpWithSet:             {"WITHSET", formABC},
	OpNsRawGet:            {"NSRAWGET", formABC},
	OpSuperBase:           {"SUPERBASE", formA},
	OpSuperGetB:           {"SUPERGETB", formABC},
	OpSuperSetB:           {"SUPERSETB", formABC},
	OpDirectEval:          {"DIRECTEVAL", formCall},
	OpExitParamScope:      {"EXITPARAMSCOPE", formNone},
	OpPushBlockEnv:        {"PUSHBLOCKENV", formA},
	OpPopBlockEnv:         {"POPBLOCKENV", formNone},
	OpSaveLexEnv:          {"SAVELEXENV", formA},
	OpRestoreLexEnv:       {"RESTORELEXENV", formA},
	OpForOfFastClose:      {"FOROFFASTCLOSE", formAB},
	OpArrayMethodGuard:    {"ARRAYMETHODGUARD", formABC},
	OpArrayHas:            {"ARRAYHAS", formABC},
	OpFuncIs:              {"FUNCIS", formABC},
	OpClosureUpvalBox:     {"CLOSUREUPVALBOX", formABC},
	OpArrayLen:            {"ARRAYLEN", formAB},
	OpArrayNumGet:         {"ARRAYNUMGET", formABC},
	OpArrayChainInert:     {"ARRAYCHAININERT", formA},
	OpRegExpLitTest:       {"REGEXPLITTEST", formABC}, // rA (frame base), kB, kC (B/C are const indices)
	OpRegExpLitExec:       {"REGEXPLITEXEC", formABC},
	OpRegExpLitSplit:      {"REGEXPLITSPLIT", formABC},
	OpNewArrayRes:         {"NEWARRAYRES", formSmallInt}, // rA, #B (B = reserved slot count)
	OpArrayPlainLen:       {"ARRAYPLAINLEN", formAB},
	OpIntrinsicIs:         {"INTRINSICIS", formABC},
	OpPushWithEnv:         {"PUSHWITHENV", formA},
	OpEnterBodyEnv:        {"ENTERBODYENV", formA},
	OpDeleteName:          {"DELETENAME", formAB},
	OpDeleteGlobal:        {"DELETEGLOBAL", formAB},
	OpFinishNamespace:     {"FINISHNS", formA},
	OpRequireModule:       {"REQUIREMOD", formAB},
	OpReexportStar:        {"REEXPORTSTAR", formAB},
	OpAsyncCloseCall:      {"ASYNCCLOSECALL", formABC},
	OpAsyncCloseCheck:     {"ASYNCCLOSECHECK", formA},
	OpIterResultCheck:     {"ITERRESULTCHECK", formA},
	OpGetGlobalLex:        {"GETGLOBALLEX", formGetGlobal},
	OpSetGlobalLex:        {"SETGLOBALLEX", formSetGlobal},
	OpDisposeMethod:       {"DISPOSEMETHOD", formABC},
	OpDisposeMerge:        {"DISPOSEMERGE", formAB},
	OpNewRegExp:           {"NEWREGEXP", formABC}, // rA, kB, kC (B/C are const indices)
	OpFreshPrivateKey:     {"FRESHPRIVKEY", formAB},
	OpDefinePrivateGetter: {"DEFPRIVGETTER", formABC},
	OpDefinePrivateSetter: {"DEFPRIVSETTER", formABC},
	OpInstallPrivAccessor: {"INSTALLPRIVACC", formABC},
	OpGetEnvNameForCall:   {"GETENVNAMECALL", formGetGlobal},
	OpEnterLexEnv:         {"ENTERLEXENV", formA},
	OpDirectEvalSpread:    {"DIRECTEVALSPREAD", formA},
	OpForInAlive:          {"FORINALIVE", formABC},
	OpJumpIfNotLt:         {"JUMPIFNOTLT", formCmpJump},
	OpJumpIfNotLte:        {"JUMPIFNOTLTE", formCmpJump},
	OpJumpIfNotGt:         {"JUMPIFNOTGT", formCmpJump},
	OpJumpIfNotGte:        {"JUMPIFNOTGTE", formCmpJump},
	OpJumpIfStrictEq:      {"JUMPIFSTRICTEQ", formCmpJump},
	OpJumpIfStrictNeq:     {"JUMPIFSTRICTNEQ", formCmpJump},
	OpNewCtx:              {"NEWCTX", formCall},
	OpCopyCtx:             {"COPYCTX", formAB},
	OpCtxParent:           {"CTXPARENT", formAB},
	OpLoadClosureCtx:      {"LOADCLOSURECTX", formA},
	OpLoadUpvals:          {"LOADUPVALS", formA},
	OpBoxLocals:           {"BOXLOCALS", formSmallInt}, // rA, #B (B = register count)
	OpGetCtx:              {"GETCTX", formCall},
	OpSetCtx:              {"SETCTX", formCall},
	OpLoadSmallInt:        {"LOADSMALLINT", formSmallInt},
	OpConcatTemplate:      {"CONCATTEMPLATE", formABC},
	OpToStringLength:      {"TOSTRINGLENGTH", formAB},
	OpAddStrLength:        {"ADDSTRLENGTH", formABC},
	OpStrCallLen:          {"STRCALLLEN", formABC},
	OpStrCall:             {"STRCALL", formABC},
	OpTypeofIs:            {"TYPEOFIS", formABC},
	OpNullishTest:         {"NULLISHTEST", formABC},
	OpMathFloor:           {"MATHFLOOR", formAB},
	OpMathCeil:            {"MATHCEIL", formAB},
	OpMathTrunc:           {"MATHTRUNC", formAB},
	OpMathAbs:             {"MATHABS", formAB},
	OpMathSqrt:            {"MATHSQRT", formAB},
	OpMathRound:           {"MATHROUND", formAB},
	OpBuiltinFold:         {"BUILTINFOLD", formABC},
	OpMethodGuard:         {"METHODGUARD", formABC},
	OpArrayCreate:         {"ARRAYCREATE", formAB},
	OpForOfMapGuard:       {"FOROFMAPGUARD", formAB},
	OpMapIterNext:         {"MAPITERNEXT", formABC},
	OpMapEntryKV:          {"MAPENTRYKV", formABC},
	OpIsArray:             {"ISARRAY", formAB},
	OpIsInteger:           {"ISINTEGER", formAB},
	OpIsFinite:            {"ISFINITE", formAB},
	OpIsNaN:               {"ISNAN", formAB},
	OpNumCall:             {"NUMCALL", formABC},
	OpMathMax:             {"MATHMAX", formAB},
	OpMathMin:             {"MATHMIN", formAB},
	OpArrayPush:           {"ARRAYPUSH", formAB},
	OpStrCharCodeAt:       {"STRCHARCODEAT", formAB},
	OpMapReduce:           {"MAPREDUCE", formAB},
	OpForOfFastGuard:      {"FOROFFASTGUARD", formAB},
	OpEnvDefine:           {"ENVDEFINE", formAB},
	OpInheritHome:         {"INHERITHOME", formA},
	OpSuperCallT:          {"SUPERCALLT", formAB},
	OpLoadUpvalBox:        {"LOADUPVALBOX", formAB},
	OpCheckSuperCtor:      {"CHECKSUPERCTOR", formA},
	OpSetFnName:           {"SETFNNAME", formABC},
	OpDefineIndex:         {"DEFINEINDEX", formABC},
	OpDefineProp:          {"DEFINEPROP", formSetProp}, // rA, kB, rC (B = name string index)
	OpImportMeta:          {"IMPORTMETA", formA},
	OpTemplateObject:      {"TEMPLATEOBJECT", formAB},
	OpConstructSpread:     {"CONSTRUCTSPREAD", formAB},

	OpPyAdd:              {"PYADD", formABC},
	OpPySub:              {"PYSUB", formABC},
	OpPyMul:              {"PYMUL", formABC},
	OpPyTrueDiv:          {"PYTRUEDIV", formABC},
	OpPyFloorDiv:         {"PYFLOORDIV", formABC},
	OpPyMod:              {"PYMOD", formABC},
	OpPyLt:               {"PYLT", formABC},
	OpPyLe:               {"PYLE", formABC},
	OpPyGt:               {"PYGT", formABC},
	OpPyGe:               {"PYGE", formABC},
	OpPyEq:               {"PYEQ", formABC},
	OpPyNe:               {"PYNE", formABC},
	OpPyNeg:              {"PYNEG", formAB},
	OpPyNot:              {"PYNOT", formAB},
	OpPyJumpIfTrue:       {"PYJUMPIFTRUE", formCondJump},
	OpPyJumpIfFalse:      {"PYJUMPIFFALSE", formCondJump},
	OpPyGetGlobal:        {"PYGETGLOBAL", formGetGlobal},
	OpPySetGlobal:        {"PYSETGLOBAL", formSetGlobal},
	OpPyCall:             {"PYCALL", formCall},
	OpPyCheckBound:       {"PYCHECKBOUND", formGetGlobal},
	OpPyBuildList:        {"PYBUILDLIST", formCall},
	OpPyBuildTuple:       {"PYBUILDTUPLE", formCall},
	OpPyBuildDict:        {"PYBUILDDICT", formCall},
	OpPyGetItem:          {"PYGETITEM", formABC},
	OpPySetItem:          {"PYSETITEM", formABC},
	OpPyGetIter:          {"PYGETITER", formAB},
	OpPyForIter:          {"PYFORITER", formCmpJump},
	OpPyUnpack:           {"PYUNPACK", formCall},
	OpPyContains:         {"PYCONTAINS", formABC},
	OpPyLoadMethod:       {"PYLOADMETHOD", formGetProp},
	OpPyIs:               {"PYIS", formABC},
	OpPyGetSlice:         {"PYGETSLICE", formABC},
	OpPySetSlice:         {"PYSETSLICE", formABC},
	OpPyInPlaceAdd:       {"PYINPLACEADD", formABC},
	OpPyInPlaceMul:       {"PYINPLACEMUL", formABC},
	OpPyPow:              {"PYPOW", formABC},
	OpPyLShift:           {"PYLSHIFT", formABC},
	OpPyRShift:           {"PYRSHIFT", formABC},
	OpPyAnd:              {"PYAND", formABC},
	OpPyOr:               {"PYOR", formABC},
	OpPyXor:              {"PYXOR", formABC},
	OpPyInvert:           {"PYINVERT", formAB},
	OpPyBuildSet:         {"PYBUILDSET", formCall},
	OpPySetAdd:           {"PYSETADD", formAB},
	OpPyListAppend:       {"PYLISTAPPEND", formAB},
	OpPyInPlaceSub:       {"PYINPLACESUB", formABC},
	OpPyInPlaceOr:        {"PYINPLACEOR", formABC},
	OpPyInPlaceAnd:       {"PYINPLACEAND", formABC},
	OpPyInPlaceXor:       {"PYINPLACEXOR", formABC},
	OpPyExcMatch:         {"PYEXCMATCH", formABC},
	OpPyRaise:            {"PYRAISE", formABC},
	OpPyGetAttr:          {"PYGETATTR", formGetProp},
	OpPyAssertFail:       {"PYASSERTFAIL", formAB},
	OpPySetAttr:          {"PYSETATTR", formSetProp},
	OpPyMakeClass:        {"PYMAKECLASS", formABC},
	OpPyNamespace:        {"PYNAMESPACE", formCall},
	OpPyClassGet:         {"PYCLASSGET", formGetProp},
	OpPySuper:            {"PYSUPER", formABC},
	OpPyCallMethod:       {"PYCALLMETHOD", formCall},
	OpPyCallKw:           {"PYCALLKW", formCall},
	OpPyCallEx:           {"PYCALLEX", formAB},
	OpPyMakeFunc:         {"PYMAKEFUNC", formMakeFunc},
	OpPyListExtend:       {"PYLISTEXTEND", formAB},
	OpPyDictMerge:        {"PYDICTMERGE", formAB},
	OpPyFormat:           {"PYFORMAT", formABC},
	OpPyBuildString:      {"PYBUILDSTRING", formCall},
	OpPyDelItem:          {"PYDELITEM", formAB},
	OpPyDelSlice:         {"PYDELSLICE", formAB},
	OpPyDelAttr:          {"PYDELATTR", formGetProp},
	OpPyDelGlobal:        {"PYDELGLOBAL", formSetGlobal},
	OpPyWithEnter:        {"PYWITHENTER", formABC},
	OpPyWithExit:         {"PYWITHEXIT", formA},
	OpPyWithExc:          {"PYWITHEXC", formAB},
	OpPyYield:            {"PYYIELD", formAB},
	OpPyYieldFrom:        {"PYYIELDFROM", formAB},
	OpPyImport:           {"PYIMPORT", formGetGlobal},
	OpPyImportFrom:       {"PYIMPORTFROM", formGetProp},
	OpPyImportStar:       {"PYIMPORTSTAR", formA},
	OpPyMatchSeq:         {"PYMATCHSEQ", formABC},
	OpPyMatchMap:         {"PYMATCHMAP", formABC},
	OpPyMatchClass:       {"PYMATCHCLASS", formAB},
	OpPyUnpackEx:         {"PYUNPACKEX", formABC},
	OpPyToTuple:          {"PYTOTUPLE", formAB},
	OpPySetUpdate:        {"PYSETUPDATE", formAB},
	OpPyDictUpdate:       {"PYDICTUPDATE", formAB},
	OpPyAwaitable:        {"PYAWAITABLE", formAB},
	OpPyGetAIter:         {"PYGETAITER", formAB},
	OpPyGetANext:         {"PYGETANEXT", formAB},
	OpPyAWithEnter:       {"PYAWITHENTER", formABC},
	OpPyAWithExit:        {"PYAWITHEXIT", formAB},
	OpPyAWithExc:         {"PYAWITHEXC", formABC},
	OpPyReraise:          {"PYRERAISE", formAB},
	OpPyMatMul:           {"PYMATMUL", formABC},
	OpPyInPlaceMatMul:    {"PYINPLACEMATMUL", formABC},
	OpPyInPlaceTrueDiv:   {"PYINPLACETRUEDIV", formABC},
	OpPyInPlaceFloorDiv:  {"PYINPLACEFLOORDIV", formABC},
	OpPyInPlaceMod:       {"PYINPLACEMOD", formABC},
	OpPyInPlacePow:       {"PYINPLACEPOW", formABC},
	OpPyInPlaceLShift:    {"PYINPLACELSHIFT", formABC},
	OpPyInPlaceRShift:    {"PYINPLACERSHIFT", formABC},
	OpPyIntrinsic:        {"PYINTRINSIC", formABC},
	OpPyClassDeref:       {"PYCLASSDEREF", formAB},
	OpPyClassNS:          {"PYCLASSNS", formA},
	OpPyPos:              {"PYPOS", formAB},
	OpPyRangeGuard:       {"PYRANGEGUARD", formCondJump},
	OpPyBuildSlice:       {"PYBUILDSLICE", formAB},
	OpPySetupAnnotations: {"PYSETUPANNOTATIONS", formA},
	OpPyLoadConstW:       {"PYLOADCONSTW", formABC},
	OpPySpecCheck:        {"PYSPECCHECK", formCmpJump},
	OpPyRebase:           {"PYREBASE", formNone},
	OpPySpecKind:         {"PYSPECKIND", formCmpJump},
	OpPySuperMethod:      {"PYSUPERMETHOD", formGetProp},
}

// Lang is the language an artifact is written in, or an op belongs to (docs/56). The zero value is
// JavaScript, so every artifact built before Python existed reads as one.
type Lang uint8

const (
	LangJS Lang = iota
	LangPy
	// LangCore marks an op whose meaning does not depend on a language's value model; no artifact
	// has it.
	LangCore
)

func (l Lang) String() string {
	switch l {
	case LangJS:
		return "js"
	case LangPy:
		return "py"
	case LangCore:
		return "core"
	}
	return fmt.Sprintf("Lang(%d)", uint8(l))
}

// PyBase is the first Python opcode; every op below it is core or JavaScript.
const PyBase = 0x100

// coreOps are the ops of the ops table both languages share: register and constant moves, control
// flow that tests no value, handlers, and closure cells.
var coreOps = map[Op]bool{
	OpNop: true, OpLoadConst: true, OpMov: true, OpJump: true, OpReturn: true, OpThrow: true,
	OpPushHandler: true, OpPopHandler: true,
	OpBoxLocal: true, OpGetBox: true, OpSetBox: true, OpGetUpval: true, OpSetUpval: true,
}

// Lang is the language op belongs to.
func (op Op) Lang() Lang {
	switch {
	case op >= PyBase:
		return LangPy
	case coreOps[op]:
		return LangCore
	}
	return LangJS
}

// HasTarget reports whether op's operand A is a branch target (read with TargetAt): a jump, a
// conditional or fused compare-and-branch, or a handler install.
func (op Op) HasTarget() bool {
	if int(op) >= NumOps {
		return false
	}
	switch opForms[op] {
	case formJump, formCondJump, formCmpJump, formPushHandler:
		return true
	}
	return false
}

// EndsBlock reports whether control never falls through op to the next instruction.
func (op Op) EndsBlock() bool { return op == OpJump || op == OpReturn || op == OpThrow }

// String returns the opcode mnemonic, or Op(n) for an unknown opcode.
func (op Op) String() string {
	if info, ok := ops[op]; ok {
		return info.name
	}
	return fmt.Sprintf("Op(%d)", uint16(op))
}

// EncodeInto writes one instruction into buf, which must be at least InstrSize bytes. It clears the
// target's high bits, so a branch written through it starts at target 0 — which is exactly the
// placeholder a backpatched jump wants; a target above 0xFFFF only ever arrives via EmitJump or
// PatchTarget.
func EncodeInto(buf []byte, op Op, a, b, c uint16) {
	_ = buf[InstrSize-1]                               // bounds-check hint
	buf[0], buf[1] = byte(op), byte(op>>8)&(OpMask>>8) // branch-target high bits cleared
	buf[2], buf[3] = byte(a), byte(a>>8)
	buf[4], buf[5] = byte(b), byte(b>>8)
	buf[6], buf[7] = byte(c), byte(c>>8)
}

// DecodeAt reads the instruction at byte offset pc in code. It does NOT reassemble a branch
// target — operand A alone holds only its low 16 bits; use TargetAt for a branch or a handler.
// Words is code as one little-endian word per instruction, for an interpreter that reads an
// instruction with one load: WordOp is its opcode, its operands the 16-bit fields at bits 16, 32 and
// 48, WordTarget its branch target.
func Words(code []byte) []uint64 {
	w := make([]uint64, len(code)/InstrSize)
	for i := range w {
		w[i] = binary.LittleEndian.Uint64(code[i*InstrSize:])
	}
	return w
}

func WordOp(w uint64) Op { return Op(w) & OpMask }

// WordTarget is the branch target, an instruction index, of instruction word w (TargetAt).
func WordTarget(w uint64) int { return int(uint16(w>>16)) | int(w>>10&0x3f)<<16 }

func DecodeAt(code []byte, pc int) (op Op, a, b, c uint16) {
	w := code[pc : pc+InstrSize]
	op = Op(uint16(w[0])|uint16(w[1])<<8) & OpMask
	a = uint16(w[2]) | uint16(w[3])<<8
	b = uint16(w[4]) | uint16(w[5])<<8
	c = uint16(w[6]) | uint16(w[7])<<8
	return
}

// MaxTarget is the largest branch target (an instruction index) the encoding can name. A target is
// the one operand that outgrew its 16-bit slot: counting instructions instead of bytes and putting
// the high 6 bits above the opcode in the first word lifts the ceiling to 4,194,303 instructions
// (32 MB of bytecode per function), which no real source reaches.
const MaxTarget = 1<<22 - 1

// TargetAt reassembles the branch target of the instruction at byte offset pc and returns it as a
// BYTE offset relative to the function entry — the unit basic blocks, handler records and the VM's
// pc all use. Call it only on an op whose A operand IS a target (OpJump, the OpJumpIf* family,
// OpPushHandler): on anything else A means something entirely different, and while the high bits
// read back as 0 there (EncodeInto clears them and only EmitJump/PatchTarget set them), the low half
// would not.
func TargetAt(code []byte, pc int) int {
	w := code[pc : pc+InstrSize]
	return (int(w[2]) | int(w[3])<<8 | int(w[1]>>2)<<16) * InstrSize
}

// encodeTarget writes an instruction-index target into an already-encoded instruction: the low 16
// bits into operand A, the high 6 above the opcode. Callers guarantee the range (the compiler's here()
// bails above MaxTarget), so an out-of-range value here is an internal invariant break, not user
// input — truncating it silently would miscompile a jump, so it panics instead.
func encodeTarget(w []byte, target int) {
	if target < 0 || target > MaxTarget {
		panic(fmt.Sprintf("bytecode: jump target %d out of range", target))
	}
	w[1] = w[1]&(OpMask>>8) | byte(target>>16)<<2
	w[2], w[3] = byte(target), byte(target>>8)
}

// MaxFunc is the largest function index an instruction can name. A function index is the other
// operand that outgrew its 16-bit slot: operand B holds its low 16 bits and, as a branch target's
// do, its high 6 bits sit above the opcode, which no op that names a function has a target for.
const MaxFunc = 1<<22 - 1

// WideFunc reports whether op names a function by a wide index (FuncAt): OpMakeFunc and
// OpMakeClosure. Python's OpPyMakeFunc names it by operand B alone.
func (op Op) WideFunc() bool { return op == OpMakeFunc || op == OpMakeClosure }

// FuncAt reassembles the function index the instruction at byte offset pc names. Call it only on an
// op that WideFunc reports.
func FuncAt(code []byte, pc int) int {
	w := code[pc : pc+InstrSize]
	return int(w[4]) | int(w[5])<<8 | int(w[1]>>2)<<16
}

// EmitFunc appends an op that WideFunc reports, naming function fn, and returns its index, like Emit.
func (e *Emitter) EmitFunc(op Op, a uint16, fn int, c uint16) int {
	if fn < 0 || fn > MaxFunc {
		panic(fmt.Sprintf("bytecode: function index %d out of range", fn))
	}
	idx := e.Emit(op, a, uint16(fn), c)
	w := e.code[idx*InstrSize:]
	w[1] = w[1]&(OpMask>>8) | byte(fn>>16)<<2
	return idx
}

// FusedRelOp maps a fused compare-and-branch opcode to the plain relational op whose comparison it
// performs (OpJumpIfNotLt -> OpLt, ...) — the VM's slow path and the lowerer's visa mapping key on
// the plain op.
func FusedRelOp(op Op) Op {
	switch op {
	case OpJumpIfNotLt:
		return OpLt
	case OpJumpIfNotLte:
		return OpLte
	case OpJumpIfNotGt:
		return OpGt
	default: // OpJumpIfNotGte
		return OpGte
	}
}

// Emitter accumulates an instruction stream.
type Emitter struct {
	code []byte
}

// Emit appends one instruction and returns its index (not its byte offset).
func (e *Emitter) Emit(op Op, a, b, c uint16) int {
	idx := len(e.code) / InstrSize
	var w [InstrSize]byte
	EncodeInto(w[:], op, a, b, c)
	e.code = append(e.code, w[:]...)
	return idx
}

// EmitJump appends a branch (or OpPushHandler) whose target is already known — a loop back-edge,
// whose destination was emitted earlier. target is an INSTRUCTION INDEX, the unit funcCompiler.here
// returns. Returns the instruction's index, like Emit.
func (e *Emitter) EmitJump(op Op, target int, b, c uint16) int {
	idx := e.Emit(op, 0, b, c)
	encodeTarget(e.code[idx*InstrSize:], target)
	return idx
}

// PatchTarget overwrites the branch target of an already-emitted branch or OpPushHandler, identified
// by the index Emit returned. It is how the compiler backpatches a forward jump: emit the jump with
// a placeholder target, then PatchTarget with the destination's instruction index once that
// instruction is reached. Only the target bytes move, so the opcode and operands B/C survive.
func (e *Emitter) PatchTarget(idx int, target int) {
	encodeTarget(e.code[idx*InstrSize:], target)
}

// PatchOp rewrites an already-emitted instruction's OPCODE in place, keeping its byte position (and
// therefore every jump target and handler PC) exactly where it is. Used to retract an instruction the
// compiler emitted speculatively — rewriting it to OpNop deletes it without shifting anything. The
// operands, including a branch target's high byte, are left exactly as they were.
func (e *Emitter) PatchOp(idx int, op Op) {
	w := e.code[idx*InstrSize:]
	w[0], w[1] = byte(op), w[1]&^(OpMask>>8)|byte(op>>8)&(OpMask>>8)
}

// PatchA rewrites operand A of an already-emitted instruction that is not a branch, identified by
// the index Emit returned.
func (e *Emitter) PatchA(idx int, a uint16) {
	w := e.code[idx*InstrSize:]
	w[2], w[3] = byte(a), byte(a>>8)
}

// Patch rewrites the instruction at idx, kept at its position, to (op, a, b, c).
func (e *Emitter) Patch(idx int, op Op, a, b, c uint16) {
	EncodeInto(e.code[idx*InstrSize:(idx+1)*InstrSize], op, a, b, c)
}

// Len is the number of instructions emitted so far.
func (e *Emitter) Len() int { return len(e.code) / InstrSize }

// Code returns the accumulated instruction bytes.
func (e *Emitter) Code() []byte { return e.code }

// FuncProto describes one function's body within an Artifact. The body is the instruction
// range Code[Entry : Entry+Length]; registers 0..NumRegs-1 are its window, the first
// NumParams of which hold positional parameters.
// PrivateFieldInitKey is the unforgeable property key under which a class stores its instance
// field-initializer closure on the constructor (a hidden PropPrivate entry). The NUL prefix makes it
// uncollidable with any source property name. vm.construct / vm.superCall read it and call the closure
// with the new instance as `this` to run the field initializers (the closure carries the class
// prototype as its [[HomeObject]] for super.x, and the per-evaluation private keys as upvalues).
const PrivateFieldInitKey = "\x00field-init"

// PrivateName is one entry of a class's private environment: the source #name (sans `#`), its
// unforgeable mangled key (the runtime property key of the private element), and whether it names a
// method/accessor (vs a data field). A direct eval inside a class member carries these so `this.#x`
// resolves to the same private element the class installed.
type PrivateName struct {
	Source  string
	Mangled string
	Method  bool
}

// ArgUnmapped marks a formal position in FuncRare.MappedParamSlots that is NOT mapped to its
// arguments index (a duplicate parameter name shadowed by a later one wins the binding, so only the
// last occurrence is mapped). 0xFFFF is never a real register slot.
const ArgUnmapped uint16 = 0xFFFF

// FastForOfRegion is one for-of fast path's throw-close region; see FuncRare.FastForOf.
//
// [Start, End) are instruction indices relative to the function's entry, the unit `fc.here()` returns
// and visa uses for SourcePC. The range covers the loop variable's BINDING and the BODY, and nothing
// else: the length and element reads are the iterator's next() work, and a throw there must not close
// (a broken next() is not closed, per IteratorClose's callers). Holes are sub-ranges where the iterator
// has ALREADY been closed by a static OpForOfFastClose (a break or return sequence), so a throw that
// escapes from one of those -- an outer close's return() throwing, say -- must not close it twice.
type FastForOfRegion struct {
	Start, End uint32
	// Src is the source; Idx is the index of the element being processed for an Array, and the elided
	// MapIterator's [[MapNextIndex]] (OpMapIterNext's answer) for a Map (vm.closeElidedForOfIterator).
	Src, Idx uint16
	Holes    [][2]uint32
}

// Covers reports whether a throw at instruction ip leaves this region with its iterator still open.
func (r FastForOfRegion) Covers(ip uint32) bool {
	if ip < r.Start || ip >= r.End {
		return false
	}
	for _, h := range r.Holes {
		if ip >= h[0] && ip < h[1] {
			return false
		}
	}
	return true
}

// The kinds of FuncProto.MemberInit.
const (
	MemberInitInstance = 1 + iota
	MemberInitStatic
)

type FuncProto struct {
	Name      string // declared name, or the inferred binding name (Named Evaluation) → the function's .name
	NumParams uint16 // positional parameter count
	ArgCount  uint16 // the function's .length: leading params before the first default/rest
	NumRegs   uint16 // register-window size (params + temporaries)
	Entry     uint32 // byte offset of the first instruction in Code
	Length    uint32 // byte length of the body
	// UsesArguments marks a function whose body references `arguments`; the caller materializes
	// the actual-argument array into register ArgumentsReg at entry (only then — most functions
	// pay nothing).
	UsesArguments bool
	ArgumentsReg  uint16
	// MappedArgs marks a function whose `arguments` object is MAPPED (a sloppy, non-arrow function
	// with a simple parameter list that references `arguments`): arguments[i] aliases the i-th
	// formal parameter's binding. MappedParamSlots[i] is the register slot of formal position i, or
	// ArgUnmapped when that position is unmapped (a duplicate name shadowed by a later parameter).
	// The caller boxes those slots and shares each box with the matching index (CreateMappedArgumentsObject);
	// the compiler suppresses the prologue OpBoxLocal for them so the box is created exactly once.
	MappedArgs bool

	// ArgsLengthOnly marks a function whose EVERY reference to `arguments` is `arguments.length`
	// (compiler.argumentsLengthOnly). Such a callee never observes the arguments OBJECT, so the bind
	// paths put the ARGUMENT COUNT in ArgumentsReg as a Number instead of building one, and the
	// compiler reads that slot directly for `arguments.length`. UsesArguments stays true -- the slot
	// is still filled, just with a different thing in it.
	ArgsLengthOnly bool

	// SimpleParams marks a function whose parameter list is SIMPLE (no default, rest, or destructuring
	// parameter). It is NOT the same predicate as MappedArgs, which additionally requires sloppy mode,
	// a non-arrow non-method function, at least one parameter, and a reference to `arguments`. The
	// arguments object is UNMAPPED — and so carries the %ThrowTypeError% poison for `callee`/`caller`
	// rather than the function — exactly when `Strict || !SimpleParams`.
	SimpleParams bool
	// UsesSuper marks a function whose body references `super` (a class constructor with super(),
	// or a method with super.x). Such a function gets two extra call-frame metadata slots — the
	// running function value (so super resolves its [[HomeObject]] and super-constructor) and the
	// new.target — written by the caller at entry. Most functions are not UsesSuper and pay nothing.
	UsesSuper bool
	// UsesNewTarget marks a function whose body references new.target. Like UsesSuper it makes the
	// frame reserve the metadata slots (so the caller can write new.target there); a function may use
	// new.target without super (an ordinary function checking how it was invoked).
	UsesNewTarget bool
	// DerivedCtor marks the constructor of a class with `extends`: its `this` is created by super()
	// (it starts uninitialized — a TDZ) rather than allocated up front. A base constructor (and any
	// ordinary function used with `new`) gets its `this` created before the body runs.
	DerivedCtor bool
	// IsClassCtor marks any class constructor (base or derived). A class constructor has no [[Call]]
	// behavior — invoking it without `new` (new.target undefined) is a TypeError thrown at the call
	// boundary, before the body runs. Construction (`new`, super(), bound-construct) is unaffected.
	IsClassCtor bool
	// MemberInit marks a class's member initializer, the function its instance fields, or its static
	// fields and blocks, run in (V8's kClassMembersInitializerFunction and
	// kClassStaticInitializerFunction): MemberInitInstance or MemberInitStatic. Its Name is its class's
	// own name, as V8's is: "" for a class expression without one.
	MemberInit uint8
	// FieldInit, when non-zero, is 1 + the FuncProto index of a class constructor's synthesized
	// instance-field-initializer function: super() invokes it (with this = the new instance) after
	// binding this in a derived class, so its fields initialize after super() returns; a base class's
	// body calls it first (FieldInitsInBody). 0 = none.
	FieldInit uint32
	// FieldInitsInBody marks a base class constructor whose body starts by calling its class's
	// field-init closure (InitializeInstanceElements), so that [[Construct]] is a [[Call]] with the
	// new object as this: construct does not run the closure itself.
	FieldInitsInBody bool
	// DerivedThisBoxReg, when non-zero, is 1 + the register of a derived constructor's `this` box (the
	// boxed binding it exposes to nested arrows). For such a constructor `this` is canonical in the box —
	// super() (direct or from an arrow via OpSuperCallT) binds it — so [[Construct]] reads the final
	// `this` from the box rather than the frame slot. 0 = no box (the frame slot is canonical).
	DerivedThisBoxReg uint16
	// HasRest marks a function with a rest parameter (`function f(a, ...rest)`). NumParams counts only
	// the fixed params; the caller materializes an array of the arguments at index NumParams onward
	// into register RestReg at entry (like UsesArguments, but the tail rather than all of them).
	HasRest bool
	RestReg uint16
	// IsGenerator marks a `function*` (or generator method). Calling it does not run the body — it
	// allocates a generator object whose .next() resumes a parked heap frame over this code; `yield`
	// emits OpYield. See vm/generator.go.
	IsGenerator bool
	// IsAsync marks an `async function`. Calling it parks a heap frame (like a generator), returns a
	// result Promise, and drives the frame to the next `await` (compiled to OpYield) via the microtask
	// queue. See vm/promise.go.
	IsAsync bool
	// NoPrototype marks a function kind that does not get an own `.prototype` property: an arrow, or a
	// concise method / getter / setter. (A generator method keeps its prototype — newFunction gates this
	// on !IsGenerator; async functions are already prototype-less via IsAsync.)
	NoPrototype bool
	// Strict marks a function compiled in strict mode (a `"use strict"` directive on it or any enclosing
	// scope, or — for class bodies — implicitly). The VM consults it where strict and sloppy diverge;
	// currently: a failed property [[Set]] throws a TypeError instead of being silently ignored.
	Strict bool
	// Upvalues describes a closure's free variables — each sourced from the DEFINING frame when the
	// closure is built (OpMakeClosure): a parent local box (the parent's R[Index], a captured-local slot
	// the parent boxed at entry via OpBoxLocal) or the parent's own upvalue[Index] (transitive capture).
	// A free-variable read/write in the body compiles to OpGetUpval/OpSetUpval i.
	Upvalues []UpvalSource
	// UsesContext marks a closure built with a context (docs/72): OpMakeClosure stores the building
	// scope's context at its FuncUpvalsOff in place of an upvalue array (Upvalues is then empty), and
	// the body reads it with OpLoadClosureCtx. Needs the funcObj slot.
	UsesContext bool
	// SourceText is the function's exact source slice — Function.prototype.toString's [[SourceText]].
	// Empty for the top-level <main>. A .warp stores it as a reference into Artifact.Source when it is
	// a slice of it.
	SourceText string
	// StartPos is where V8 starts the function (SharedFunctionInfo::StartPosition), a 1-based byte
	// offset into Artifact.Source: its parameter list's opening parenthesis, an arrow function's first
	// token, a class's constructor's, or the class keyword of one with none. 0 for the top-level
	// <main>, which starts at the source's start.
	StartPos uint32
	// UnitUp is the unit the function was compiled in: 0 the program, i > 0 the function Funcs[i-1],
	// i < 0 the spliced body Artifact.SpliceUnits[-i-1]. A stack trace names an unnamed function
	// after the unit's name, as V8's FuncNameInferrer does (Artifact.Parse).
	UnitUp int32
	// Positions is the function's pc→source-position side table, for stack traces only: PosEntry rows
	// ascending by IP, each saying the instructions from IP up to the next row were compiled from
	// source position Pos (a 1-based byte offset into Artifact.Source), kept as EncodePositions writes
	// them. Nothing on any execution path reads it; an Error's construction does, once per frame it
	// reports, through PosAt.
	Positions []byte
	// EnvRole marks how a function participates in the direct-eval Environment Record chain.
	// EnvNone (default) = register/box fast path, nothing emitted. EnvResolved = the eval's
	// VarEnv-owner subtree: resolves its own declared bindings AND free names through env records.
	// EnvExpose = a lexical ancestor: keeps fast own-access but allocates a name->box env record so
	// descendants/eval resolve up through it. EnvShapeIdx indexes
	// Artifact.EnvShapes for this function's top scope.
	EnvRole     uint8
	EnvShapeIdx uint32
	// SuperPropOK / SuperCallOK record this function's static `super` context, for a direct eval in its
	// body: a `super.x` in eval code is a SyntaxError unless SuperPropOK (the function is a method /
	// accessor / constructor), and a `super(...)` is one unless SuperCallOK (a derived constructor).
	// Arrows inherit both from their enclosing non-arrow function (super is lexical).
	SuperPropOK bool
	SuperCallOK bool
	// NewTargetOK records whether new.target is legal in a direct eval in this function's body — true for
	// any non-arrow function (arrows inherit it), false at the program top level. A `new.target` in eval
	// code is a SyntaxError when false.
	NewTargetOK bool
	// ArgumentsForbidden records that this function is a class field initializer (or a static block):
	// `arguments` is not bound there, so a direct eval whose StatementList contains an `arguments`
	// reference is a SyntaxError (the ContainsArguments early error inside an initializer). Arrows
	// inherit it (arguments is lexical); an ordinary nested function clears it (it binds its own).
	ArgumentsForbidden bool
	// TopLevelEval marks a program <main> that directly owns a top-level `eval(...)` call (not inside a
	// nested function). Such a <main> gets the env-record frame slots (lexEnv/varEnv) holding the realm's
	// Global Environment Record, so the top-level eval runs as a real DIRECT eval — inheriting the caller's
	// strictness and using the global env as its variable environment. The <main> itself is NOT EnvResolved
	// (its own names stay OpGetGlobal/OpSetGlobal); only OpDirectEval reads these slots.
	TopLevelEval bool
	// BodyVarShapeIdx indexes Artifact.EnvShapes for a split-parameter env-mode function's body variable
	// environment (FDI bodyVarEnv): the body's var/function-declaration names. 0 = none (no split, or no
	// body var declarations). When set, OpEnterBodyEnv allocates that env so a body `var x` is a binding
	// distinct from a same-named one in the function env (where a param-default eval / a captured nested
	// arrow sees it). EnvShapeIdx then holds the function env's PARAMETER bindings only.
	BodyVarShapeIdx uint32
	// Rare holds what few functions have, nil for the rest.
	Rare *FuncRare
}

// FuncRare is the part of a FuncProto few functions have, kept apart so that the rest pay a pointer
// for it rather than its slices and strings.
type FuncRare struct {
	// FastForOf lists this function's for-of FAST-PATH regions: bytecode ranges whose array iterator the
	// compiler elided (OpForOfFastGuard), and the two registers that stand in for it. A THROW out of such a
	// region must still run IteratorClose once a `return` has become reachable (the sticky
	// ObjIterReturnDefined latch), and a throw is not a static edge the compiler can put an
	// OpForOfFastClose on -- so the unwinder reads this table instead. Empty for most functions.
	FastForOf []FastForOfRegion
	// MappedParamSlots is the register slot of each formal position of a MappedArgs function.
	MappedParamSlots []uint16
	// SelfName, when non-empty, is a named function expression's own name, bound (to the function
	// itself, via OpLoadFuncObj) as a local at entry so the body can reference it. Needs the funcObj slot.
	SelfName string
	// PrivateNames is the enclosing class private environment visible to a direct eval in this function
	// (class members + nested eval-owners): each #name with its unforgeable mangled key, so the eval can
	// resolve `this.#x` to the same private element. Only set on env-resolved (eval-owner) functions
	// lexically inside a class; nil otherwise.
	PrivateNames []PrivateName
	// Inlines are the calls the compiler inlined into this function, for stack traces only.
	Inlines []InlineRun
	// HoleNames names the binding each instruction that can find a let, const or class binding in its
	// dead zone (an OpGetBox, OpGetUpval or OpSetUpval) reads or writes, for the ReferenceError it then
	// throws, as V8's ThrowReferenceErrorIfHole carries the name: rows of an instruction index and the
	// name's constant index, kept as EncodePositions writes them. The name "this" is a derived
	// constructor's `this` before super().
	HoleNames []byte
	// EvalPositions gives each direct eval (an OpDirectEval or OpDirectEvalSpread) the position of
	// V8's ResolvePossiblyDirectEval, the call before the eval's own that checks and compiles its
	// source, which a throw there reports: rows of an instruction index and a source position, kept as
	// EncodePositions writes them.
	EvalPositions []byte
	// ThisUpval is 1 + the upvalue an arrow's super references find `this` in: the box of the
	// enclosing function's that it captures, as the arrow's own frame holds the receiver it was
	// called with. 0 for an arrow with no super reference, and for any other function.
	ThisUpval uint16
	// CapturedParams are the formal positions of a simple parameter list that a nested function or
	// class names, spliced or not: V8 keeps those parameters in a context, so a frame's own slot keeps
	// the value passed (a sloppy function's legacy arguments show it).
	CapturedParams []uint16
}

// LegacyAccessors reports whether f's functions have their own legacy arguments and caller, which
// show each parameter's current value while the function runs: a sloppy ordinary function's.
func (f *FuncProto) LegacyAccessors() bool {
	return !f.Strict && !f.NoPrototype && !f.IsGenerator && !f.IsAsync && !f.IsClassCtor
}

// HoleName is the constant index of the name FuncRare.HoleNames gives the instruction at ip.
func (f *FuncProto) HoleName(ip int) (uint16, bool) {
	if f.Rare == nil {
		return 0, false
	}
	k, ok := rowAt(f.Rare.HoleNames, ip)
	return uint16(k), ok
}

// EvalPos is the position FuncRare.EvalPositions gives the direct eval at ip.
func (f *FuncProto) EvalPos(ip int) (uint32, bool) {
	if f.Rare == nil {
		return 0, false
	}
	pos, ok := rowAt(f.Rare.EvalPositions, ip)
	return uint32(pos), ok
}

// rowAt is the value the rows b, as EncodePositions writes them, give instruction ip, false when
// none is for ip.
func rowAt(b []byte, ip int) (int64, bool) {
	var at uint32
	var v int64
	for len(b) > 0 {
		dip, dv, rest, whole := posRow(b)
		if !whole {
			break
		}
		if at += uint32(dip); int(at) > ip {
			break
		}
		if v += dv; int(at) == ip {
			return v, true
		}
		b = rest
	}
	return 0, false
}

// FastForOf is f's for-of fast-path regions (FuncRare.FastForOf).
func (f *FuncProto) FastForOf() []FastForOfRegion {
	if f.Rare == nil {
		return nil
	}
	return f.Rare.FastForOf
}

// InlineRun is the instructions [Start, End) a function runs in place of a call it inlined, made at
// source position Pos (a PosEntry.Pos): an Array.prototype method's loop (Method, an ArrayMethod id),
// the global builtin named Callee called as a function (a fold of String(x)), or, Spliced, the body of
// the function named Callee. Runs nest, as the calls do: a stack trace at an instruction shows a frame
// for each run holding it, innermost first -- the callee's, or the builtin's (V8's "at Array.map
// (<anonymous>)") -- above the function's own, each frame at the position of the call the next run in
// makes. A Framed run is a call the inliner spliced with its call frame kept: the callee's this,
// function object and Argc arguments stay in registers Base, Base+1 and Base+2 on while its body runs
// (the parameters, which the body writes in place, among them), so the activation can be read as a
// frame's (its function, its legacy arguments). A spliced run's callee is Proto, 1 + the index of its
// FuncProto when it was compiled too (0 when not), which V8 starts at StartPos (FuncProto.StartPos's).
type InlineRun struct {
	Start, End uint32
	Pos        uint32
	Method     uint16 // NoArrayMethod for a spliced call
	Spliced    bool
	Callee     string
	Framed     bool
	Base, Argc uint16
	Proto      uint32
	StartPos   uint32
}

// NoArrayMethod is the InlineRun.Method of a run that is no Array.prototype method's.
const NoArrayMethod = NumArrayMethods

// The builtins an InlineRun's Callee names when it is neither an Array method nor spliced.
const (
	InlineString        = "String"
	InlineNumber        = "Number"
	InlineArrayIterNext = "%ArrayIteratorPrototype%.next" // a for-of step over an array, the iterator elided
)

// Inlines is f's inlined calls (FuncRare.Inlines).
func (f *FuncProto) Inlines() []InlineRun {
	if f.Rare == nil {
		return nil
	}
	return f.Rare.Inlines
}

// MappedParamSlots is f's mapped parameter registers (FuncRare.MappedParamSlots).
func (f *FuncProto) MappedParamSlots() []uint16 {
	if f.Rare == nil {
		return nil
	}
	return f.Rare.MappedParamSlots
}

// CapturedParams is f's captured formal positions (FuncRare.CapturedParams).
func (f *FuncProto) CapturedParams() []uint16 {
	if f.Rare == nil {
		return nil
	}
	return f.Rare.CapturedParams
}

// SelfName is f's own name as a named function expression (FuncRare.SelfName).
func (f *FuncProto) SelfName() string {
	if f.Rare == nil {
		return ""
	}
	return f.Rare.SelfName
}

// PrivateNames is the class private environment a direct eval in f sees (FuncRare.PrivateNames).
func (f *FuncProto) PrivateNames() []PrivateName {
	if f.Rare == nil {
		return nil
	}
	return f.Rare.PrivateNames
}

// HasEnvSlots reports whether a JavaScript frame of f allocates the lexEnv and varEnv metadata slots
// (NumRegs+4, +5): f takes part in direct eval's environment records.
func (f *FuncProto) HasEnvSlots() bool { return f.EnvRole != EnvNone || f.TopLevelEval }

// HasNewTargetSlot reports whether a JavaScript frame of f allocates the new.target metadata slot
// (NumRegs+3). The offsets are fixed, so the environments imply it.
func (f *FuncProto) HasNewTargetSlot() bool {
	return f.UsesSuper || len(f.Upvalues) > 0 || f.UsesContext || f.SelfName() != "" || f.UsesNewTarget || !f.Strict || f.HasEnvSlots()
}

// JSMetaSlots is how many metadata slots a JavaScript frame of f keeps past its registers: the call
// record, `this` and the running function, as every frame has, and what HasNewTargetSlot and
// HasEnvSlots add.
func (f *FuncProto) JSMetaSlots() uint16 {
	switch {
	case f.HasEnvSlots():
		return 6
	case f.HasNewTargetSlot():
		return 4
	}
	return 3
}

// PosEntry is one row of FuncProto.Positions: IP is an instruction index relative to the function's
// entry (the unit fc.here() and visa's SourcePC use), Pos the source position (1-based byte offset
// into Artifact.Source) of the construct compiled there.
type PosEntry struct {
	IP  uint32
	Pos uint32
}

// EncodePositions packs rows, ascending by IP, as each row's IP less the last's, unsigned, then its
// Pos less the last's, zigzagged, both as varints, the way V8 packs its source position tables: a
// row is a byte or two of each rather than eight, and the table is made at its exact size.
func EncodePositions(rows []PosEntry) []byte {
	if len(rows) == 0 {
		return nil
	}
	n := 0
	var ip, pos uint32
	for _, r := range rows {
		n += uvarintLen(uint64(r.IP-ip)) + uvarintLen(zigzag(int64(r.Pos)-int64(pos)))
		ip, pos = r.IP, r.Pos
	}
	b := make([]byte, 0, n)
	ip, pos = 0, 0
	for _, r := range rows {
		b = binary.AppendUvarint(b, uint64(r.IP-ip))
		b = binary.AppendVarint(b, int64(r.Pos)-int64(pos))
		ip, pos = r.IP, r.Pos
	}
	return b
}

// uvarintLen is the length of x as binary.AppendUvarint writes it.
func uvarintLen(x uint64) int { return (bits.Len64(x|1) + 6) / 7 }

// zigzag is x as binary.AppendVarint maps it before writing it as a uvarint.
func zigzag(x int64) uint64 {
	ux := uint64(x) << 1
	if x < 0 {
		ux = ^ux
	}
	return ux
}

// PosAt returns the source position the instruction at ip was compiled from: the last row at or
// before ip. ok is false when no row covers it. Like V8's, the table is read from its start.
func (f *FuncProto) PosAt(ip int) (pos uint32, ok bool) {
	var at uint32
	for b := f.Positions; len(b) > 0; {
		dip, dpos, rest, whole := posRow(b)
		if !whole {
			break
		}
		if at += uint32(dip); int(at) > ip {
			break
		}
		pos, ok, b = uint32(int64(pos)+dpos), true, rest
	}
	return pos, ok
}

// FirstPos is the source position of the table's first row, false when it has none.
func (f *FuncProto) FirstPos() (uint32, bool) {
	_, d, _, ok := posRow(f.Positions)
	return uint32(d), ok
}

// posRow decodes the row b starts with and returns what follows it, false when b does not start with
// a whole row: a varint cut short or one too long for 64 bits, which only a corrupt file holds.
func posRow(b []byte) (dip uint64, dpos int64, rest []byte, ok bool) {
	dip, n := binary.Uvarint(b)
	if n <= 0 {
		return 0, 0, nil, false
	}
	dpos, m := binary.Varint(b[n:])
	if m <= 0 {
		return 0, 0, nil, false
	}
	return dip, dpos, b[n+m:], true
}

// EnvRole values for FuncProto.EnvRole.
const (
	EnvNone     uint8 = 0 // fast path: register/box/upvalue resolution
	EnvResolved uint8 = 1 // eval's VarEnv-owner subtree: own declared + free names via env records
	EnvExpose   uint8 = 2 // lexical ancestor: fast own-access + a name->box env record for descendants
)

// EnvShape is the immutable, compile-time description of one lexical scope's declarative bindings,
// shared across every activation of that scope (a per-activation TagEnv cell points back at it). The
// direct-eval subsystem looks an eval-referenced name up here to find its static slot index. Names
// holds Strings-pool INDICES (not live VM heap refs — those don't exist until load), resolved to
// interned name refs per-VM at load time. Data model only in the current step; the compiler emits
// these and the VM resolves+consults them in later steps of the env-record rollout.
type EnvShape struct {
	Names []uint32 // per static slot: Strings-pool index of the binding name
	Attrs []uint8  // per static slot: EnvAttr* bits (binding kind + mutability + deletability)
	Regs  []uint16 // per static slot: the function register the binding occupies (OpEnvPublish reads its box)
	Kind  uint8    // mirrors value.EnvDeclarative / EnvFunction / EnvObject / EnvGlobal
}

// EnvAttr* are the per-slot binding-metadata bits packed into EnvShape.Attrs.
const (
	EnvAttrKindMask  uint8 = 0b0000_0111 // binding kind: var/let/const/function/param/catch
	EnvAttrMutable   uint8 = 0b0000_1000 // assignable after initialization (let/var/param; not const)
	EnvAttrDeletable uint8 = 0b0001_0000 // deletable (a sloppy direct-eval-introduced var); normally 0
	// EnvAttrFnName marks the named-function-expression self-binding: immutable like a const, but a
	// SLOPPY assignment to it is silently ignored (a strict one throws), unlike a const which always
	// throws. Published so a (possibly eval'd) reference can resolve it, while a write is a no-op/throw.
	EnvAttrFnName uint8 = 0b0010_0000
)

// SetEnvVarEnv is OpSetEnvName's C operand for a store that must target the running context's
// VariableEnvironment instead of resolving up the LEXICAL chain. Annex B B.3.2.3's block-function copy
// is the only such store: "Let genv be the running execution context's VariableEnvironment … Perform
// genv.SetMutableBinding(F, fobj, false)". A chain walk cannot express it — the walk starts at the block
// Environment Record, which binds the very same name (the block-local function), so it would write the
// block binding back onto itself and never reach the eval's var environment.
const SetEnvVarEnv uint16 = 1

// UpvalSource tells OpMakeClosure where a closure's i-th upvalue box comes from in the frame that
// builds it: the parent's local register (a boxed captured local) when FromParentLocal, otherwise the
// parent's own upvalue array (transitive capture through an intermediate function). ByValue (with
// FromParentLocal) marks a by-value capture: the register holds the binding's VALUE, never written
// after the closure is born, and the birth boxes a copy of it for this closure alone.
type UpvalSource struct {
	FromParentLocal bool
	Index           uint16
	ByValue         bool
}

// PyFunc is a Python function's signature: its parameter names in register order (positional-only,
// positional-or-keyword, keyword-only, then the *args and **kwargs names when present), and the
// defaults that are compile-time constants, as constant-pool indexes (-1 where a keyword-only
// parameter has none).
type PyFunc struct {
	Params     []string
	PosOnly    uint16
	KwOnly     uint16
	VarArgs    bool
	VarKw      bool
	Defaults   []int32
	KwDefaults []int32
	// Frees counts the function's free variables; the binder puts its closure's cells tuple in
	// register ClosureReg (docs/56 §7.6).
	Frees      uint16
	ClosureReg uint16
	// Generator marks a function containing yield: calling it makes a generator (docs/56 §7.9).
	Generator bool
	// Coroutine marks an async function: calling it makes a coroutine (docs/56 §7.18).
	Coroutine bool
	// Doc is the function's docstring, when HasDoc (docs/56 §7.19).
	Doc    string
	HasDoc bool
	// Locals names each register that holds a local ("" for the rest) and FreeNames the closure's
	// cells in order, for locals(), vars() and dir(); Introspects marks a function that names one
	// of them, which keeps it on the interpreter (docs/56 §7.23).
	Locals      []string
	FreeNames   []string
	Introspects bool
	// CompLocals name the registers an inlined comprehension's targets live in while its
	// instructions run, which locals() inside it shows (PEP 709).
	CompLocals []CompLocal
	// Module, set on a Python module's module function, is the name it is imported by; the module
	// functions in order are the module indexes. ModuleOf is 1 + the index of the module whose code
	// a function is, 0 for the program's own: its global ops then read that module's dict
	// (docs/56 §7.25).
	Module   string
	ModuleOf uint16
	// Lines maps instructions to source lines (IP to line, as Positions does to offsets; line 0 is
	// none of their own, the line run before, and NoLine none at all) and
	// FirstLine is the def's line; File names a module function's file and Source holds a module's
	// text when the frozen stdlib does not; Handlers are the except clauses' pc ranges, for
	// tracebacks and sys.exc_info (docs/56 §7.38).
	Lines []PosEntry
	// Spans maps instructions to the source byte range of the node each comes from, as Lines does
	// to lines; Start -1 for none. A traceback's carets and co_positions read it (PEP 657).
	Spans     []SpanEntry
	FirstLine uint32
	File      string
	Source    string
	Handlers  []HandlerRange
	// Package marks a module function whose module is a package, its __init__ (docs/56 §7.39).
	Package bool
	// Loops are the for loops' instructions that run holding the loop's iterator, and Stmts the
	// instructions statements start at, sorted: what a jump of a frame's f_lineno checks.
	Loops []LoopRange
	Stmts []uint32
	// LiveRegs bounds, for each instruction, the registers that can hold a live value while it runs:
	// the compiler allocates temporaries stack-like, so every register at or above the bound is a
	// dead temporary there, and the collector does not keep what it holds (docs/56 §7.45).
	LiveRegs []uint16
}

// SpanEntry is the source range [Start, End) of the instructions from IP on.
type SpanEntry struct {
	IP         uint32
	Start, End int32
}

// CompLocal is an inlined comprehension's target Name, in register Reg over instructions [Lo, Hi).
type CompLocal struct {
	Reg    uint16
	Name   string
	Lo, Hi uint32
}

// NoLine is the Lines row line of instructions that have no line, nor take one from the code run
// before them (CPython's NO_LOCATION code where it cannot propagate one).
const NoLine = 1<<32 - 1

// LoopRange is a for loop's instructions [Lo, Hi): its test, body and step.
type LoopRange struct {
	Lo, Hi uint32
}

// HandlerRange is an except clause list's instructions [Lo, Hi) and the register its exception is in.
type HandlerRange struct {
	Lo, Hi uint32
	Reg    uint16
}

// Artifact is the compiled form of a whole program: one shared Code stream, one shared
// constant pool, the function table, and the string-literal pool. Later slices add the
// name/template pools and the per-function virtual machine code.
//
// A string literal compiles to a value.StringConst placeholder in Constants that indexes
// Strings; the loader resolves each placeholder to a live heap string once a Memory exists
// (the bytes can't be a heap Ref at compile time). Strings therefore travels with the
// artifact so the loader has the bytes to allocate.
// TemplateSite holds one tagged-template literal's cooked + raw string segments (len(Cooked) ==
// len(Raw) == substitutions+1). OpTemplateObject builds — and the realm caches per site — the frozen
// template object (the `strings` array with its frozen `.raw`) handed to the tag function.
type TemplateSite struct {
	Cooked []string
	Raw    []string
	// CookedValid[i] is false when cooked segment i has an invalid escape → its array element is
	// undefined (a nil slice means all-valid, the common case). Raw segments are always present.
	CookedValid []bool
}

// ConcatSite holds one untagged-template literal's N+1 literal segments as constant-pool indices
// (each a value.StringConst placeholder resolved to a heap string by the loader, exactly like a
// string literal). The N substitutions are ToString'd at runtime and passed in registers, so they
// are NOT stored here; N == len(SegConsts)-1. OpConcatTemplate's operand B indexes Concats.
type ConcatSite struct {
	SegConsts []uint16
}

// ParseSpec is how a program's source was parsed (ast.ParseSpec): Kind is an ast.SourceKind,
// Without an ast.Syntax.
type ParseSpec struct {
	Kind       uint8
	StrictEval bool
	Without    uint8
	Eager      bool
	Params     []string
	Extensions int32
}

// SpliceUnit is a spliced body's unit (Artifact.SpliceUnits): the name of the function it is, its
// source text's offset in Artifact.Source (-1 for none), and the unit it was spliced into
// (FuncProto.UnitUp).
type SpliceUnit struct {
	Name string
	At   int32
	Up   int32
}

type Artifact struct {
	Lang      Lang
	Code      []byte
	Constants []value.Value
	// WideConstants are the constants past those an operand reaches, of a program with that many,
	// which only OpLoadWideConst loads. The runtime holds them past the runtime cells (WideConstBase).
	WideConstants []value.Value
	Funcs         []FuncProto
	Strings       []string
	// SourceName and Source are the name the program was parsed under and its text, for stack traces
	// (FuncProto.Positions are offsets into Source) and the functions' [[SourceText]].
	SourceName string
	Source     string
	// SourceURL and SourceMappingURL are the source's magic comments (ast.SourceInfo): a stack trace
	// names the code by SourceURL when it has one, and an eval's origin is it.
	SourceURL, SourceMappingURL string
	// Parse is how Source was parsed, which a stack trace repeats to name the unnamed functions it
	// shows (V8's FuncNameInferrer: parser.InferNames).
	Parse ParseSpec
	// SpliceUnits are the bodies the compiler spliced in from functions it compiled nowhere else: the
	// units of the functions compiled inside them (FuncProto.UnitUp).
	SpliceUnits []SpliceUnit
	// MentionsTypedArrays: the string pool names a TypedArray, ArrayBuffer or DataView constructor. It
	// gates the lowering's typed-array read arm, which every index-read site would otherwise carry.
	MentionsTypedArrays bool
	// Templates is one entry per tagged-template SITE; OpTemplateObject's operand B indexes it.
	Templates []TemplateSite
	// Concats is one entry per UNtagged-template SITE; OpConcatTemplate's operand B indexes it.
	Concats []ConcatSite
	// BigInts is the BigInt-literal pool: each entry is a value's decimal string. A KindBigIntConst
	// constant carries an index into it; the loader materializes a TagBigInt cell (like Strings).
	BigInts []string
	// PyFuncs holds each Python function's signature (docs/56 §7.5), index-parallel to Funcs; nil for
	// a JavaScript artifact.
	PyFuncs []PyFunc
	// GlobalVars are the script-level `var` names (global bindings). The loader pre-creates
	// each as an undefined property of the global object (CreateGlobalVarBinding: an existing
	// property is left alone) and seeds the unit's global box cache with each one's box, so the
	// lowered gen-guarded access hits from the first read or write. See vm.seedGlobalCache.
	GlobalVars []string
	// GlobalLexicals are the script-level lexical names (let/const/class) and GlobalFuncs the
	// script-level function-declaration names. They are NOT pre-created like GlobalVars; the loader
	// uses them only for the GlobalDeclarationInstantiation early-error check (a redeclaration of an
	// existing global binding, or a lexical over a non-configurable global property, is a SyntaxError;
	// a function over a non-configurable non-data global is a TypeError) before any binding is created.
	GlobalLexicals []string
	GlobalFuncs    []string
	// EvalVarNames / EvalFuncNames are a direct-eval unit's (CompileEvalEnv) top-level var and function
	// declaration names — the EvalDeclarationInstantiation list the VM creates in the CALLER's variable
	// environment before running the eval. They are kept separate from GlobalVars/GlobalFuncs (which stay
	// empty for a direct-eval unit) precisely so the loader does NOT pre-create them as globals.
	EvalVarNames  []string
	EvalFuncNames []string
	// EvalAnnexBNames are a direct-eval unit's Annex B B.3.2.3 block-function names: sloppy block-level
	// function declarations whose var binding is created in the caller's variable environment alongside
	// EvalVarNames. Separate because they are NOT VarDeclaredNames of the eval body, so they must be
	// left out of EvalDeclarationInstantiation's step-3 conflict walk (an intervening `let` of the same
	// name silently wins instead of throwing a redeclaration SyntaxError) and out of the global-var-env
	// early errors. Empty unless the eval body has an Annex-B-eligible block function.
	EvalAnnexBNames []string
	// ModuleRecord is the static module metadata (the spec's [[RequestedModules]] + Import/Export
	// entries), populated by CompileModule from the AST and nil for non-module artifacts. The VM's
	// module Link phase walks it to resolve imports/exports, allocate per-binding boxes, and detect
	// ambiguous/circular exports. In-memory only (not serialized to .warp yet).
	ModuleRecord *ModuleRecord
	// EnvShapes are the per-scope Environment Record descriptions for the direct-eval subsystem: an
	// env-mode function's FuncProto.EnvShapeIdx indexes this slice for its top (var) scope's static
	// bindings. Empty unless the program contains a function-scoped direct eval (the only thing that
	// turns on env mode); index 0 is the empty/no-shape sentinel. The loader interns each shape's name
	// indices to per-VM name refs (see module.envShapes). Resolved at load, like Strings/Constants.
	EnvShapes []EnvShape
	// LowerFnBase is a LOWERING input, never set on a loaded artifact and never serialized: the flat
	// function id of Funcs[0] in the one VM a per-registration lowering is made for (an imported ES
	// module's, vm.registerLoadedModule, which hands the lowerer a shallow copy carrying it). Nonzero
	// means the lowered code bakes FLAT function ids (the function-birth target, the inliner's
	// exact-target guard, OpFuncIs) instead of unit-local indices, so its progs are not
	// UnitLocalFnIdx. Zero is the main program (flat == local) and a process-shared eval unit
	// (unit-local, declined for any unit based above 0).
	LowerFnBase uint32
}

// ModuleRecord holds a module's static link metadata, mirroring the spec's Source Text Module Record
// fields. Names are JS identifier strings (or "*" for a namespace import / star-namespace re-export,
// "default" for the default import/export). See Artifact.ModuleRecord.
type ModuleRecord struct {
	Requested       []string         // [[RequestedModules]] — dedup'd specifiers in source order
	Imports         []ModuleImport   // [[ImportEntries]]
	LocalExports    []ModuleExport   // exports of a local binding: {Exported, Local}
	IndirectExports []ModuleReexport // `export {a as b} from "m"` and `export * as ns from "m"` (Import="*")
	StarExports     []string         // `export * from "m"` (contributes no single name)
	// RequestAttrs is a request's import attributes (its `with { ... }` clause), keyed by the SAME
	// specifier string that appears in Requested/Imports/IndirectExports/StarExports — absent (nil map
	// entry) means no attributes were given, i.e. an ordinary JS module request. Only a static request's
	// attributes live here (they are compile-time-known literals); a dynamic import()'s attributes are a
	// runtime value threaded separately (see vm.evaluateImportCall). Two static requests for the exact
	// same specifier text with DIFFERENT attributes are a corpus-unexercised edge this map does not
	// disambiguate (last one written wins) — see the compiler's request() in buildModuleRecord.
	RequestAttrs map[string]ImportAttrs
	// SourceClass is the [[ModuleSourceClassName]] of this module record's [[ModuleSource]], and empty
	// for the ordinary case: a Source Text Module Record's [[ModuleSource]] is always empty, so
	// `import source x from "m"` on one is a SyntaxError (GetModuleSource). A HOST that hands the
	// resolver a module record of some other kind — a WebAssembly Module Record, or the synthetic module
	// test262 resolves the `<module source>` specifier to — sets this to the class name that record's
	// module source reports through %AbstractModuleSource%.prototype[@@toStringTag]. Nothing the
	// compiler produces ever sets it; it exists so the resolver can say "this module HAS a source phase
	// representation" without a second channel alongside the artifact.
	SourceClass string
}

// ImportAttrs is a resolved import-attributes bag ("with { ... }" or a dynamic import()'s options
// bag): attribute key -> value. Both key and value are always strings — the WithClause grammar requires
// a StringLiteral on both sides for a static import, and the VM's runtime read of a dynamic import()'s
// options enforces the same shape. A nil/empty map means no attributes were given.
type ImportAttrs map[string]string

// ModuleImport is one [[ImportEntry]]: bind the source module's `Import` export to local name `Local`.
// Import is "*" for `import * as ns`, "default" for `import d`, else the named export.
type ModuleImport struct {
	Source, Import, Local string
	Pos, End              int32 // where the import names Import (ast.Pos) and where that ends, for a link error
}

// ModuleExport is one local export: the local binding `Local` surfaced under name `Exported`.
type ModuleExport struct{ Exported, Local string }

// ModuleReexport is a re-export pulling from another module: surface `Source`'s export `Import` under
// name `Exported` (Import="*" means the whole source namespace, for `export * as ns from`;
// Import=ImportNameSource means the source module's [[ModuleSource]], for `import source x` +
// `export {x}`).
type ModuleReexport struct {
	Exported, Source, Import string
	Pos, End                 int32 // where it names Import (ast.Pos) and where that ends, for a link error
}

// ImportNameSource is the spec's ~source~ [[ImportName]] / ~source~ ResolvedBinding [[BindingName]]:
// the binding is the requested module's [[ModuleSource]], not one of its exports. It is spelled as a
// name no IdentifierName can be, alongside the existing "*" for ~namespace-object~.
const ImportNameSource = "*source*"

// GlobalObjConst is the constant-pool index at which the runtime publishes the global
// object's ref when loading this artifact: immediately past the artifact's own constants.
// The VM appends the live ref there at load (vm.load), and the lowering reads the global
// object via OpStrConst at this index (compile.lowerGetGlobal) so native global resolution
// can scan it like any object. Defined once, on the shared artifact type, so the producer
// and consumer of that synthetic constant slot cannot disagree.
func (a *Artifact) GlobalObjConst() int { return len(a.Constants) }

// ICCacheConst is the constant-pool index at which the runtime publishes the inline-cache cell's
// body ref — one slot, just past GlobalObjConst. The lowering reads it via OpStrConst to address
// per-site cached entry indices; the VM allocates the cell at load (vm.buildConsts), sized to
// Program.NumICSites.
func (a *Artifact) ICCacheConst() int { return len(a.Constants) + 1 }

// TypeofTableConst is the constant-pool index at which the runtime publishes the kind→typeof-name
// table cell's ref (TagTypeofTable: value.TypeofSlots u32 interned string refs, indexed by a
// value's kind word) — one slot, just past ICCacheConst. The lowering reads it via OpStrConst so
// `typeof <dynamic>` is a masked table load instead of a service exit; the VM builds the cell at
// load (vm.buildConsts) from value.TypeofNameForKind.
func (a *Artifact) TypeofTableConst() int { return a.ICCacheConst() + 1 }

// GlobalCacheConst is the constant-pool index at which the runtime publishes the free-global box
// cache cell's ref (TagGlobalCache: liveGen + one {boxRef, genSeen} entry per name-const) — one
// slot, just past TypeofTableConst. The lowering probes it so a free-global read/write is a
// gen-guarded box access instead of a scan + service exit; built in vm.buildConsts, recached by
// SvcResolveGlobal, invalidated by vm.bumpGlobalGen.
func (a *Artifact) GlobalCacheConst() int { return a.TypeofTableConst() + 1 }

// FnMetaConst is the constant-pool index at which the runtime publishes the function-meta table
// cell's ref (value.TagFnMeta: 6 fixed property-key refs, then one interned .name ref per
// artifact function) — one slot, just past GlobalCacheConst. The lowering reads it via OpStrConst
// so an inline function birth (lowerMakeFunc) can stamp .length/.name/.prototype/.constructor
// (and the sloppy caller/arguments accessors) with canonical interned key refs; built in
// vm.buildConsts through internPropKey, so the refs are ref-identical to the VM tier's memoized
// keys.
func (a *Artifact) FnMetaConst() int { return a.GlobalCacheConst() + 1 }

// IntrinsicStringConst is the constant-pool index at which the runtime publishes the %String%
// constructor's ref (as a KindFunction value) — one slot, just past FnMetaConst. The lowered
// `String(x).length` fast path (OpStrCallLen) reads it via OpStrConst to compare the resolved global
// `String` against the intrinsic, so it can fold to ToStringLength only while `String` is unshadowed
// and unreassigned. Written in vm.buildConsts; since InstallBuiltins (which creates the ctor) runs
// AFTER LoadProgram/buildConsts for the main module, module 0's slot is born as a zero placeholder
// (which never matches a real ctor ref → always the safe slow path) and patched to the live ref by
// installCtor("String"). Modules loaded later (eval) read the live ref in buildConsts directly.
func (a *Artifact) IntrinsicStringConst() int { return a.FnMetaConst() + 1 }

// IntrinsicMathTableConst is the constant-pool index of the %Math% intrinsic unary-method ref table —
// one slot just past IntrinsicStringConst, holding a KindObject value that points at a small pinned
// TagMathMethods cell of 5 u32 method refs (floor=0, ceil=1, trunc=2, abs=3, sqrt=4; see value.MathTable*).
// The lowered `Math.<m>(x)` fold (OpMath<M>) reads the cell via OpStrConst + OpLoadU32 to compare the
// resolved method against the intrinsic, so it folds to an inline SSE op only while the method is the
// original. Like IntrinsicStringConst, module 0's cell is born zeroed at buildConsts (before
// InstallBuiltins) — a never-matching placeholder → the safe real-call path — and patched by
// installMath; eval modules get the live refs directly.
func (a *Artifact) IntrinsicMathTableConst() int { return a.IntrinsicStringConst() + 1 }

// SweepGenMirrorConst is the constant-pool index of a 1-word pinned cell holding a u32 mirror of
// mem.SweepGen() — one slot just past IntrinsicMathTableConst. The ext-slot property-read IC
// reads it via OpStrConst + OpLoadU32 to guard a cached extension-cell ref against a
// freed+reused cell across a Sweep: a cached IC entry's extGen is trusted only while it equals this
// live mirror. The VM writes it at buildConsts and immediately after every mem.Sweep()
// (vm.publishSweepGen), so it is current at every native activation entry (Sweep is safepoint-only
// and self-defers under lowered activations, so it never changes mid-activation).
func (a *Artifact) SweepGenMirrorConst() int { return a.IntrinsicMathTableConst() + 1 }

// IntrinsicPredTableConst is the constant-pool index of the intrinsic predicate-method ref table for
// the `Array.isArray(x)` / `Number.isInteger(x)` folds — one slot just past SweepGenMirrorConst, holding
// a KindObject value that points at a small pinned TagPredMethods cell of 2 u32 method refs (slot 0 =
// %Array.isArray%, slot 1 = %Number.isInteger%; see value.PredTable*). The lowered OpIsArray/OpIsInteger
// folds read the cell via OpStrConst + OpLoadU32 to compare the resolved method against the intrinsic, so
// they fold to inline native only while the method is the original. Like IntrinsicMathTableConst, module
// 0's cell is born zeroed at buildConsts (before InstallBuiltins) — a never-matching placeholder → the
// safe real-call path — and patched by InstallBuiltins; eval modules get the live refs directly.
func (a *Artifact) IntrinsicPredTableConst() int { return a.SweepGenMirrorConst() + 1 }

// IntrinsicNumberConst is the constant-pool index at which the runtime publishes the %Number%
// constructor's ref (as a KindFunction value) — one slot just past IntrinsicPredTableConst (appended
// last so no existing trailing slot shifts). The lowered `Number(x)` fast path (OpNumCall) reads it via
// OpStrConst to compare the resolved global `Number` against the intrinsic, so it can fold to inline
// ToNumber only while `Number` is unshadowed and unreassigned. Like IntrinsicStringConst, module 0's
// slot is born as a zero placeholder at buildConsts (before InstallBuiltins, which creates the ctor)
// — a never-matching ref → the safe real-call path — and patched to the live ref by installCtor
// ("Number"). Modules loaded later (eval) read the live ref in buildConsts directly.
func (a *Artifact) IntrinsicNumberConst() int { return a.IntrinsicPredTableConst() + 1 }

// IntrinsicPushTableConst is the constant-pool index of the intrinsic array-push fold ref table for
// the `arr.push(x)` fold — one slot just past IntrinsicNumberConst (appended last so no existing
// trailing slot shifts), holding a KindObject value that points at a small pinned TagPushMethods cell
// of 3 u32 refs (slot 0 = %Array.prototype.push%, slot 1 = %Array.prototype%, slot 2 =
// %Object.prototype%; see value.PushTable*). The lowered OpArrayPush fold reads the cell via OpStrConst
// + OpLoadU32 to ref-compare the resolved method against %push% and to load the two canonical protos
// its chain guard checks. Like IntrinsicMathTableConst, module 0's cell is born zeroed at buildConsts
// (before InstallBuiltins) — a never-matching placeholder → the safe real-call path — and patched by
// InstallBuiltins; eval modules get the live refs directly.
func (a *Artifact) IntrinsicPushTableConst() int { return a.IntrinsicNumberConst() + 1 }

// IntrinsicForOfTableConst is the constant-pool index of the intrinsic for-of dense-array-iterator
// fast-step ref table — one slot just past IntrinsicPushTableConst (appended last so no existing
// trailing slot shifts), holding a KindObject value that points at a small pinned TagForOfMethods
// cell of 4 u32 refs (slot 0 = %ArrayIteratorPrototype%.next, slots 1-3 = the three unforgeable
// private key strings' interned refs newArrayIterator installs, in fixed construction order; see
// value.ForOfTable*). The lowered for-of dense-iterator fast step reads the cell via
// OpStrConst + OpLoadU32 to ref-compare the cached [[NextMethod]] against the intrinsic and to
// probe the iterator's fixed-offset private entries. Like IntrinsicMathTableConst, module 0's cell
// is born zeroed at buildConsts (before InstallBuiltins) — a never-matching placeholder → the safe
// SvcIterNextCached fallback always runs — and patched by InstallBuiltins; eval modules get the
// live refs directly.
func (a *Artifact) IntrinsicForOfTableConst() int { return a.IntrinsicPushTableConst() + 1 }

// IterScratchMirrorConst is the constant-pool index at which the runtime publishes a KindObject value
// pointing at a single VM-wide pinned cell holding vm.iterScratch's ref — one slot just past
// IntrinsicForOfTableConst (appended last so no existing trailing slot shifts). vm.iterScratch is the
// reused {value,done:false} result object the for-of dense-iterator fast step's HIT arm writes into
// (see scratchIterResult / vm.publishIterScratch): reading this mirror lets the lowered fast step reuse
// the SAME shared object across iterations — zero allocation, exactly like the service-tier
// arrayIterNextFast — instead of building a fresh object every step. iterScratch (and so the mirror) is
// 0 until the first for-of step anywhere runs; a zero mirror is a guard MISS (never a bogus ref), taking
// the SvcIterNextCached fallback, which lazily builds and publishes it for every native hit from then on.
func (a *Artifact) IterScratchMirrorConst() int { return a.IntrinsicForOfTableConst() + 1 }

// RealmProtoTableConst is the constant-pool index of the CURRENT realm's primitive wrapper-prototype
// mirror — one slot just past IterScratchMirrorConst (appended last so no existing trailing slot
// shifts), holding a KindObject value that points at a single VM-wide pinned TagRealmProtos cell of
// RealmProtoSlots u32 object refs indexed by value KIND (see value.RealmProtoSlots). The lowered
// primitive-holder property IC reads it via OpStrConst + OpLoadU32 to resolve `"abc".m` / `(5).m` /
// `true.m` to %String/Number/Boolean.prototype% with one mask and one load, then runs the existing
// ext-slot IC probe against that holder.
//
// THE LOAD IS RE-EXECUTED PER READ ON PURPOSE (the lowering leaves it unclassified/memOther, so it
// never hoists out of a loop). vm.publishRealmHeader rewrites the cell on every realm switch, which
// is what makes a cross-realm `"x".m` resolve through the CALLING realm's %String.prototype% — the
// bug class realm.go documents for HdrArrayProto. Every module's slot points at the SAME cell; it is
// born zeroed at buildConsts (before InstallBuiltins for module 0), and a zero slot is a guard MISS
// (never a bogus ref) that takes the service.
func (a *Artifact) RealmProtoTableConst() int { return a.IterScratchMirrorConst() + 1 }

// IntrinsicFoldTableConst is the constant-pool index of the BUILTIN FOLD TABLE's shared intrinsic-ref
// cell — one slot just past RealmProtoTableConst (appended last so no existing trailing slot shifts),
// holding a KindObject value that points at a pinned value.TagFoldMethods cell of FoldTableSlots()
// u32 refs. Slot assignment is FoldRefSlot(id, i) and nothing hand-maintains it: a row that adds a
// ref widens the cell and shifts nothing else, because every reader asks FoldRefSlot.
//
// ONE CELL FOR EVERY ROW is the point. The four tables this replaces each minted their own cell
// and const-pool index, which is why `charCodeAt` and `apply` ended up squatting in the push table's
// slots 3 and 4 rather than getting one of their own.
//
// Like IntrinsicMathTableConst, module 0's cell is born zeroed at buildConsts (before
// InstallBuiltins) — a never-matching placeholder, so every row's guard misses and the safe REAL
// call runs — and is patched by installFoldTable; eval modules read the live refs directly.
func (a *Artifact) IntrinsicFoldTableConst() int { return a.RealmProtoTableConst() + 1 }

// MethodGuardTableConst is the constant-pool index of the METHOD-GUARD REGISTRY's shared cell — one
// slot just past IntrinsicFoldTableConst (appended last so no existing trailing slot shifts),
// holding a KindObject value that points at a pinned value.TagMethodGuards cell of
// MethodGuardTableSlots() u32 refs. Slot assignment is MethodGuardSlot(id, i); nothing
// hand-maintains it.
//
// ITS LOADS HOIST, which is the whole reason the registry exists. The cell is written ONCE, by
// installMethodGuardTable at VM setup, and never mutated at run time — a user reassigning
// `Math.round` mutates the %Math% OBJECT's entry, which the probe observes as a MISS when it
// re-reads that entry, not as a store here — so the lowering marks these loads memIntrinsicTable
// and a loop's hoist clone omits them entirely.
//
// Like IntrinsicMathTableConst, module 0's cell is born zeroed at buildConsts (before
// InstallBuiltins) — every row unarmed, so every probe misses and the ordinary GETPROP runs — and
// is patched by installMethodGuardTable; eval modules read the live refs directly.
func (a *Artifact) MethodGuardTableConst() int { return a.IntrinsicFoldTableConst() + 1 }

// CharTableConst is the constant-pool index of the single-character string CACHE — one slot just past
// MethodGuardTableConst (appended last so no existing trailing slot shifts), holding a KindObject value
// that points at a pinned value.TagCharTable cell of value.CharTableSlots u32 refs, one per ASCII code
// point (0..127), each an interned one-character string. The lowered `s[i]` fast path
// (compile.lowerGetIndexString) reads it via OpStrConst + OpLoadU32 by BYTE VALUE to yield the result
// without allocating — a hot element-read loop over an ASCII string therefore costs no arena traffic at
// all, mirroring V8's own single-character string cache.
//
// Unlike every OTHER intrinsic table above, this one needs no InstallBuiltins patch: its entries are
// pure data (ASCII code points), not builtin identities, so vm.buildConsts fills the whole table itself
// — mirrors TypeofTableConst exactly, down to using the same internPropKey call for each entry. The
// table is therefore complete before any script runs, on every module (main and eval alike).
func (a *Artifact) CharTableConst() int { return a.MethodGuardTableConst() + 1 }

// EnumCacheConst is the constant-pool index of the for-in ENUM CACHE — one slot just past
// CharTableConst (appended last so no existing trailing slot shifts), holding a KindObject value that
// points at the VM-wide pinned cell of value.EnumCacheSlots u32 key-array refs the lowered OpEnumKeys
// arm (compile.lowerEnumKeysCached) reuses. Every module's slot points at the SAME cell. The cell is
// untraced as a cell, but vm.markRoots marks every array it holds, and only the SvcEnumKeys service
// ever writes it; see vm.fillEnumCache for the fill and lower_forin.go for the proof the arm re-runs.
func (a *Artifact) EnumCacheConst() int { return a.CharTableConst() + 1 }

// LitTemplateConst is the constant-pool index of the module's OBJECT-LITERAL TEMPLATE DIRECTORY —
// one slot just past EnumCacheConst. The VM publishes a pinned cell of one u32 per function there
// (buildConsts): function i's template cell ref, 0 until its first literal miss builds it
// (SvcNewObjectLit). The lowered literal birth reads it with OpStrConst.
func (a *Artifact) LitTemplateConst() int { return a.EnumCacheConst() + 1 }

// NameICConst is the constant-pool index of the module's per-name property inline cache, one slot
// just past LitTemplateConst: the bytecode tier's inline cache entry per name-const
// (value.ICEntrySize), which baseline code's property kernels probe and the bytecode tier's steps fill.
func (a *Artifact) NameICConst() int { return a.LitTemplateConst() + 1 }

// TierCountersConst is the constant-pool index of the module's hotness counters for the second tier
// (docs/74 §2.1), one slot just past NameICConst: a pinned cell of one u32 per function, which
// baseline code linked to count (baseline.Linker.SetCounting) counts down at its entry and back
// edges. Undefined while the VM runs no second tier.
func (a *Artifact) TierCountersConst() int { return a.NameICConst() + 1 }

// WideConstBase is the constant-pool index of WideConstants[0], just past TierCountersConst.
func (a *Artifact) WideConstBase() int { return a.TierCountersConst() + 1 }

// Disassemble renders an artifact as human-readable text, one block per function. It is the
// reference rendering the compiler tests assert against.
func Disassemble(a *Artifact) string {
	var b strings.Builder
	for _, fn := range a.Funcs {
		fmt.Fprintf(&b, "func %s/%d (regs=%d):\n", fn.Name, fn.NumParams, fn.NumRegs)
		body := a.Code[fn.Entry : fn.Entry+fn.Length]
		for pc := 0; pc < len(body); pc += InstrSize {
			op, opa, opb, opc := DecodeAt(body, pc)
			tgt := TargetAt(body, pc) / InstrSize // an instruction index, so a target reads as a line number
			ob := int(opb)
			if op.WideFunc() {
				ob = FuncAt(body, pc)
			}
			fmt.Fprintf(&b, "  %04d  %-11s %s%s\n", pc/InstrSize, op, operands(op, opa, ob, opc, tgt), a.nameComment(op, opa, opb, opc))
		}
	}
	return b.String()
}

// nameComment returns a trailing `  ; "name"` comment that resolves a string the operands
// alone do not show: the bytes a constant-pool StringConst stands for — a string literal
// (LOADCONST), a property name (GETPROP/SETPROP), or a global binding name
// (GETGLOBAL/SETGLOBAL), all of which ride the constant pool. Empty for every other
// instruction (numeric constants already read fine as kN).
func (a *Artifact) nameComment(op Op, opa, opb, opc uint16) string {
	switch op {
	case OpLoadConst, OpSetProp, OpClearEnum, OpSuperGet, OpAddPrivate, OpSetPrivate, OpSetPrivateMethod, OpDefineMethod, OpCheckTDZ:
		return a.constStringComment(opb) // constant index in operand B
	case OpGetProp, OpGetPrivate, OpHasPrivate, OpGetPrivateMethod, OpHasPrivateMethod:
		return a.constStringComment(opc) // constant index in operand C
	case OpGetGlobal:
		return a.constStringComment(opb) // global name: constant index in operand B
	case OpSetGlobal, OpSuperSet, OpThrowTypeError, OpThrowReferenceError:
		return a.constStringComment(opa) // global name / message: constant index in operand A
	case OpMethodGuard:
		// C is a METHOD-GUARD ROW, not a constant index — render the (holder, method) it proves so a
		// disassembly says which intrinsic the probe is about.
		if int(opc) < NumMethodGuards {
			r := methodGuardRows[opc]
			return "  ; " + r.Holder + "." + r.Method
		}
		return ""
	default:
		return ""
	}
}

// constStringComment renders the property/literal/global name a constant-pool StringConst at
// idx stands for. Empty when the constant is not a StringConst (a numeric constant reads as kN).
func (a *Artifact) constStringComment(idx uint16) string {
	if int(idx) >= len(a.Constants) {
		return ""
	}
	k := a.Constants[idx]
	if !k.IsStringConst() {
		return ""
	}
	si := int(k.StringConstIndex())
	if si >= len(a.Strings) {
		return fmt.Sprintf("  ; strconst#%d", si)
	}
	return fmt.Sprintf("  ; %q", a.Strings[si])
}

// operands formats an instruction's operands per its opcode form. tgt is the reassembled branch
// target as an instruction index, a separate parameter because a target no longer fits operand A;
// it is meaningful only for the jump/handler forms. b is the function index (FuncAt) for an op that
// WideFunc reports.
func operands(op Op, a uint16, b int, c uint16, tgt int) string {
	form := formNone
	if info, ok := ops[op]; ok {
		form = info.form
	}
	switch form {
	case formA:
		return fmt.Sprintf("r%d", a)
	case formThrow:
		if b != 0 {
			return fmt.Sprintf("r%d, rethrow", a)
		}
		return fmt.Sprintf("r%d", a)
	case formAB:
		return fmt.Sprintf("r%d, r%d", a, b)
	case formABC:
		return fmt.Sprintf("r%d, r%d, r%d", a, b, c)
	case formLoadConst:
		return fmt.Sprintf("r%d, k%d", a, b)
	case formJump:
		return fmt.Sprintf("@%d", tgt)
	case formCondJump:
		return fmt.Sprintf("r%d, @%d", b, tgt)
	case formCmpJump:
		return fmt.Sprintf("r%d, r%d, @%d", b, c, tgt)
	case formSmallInt:
		return fmt.Sprintf("r%d, #%d", a, int16(b))
	case formGetGlobal:
		return fmt.Sprintf("r%d, g%d", a, b)
	case formSetGlobal:
		return fmt.Sprintf("g%d, r%d", a, b)
	case formMsgConst:
		return fmt.Sprintf("k%d", a)
	case formGetProp:
		return fmt.Sprintf("r%d, r%d, k%d", a, b, c)
	case formSetProp:
		return fmt.Sprintf("r%d, k%d, r%d", a, b, c)
	case formCall:
		return fmt.Sprintf("r%d, r%d, #%d", a, b, c)
	case formMakeFunc:
		if op == OpMakeClosure && c != 0 {
			return fmt.Sprintf("r%d, fn%d, ctx r%d", a, b, c-1)
		}
		return fmt.Sprintf("r%d, fn%d", a, b)
	case formPushHandler:
		return fmt.Sprintf("@%d, r%d", tgt, b)
	case formClearEnum:
		return fmt.Sprintf("r%d, k%d", a, b)
	default:
		return ""
	}
}
