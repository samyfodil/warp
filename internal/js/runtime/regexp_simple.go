package runtime

import (
	"strings"
	"unsafe"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/regexp2"
	"github.com/samyfodil/warp/internal/regexp2/syntax"
	"github.com/samyfodil/warp/internal/value"
)

// An all-ASCII String subject is matched straight off its flat cell's bytes: no copy out of the arena
// and no decode to code units, and no Go allocation. A program with a byte-scan form (syntax.Simple:
// an ASCII literal or a run of one class, optionally anchored, no capture group) needs no matcher at
// all; any other runs over the bytes widened to runes in a buffer the VM reuses (reASCIIInput), whose
// rune, unit and byte indices are all the same. Every other subject takes the general path, unchanged.

// reSimpleSubject is the String subj as a view of its flat cell when every unit is ASCII (byte i is
// then code unit i, which every index here counts in); ok false otherwise.
func (vm *VM) reSimpleSubject(subj value.Value) (flat uint32, s string, ok bool, err error) {
	if !subj.IsString() {
		return 0, "", false, nil
	}
	if flat, err = vm.flattenStr(subj.Ref()); err != nil {
		return 0, "", false, err
	}
	if vm.stringAsciiState(flat) != value.StrAsciiYes {
		return 0, "", false, nil
	}
	return flat, vm.mem.ViewString(flat), true, nil
}

// reASCIIProg is the RegExp cell's program and its byte-scan form (nil without one), or a nil program:
// one that does not compile (the general path raises its error), or flag bits in refuse.
func (vm *VM) reASCIIProg(cell, refuse uint32) (*regexp2.Regexp, *syntax.Simple) {
	if vm.readU32(cell, value.ReFlagsOff)&refuse != 0 {
		return nil, nil
	}
	prog, err := vm.regExpProg(cell)
	if err != nil {
		return nil, nil
	}
	return prog, prog.Simple()
}

// reASCIIRunesKeep is the longest rune buffer (runes) reASCIIInput keeps for the next subject.
const reASCIIRunesKeep = 1 << 16

// reASCIIInput is the matcher input for the all-ASCII view s of the flat cell flat: its bytes widened
// to runes, polling after each pollBlock of them. It serves searches that run no JS and allocate
// nothing until they are done with it (s aliases the arena). The same cell with no Sweep since (so not
// freed and reused: its contents are the ones widened last) reuses the runes, as a run of regexps over
// one subject asks.
func (vm *VM) reASCIIInput(flat uint32, s string) (*regexp2.Subject, error) {
	gen := vm.mem.SweepGen()
	if in := &vm.reWideInput; flat == vm.reWideRef && gen == vm.reWideGen && len(in.Runes) == len(s) && in.Runes != nil {
		in.ASCII, in.Interrupt = s, vm.mem.InterruptFlag()
		return in, nil
	}
	vm.reWideRef, vm.reWideGen = 0, 0
	r := vm.reWideRunes[:0]
	if cap(r) < len(s) {
		r = make([]rune, 0, len(s))
	}
	r = r[:len(s)]
	for lo := 0; lo < len(s); lo += pollBlock {
		if lo > 0 {
			if err := vm.pollBy(pollBlock); err != nil {
				return nil, err
			}
		}
		for i, c := range []byte(s[lo:min(lo+pollBlock, len(s))]) {
			r[lo+i] = rune(c)
		}
	}
	if cap(r) <= reASCIIRunesKeep {
		vm.reWideRunes = r
		vm.reWideRef, vm.reWideGen = flat, gen
	}
	vm.reWideInput = regexp2.Subject{Runes: r, ASCII: s, IsASCII: true, Interrupt: vm.mem.InterruptFlag()}
	return &vm.reWideInput, nil
}

// reASCIIMatch reports whether prog (the cell's) matches the all-ASCII view s of the flat cell flat at
// or after position 0.
func (vm *VM) reASCIIMatch(cell uint32, prog *regexp2.Regexp, sp *syntax.Simple, flat uint32, s string) (bool, error) {
	if sp != nil {
		st, _, err := sp.Find(s, 0, vm.mem.InterruptFlag())
		return st >= 0, vm.reErr(err)
	}
	in, err := vm.reASCIIInput(flat, s)
	if err != nil {
		return false, err
	}
	var hit bool
	if own := vm.regExpOwned(cell); own != nil {
		hit, err = own.MatchSubject(in, 0)
	} else {
		hit, err = prog.MatchSubject(in, 0)
	}
	return hit, vm.reErr(err)
}

