package tier2

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/liveness"
)

// liveSet is a set of registers.
type liveSet []uint64

func (s liveSet) has(r uint16) bool { return s[r/64]&(1<<(r%64)) != 0 }

// computeLiveness is the registers live into each reachable instruction of fn: those it or a later
// instruction may read before a write that covers every completion, and inside a try region what
// its handler's block reads (a throw from a safe point continues there in baseline code). reach
// covers the handler blocks too. nil means an instruction the effects model does not cover.
func computeLiveness(fn *Fn, leader, reach []bool, inner []int32) []liveSet {
	n, nr := fn.Len(), int(fn.Proto.NumRegs)
	words := (nr + 63) / 64
	reads, writes := make([][]uint16, n), make([][]uint16, n)
	for ip := 0; ip < n; ip++ {
		if !reach[blockStart(leader, ip)] {
			continue
		}
		op, a, b, c := fn.Instr(ip)
		ok := liveness.Effects(fn.Art, fn.Proto, ip, op, a, b, c, func(r uint16) {
			if int(r) < nr {
				reads[ip] = append(reads[ip], r)
			}
		}, func(r uint16) {
			if int(r) < nr {
				writes[ip] = append(writes[ip], r)
			}
		})
		if !ok {
			return nil
		}
	}
	live := make([]liveSet, n)
	backing := make([]uint64, n*words)
	for ip := range live {
		live[ip] = backing[ip*words : (ip+1)*words]
	}
	var starts []int
	for ip := 0; ip < n; ip++ {
		if leader[ip] && reach[ip] {
			starts = append(starts, ip)
		}
	}
	out := make(liveSet, words)
	for changed := true; changed; {
		changed = false
		for k := len(starts) - 1; k >= 0; k-- {
			start := starts[k]
			end := start + 1
			for end < n && !leader[end] {
				end++
			}
			clear(out)
			for _, s := range succIPs(fn, leader, start) {
				for w := range out {
					out[w] |= live[s][w]
				}
			}
			for ip := end - 1; ip >= start; ip-- {
				for _, r := range writes[ip] {
					out[r/64] &^= 1 << (r % 64)
				}
				for _, r := range reads[ip] {
					out[r/64] |= 1 << (r % 64)
				}
				if h := inner[ip]; h >= 0 {
					// The handler binds B (B and B+1 for a finally) before its block runs.
					_, _, b, c := fn.Instr(int(h))
					hl := live[fn.Target(int(h))]
					for w := range out {
						m := hl[w]
						for r := b; r <= b+c; r++ {
							if int(r)/64 == w {
								m &^= 1 << (r % 64)
							}
						}
						out[w] |= m
					}
				}
				for w := range out {
					if live[ip][w] != out[w] {
						live[ip][w] = out[w]
						changed = true
					}
				}
			}
		}
	}
	keep := func(from, to, r0, r1 int) {
		for ip := from; ip < min(to, n); ip++ {
			for r := r0; r < min(r1, nr); r++ {
				live[ip][r/64] |= 1 << (r % 64)
			}
		}
	}
	// A call can read a sloppy function's legacy arguments, its parameters' slots, and those of a
	// call spliced in with its frame kept (the run's this, function object and arguments): every
	// frame state keeps them.
	if fn.Proto.LegacyAccessors() {
		keep(0, n, 0, int(fn.Proto.NumParams))
	}
	for _, run := range fn.Proto.Inlines() {
		if !run.Framed || run.Proto != 0 && int(run.Proto) <= len(fn.Art.Funcs) && !fn.Art.Funcs[run.Proto-1].LegacyAccessors() {
			continue
		}
		keep(int(run.Start), int(run.End), int(run.Base), int(run.Base)+2+int(run.Argc))
	}
	return live
}

// blockStart is the leader of the block holding ip.
func blockStart(leader []bool, ip int) int {
	for !leader[ip] {
		ip--
	}
	return ip
}

// handlerStacks is, per instruction, its innermost active handler's OPPUSHHANDLER instruction (-1
// for none), and which instructions normal and exceptional control reach; ok false when two paths
// reach an instruction with different handler stacks.
func handlerStacks(fn *Fn) (inner []int32, seen []bool, ok bool) {
	n := fn.Len()
	inner, seen = make([]int32, n), make([]bool, n)
	stacks := make([][]int32, n)
	type seed struct {
		i  int
		st []int32
	}
	work := []seed{{0, nil}}
	for len(work) > 0 {
		s := work[len(work)-1]
		work = work[:len(work)-1]
		if s.i < 0 || s.i >= n {
			return nil, nil, false
		}
		if seen[s.i] {
			if !slices.Equal(stacks[s.i], s.st) {
				return nil, nil, false
			}
			continue
		}
		seen[s.i], stacks[s.i] = true, s.st
		inner[s.i] = -1
		if len(s.st) > 0 {
			inner[s.i] = s.st[len(s.st)-1]
		}
		op, _, _, _ := fn.Instr(s.i)
		next := s.st
		switch {
		case op == bytecode.OpPushHandler:
			work = append(work, seed{fn.Target(s.i), s.st})
			next = append(slices.Clip(s.st), int32(s.i))
		case op == bytecode.OpPopHandler:
			if len(s.st) == 0 {
				return nil, nil, false
			}
			next = s.st[: len(s.st)-1 : len(s.st)-1]
		case op == bytecode.OpReturn || op == bytecode.OpThrow || op == bytecode.OpThrowTypeError ||
			op == bytecode.OpThrowReferenceError:
			continue
		case op == bytecode.OpJump:
			work = append(work, seed{fn.Target(s.i), s.st})
			continue
		case isJump(op):
			work = append(work, seed{fn.Target(s.i), s.st})
		}
		work = append(work, seed{s.i + 1, next})
	}
	for i := range inner {
		if !seen[i] {
			inner[i] = -1
		}
	}
	return inner, seen, true
}
