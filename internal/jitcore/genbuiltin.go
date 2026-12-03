package jitcore

import "github.com/samyfodil/warp/internal/coreout"

//go:generate go run ../hot/kernels/kgen -root ..

// A GenBuiltin is a generated kernel (gen.go) and the builtins it is the native form of: JS
// {holder, name} as installNativeBuiltins names them, Python {owner, name} ("builtins", "len";
// "str", "lower" for a method, whose self is argument 0), and what its paths raise (coreout.OutRaise's
// operand indexes Raises).
type GenBuiltin struct {
	K      HandKernel
	Name   string
	JS, Py []Binding
	Raises []coreout.Raise
	// Core is a builtin whose kernel is its implementation (docs/80): it declines to Go for no call.
	Core bool
	// Mutates is kbuild.Def.Mutates.
	Mutates bool
	// Window is kbuild.Def.Window.
	Window int
}

// A Binding names a builtin by its holder and its name.
type Binding struct{ Holder, Name string }
