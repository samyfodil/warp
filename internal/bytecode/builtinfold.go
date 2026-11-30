package bytecode

// The builtin fold table: one mechanism for giving a builtin an inline fast path. A native call
// site that reaches a Go builtin exits to Go, which dominates the cost of a cheap call. The
// per-site fold has the lowering emit the fast path into the caller's prog, so it inherits the
// caller's exit maps, register promotion and hoisting; only a loop-free stub could be admissible
// without exit maps.
//
// A new row is three registration sites; the opcode, liveness case, compiler emit clause, id space,
// ref-table cell and its const-pool slot are shared:
//  1. here: an id, a bump of NumBuiltinFolds and a foldRows entry (name, arg count, the intrinsic
//     refs it guards against);
//  2. internal/js/runtime/builtinfold.go: one `case` in vm.builtinFold plus the row's Go fast path, the
//     bytecode tier's oracle, which must equal the Go builtin on every input it accepts;
//  3. internal/compile/lower_builtinfold.go: one `foldRows` entry (admit + emit) plus the emitter.
//     The intrinsic-identity guard, receiver guard, refusal-to-the-real-call arm, arithmetic
//     helpers and result bind come from the scaffold.
//
// A row whose fast path needs a lazy witness, a fact computed on first use rather than at birth,
// owes a fourth site. String.prototype.slice/indexOf need value.StrAsciiYes on a flat cell, and a
// cell is born value.StrAsciiUnknown as a rope: the emitted arm cannot compute either (both
// allocate), so it refuses, and the refusal must reach a builtin that installs them or the loop
// refuses forever. vm.armStringFold is that install, at the top of the builtin the row replaces. A
// probe test must state how many entries into the real builtin the row structurally cannot avoid
// (builtinfold_probe_test.go's armMisses): 0 or 1, never "some".
//
// A row registered here but not in internal/compile/lower_builtinfold.go's foldRows panics the
// lowering (a nil emitter) the first time a program contains that call. Registering it here but
// not in internal/js/runtime/builtinfold.go's switch is the safe half-state: the bytecode tier runs the
// real builtin and only the fold's benefit is missing.

// BuiltinFold ids. The id is the OpBuiltinFold C operand and the key for every per-row lookup. It
// is never a register: see internal/compile/liveness.go, whose OpBuiltinFold case reads B..B+1+Argc.
const (
	FoldArrayPop       = 0  // Array.prototype.pop()             — MUTATING
	FoldObjectHasOwn   = 1  // Object.prototype.hasOwnProperty(k) — read-only
	FoldStringSlice    = 2  // String.prototype.slice(a,b)        — read-only, ALLOCATES
	FoldStringIndexOf  = 3  // String.prototype.indexOf(n)        — read-only
	FoldArrayShift     = 4  // Array.prototype.shift()            — MUTATING, bulk
	FoldMapGet         = 5  // Map.prototype.get(k)               — read-only, NUMBER keys only
	FoldMapHas         = 6  // Map.prototype.has(k)               — read-only, NUMBER keys only
	FoldArraySlice     = 7  // Array.prototype.slice(a,b)         — read-only, ALLOCATES; FoldStringSlice's Next arm
	FoldArrayIndexOf   = 8  // Array.prototype.indexOf(x)         — read-only, NUMBER x only; FoldStringIndexOf's Next arm
	FoldStringIndexOf2 = 9  // String.prototype.indexOf(n, from)  — read-only, canonical u32 `from`
	FoldMapSet         = 10 // Map.prototype.set(k, v)            — MUTATING, NUMBER k and v only
	NumBuiltinFolds    = 11
)

// FoldArraySlice's ref slots, by index into its Refs. Named because vm.arraySliceFold and
// compile.emitFoldArraySlice both address them, so a renumbering in one place only is a compile
// error rather than a silent species-proof hole.
const (
	SliceRefMethod     = 0 // %Array.prototype.slice%
	SliceRefArrayProto = 1 // %Array.prototype% — the receiver's required [[Prototype]]
	SliceRefArrayCtor  = 2 // %Array% — the value Array.prototype.constructor must still hold
	SliceRefCtorEntry  = 3 // ADDRESS of %Array.prototype%'s own "constructor" entry
	SliceRefCtorKey    = 4 // the interned "constructor" key
	SliceRefSpecEntry  = 5 // ADDRESS of %Array%'s own @@species entry
	SliceRefSpecKey    = 6 // the @@species symbol
	SliceRefSpecGetter = 7 // %Array%[@@species]'s built-in getter function
)

