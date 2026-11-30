package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/kbuild"
)

// The fdlibm functions as kernel code, which JavaScript's Math and Python's math share.

type irM = fdlibm.M[kbuild.V, kbuild.C, *kbuild.Label]

// irOps writes the fdlibm functions as kernel code.
type irOps struct{ *kbuild.B }

func (o irOps) Var(init kbuild.V) fdlibm.Var[kbuild.V] { return o.B.Var(init) }

func (o irOps) Loop(body func(brk, cont func())) {
	o.B.Loop(func(l *kbuild.Loop) { body(l.Break, l.Continue) })
}

// Scratch is the bytes of a new flat string: the reduction of a huge argument is the one user.
func (o irOps) Scratch(words int) kbuild.V {
	return o.Add(allocASCII(o.B, o.Const(uint64(8*words))), o.Const(strBytes))
}

func (o irOps) Tab() kbuild.V { return o.Table(coreout.TableMath) }

func (o irOps) Load(base kbuild.V, disp int32) kbuild.V     { return o.Load64(base, disp) }
func (o irOps) Store(base kbuild.V, disp int32, x kbuild.V) { o.Store64(base, disp, x) }
