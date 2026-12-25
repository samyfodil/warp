//go:build !amd64

package builtin

// engineCPUFeatures is the line V8's help starts with: none, as arm64's CpuFeatures::PrintFeatures
// prints nothing (src/codegen/arm64/assembler-arm64.cc); warp's other architectures take arm64's
// flags.
func engineCPUFeatures(engineView) string { return "" }
