// Package core holds the engine's shared constants: what one layer needs from another without
// depending on its package.
package core

// RawRefKind is the carried-value kind sentinel for a bare cell ref (e.g. an rtBox ref, which
// has no value.Kind): the GC marks it by the CELL's tag. Far outside the value.Kind space.
const RawRefKind = uint64(0x7F52)