// reSimpleExec is RegExpBuiltinExec(rx, subj) for a non-global, non-sticky rx and an all-ASCII
// subject: its only observable step is then the read of lastIndex, effect-free when rx's own
// lastIndex holds a Number, and it writes nothing. A miss is null; a match is built as
// buildMatchResultSpans builds it, unless the result needs more than that (the d flag, named groups,
// more groups than one allocation takes), when ok is false: the caller runs the exec in full, nothing
// having been observed.
func (vm *VM) reSimpleExec(rx, subj value.Value, cell uint32) (value.Value, bool, error) {
	prog, sp := vm.reASCIIProg(cell, value.ReGlobal|value.ReSticky)
	if prog == nil || !vm.reOwnLastIndex(rx) {
		return value.Undefined, false, nil
	}
	if _, ok := vm.reLastIndexNumber(rx); !ok {
		return value.Undefined, false, nil
	}
	flat, s, ok, err := vm.reSimpleSubject(subj)
	if !ok || err != nil {
		return value.Undefined, false, err
	}
	hit, err := vm.reASCIIMatch(cell, prog, sp, flat, s)
	if err != nil || !hit {
		return value.Null, err == nil, err
	}
	vm.reMatchedString(prog, vm.readU32(cell, value.ReFlagsOff), subj, 0, false)
	if vm.readU32(cell, value.ReFlagsOff)&value.ReHasIndices != 0 || prog.NamedGroups() || prog.GroupCount() > reResultOneCellMax ||
		vm.arrayProto == 0 || !reResultOneCell || vm.reInternKeys() == 0 {
		return value.Undefined, false, nil
	}
	spans := vm.reSpans[:0]
	if sp != nil {
		st, en, err := sp.Find(s, 0, vm.mem.InterruptFlag())
		if err != nil {
			return value.Undefined, true, vm.reErr(err)
		}
		spans = append(spans, st, en-st)
	} else {
		in, err := vm.reASCIIInput(flat, s)
		if err != nil {
			return value.Undefined, true, err
		}
		var rerr error
		if own := vm.regExpOwned(cell); own != nil {
			spans, rerr = own.FindGroupSpans(in, 0, false, spans)
		} else {
			spans, rerr = prog.FindGroupSpans(in, 0, false, spans)
		}
		if err := vm.reErr(rerr); err != nil || spans == nil {
			return value.Undefined, err != nil, err
		}
	}
	vm.reSpans = spans
	// The pieces are copied after the result's allocation, which may move the arena: from a copy.
	text := append(vm.reText[:0], vm.mem.ViewString(flat)...)
	if cap(text) <= reASCIIRunesKeep {
		vm.reText = text
	}
	v, err := vm.buildMatchResultOne(spans, unsafe.String(unsafe.SliceData(text), len(text)), spans[0], subj)
	return v, true, err
}

// reSimpleTest is RegExp.prototype.test(subj) for a pristine (rePristine with reNeedExec), non-global,
// non-sticky rx and an all-ASCII String subject: RegExpExec runs the intrinsic exec, whose lastIndex
// read is effect-free for a Number and which writes nothing. ok false: the caller takes the general
// path, nothing having been observed.
func (vm *VM) reSimpleTest(rx, subj value.Value) (hit, ok bool, err error) {
	cell, ok := vm.rePristine(rx, reNeedExec)
	if !ok {
		return false, false, nil
	}
	prog, sp := vm.reASCIIProg(cell, value.ReGlobal|value.ReSticky)
	if prog == nil {
		return false, false, nil
	}
	if err := vm.reNoteScan(cell, sp); err != nil {
		return false, true, err
	}
	if _, ok := vm.reLastIndexNumber(rx); !ok {
		return false, false, nil
	}
	flat, s, ok, err := vm.reSimpleSubject(subj)
	if !ok || err != nil {
		return false, false, err
	}
	hit, err = vm.reASCIIMatch(cell, prog, sp, flat, s)
	if hit {
		vm.reMatchedString(prog, vm.readU32(cell, value.ReFlagsOff), subj, 0, false)
	}
	return hit, true, err
}

