package runtime

import "github.com/samyfodil/warp/internal/mem"

// FuncEntryHook, when non-nil, sees every function activation the runtime begins: its module and
// index, and whether it runs baseline code. Machine-code calls (the call kernel) do not reach it.
// Measurement only: nil in production.
var FuncEntryHook func(mid, idx uint32, native bool)

// tier2Hook, when non-nil, runs a bytecode-tier activation from its first instruction in its place
// (the tier-2 IR interpreter of the tests): ok false leaves the activation to the bytecode tier,
// otherwise the activation continues at instruction ip, or err is a throw from instruction ip.
// Tests only: nil in production.
var tier2Hook func(vm *VM, frame mem.Ref, funcRef uint32) (ip int, err error, ok bool)
