package runtime

// A regexp in machine code: String.prototype.replace and RegExp.prototype.test run a pattern that has a
// byte-scan form (syntax.Simple) over an all-ASCII subject in their jitcore builtins, under the same
// proof as reSimpleReplace and reSimpleTest. The builtin reads what Go keeps in the arena for it:
//
//   - the matcher's byte-scan program, a pinned TagReScan cell each RegExp cell of the matcher names
//     (value.ReScanOff), made the first time Go runs the pattern that way and given to every cell born
//     after;
//   - the realm's regexp protector, mirrored in a word of its protos cell (value.RealmReWatchSlot),
//     and the interned "lastIndex" beside it;
//   - the realm's last match, which the builtin notes in the protos cell (value.RealmReLastSlot) and
//     Go takes over into vm.reLast before it reads or writes that record (reTakeNative).

import (
	"github.com/samyfodil/warp/internal/regexp2/syntax"
	"github.com/samyfodil/warp/internal/value"
)

// fillRegExpCell writes a new TagRegExp cell's source, flag bits and matcher slot, and the matcher's
// byte-scan program when it has one.
func (vm *VM) fillRegExpCell(cell, src, bits, slot uint32) {
	vm.writeU32(cell, value.ReSourceOff, src)
	vm.writeU32(cell, value.ReFlagsOff, bits)
	vm.writeU32(cell, value.ReProgOff, slot)
	if slot != 0 {
		vm.writeU32(cell, value.ReScanOff, vm.reProgs[slot-1].scan)
	}
}

// reNoteScan gives the RegExp cell its matcher's byte-scan program, made from sp if need be.
func (vm *VM) reNoteScan(cell uint32, sp *syntax.Simple) error {
	slot := vm.readU32(cell, value.ReProgOff)
	if sp == nil || slot == 0 || vm.readU32(cell, value.ReScanOff) != 0 {
		return nil
	}
	e := &vm.reProgs[slot-1]
	if e.scan == 0 {
		c, err := vm.mem.Alloc(value.TagReScan, value.ReScanLitOff+uint32(len(sp.Lit)))
		if err != nil {
			return err
		}
		var flags uint32
		if sp.Lit != "" {
			flags |= value.ReScanLit
		}
		if sp.Begin {
			flags |= value.ReScanBegin
		}
		if sp.End {
			flags |= value.ReScanEnd
		}
		max := uint32(value.ReScanUnbounded)
		if sp.Max >= 0 {
			max = uint32(sp.Max)
		}
		body := vm.mem.Body(c)
		for i, in := range sp.In {
			if in {
				body[value.ReScanClassOff+i] = 1
			}
		}
		copy(body[value.ReScanLitOff:], sp.Lit)
		vm.writeU32(uint32(c), value.ReScanFlagsOff, flags)
		vm.writeU32(uint32(c), value.ReScanMinOff, uint32(sp.Min))
		vm.writeU32(uint32(c), value.ReScanMaxOff, max)
		vm.writeU32(uint32(c), value.ReScanLenOff, uint32(len(sp.Lit)))
		vm.mem.Pin(c)
		e.scan = uint32(c)
	}
	vm.writeU32(cell, value.ReScanOff, e.scan)
	return nil
}

// reSetTripped sets w's state and the word of its realm's protos cell that mirrors it.
func (vm *VM) reSetTripped(w *reWatch, tripped bool) {
	w.tripped = tripped
	if w.mirror != 0 {
		var stands uint32
		if !tripped {
			stands = 1
		}
		vm.writeU32(w.mirror, int(value.RealmReWatchSlot)*4, stands)
	}
}

// publishRegExpWords writes the regexp words of the running realm's protos cell: its protector's
// state and the interned "lastIndex".
func (vm *VM) publishRegExpWords() {
	m := vm.realmProtoMirrorRef
	var stands uint32
	if i := vm.reWatchIndex(); i >= 0 {
		w := &vm.reWatches[i]
		w.mirror = m
		if !w.tripped {
			stands = 1
		}
	}
	key := vm.reInternKeys()
	if key == 0 {
		stands = 0
	}
	vm.writeU32(m, int(value.RealmReWatchSlot)*4, stands)
	vm.writeU32(m, int(value.RealmReLastIndexSlot)*4, key)
}

// reLastWord is the offset in a protos cell of word i of the last match a jitcore builtin noted.
func reLastWord(i int) int { return (int(value.RealmReLastSlot) + i) * 4 }

// reTakeNative makes the last match a jitcore builtin noted in the running realm the realm's record,
// when it is the newer.
func (vm *VM) reTakeNative() {
	m := vm.realmProtoMirrorRef
	if m == 0 {
		return
	}
	subj := vm.readU32(m, reLastWord(value.ReLastSubj))
	if subj == 0 {
		return
	}
	vm.writeU32(m, reLastWord(value.ReLastSubj), 0)
	r := vm.reLast
	if r == nil {
		return
	}
	// The matcher compiled before its byte-scan program was made, and stays compiled.
	prog := vm.reProgs[vm.readU32(m, reLastWord(value.ReLastProg))-1].prog
	*r = reLastMatch{prog: prog, val: value.NewString(subj), bits: vm.readU32(m, reLastWord(value.ReLastBits)),
		start: int(vm.readU32(m, reLastWord(value.ReLastStart))), anchored: vm.readU32(m, reLastWord(value.ReLastAnchored)) != 0}
}

// reDropNative is a match Go notes: the one a jitcore builtin noted before it is the older.
func (vm *VM) reDropNative() {
	if m := vm.realmProtoMirrorRef; m != 0 {
		vm.writeU32(m, reLastWord(value.ReLastSubj), 0)
	}
}

// markNativeMatch marks the subject of the last match a jitcore builtin noted in realm r.
func (vm *VM) markNativeMatch(r *realmFields) {
	if m := r.realmProtoMirrorRef; m != 0 {
		if s := vm.readU32(m, reLastWord(value.ReLastSubj)); s != 0 {
			vm.markReachable(value.NewString(s))
		}
	}
}