// FoldRefKind says what a row's intrinsic-ref slot holds.
type FoldRefKind uint8

const (
	// FoldRefMethod: the function object %Holder.Name% holds at InstallBuiltins time, which a fold's
	// guard 1 ref-compares the resolved method against. Slot 0 of every row is one of these by
	// convention: both the shared lowering guard and vm.builtinFold read FoldRefSlot(id, 0).
	FoldRefMethod FoldRefKind = iota
	// FoldRefObject: the holder object itself (e.g. %Array.prototype% as a receiver's expected
	// [[Prototype]], as FoldArraySlice uses it).
	FoldRefObject
	// FoldRefEntry: the address of the holder's own property entry for Name, folded into one word as
	// cellRef + entryOff: the entry's name word is at +CellHeaderSize+PropNameOff, its flags at
	// +PropFlagsOff, its value pair at +PropValueOff. The address is only a place to look: every
	// reader re-reads name, flags and value there and misses on a mismatch, because a delete or
	// compaction can slide a different entry (or zeroes) into it. Data or accessor, never
	// deleted/private.
	FoldRefEntry
	// FoldRefKey: the canonical interned key ref for Name ("@@species" names the @@species symbol) —
	// what a FoldRefEntry reader compares the recorded entry's name word against.
	FoldRefKey
	// FoldRefGetter: the getter function of the holder's own ACCESSOR property Name — the identity a
	// reader compares the live accessor cell's getter slot against.
	FoldRefGetter
)

// FoldRef names one intrinsic a row's guards compare against. Holder is resolved by
// vm.installFoldTable's switch (the ONE place a holder name becomes a VM field).
type FoldRef struct {
	Kind   FoldRefKind
	Holder string // "Array.prototype", "Object.prototype", "String.prototype", "Function.prototype", "Map.prototype", "Array"
	Name   string // the property name (FoldRefMethod/Entry/Key/Getter); "@@species" is the well-known symbol
}

// BuiltinFoldRow is one row of the table.
type BuiltinFoldRow struct {
	ID     int
	Method string    // the member NAME a call site must use for the compiler to emit this row
	Argc   int       // the exact argument count the call site must have
	Refs   []FoldRef // the intrinsic refs this row's guards read; Refs[0] is its own method fn
	Doc    string    `fp:"-"` // one line, for grepping the table and for a row's own summary
	// Next chains a second arm onto this row's call site: a row whose (Method, Argc) key collides
	// with this one's (`Array.prototype.slice(a,b)` against `String.prototype.slice(a,b)`) is only
	// reachable as an arm of the site the compiler already emits for the key. Both tiers try the
	// arms in chain order, guard 0 (the resolved method's intrinsic identity) selects the arm, and a
	// miss on every arm is the real call. 0 means no further arm; it must be greater than ID and
	// share this row's key. See FoldArms.
	Next int
}

