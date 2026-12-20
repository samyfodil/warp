//go:build !amd64 && !arm64

package builtin

import (
	_ "embed"
	"runtime"
)

// No node 23 build exists for warp's other architectures to record V8's flags from, so they take
// arm64's, which differ from another architecture's only where flag-definitions.h guards a flag
// by its target: sim-abort-on-bad-auth is arm64's alone (left out in engineFlagTypes), and the
// riscv flags are riscv64's. Where node builds V8 without Maglev (all but x64, arm and arm64), V8
// defines the Maglev flags read-only; that difference is not kept.
//
//go:embed v8flags_arm64.json
var v8FlagsJSON []byte

// archEngineFlags are the flags V8 defines for this architecture beyond the table's.
var archEngineFlags = func() map[string]string {
	if runtime.GOARCH == "riscv64" {
		return map[string]string{"riscv-trap-to-simulator-debugger": "bool", "riscv-debug": "bool",
			"riscv-constant-pool": "bool", "riscv-c-extension": "bool", "riscv-b-extension": "bool"}
	}
	return nil
}()
