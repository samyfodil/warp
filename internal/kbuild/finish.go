package kbuild

import (
	"fmt"
	"slices"

	"github.com/samyfodil/warp/internal/tier2"
)

// finish makes the built kernel a well-formed Func for the back end: unreachable blocks gone, trivial
// phis folded, critical edges split (an edge's phi moves then always sit in a block of one
// successor), dead values gone, then tier2.Check.
func (b *B) finish() (*tier2.Func, error) {
	if b.cur != nil {
		b.fail("a path ends without Answer or Decline")
	}
	for blk := range b.incomp {
		if !b.sealed[blk] {
			b.fail("b%d is never sealed", blk.ID)
		}
	}
	if b.err != nil {
		return nil, b.err
	}
	f := b.f
	dropUnreachable(f)
	foldTrivialPhis(f)
	splitCriticalEdges(f)
	dropDead(f)
	if err := tier2.Check(f); err != nil {
		return nil, fmt.Errorf("kbuild %s: %v\n%s", f.Kernel, err, f)
	}
	return f, nil
}

func dropUnreachable(f *tier2.Func) {
	seen := map[*tier2.Block]bool{}
	var walk func(*tier2.Block)
	walk = func(blk *tier2.Block) {
		if seen[blk] {
			return
		}
		seen[blk] = true
		for _, s := range blk.Succs {
			walk(s)
		}
	}
	walk(f.Entry())
	for _, blk := range f.Blocks {
		if seen[blk] {
			continue
		}
		for _, s := range blk.Succs {
			if !seen[s] {
				continue
			}
			i := slices.Index(s.Preds, blk)
			s.Preds = slices.Delete(s.Preds, i, i+1)
			for _, v := range s.Values {
				if v.Op == tier2.OpPhi {
					v.Args[i].Uses--
					v.Args = slices.Delete(v.Args, i, i+1)
				}
			}
		}
		for _, v := range blk.Values {
			for _, a := range v.Args {
				a.Uses--
			}
		}
	}
	f.Blocks = slices.DeleteFunc(f.Blocks, func(blk *tier2.Block) bool { return !seen[blk] })
}

// replaceUses makes every use of old a use of x.
func replaceUses(f *tier2.Func, old, x *tier2.Value) {
	for _, blk := range f.Blocks {
		for _, v := range blk.Values {
			for i, a := range v.Args {
				if a == old {
					v.SetArg(i, x)
				}
			}
		}
		if blk.Control == old {
			blk.Control = x
			old.Uses--
			x.Uses++
		}
	}
}

func foldTrivialPhis(f *tier2.Func) {
	for changed := true; changed; {
		changed = false
		for _, blk := range f.Blocks {
			for _, v := range blk.Values {
				if v.Op != tier2.OpPhi || v.Uses < 0 {
					continue
				}
				var same *tier2.Value
				trivial := true
				for _, a := range v.Args {
					if a == v || a == same {
						continue
					}
					if same != nil {
						trivial = false
						break
					}
					same = a
				}
				if !trivial || same == nil {
					continue
				}
				replaceUses(f, v, same)
				for _, a := range v.Args {
					a.Uses--
				}
				v.Args = nil
				v.Uses = -1 // gone: dropped below
				changed = true
			}
			blk.Values = slices.DeleteFunc(blk.Values, func(v *tier2.Value) bool { return v.Uses < 0 })
		}
	}
}

func splitCriticalEdges(f *tier2.Func) {
	for _, blk := range slices.Clone(f.Blocks) {
		if len(blk.Succs) < 2 {
			continue
		}
		for si, s := range blk.Succs {
			if len(s.Preds) < 2 {
				continue
			}
			mid := f.NewBlock(tier2.BlockPlain, -1)
			blk.Succs[si] = mid
			mid.Preds = []*tier2.Block{blk}
			mid.Succs = []*tier2.Block{s}
			s.Preds[slices.Index(s.Preds, blk)] = mid
		}
	}
}

func dropDead(f *tier2.Func) {
	for changed := true; changed; {
		changed = false
		for _, blk := range f.Blocks {
			blk.Values = slices.DeleteFunc(blk.Values, func(v *tier2.Value) bool {
				if v.Uses > 0 || v.Op.HasEffect() {
					return false
				}
				for _, a := range v.Args {
					a.Uses--
				}
				changed = true
				return true
			})
		}
	}
}