// foldRows is THE table. Everything else in this file is derived from it.
var foldRows = [NumBuiltinFolds]BuiltinFoldRow{
	FoldArrayPop: {
		ID: FoldArrayPop, Method: "pop", Argc: 0,
		Refs: []FoldRef{{Kind: FoldRefMethod, Holder: "Array.prototype", Name: "pop"}},
		Doc:  "arr.pop() over a packed dense array with a plain top element",
	},
	FoldObjectHasOwn: {
		ID: FoldObjectHasOwn, Method: "hasOwnProperty", Argc: 1,
		Refs: []FoldRef{{Kind: FoldRefMethod, Holder: "Object.prototype", Name: "hasOwnProperty"}},
		Doc:  "o.hasOwnProperty(k) over a plain object with an interned string key",
	},
	FoldStringSlice: {
		ID: FoldStringSlice, Method: "slice", Argc: 2,
		Refs: []FoldRef{{Kind: FoldRefMethod, Holder: "String.prototype", Name: "slice"}},
		Doc:  "s.slice(a,b) over a flat all-ASCII receiver with canonical in-range indices",
		Next: FoldArraySlice,
	},
	FoldStringIndexOf: {
		ID: FoldStringIndexOf, Method: "indexOf", Argc: 1,
		Refs: []FoldRef{{Kind: FoldRefMethod, Holder: "String.prototype", Name: "indexOf"}},
		Doc:  "s.indexOf(n) as a byte scan over two flat all-ASCII cells",
		Next: FoldArrayIndexOf,
	},
	FoldArrayShift: {
		ID: FoldArrayShift, Method: "shift", Argc: 0,
		Refs: []FoldRef{{Kind: FoldRefMethod, Holder: "Array.prototype", Name: "shift"}},
		Doc:  "arr.shift() over a hole-free all-number dense array (a bulk move-down)",
	},
	FoldMapGet: {
		ID: FoldMapGet, Method: "get", Argc: 1,
		Refs: []FoldRef{{Kind: FoldRefMethod, Holder: "Map.prototype", Name: "get"}},
		Doc:  "m.get(k) over a genuine Map with a Number key — the hash/bucket walk inline",
	},
	FoldMapSet: {
		ID: FoldMapSet, Method: "set", Argc: 2,
		Refs: []FoldRef{{Kind: FoldRefMethod, Holder: "Map.prototype", Name: "set"}},
		Doc:  "m.set(k, v) over a genuine Map with Number k and v — overwrite in place, or append while the table has room",
	},
	FoldMapHas: {
		ID: FoldMapHas, Method: "has", Argc: 1,
		Refs: []FoldRef{{Kind: FoldRefMethod, Holder: "Map.prototype", Name: "has"}},
		Doc:  "m.has(k) over a genuine Map with a Number key — the hash/bucket walk inline",
	},
	// The Array arm of the `x.slice(a,b)` call site (FoldStringSlice.Next). Refs 1-7 are the species
	// proof — see the SliceRef* names above and vm.arraySliceFold's doc for what each term proves.
	FoldArraySlice: {
		ID: FoldArraySlice, Method: "slice", Argc: 2,
		Refs: []FoldRef{
			SliceRefMethod:     {Kind: FoldRefMethod, Holder: "Array.prototype", Name: "slice"},
			SliceRefArrayProto: {Kind: FoldRefObject, Holder: "Array.prototype"},
			SliceRefArrayCtor:  {Kind: FoldRefObject, Holder: "Array"},
			SliceRefCtorEntry:  {Kind: FoldRefEntry, Holder: "Array.prototype", Name: "constructor"},
			SliceRefCtorKey:    {Kind: FoldRefKey, Name: "constructor"},
			SliceRefSpecEntry:  {Kind: FoldRefEntry, Holder: "Array", Name: "@@species"},
			SliceRefSpecKey:    {Kind: FoldRefKey, Name: "@@species"},
			SliceRefSpecGetter: {Kind: FoldRefGetter, Holder: "Array", Name: "@@species"},
		},
		Doc: "a.slice(a,b) over a hole-free dense array with default species — a fresh copy, allocated inline",
	},
	// `s.indexOf(n, from)`: FoldStringIndexOf's scan with its outer cursor starting at `from`. A
	// negative, fractional, NaN or >= 2^32 `from` (ToIntegerOrInfinity + clamp territory) refuses.
	FoldStringIndexOf2: {
		ID: FoldStringIndexOf2, Method: "indexOf", Argc: 2,
		Refs: []FoldRef{{Kind: FoldRefMethod, Holder: "String.prototype", Name: "indexOf"}},
		Doc:  "s.indexOf(n, from) as a byte scan from `from` over two flat all-ASCII cells",
	},
	// The Array arm of the `x.indexOf(n)` call site (FoldStringIndexOf.Next).
	FoldArrayIndexOf: {
		ID: FoldArrayIndexOf, Method: "indexOf", Argc: 1,
		Refs: []FoldRef{{Kind: FoldRefMethod, Holder: "Array.prototype", Name: "indexOf"}},
		Doc:  "a.indexOf(x) for a Number x — a strict-equality scan of a dense array, refusing at a hole or an attributed slot",
	},
}

