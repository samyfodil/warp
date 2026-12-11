package bytecode

import "sync"

// Generation is a hand-bumped counter folded into BuildFingerprint, for the changes to what a
// Program means that no table Fingerprint hashes can show. Bump it when a Program marshaled
// by the previous build could load into this one and run differently because:
//
//   - the compiler, or the parser and ast under it, emits different bytecode for the same source:
//     another instruction sequence, register layout, operand convention, or constant or string pool
//     order;
//   - the VM reads an existing instruction or FuncProto field differently.
//
// engine's TestBytecodeGolden catches the first by compiling a fixed corpus, and fails until this
// moves; only the person making the change can see the second. A change to how warpfile encodes an
// artifact bumps warpfile.Version instead, and the test accepts either.
const Generation = 32

var (
	buildFPOnce sync.Once
	buildFP     uint64
)

// BuildFingerprint identifies the bytecode this build writes and reads: Fingerprint of Generation.
// It is computed the first time it is asked for, not at package init, and a zero sync.Once costs
// nothing at init where a package-level sync.OnceValue is two allocations.
func BuildFingerprint() uint64 {
	buildFPOnce.Do(func() { buildFP = Fingerprint(Generation) })
	return buildFP
}
