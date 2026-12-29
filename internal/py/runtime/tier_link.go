//go:build arm64 || amd64

package runtime

import (
	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
)

// nativeLinker is a runtime's baseline linker (docs/75), the one JavaScript's functions link with.
type nativeLinker struct {
	k     baseline.Linker
	ready bool
}

// link links function fi of art, whose temporaries die after the instructions deaths names, its
// attribute loads' names the interned keys names, and whose global loads read glob, its def
// constants defs; nil when it cannot be linked (err) or has nothing to run natively.
func (l *nativeLinker) link(art *bytecode.Artifact, fi int, deaths [][]uint16, sites, names []uint32, glob nativeGlobals, defs []bool) (*nativeFn, error) {
	if !l.ready {
		l.ready = true
		l.k.SetIndirect(!baseline.KernelsNear())
	}
	// PyCode holds nothing of the linker's buffers, which a large function grows to many megabytes.
	defer l.k.Trim()
	c, err := l.k.LinkPy(art, fi, deaths, sites, names, baseline.PyGlobals{Dict: glob.dict, Builtins: glob.builtins, Epoch: glob.epoch, Program: glob.program}, defs)
	if err != nil {
		return nil, err
	}
	f := &art.Funcs[fi]
	n := newNativeFn(c.Code, c.Offsets, c.Native, bytecode.Words(art.Code[f.Entry:f.Entry+f.Length]))
	if n != nil {
		n.callEntry = c.Entry
	}
	return n, nil
}