// foldRefBase[id] is row id's first slot in the shared ref table; foldTableSlots is the total.
// foldArms[id] is FoldArms(id).
var (
	foldRefBase    [NumBuiltinFolds]int
	foldTableSlots int
	foldArms       [NumBuiltinFolds][]int
)

func init() {
	n := 0
	seen := map[string]int{} // key -> the LAST row of that key's arm chain seen so far
	for id := range foldRows {
		if foldRows[id].ID != id {
			panic("bytecode: builtin fold row ID does not match its index")
		}
		if nx := foldRows[id].Next; nx != 0 {
			if nx <= id || nx >= NumBuiltinFolds ||
				foldRows[nx].Method != foldRows[id].Method || foldRows[nx].Argc != foldRows[id].Argc {
				panic("bytecode: builtin fold row " + foldRows[id].Method + " names a Next arm that is not a later row of the same method/arity key")
			}
		}
		// (Method, Argc) is the table's key and must be unique. BuiltinFoldFor matches a call site on
		// the member name and argument count alone, with no static receiver test, so a second row
		// with the same key would be unreachable. A same-name row must take a different arity or be
		// chained as a Next arm, the one sanctioned way two rows share a key.
		key := foldRows[id].Method + "/" + string(rune('0'+foldRows[id].Argc))
		if prev, dup := seen[key]; dup && foldRows[prev].Next != id {
			panic("bytecode: builtin fold rows " + string(rune('0'+prev)) + " and " +
				string(rune('0'+id)) + " share the method/arity key " + key + " without a Next chain")
		}
		seen[key] = id
		foldRefBase[id] = n
		n += len(foldRows[id].Refs)
	}
	foldTableSlots = n
	for id := range foldRows {
		foldArms[id] = []int{id}
		for nx := foldRows[id].Next; nx != 0; nx = foldRows[nx].Next {
			foldArms[id] = append(foldArms[id], nx)
		}
	}
}

// BuiltinFoldRows exposes the table for iteration (the compiler's match, the VM's install loop).
func BuiltinFoldRows() []BuiltinFoldRow { return foldRows[:] }

// BuiltinFoldRowOf returns row id. Panics on an out-of-range id — every caller holds an id that
// came from this file.
func BuiltinFoldRowOf(id int) BuiltinFoldRow { return foldRows[id] }

// BuiltinFoldFor reports the row a non-computed, non-optional member call `recv.<method>(args…)`
// matches — the ONE place the compiler asks "is this call a fold site". Arity must match exactly:
// a row is a fold of a specific arity, and a 2-arg `pop` is not `pop`.
func BuiltinFoldFor(method string, argc int) (int, bool) {
	for id := range foldRows {
		if foldRows[id].Method == method && foldRows[id].Argc == argc {
			return id, true
		}
	}
	return 0, false
}

// FoldArms is the ARM CHAIN of the call site row id heads: id itself, then its Next, and so on. A
// site the compiler emitted for row id tries these rows in order — each one's guard 0 is its own
// method's intrinsic identity, so at most one arm can match a given resolved method — and a miss on
// all of them is the real call. For every row without a Next it is just [id]. The slice is shared:
// callers read it, never write it.
func FoldArms(id int) []int { return foldArms[id] }

// FoldRefSlot is row id's ref i inside the shared intrinsic table cell (value.TagFoldMethods,
// published at Artifact.IntrinsicFoldTableConst). The slot is a u32 at CellHeaderSize + slot*4.
func FoldRefSlot(id, i int) int { return foldRefBase[id] + i }

// FoldTableSlots / FoldTableBodySize size the shared cell. Derived, never hand-maintained: a row
// that adds a ref widens the cell automatically.
func FoldTableSlots() int    { return foldTableSlots }
func FoldTableBodySize() int { return foldTableSlots * 4 }

// FoldRefList flattens the table into install order — vm.installFoldTable's single loop.
func FoldRefList() []FoldRef {
	out := make([]FoldRef, 0, foldTableSlots)
	for id := range foldRows {
		out = append(out, foldRows[id].Refs...)
	}
	return out
}