// reSimpleReplace is RegExp.prototype[@@replace](subj, repl) for a pristine (reNeedReplace), non-sticky
// rx, an all-ASCII String subject and a String replacement with no `$`: GetSubstitution is then the
// replacement itself for every match, whatever its captures. The matches are the ones the spec's exec
// loop finds: one for a
// non-global rx, whose lastIndex it only reads (effect-free for a Number); for a global one every
// match from 0, each search resuming at the previous match's end (one past an empty one), and
// lastIndex left at 0 by the failing exec that ends the loop. The result is built in one arena cell.
// ok false: the caller takes the general path, nothing having been observed.
func (vm *VM) reSimpleReplace(rx, subj, repl value.Value) (value.Value, bool, error) {
	if !subj.IsString() || !repl.IsString() {
		return value.Undefined, false, nil
	}
	cell, ok := vm.rePristine(rx, reNeedReplace)
	if !ok {
		return value.Undefined, false, nil
	}
	prog, sp := vm.reASCIIProg(cell, value.ReSticky)
	if prog == nil {
		return value.Undefined, false, nil
	}
	if err := vm.reNoteScan(cell, sp); err != nil {
		return value.Undefined, true, err
	}
	global := vm.readU32(cell, value.ReFlagsOff)&value.ReGlobal != 0
	if !global {
		if _, ok := vm.reLastIndexNumber(rx); !ok {
			return value.Undefined, false, nil
		}
	}
	replFlat, err := vm.flattenStr(repl.Ref())
	if err != nil {
		return value.Undefined, true, err
	}
	rv := vm.mem.ViewString(replFlat)
	if strings.IndexByte(rv, '$') >= 0 {
		return value.Undefined, false, nil
	}
	flat, s, ok, err := vm.reSimpleSubject(subj)
	if !ok || err != nil {
		return value.Undefined, err != nil, err
	}
	var in *regexp2.Subject
	var own *regexp2.Owned
	if sp == nil {
		if in, err = vm.reASCIIInput(flat, s); err != nil {
			return value.Undefined, true, err
		}
		own = vm.regExpOwned(cell)
	}
	spans := vm.reScanSpans[:0]
	cut := 0
	for from := 0; from <= len(s); {
		var st, en int
		if sp != nil {
			var err error
			if st, en, err = sp.Find(s, from, vm.mem.InterruptFlag()); err != nil {
				return value.Undefined, true, vm.reErr(err)
			}
		} else {
			var n int
			var rerr error
			if own != nil {
				st, n, rerr = own.FindSpan(in, from, false)
			} else {
				st, n, rerr = prog.FindSpan(in, from, false)
			}
			if err := vm.reErr(rerr); err != nil {
				return value.Undefined, true, err
			}
			en = st + n
		}
		if st < 0 {
			break
		}
		spans = append(spans, st, en)
		cut += en - st
		if !global {
			break
		}
		if err := vm.poll(); err != nil {
			return value.Undefined, true, err
		}
		from = en
		if en == st {
			from++
		}
	}
	if cap(spans) <= 1024 {
		vm.reScanSpans = spans
	}
	if n := len(spans); n > 0 {
		vm.reMatchedString(prog, vm.readU32(cell, value.ReFlagsOff), subj, spans[n-2], true)
	}
	if global {
		if err := vm.reSetLastIndex(rx, value.Number(0)); err != nil {
			return value.Undefined, true, err
		}
	}
	if len(spans) == 0 {
		return subj, true, nil
	}
	var b arenastr.Builder
	b.Init(vm.mem)
	if err := b.Grow(len(s) - cut + len(spans)/2*len(rv)); err != nil {
		return value.Undefined, true, err
	}
	// The allocation may have moved the arena: view both strings again.
	s, rv = vm.mem.ViewString(flat), vm.mem.ViewString(replFlat)
	prev := 0
	for i := 0; i < len(spans); i += 2 {
		if i&(2*pollBlock-1) == 0 && i > 0 {
			if err := vm.pollSlow(); err != nil {
				return value.Undefined, true, err
			}
		}
		if err := b.WriteString(s[prev:spans[i]]); err != nil {
			return value.Undefined, true, err
		}
		if err := b.WriteString(rv); err != nil {
			return value.Undefined, true, err
		}
		prev = spans[i+1]
	}
	if err := b.WriteString(s[prev:]); err != nil {
		return value.Undefined, true, err
	}
	ref, err := b.Finish()
	if err != nil {
		return value.Undefined, true, err
	}
	return value.NewString(ref), true, nil
}
