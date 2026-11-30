// Package jitcore holds the hand-written kernels baseline templates call (docs/71): the work of a
// bytecode instruction past its template's few inline bytes, shared by every site, linked into the
// binary.
//
// Table is what a runtime publishes in its arena header (mem.HdrJitCore): the address of the
// kernels' entry addresses, by HandKernel. 0 on an architecture with none.
package jitcore
