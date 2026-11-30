//go:build arm64 || amd64

package baseline

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
)

// A seed is instruction i reached at handler depth d.
type seed struct {
	i int
	d int32
}

// coveredInstrs reports, per instruction of body, whether it runs under a handler of the function:
// nil when the body has none. Where the handler nesting is not static, every instruction is taken to.
// The answer is in k's buffers until its next link.
func (k *Linker) coveredInstrs(body []byte) []bool {
	depths, has, ok := k.handlerDepths(body)
	if !has {
		return nil
	}
	k.covered = slices.Grow(k.covered[:0], len(body)/bytecode.InstrSize)[:len(body)/bytecode.InstrSize]
	for i := range k.covered {
		k.covered[i] = !ok || depths[i] > 0
	}
	return k.covered
}

// handlerDepths is the try-handler nesting depth before each instruction runs, over the function's
// control flow: a handler's catch or finally block at the depth its push saw (the handler is popped
// before control enters it). Two paths reaching an instruction at different depths, a pop at depth
// zero, or an edge off the body report ok false. An instruction no path reaches has depth -1. depths
// is nil when the body has no handler.
func (k *Linker) handlerDepths(body []byte) (depths []int32, hasHandlers, ok bool) {
	if hasHandlers = k.markTargets(body); !hasHandlers {
		return nil, false, true
	}
	n := len(body) / bytecode.InstrSize
	k.depths = slices.Grow(k.depths[:0], n)[:n]
	depths = k.depths
	for i := range depths {
		depths[i] = -1
	}
	work := append(k.work[:0], seed{0, 0})
	defer func() { k.work = work[:0] }()
	for len(work) > 0 {
		s := work[len(work)-1]
		work = work[:len(work)-1]
		if s.i < 0 || s.i >= n {
			return nil, true, false
		}
		if depths[s.i] != -1 {
			if depths[s.i] != s.d {
				return nil, true, false
			}
			continue
		}
		depths[s.i] = s.d
		op, _, _, _ := bytecode.DecodeAt(body, s.i*bytecode.InstrSize)
		tgt := bytecode.TargetAt(body, s.i*bytecode.InstrSize) / bytecode.InstrSize
		next := s.d
		switch {
		case op == bytecode.OpPushHandler:
			work = append(work, seed{tgt, s.d})
			next = s.d + 1
		case op == bytecode.OpPopHandler:
			if s.d == 0 {
				return nil, true, false
			}
			next = s.d - 1
		case op == bytecode.OpReturn, op == bytecode.OpThrow,
			op == bytecode.OpThrowTypeError, op == bytecode.OpThrowReferenceError:
			continue
		case op == bytecode.OpJump:
			work = append(work, seed{tgt, s.d})
			continue
		case isJump(op):
			work = append(work, seed{tgt, s.d})
		}
		work = append(work, seed{s.i + 1, next})
	}
	return depths, true, true
}
