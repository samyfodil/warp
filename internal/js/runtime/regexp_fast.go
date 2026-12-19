package runtime

// The PRISTINE-REGEXP fast paths for split, replace, match, test and exec.
//
// The RegExp protocol is written against observable property reads: @@split looks up
// rx.constructor and its @@species, reads rx.flags (which reads eight flag getters), constructs a
// sticky splitter and then, at EVERY subject position, writes splitter.lastIndex, reads
// splitter.exec, reads lastIndex back and writes it again; @@replace does the exec/lastIndex
// round trip once per match.
//
// Every one of those reads lands on an own data property of the receiver (lastIndex) or on a
// property of %RegExp.prototype% / %RegExp% that the engine installed. When all of them are still
// the installed ones, the protocol's outcome is a function of the pattern, the flag bits and the
// subject alone, so the fast paths compute it directly from the compiled matcher -- the shape of
// V8's "unmodified RegExp" check (initial receiver map + untouched prototype + species protector).
//
// THE PROOF is the same entry-probe the fold table and the method-guard registry use: at install
// time record, per guarded property, the ADDRESS of its own entry in the holder, its key and the
// intrinsic function (the method, or the accessor's getter). While the realm's protector (reWatch)
// holds, nothing that could change a probe has happened and a check passes at once; once it trips,
// a check re-reads the name, the flags and the value at that address live and refuses on any
// mismatch -- a reassignment, an accessor conversion, a delete (which shifts or compacts entries)
// and a redefinition all read as "not pristine".
//
// THE RECEIVER must be a plain RegExp instance: a TagRegExp internal cell, [[Prototype]] exactly
// the running realm's %RegExp.prototype% (a subclass instance or another realm's regexp refuses),
// and exactly one own property, `lastIndex`, a writable data property in direct slot 0 (where
// RegExpInitialize puts it). An own `exec`, `flags`, `constructor`, symbol method or any other
// property refuses, so no own entry can shadow a probed prototype entry.
//
// A refusal runs the unchanged spec path, so a monkeypatched exec, an overridden flag getter, a
// species constructor, a frozen regexp (lastIndex not writable) and a lastIndex holding an object
// whose valueOf has effects all behave exactly as before.

import (
	"math"
	"slices"
	"sync/atomic"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/regexp2"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// The guarded properties, one probe each. The eight flag getters are guarded because the `flags`
// getter reads them (GetFlags is defined through Get(R, "global") etc.), and @@match because the
// RegExp constructor's IsRegExp reads it when @@split builds its splitter.
const (
	reGuardExec = iota
	reGuardFlags
	reGuardHasIndices
	reGuardGlobal
	reGuardIgnoreCase
	reGuardMultiline
	reGuardDotAll
	reGuardUnicode
	reGuardUnicodeSets
	reGuardSticky
	reGuardMatch
	reGuardSplit
	reGuardReplace
	reGuardCtor    // %RegExp.prototype%.constructor, a data property holding %RegExp%
	reGuardSpecies // %RegExp%[@@species], an accessor whose getter is the installed one
	reGuardCount
)

// reGuardSlotsPer is the per-probe slot count in vm.reGuardRefs: the entry address (cellRef +
// entryOff, the fold table's FoldRefEntry encoding), the key ref, and the expected function ref.
const reGuardSlotsPer = 3

// Masks of the probes each operation needs.
const (
	reNeedExec  = 1 << reGuardExec
	reNeedFlags = 1<<reGuardFlags | 1<<reGuardHasIndices | 1<<reGuardGlobal | 1<<reGuardIgnoreCase |
		1<<reGuardMultiline | 1<<reGuardDotAll | 1<<reGuardUnicode | 1<<reGuardUnicodeSets | 1<<reGuardSticky
	reNeedReplace = reNeedExec | reNeedFlags
	reNeedMatch   = reNeedExec | reNeedFlags
	reNeedSplit   = reNeedExec | reNeedFlags | 1<<reGuardMatch | 1<<reGuardCtor | 1<<reGuardSpecies
)

// installRegExpGuardTable records the probes for the running realm. All-or-nothing: if any probe
// cannot be recorded the whole table stays zero and every check refuses.
func (vm *VM) installRegExpGuardTable() error {
	vm.reGuardRefs = nil
	if vm.regexpProto == 0 || vm.regexpIntrinsicCtor == 0 {
		return nil
	}
	var err error
	type probe struct {
		id     int
		holder uint32
		key    uint32
		name   string // when key is 0
		getter bool
	}
	p := vm.regexpProto
	probes := []probe{
		{id: reGuardExec, holder: p, name: "exec"},
		{id: reGuardFlags, holder: p, name: "flags", getter: true},
		{id: reGuardHasIndices, holder: p, name: "hasIndices", getter: true},
		{id: reGuardGlobal, holder: p, name: "global", getter: true},
		{id: reGuardIgnoreCase, holder: p, name: "ignoreCase", getter: true},
		{id: reGuardMultiline, holder: p, name: "multiline", getter: true},
		{id: reGuardDotAll, holder: p, name: "dotAll", getter: true},
		{id: reGuardUnicode, holder: p, name: "unicode", getter: true},
		{id: reGuardUnicodeSets, holder: p, name: "unicodeSets", getter: true},
		{id: reGuardSticky, holder: p, name: "sticky", getter: true},
		{id: reGuardMatch, holder: p, key: vm.symMatch},
		{id: reGuardSplit, holder: p, key: vm.symSplit},
		{id: reGuardReplace, holder: p, key: vm.symReplace},
		{id: reGuardCtor, holder: p, name: "constructor"},
		{id: reGuardSpecies, holder: vm.regexpIntrinsicCtor, key: vm.symSpecies, getter: true},
	}
	refs := make([]uint32, reGuardCount*reGuardSlotsPer)
	for _, pr := range probes {
		key := pr.key
		if pr.name != "" {
			if key, err = vm.internPropKey(pr.name); err != nil {
				return err
			}
		}
		if key == 0 {
			return nil
		}
		cell, off, flags, found := vm.ownEntry(pr.holder, key)
		if !found || flags&(value.PropDeleted|value.PropPrivate) != 0 || (flags&value.PropAccessor != 0) != pr.getter {
			return nil
		}
		var fn value.Value
		if pr.getter {
			fn = vm.accessorGetter(vm.entryPayload(cell, off))
		} else {
			fn = vm.entryRaw(cell, off)
		}
		if !fn.IsFunction() {
			return nil
		}
		if pr.id == reGuardCtor && fn.Ref() != vm.regexpIntrinsicCtor {
			return nil
		}
		b := pr.id * reGuardSlotsPer
		refs[b], refs[b+1], refs[b+2] = cell+uint32(off), key, fn.Ref()
	}
	vm.reGuardRefs = refs
	vm.watchRegExpGuards()
	return nil
}

// reWatch is a realm's regexp protector: while it holds, every probe of the realm's guard table
// (installRegExpGuardTable) still reads as recorded, so a pristine check need not re-read them.
// %RegExp.prototype% and %RegExp% are watched (value.ObjWatched) and the probes' entries are in the
// entry filter, so a write of a probe's entry, any define on either object and any delete from one
// reach Go (notePromiseEntry, notePromiseObject) and trip it for good.
type reWatch struct {
	proto, ctor uint32
	entries     [reGuardCount]uint32
	tripped     bool
	mirror      uint32 // the realm's protos cell, whose value.RealmReWatchSlot word is 1 while w holds
}

// watchRegExpGuards arms the running realm's regexp protector over its guard table.
func (vm *VM) watchRegExpGuards() {
	w := reWatch{proto: vm.regexpProto, ctor: vm.regexpIntrinsicCtor, mirror: vm.realmProtoMirrorRef}
	vm.setObjFlag(w.proto, value.ObjWatched)
	vm.setObjFlag(w.ctor, value.ObjWatched)
	for id := range reGuardCount {
		w.entries[id] = vm.reGuardRefs[id*reGuardSlotsPer]
		vm.watchEntry(w.entries[id])
	}
	i := vm.reWatchIndex()
	if i < 0 {
		i = len(vm.reWatches)
		vm.reWatches = append(vm.reWatches, w)
	}
	vm.reWatches[i] = w
	vm.reSetTripped(&vm.reWatches[i], false)
}

// reWatchIndex is the running realm's regexp protector's index in vm.reWatches, -1 for none.
func (vm *VM) reWatchIndex() int {
	for i := range vm.reWatches {
		if vm.reWatches[i].proto == vm.regexpProto {
			return i
		}
	}
	return -1
}

// noteRegExpEntry trips the regexp protector one of whose probe entries is at address a.
func (vm *VM) noteRegExpEntry(a uint32) {
	for i := range vm.reWatches {
		if w := &vm.reWatches[i]; !w.tripped && slices.Contains(w.entries[:], a) {
			vm.reSetTripped(w, true)
		}
	}
}

// noteRegExpObject trips the regexp protector watching objRef.
func (vm *VM) noteRegExpObject(objRef uint32) {
	for i := range vm.reWatches {
		if w := &vm.reWatches[i]; objRef == w.proto || objRef == w.ctor {
			vm.reSetTripped(w, true)
		}
	}
}

// reGuards reports whether every probe in need still reads as recorded: at once while the running
// realm's protector holds, else by re-reading them. A tripped protector whose probes all read as
// recorded again is re-armed: the bootstrap's own defines on %RegExp.prototype% trip it.
func (vm *VM) reGuards(need uint32) bool {
	if len(vm.reGuardRefs) == 0 {
		return false
	}
	i := vm.reWatchIndex()
	if i < 0 {
		return vm.reGuardsRead(need)
	}
	w := &vm.reWatches[i]
	if !w.tripped {
		return true
	}
	if vm.reGuardsRead(1<<reGuardCount - 1) {
		vm.reSetTripped(w, false)
		return true
	}
	return vm.reGuardsRead(need)
}

// reGuardsRead re-reads every probe in need.
func (vm *VM) reGuardsRead(need uint32) bool {
	for id := 0; need != 0; id, need = id+1, need>>1 {
		if need&1 != 0 && !vm.reGuardOK(id) {
			return false
		}
	}
	return true
}

// reGuardOK re-reads one probe against live memory.
func (vm *VM) reGuardOK(id int) bool {
	b := id * reGuardSlotsPer
	entry, key, fn := vm.reGuardRefs[b], vm.reGuardRefs[b+1], vm.reGuardRefs[b+2]
	if vm.readU32(entry, value.PropNameOff) != key {
		return false
	}
	flags := vm.readU32(entry, value.PropFlagsOff)
	if flags&(value.PropDeleted|value.PropPrivate) != 0 {
		return false
	}
	var v value.Value
	if id == reGuardSpecies || (id >= reGuardFlags && id <= reGuardSticky) {
		if flags&value.PropAccessor == 0 {
			return false
		}
		v = vm.accessorGetter(vm.entryPayload(entry, 0))
	} else {
		if flags&value.PropAccessor != 0 {
			return false
		}
		v = vm.entryRaw(entry, 0) // a shared box has KindBox, never KindFunction
	}
	return v.Kind == value.KindFunction && v.Ref() == fn
}

// reOwnLastIndex reports whether rx's direct entry 0 is its own `lastIndex` data property (not an
// accessor, not a shared box) -- the slot RegExpInitialize defines it in. Get(rx, "lastIndex") is
// then exactly that entry's value, whatever rx's prototype is, since an own property is found
// before the prototype is consulted.
func (vm *VM) reOwnLastIndex(rx value.Value) bool {
	if !rx.IsObjectLike() || vm.reInternKeys() == 0 {
		return false
	}
	o := rx.Ref()
	if vm.readU32(o, value.ObjCountOff) == 0 || vm.readU32(o, value.ObjEntriesOff+value.PropNameOff) != vm.lastIndexKey {
		return false
	}
	if vm.readU32(o, value.ObjEntriesOff+value.PropFlagsOff)&(value.PropAccessor|value.PropDeleted|value.PropPrivate) != 0 {
		return false
	}
	return !vm.entryRaw(o, value.ObjEntriesOff).IsBox()
}

// reGetLastIndex is Get(rx, "lastIndex").
func (vm *VM) reGetLastIndex(rx value.Value) (value.Value, error) {
	if vm.reOwnLastIndex(rx) {
		return vm.entryRaw(rx.Ref(), value.ObjEntriesOff), nil
	}
	return vm.getMember(rx.Ref(), "lastIndex")
}

// reSetLastIndex is Set(rx, "lastIndex", v, true) (setRegExpLastIndex): an own writable data
// property is overwritten in place, exactly what [[Set]] does to it; anything else takes the
// generic path, which also raises the TypeError for a non-writable one.
func (vm *VM) reSetLastIndex(rx, v value.Value) error {
	if vm.reOwnLastIndex(rx) && vm.readU32(rx.Ref(), value.ObjEntriesOff+value.PropFlagsOff)&value.PropWritable != 0 {
		vm.setEntryValue(rx.Ref(), rx.Ref(), value.ObjEntriesOff, v)
		return nil
	}
	return vm.setRegExpLastIndex(rx, v)
}

// rePristine reports whether rx is a plain RegExp instance of the running realm whose every probe
// in need still holds (see the file comment), returning its TagRegExp cell.
func (vm *VM) rePristine(rx value.Value, need uint32) (uint32, bool) {
	cell, ok := vm.rePristineCheck(rx, need)
	if ZZRegExpFastHook != nil {
		ZZRegExpFastHook(need, ok)
	}
	return cell, ok
}

// ZZRegExpFastHook reports every pristine decision -- the probe mask asked for and the answer.
// Probe seam, nil in production: the tests use it to prove a fast path is actually taken (and
// refused where it must be), which an output comparison alone cannot.
var ZZRegExpFastHook func(need uint32, ok bool)

func (vm *VM) rePristineCheck(rx value.Value, need uint32) (uint32, bool) {
	if rx.Kind != value.KindObject || len(vm.reGuardRefs) == 0 {
		return 0, false
	}
	o := rx.Ref()
	cell := vm.objInternal(o)
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagRegExp ||
		vm.readU32(o, value.ObjProtoOff) != vm.regexpProto || vm.readU32(o, value.ObjCountOff) != 1 ||
		!vm.reOwnLastIndex(rx) ||
		vm.readU32(o, value.ObjEntriesOff+value.PropFlagsOff)&value.PropWritable == 0 {
		return 0, false
	}
	if !vm.reGuards(need) {
		return 0, false
	}
	return cell, true
}

// reLastIndexNumber is rx's own lastIndex as a ToLength'd integer when it holds a Number, whose
// ToLength has no effect; ok false otherwise (an object's valueOf, a string's parse: the spec path).
func (vm *VM) reLastIndexNumber(rx value.Value) (int, bool) {
	v := vm.entryRaw(rx.Ref(), value.ObjEntriesOff)
	if !v.IsNumber() {
		return 0, false
	}
	return int(clampLength(vm.toNumber(v))), true
}

// reFastScan is regExpAllMatches for a pristine rx (rePristine with reNeedExec): every RegExpExec
// is RegExpBuiltinExec, the lastIndex reads see the values the loop itself wrote, and only the
// FINAL lastIndex is observable afterwards -- so the matches are found straight off the compiled
// matcher and lastIndex is written once, with the value the spec loop leaves behind (0 after the
// failing exec that ends a global loop). each gets every match in order, with its extent in code
// units; m is the full match, or nil in spans mode, where only the extent is computed (no Match is
// built). ok false -- only for a non-global rx whose lastIndex is not a Number -- means the caller
// takes the spec path (nothing has been written or reported).
func (vm *VM) reFastScan(rx value.Value, cell uint32, sub *reSubject, global, spans bool, each func(m *regexp2.Match, start, end int)) (bool, error) {
	bits := vm.readU32(cell, value.ReFlagsOff)
	prog, cerr := vm.regExpProg(cell)
	if cerr != nil { // what RegExpBuiltinExec raises (execRegExpMatch)
		return true, &ThrownError{Value: mustError(vm, "SyntaxError", cerr.Error())}
	}
	sticky := bits&value.ReSticky != 0
	unicode := bits&(value.ReUnicode|value.ReUnicodeSets) != 0
	var in *reInput
	var err error
	if spans {
		in, err = vm.reScanInputOf(sub, bits)
	} else {
		in, err = vm.reInputOf(sub, bits)
	}
	if err != nil {
		return true, err
	}
	size := len(sub.units)
	var ierr error
	find := func(li int) (*regexp2.Match, int, int, bool) {
		if spans {
			mi, ml, rerr := prog.FindSpan(&in.subj, in.runeAt(li), sticky)
			if ierr = vm.reErr(rerr); mi < 0 {
				return nil, 0, 0, false
			}
			return nil, in.unit(mi), in.unit(mi + ml), true
		}
		m, rerr := prog.FindSubject(&in.subj, in.runeAt(li), sticky)
		if ierr = vm.reErr(rerr); m == nil {
			return nil, 0, 0, false
		}
		return m, in.unit(m.Index), in.unit(m.Index + m.Length), true
	}
	if !global {
		// One RegExpBuiltinExec. A non-global, non-sticky exec reads lastIndex (ToLength, which a
		// Number makes effect-free) and ignores it; a sticky one starts there.
		li, ok := vm.reLastIndexNumber(rx)
		if !ok {
			return false, nil
		}
		if !sticky {
			li = 0
		}
		if li > size {
			return true, vm.reSetLastIndex(rx, value.Number(0)) // sticky: reset and fail
		}
		m, start, end, hit := find(li)
		if ierr != nil {
			return true, ierr
		}
		if !hit {
			if sticky {
				return true, vm.reSetLastIndex(rx, value.Number(0))
			}
			return true, nil
		}
		vm.reMatched(prog, bits, sub, start, true)
		if sticky {
			if err := vm.reSetLastIndex(rx, value.Number(float64(end))); err != nil {
				return true, err
			}
		}
		each(m, start, end)
		return true, nil
	}
	// Global: lastIndex := 0, then exec until null. Each exec starts at the previous match's end
	// (advanced one code point / unit past an empty match) and the null exec resets lastIndex to 0.
	li, last := 0, -1
	intr := vm.mem.InterruptFlag()
	for li <= size {
		if atomic.LoadUint32(intr) != 0 {
			return true, vm.interruptErr()
		}
		m, start, end, hit := find(li)
		if ierr != nil {
			return true, ierr
		}
		if !hit {
			break
		}
		each(m, start, end)
		last, li = start, end
		if end == start {
			li = advanceStringIndex(sub.units, li, unicode)
		}
	}
	if last >= 0 {
		vm.reMatched(prog, bits, sub, last, true)
	}
	return true, vm.reSetLastIndex(rx, value.Number(0))
}

// reFastAllMatches is reFastScan collecting regExpAllMatches' result list.
func (vm *VM) reFastAllMatches(rx value.Value, cell uint32, sub *reSubject, global bool) ([]reResult, bool, error) {
	var results []reResult
	bits := vm.readU32(cell, value.ReFlagsOff)
	in, err := vm.reInput(sub, bits&(value.ReUnicode|value.ReUnicodeSets) != 0)
	if err != nil {
		return nil, true, err
	}
	ok, err := vm.reFastScan(rx, cell, sub, global, false, func(m *regexp2.Match, _, _ int) {
		results = append(results, reResult{raw: true, hit: true, m: m, in: in, bits: bits})
	})
	return results, ok, err
}

// reFastReplaceSpans is @@replace's whole result for a pristine rx with NO capture groups and a
// replacement STRING: each match contributes GetSubstitution(matched, S, position, « », undefined,
// template), which needs only the match's extent -- so no Match is built and no capture list is
// formed. A template without `$` is its own substitution. ok false: the caller takes the general path.
func (vm *VM) reFastReplaceSpans(rx value.Value, cell uint32, sub *reSubject, global bool, tmpl []uint16) (value.Value, bool, error) {
	units := sub.units
	dollar := false
	for _, c := range tmpl {
		if c == '$' {
			dollar = true
			break
		}
	}
	var out []uint16
	nextPos := 0
	var serr error
	ok, err := vm.reFastScan(rx, cell, sub, global, true, func(_ *regexp2.Match, start, end int) {
		if serr != nil {
			return
		}
		if out == nil {
			out = make([]uint16, 0, len(units)+len(tmpl))
		}
		out = append(out, units[nextPos:start]...)
		if dollar {
			r, e := vm.regexpSubstitute(units[start:end], units, start, nil, value.Undefined, tmpl)
			if e != nil {
				serr = e
				return
			}
			out = append(out, r...)
		} else {
			out = append(out, tmpl...)
		}
		nextPos = end
	})
	if !ok {
		return value.Undefined, false, nil
	}
	if err == nil {
		err = serr
	}
	if err != nil {
		return value.Undefined, true, err
	}
	if out == nil { // no match: S itself
		sv, e := vm.subjectValue(sub)
		return sv, true, e
	}
	out = append(out, units[nextPos:]...)
	v, e := vm.AllocString(wtf8.Encode(out))
	return v, true, e
}

// reFastReplaceFnSpans is @@replace's whole result for a pristine rx with NO capture groups and a
// replacer FUNCTION: the matches are taken as extents only (no Match is built), all of them before the
// replacer first runs, as the spec's exec loop completes before its result list is walked; then each
// match's replacement is replacer(matched, position, S). ok false: the caller takes the general path.
func (vm *VM) reFastReplaceFnSpans(rx value.Value, cell uint32, sub *reSubject, global bool, fn value.Value) (value.Value, bool, error) {
	var buf [32]int
	spans := buf[:0]
	ok, err := vm.reFastScan(rx, cell, sub, global, true, func(_ *regexp2.Match, start, end int) {
		spans = append(spans, start, end)
	})
	if !ok {
		return value.Undefined, false, nil
	}
	if err != nil {
		return value.Undefined, true, err
	}
	sv, err := vm.subjectValue(sub)
	if err != nil || len(spans) == 0 { // no match: S itself
		return sv, true, err
	}
	units := sub.units
	out := make([]uint16, 0, len(units))
	nextPos := 0
	for k := 0; k < len(spans); k += 2 {
		if err := vm.poll(); err != nil {
			return value.Undefined, true, err
		}
		start, end := spans[k], spans[k+1]
		matched, err := vm.reSubstring(sub, start, end)
		if err != nil {
			return value.Undefined, true, err
		}
		res, err := vm.call3(fn, value.Undefined, matched, value.Number(float64(start)), sv)
		if err != nil {
			return value.Undefined, true, err
		}
		toString := vm.toStringErr // V8 replaces through a non-global regexp in C++
		if global {
			toString = vm.toStringInline
		}
		rs, err := toString(res)
		if err != nil {
			return value.Undefined, true, err
		}
		out = append(out, units[nextPos:start]...)
		out = wtf8.AppendDecode(out, rs)
		nextPos = end
	}
	out = append(out, units[nextPos:]...)
	v, err := vm.AllocString(wtf8.Encode(out))
	return v, true, err
}

// reFastSplit is RegExp.prototype[@@split] past ToString(S) for a pristine rx (rePristine with
// reNeedSplit). SpeciesConstructor yields %RegExp% (constructor and @@species are the installed
// ones), Get(rx, "flags") is the flag bits' string, and the splitter %RegExp%(rx, flags+"y") is a
// fresh object nothing else can reach, with the installed exec, compiled from rx's own source --
// its construction has no observable effect (IsRegExp(rx) reads the installed @@match) and its
// program is rx's (g/y/d do not change the compiled program, see reCompileOpts).
//
// The spec loop tries a STICKY match at q = p, p+1, ... and takes the first that succeeds (unless
// it ends at p, i.e. an empty match at p, which advances q). An unanchored search from q returns the
// match at exactly that first succeeding position -- the backtracker's match at a start position
// does not depend on how the start was reached -- so each split point costs one search instead of
// one exec per position. In unicode mode both step by code points (AdvanceStringIndex, and the
// matcher's runes); otherwise both step by code units.
func (vm *VM) reFastSplit(cell uint32, sub *reSubject, limArg value.Value) (value.Value, error) {
	bits := vm.readU32(cell, value.ReFlagsOff)
	prog, cerr := vm.regExpProg(cell)
	if cerr != nil {
		return value.Undefined, &ThrownError{Value: mustError(vm, "SyntaxError", cerr.Error())}
	}
	unicode := bits&(value.ReUnicode|value.ReUnicodeSets) != 0
	lim := int64(1)<<32 - 1
	if limArg != value.Undefined {
		n, e := vm.toNumberErr(limArg)
		if e != nil {
			return value.Undefined, e
		}
		lim = int64(value.ToUint32(n))
	}
	if lim == 0 {
		return vm.newArrayLen(0)
	}
	units := sub.units
	size := len(units)
	in, err := vm.reInputOf(sub, bits)
	if err != nil {
		return value.Undefined, err
	}
	last := -1 // the start of the last match the spec loop's execs find
	defer func() {
		if last >= 0 {
			vm.reMatched(prog, bits, sub, last, true)
		}
	}()
	// The elements are gathered first and the array is built once (reArrayOf): CreateDataProperty
	// of ascending indices on a fresh array nothing else can reach is unobservable.
	// vals reuses one VM-owned buffer: nothing between here and reArrayOf runs user code (the limit
	// was converted above), so no nested split can be using it, and its contents are copied into the
	// array before it is handed back. Kept only while modest, so one huge split does not pin it.
	vals := vm.reVals[:0]
	defer func() {
		if cap(vals) <= reValsKeep {
			vm.reVals = vals[:0]
		}
	}()
	// Over an all-ASCII subject with no captures every element is a piece of the subject, so only the
	// pieces' extents are gathered, and reArrayOfPieces builds the strings and the array in a few
	// allocations at the end. Nothing between here and there can observe the order.
	if groups := prog.GroupCount(); groups == 1 && len(sub.bytes) == len(units) && reResultOneCell {
		return vm.reFastSplitPieces(prog, bits, sub, in, lim)
	}
	addUnits := func(from, to int) (bool, error) {
		sv, e := vm.AllocString(sub.substring(from, to))
		if e != nil {
			return false, e
		}
		vals = append(vals, sv)
		return int64(len(vals)) >= lim, nil
	}
	if size == 0 {
		k, _, rerr := prog.FindSpan(&in.subj, 0, true)
		if err := vm.reErr(rerr); err != nil {
			return value.Undefined, err
		}
		if k >= 0 {
			last = 0
			return vm.newArrayLen(0)
		}
		if _, err := addUnits(0, 0); err != nil {
			return value.Undefined, err
		}
		return vm.reArrayOf(vals)
	}
	groups := prog.GroupCount()
	p, q := 0, 0
	intr := vm.mem.InterruptFlag()
	for q < size {
		if atomic.LoadUint32(intr) != 0 {
			return value.Undefined, vm.interruptErr()
		}
		var m *regexp2.Match
		var mi, ml int
		var rerr error
		if groups == 1 { // no captures: the extent is all that is needed, so no Match is built
			mi, ml, rerr = prog.FindSpan(&in.subj, in.runeAt(q), false)
			if err := vm.reErr(rerr); err != nil {
				return value.Undefined, err
			}
			if mi < 0 {
				break
			}
		} else {
			m, rerr = prog.FindSubject(&in.subj, in.runeAt(q), false)
			if err := vm.reErr(rerr); err != nil {
				return value.Undefined, err
			}
			if m == nil {
				break
			}
			mi, ml = m.Index, m.Length
		}
		start := in.unit(mi)
		if start >= size { // the spec loop stops before trying q = size
			break
		}
		last = start
		e := min(in.unit(mi+ml), size)
		if e == p { // an empty match at p: the spec advances q past it
			q = advanceStringIndex(units, start, unicode)
			continue
		}
		if done, err := addUnits(p, start); err != nil {
			return value.Undefined, err
		} else if done {
			return vm.reArrayOf(vals)
		}
		for i := 1; i < groups; i++ {
			cv := value.Undefined
			if g := m.GroupByNumber(i); g != nil && len(g.Captures) != 0 {
				var err error
				if cv, err = vm.AllocString(sub.substring(in.unit(g.Index), in.unit(g.Index+g.Length))); err != nil {
					return value.Undefined, err
				}
			}
			vals = append(vals, cv)
			if int64(len(vals)) >= lim {
				return vm.reArrayOf(vals)
			}
		}
		p, q = e, e
	}
	if _, err := addUnits(p, size); err != nil {
		return value.Undefined, err
	}
	return vm.reArrayOf(vals)
}

// reFastSplitPieces is reFastSplit for an all-ASCII subject and a separator with no captures (lim > 0):
// the same spec loop, gathering each piece's extent, then reArrayOfPieces.
func (vm *VM) reFastSplitPieces(prog *regexp2.Regexp, bits uint32, sub *reSubject, in *reInput, lim int64) (value.Value, error) {
	size := len(sub.units)
	pieces := vm.rePieces[:0]
	last := -1
	defer func() {
		if cap(pieces) <= 2*reValsKeep {
			vm.rePieces = pieces[:0]
		}
		if last >= 0 {
			vm.reMatched(prog, bits, sub, last, true)
		}
	}()
	if size == 0 {
		k, _, rerr := prog.FindSpan(&in.subj, 0, true)
		if err := vm.reErr(rerr); err != nil {
			return value.Undefined, err
		}
		if k >= 0 {
			last = 0
			return vm.newArrayLen(0)
		}
		return vm.reArrayOfPieces(sub.bytes, append(pieces, 0, 0))
	}
	p, q := 0, 0
	intr := vm.mem.InterruptFlag()
	for q < size {
		if atomic.LoadUint32(intr) != 0 {
			return value.Undefined, vm.interruptErr()
		}
		mi, ml, rerr := prog.FindSpan(&in.subj, q, false) // ASCII: rune index == unit index
		if err := vm.reErr(rerr); err != nil {
			return value.Undefined, err
		}
		if mi < 0 || mi >= size { // the spec loop stops before trying q = size
			break
		}
		last = mi
		e := min(mi+ml, size)
		if e == p { // an empty match at p: the spec advances q past it (one unit: no surrogates in ASCII)
			q = mi + 1
			continue
		}
		pieces = append(pieces, p, mi)
		if int64(len(pieces)/2) >= lim {
			return vm.reArrayOfPieces(sub.bytes, pieces)
		}
		p, q = e, e
	}
	return vm.reArrayOfPieces(sub.bytes, append(pieces, p, size))
}

// reSplitChunk is how many piece strings reArrayOfPieces births per allocation.
const reSplitChunk = 64

// reArrayOfPieces is CreateArrayFromList of the substrings s[pieces[2k]:pieces[2k+1]] of an all-ASCII
// subject s: the array object and its elements cell in one allocation, then the strings reSplitChunk
// per allocation (mem.AllocCells), each born with the StrAsciiYes witness as reSubstring's are. What it
// leaves is what reArrayOf over reSubstring's strings leaves: the same cells, values and format. The
// elements are not readable before every slot is written -- the array is unreachable until it is
// returned, and no collection can run inside a builtin -- so a failed allocation leaves only garbage.
func (vm *VM) reArrayOfPieces(s string, pieces []int) (value.Value, error) {
	n := len(pieces) / 2
	if n > maxDenseElems || vm.arrayProto == 0 {
		vals := make([]value.Value, n)
		for k := range vals {
			if err := vm.poll(); err != nil {
				return value.Undefined, err
			}
			v, err := vm.reSubstringASCII(s, pieces[2*k], pieces[2*k+1])
			if err != nil {
				return value.Undefined, err
			}
			vals[k] = v
		}
		return vm.reArrayOf(vals)
	}
	objTotal, elemTotal := mem.CellTotal(value.ObjBodySize), mem.CellTotal(value.ElemBodySize(uint32(n)))
	base, err := vm.mem.AllocCells([]uint8{value.TagObject, value.TagElements}, []uint32{objTotal, elemTotal})
	if err != nil {
		return value.Undefined, err
	}
	obj, elems := uint32(base), uint32(base)+objTotal
	blk := unsafe.Pointer(&vm.mem.Bytes()[base]) // the array's block; see buildMatchResultSpans
	const ob = mem.CellHeaderSize
	put64(blk, ob+value.ObjCountOff, 0)                        // count | flags
	put64(blk, ob+value.ObjNextOff, uint64(vm.arrayProto)<<32) // next | proto
	put64(blk, ob+value.ObjInternalOff, uint64(elems))         // internal | pad
	for e := uintptr(0); e < value.DirectProps; e++ {
		put64(blk, ob+value.ObjEntriesOff+e*value.PropEntrySize+value.PropNameOff, 0)
	}
	eo := uintptr(objTotal)
	eb := eo + mem.CellHeaderSize
	put64(blk, eb+value.ElemLengthOff, uint64(n)|uint64(n)<<32) // length | cap
	put64(blk, eb+value.ElemFlagsOff, 0)
	if n > 0 {
		(*mem.CellHeader)(unsafe.Add(blk, eo)).Aux = value.ElemAux(value.ElemFmtHoley) // strings in range
	}
	var tags [reSplitChunk]uint8
	var totals [reSplitChunk]uint32
	for k0 := 0; k0 < n; k0 += reSplitChunk {
		k1 := min(k0+reSplitChunk, n)
		if k0 > 0 { // the first chunk is free, as the first block of a pollBlockAt loop is
			if err := vm.pollBy(k1 - k0); err != nil {
				return value.Undefined, err
			}
		}
		for k := k0; k < k1; k++ {
			tags[k-k0], totals[k-k0] = tagString, mem.CellTotal(mem.StringHeaderSize+uint32(pieces[2*k+1]-pieces[2*k]))
		}
		sref, err := vm.mem.AllocCells(tags[:k1-k0], totals[:k1-k0])
		if err != nil {
			return value.Undefined, err
		}
		// The allocation may have grown the backing: both pointers are taken again after it.
		mb := vm.mem.Bytes()
		blk = unsafe.Pointer(&mb[base])
		sp := unsafe.Pointer(&mb[sref])
		so := uintptr(0)
		for k := k0; k < k1; k++ {
			from, to := pieces[2*k], pieces[2*k+1]
			ln := to - from
			(*mem.CellHeader)(unsafe.Add(sp, so)).Aux = value.StrAsciiYes
			put64(sp, so+mem.CellHeaderSize, uint64(ln)|uint64(ln)<<32) // len | cap (frozen)
			copy(unsafe.Slice((*byte)(unsafe.Add(sp, so+mem.CellHeaderSize+mem.StringHeaderSize)), ln), s[from:to])
			slot := eb + value.ElemSlotsOff + uintptr(k)*value.ElemSlotSize
			put64(blk, slot, value.KindString)
			put64(blk, slot+8, uint64(uint32(sref)+uint32(so)))
			so += uintptr(totals[k-k0])
		}
	}
	vm.mem.Barrier(mem.Ref(obj))
	vm.mem.Barrier(mem.Ref(elems))
	return value.NewObject(obj), nil
}

// reSubstringASCII is reSubstring for a piece s[start:end] of an all-ASCII subject.
func (vm *VM) reSubstringASCII(s string, start, end int) (value.Value, error) {
	ref, err := vm.mem.AllocString(tagString, s[start:end], uint32(end-start))
	if err != nil {
		return value.Undefined, err
	}
	h := vm.mem.Cell(ref)
	h.Aux = (h.Aux &^ value.StrAsciiMask) | value.StrAsciiYes
	return value.NewString(uint32(ref)), nil
}

// reArrayOf is CreateArrayFromList(vals) for a builtin's fresh result array.
func (vm *VM) reArrayOf(vals []value.Value) (value.Value, error) {
	return vm.reArrayIn(vals, value.ExoObjBodySize)
}

// reArrayIn is reArrayOf in an object cell of bodySize: a match result, which reAppendFresh gives
// index, input and groups, is born in a plain object's cell (value.ObjBodySize).
func (vm *VM) reArrayIn(vals []value.Value, bodySize uint32) (value.Value, error) {
	if len(vals) > maxDenseElems { // past the dense ceiling: the element-by-element path
		arr, err := vm.newArrayCell(0, true, bodySize)
		if err != nil {
			return value.Undefined, err
		}
		for i, v := range vals {
			if err := vm.poll(); err != nil {
				return value.Undefined, err
			}
			if err := vm.idxCreateDataThrow(arr.Ref(), int64(i), v); err != nil {
				return value.Undefined, err
			}
		}
		return arr, nil
	}
	arr, err := vm.newArrayCell(uint32(len(vals)), false, bodySize)
	if err != nil {
		return value.Undefined, err
	}
	elems := vm.arrayElements(arr.Ref())
	for lo := 0; lo < len(vals); {
		hi, err := vm.pollBlockAt(lo, len(vals))
		if err != nil {
			return value.Undefined, err
		}
		for i, v := range vals[lo:hi] {
			vm.setElemAt(elems, uint32(lo+i), v)
		}
		lo = hi
	}
	return arr, nil
}

// reFastExec reports whether RegExpExec(rx, S) may skip Get(rx, "exec"): rx is pristine for the
// installed exec, so the Get would return the running realm's %RegExp.prototype.exec%.
func (vm *VM) reFastExec(rx value.Value) bool {
	_, ok := vm.rePristine(rx, reNeedExec)
	return ok
}

// newRegExpConst is newRegExp for a regexp LITERAL: source and flags are const-pool strings, which
// are pinned for the life of the VM (gc.go: "const strings individually pinned"). Keyed by the two
// pinned refs, the validation memo needs no string at all, and the cell's [[OriginalSource]] can be the
// pinned const itself (nothing ever writes a source string). The object is fresh, so `lastIndex` is
// appended as its first entry without a lookup.
// reLitEntry is a regexp literal's memo: its flag bits, matcher slot and shared, pinned TagRegExp cell.
type reLitEntry struct {
	bits, slot, cell uint32
}

// reLitMemoN is the size of reLitLookup's direct-mapped memo (a power of two).
const reLitMemoN = 8

type reLitMemoEntry struct {
	src, flags uint32
	e          reLitEntry
}

func (vm *VM) newRegExpConst(srcRef, flagsRef uint32) (value.Value, error) {
	if vm.reInternKeys() == 0 {
		return vm.newRegExp(vm.strContentBE(srcRef), vm.strContentBE(flagsRef))
	}
	e, err := vm.reLitLookup(srcRef, flagsRef)
	if err != nil {
		return value.Undefined, err
	}
	if m := vm.realmProtoMirrorRef; m != 0 && vm.readU32(m, int(value.RealmReLitSlot)*4) != vm.reLitTable {
		// The realm's cell names an older table (or none): machine code reads the current one from now.
		vm.mem.WriteU32(mem.Ref(m), int(value.RealmReLitSlot)*4, vm.reLitTable)
	}
	return vm.reLitObject(srcRef, e)
}

// NewRegExpLiteral is what the literal /source/flags evaluates to (OpNewRegExp): a new RegExp whose
// compiled matcher every evaluation of the literal shares, as V8 makes a literal's object from its
// boilerplate. The interned source and flags stand for the literal's constants.
func (vm *VM) NewRegExpLiteral(source, flags string) (value.Value, error) {
	src, err := vm.internPropKey(source)
	if err != nil {
		return value.Undefined, err
	}
	fl, err := vm.internPropKey(flags)
	if err != nil {
		return value.Undefined, err
	}
	return vm.newRegExpConst(src, fl)
}

// reLitLookup is a regexp literal's memo entry, validating (and, when the memo has room, building
// the shared pinned cell) on first use. Every failure is the SyntaxError the literal's evaluation
// raises. The caller has run reInternKeys.
func (vm *VM) reLitLookup(srcRef, flagsRef uint32) (reLitEntry, error) {
	// A direct-mapped memo in front of the map. An entry only ever repeats what the map holds (entries
	// are never removed or changed), so a stale or colliding slot can only miss.
	mi := (srcRef*0x9E3779B1 ^ flagsRef) >> 29 & (reLitMemoN - 1)
	if m := &vm.reLitMemo[mi]; m.src == srcRef && m.flags == flagsRef && m.e.cell != 0 {
		return m.e, nil
	}
	key := [2]uint32{srcRef, flagsRef}
	if e, ok := vm.reLitCache[key]; ok {
		vm.reLitMemo[mi] = reLitMemoEntry{srcRef, flagsRef, e}
		return e, nil
	}
	bits, slot, err := vm.regExpValidate(vm.strContentBE(srcRef), vm.strContentBE(flagsRef))
	if err != nil {
		return reLitEntry{}, err
	}
	e := reLitEntry{bits: bits, slot: slot}
	if slot != 0 && len(vm.reLitCache) < reProgMax {
		// The cell is SHARED by every object this literal creates: nothing writes a TagRegExp
		// cell after RegExpInitialize fills it (there is no RegExp.prototype.compile) but its
		// matcher's byte-scan program (reNoteScan), so its [[OriginalSource]], [[OriginalFlags]]
		// and matcher are the same for all of them. It is
		// pinned because the memo outlives any one of those objects.
		c, aerr := vm.mem.Alloc(value.TagRegExp, value.ReBodySize)
		if aerr != nil {
			return reLitEntry{}, aerr
		}
		vm.fillRegExpCell(uint32(c), srcRef, bits, slot)
		vm.mem.Pin(c)
		e.cell = uint32(c)
		if vm.reLitCache == nil {
			vm.reLitCache = map[[2]uint32]reLitEntry{}
		}
		vm.reLitCache[key] = e
		if err := vm.reLitTableAdd(srcRef, flagsRef, e.cell); err != nil {
			return reLitEntry{}, err
		}
	}
	return e, nil
}

// reLitTableAdd records a literal's shared cell in the table the literal's machine-code birth probes
// (value.TagReLitTable), replacing a table that would be over half full with one twice its size. The
// one replaced stays pinned: a realm's cell that names it (newRegExpConst renames the running realm's
// at its next miss) still finds right answers there.
func (vm *VM) reLitTableAdd(src, flags, cell uint32) error {
	t := vm.reLitTable
	if t == 0 || 2*(vm.readU32(t, value.ReLitCountOff)+1) > vm.readU32(t, value.ReLitMaskOff)+1 {
		n := uint32(64)
		if t != 0 {
			n = 2 * (vm.readU32(t, value.ReLitMaskOff) + 1)
		}
		c, err := vm.mem.Alloc(value.TagReLitTable, value.ReLitSlotsOff+n*value.ReLitSlotSize)
		if err != nil {
			return err
		}
		vm.mem.Pin(c)
		nt := uint32(c)
		vm.mem.WriteU32(mem.Ref(nt), value.ReLitMaskOff, n-1)
		vm.mem.WriteU32(mem.Ref(nt), value.ReLitLastIndexOff, vm.lastIndexKey)
		if t != 0 {
			for i := range vm.readU32(t, value.ReLitMaskOff) + 1 {
				at := value.ReLitSlotsOff + int(i)*value.ReLitSlotSize
				if s := vm.readU32(t, at); s != 0 {
					vm.reLitTablePut(nt, s, vm.readU32(t, at+4), vm.readU32(t, at+value.ReLitCellOff))
				}
			}
		}
		vm.reLitTable = nt
	}
	vm.reLitTablePut(vm.reLitTable, src, flags, cell)
	return nil
}

func (vm *VM) reLitTablePut(t, src, flags, cell uint32) {
	mask := vm.readU32(t, value.ReLitMaskOff)
	i := value.ReLitHash(src, flags) & mask
	for vm.readU32(t, value.ReLitSlotsOff+int(i)*value.ReLitSlotSize) != 0 {
		i = (i + 1) & mask
	}
	at := value.ReLitSlotsOff + int(i)*value.ReLitSlotSize
	vm.mem.WriteU32(mem.Ref(t), at, src)
	vm.mem.WriteU32(mem.Ref(t), at+4, flags)
	vm.mem.WriteU32(mem.Ref(t), at+value.ReLitCellOff, cell)
	vm.mem.WriteU32(mem.Ref(t), value.ReLitCountOff, vm.readU32(t, value.ReLitCountOff)+1)
}

// reLitObject builds the fresh RegExp object a literal evaluates to, over e's shared cell (or a
// private one when the memo had no room for it).
func (vm *VM) reLitObject(srcRef uint32, e reLitEntry) (value.Value, error) {
	obj, err := vm.newObjectSized(value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	if vm.regexpProto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.regexpProto)
	}
	cell := e.cell
	if cell == 0 {
		c, err := vm.mem.Alloc(value.TagRegExp, value.ReBodySize)
		if err != nil {
			return value.Undefined, err
		}
		cell = uint32(c)
		vm.fillRegExpCell(cell, srcRef, e.bits, e.slot)
	}
	vm.setObjInternal(obj.Ref(), cell)
	vm.reAppendFresh(obj.Ref(), []uint32{vm.lastIndexKey}, []value.Value{value.Number(0)}, value.PropWritable)
	return obj, nil
}

// The short-subject ring: newSubject's one-entry memo (reLastSubj) misses on every call of a loop
// that tests a regexp against a few strings in turn (`re.test(p[i&3])`), so the ring remembers the
// last reSubjRingN SHORT subjects by content. Short only, so it pins at most
// reSubjRingN*reSubjRingMax bytes of decoded data however large the program's strings are.
const (
	reSubjRingN   = 4    // entries
	reSubjRingMax = 1024 // longest subject (WTF-8 bytes) the ring keeps
)

type reSubjEntry struct {
	bytes string
	dec   *reDecoded
	ref   uint32 // the String cell last seen with these contents, and mem.SweepGen() then (reSubjectOf)
	gen   uint64
}

// reSubjRingSeen reports s noted by a first-sight scratch decode (an entry with no decoded forms),
// clearing the note: the caller is about to decode it for keeps.
func (vm *VM) reSubjRingSeen(s string) bool {
	for i := range vm.reSubjRing {
		if e := &vm.reSubjRing[i]; e.dec == nil && e.bytes == s && s != "" {
			*e = reSubjEntry{}
			return true
		}
	}
	return false
}

// reOwnDec is dec for a new holder: the scratch itself for a scratch-mode caller (counted busy), else
// an owned copy that replaces the scratch in the memo, so a holder that may run JS or keep the
// subject never sees the scratch rewritten under it.
func (vm *VM) reOwnDec(dec *reDecoded, scratch bool) *reDecoded {
	if dec.scr == nil {
		return dec
	}
	if scratch {
		vm.reScr.busy++
		return dec
	}
	own := &reDecoded{units: slices.Clone(dec.units)}
	vm.reLastSubj.dec = own
	return own
}

func (vm *VM) reSubjRingFind(s string) *reDecoded {
	if len(s) > reSubjRingMax {
		return nil
	}
	for i := range vm.reSubjRing {
		if e := &vm.reSubjRing[i]; e.dec != nil && e.bytes == s {
			return e.dec
		}
	}
	return nil
}

func (vm *VM) reSubjRingAdd(s string, dec *reDecoded) {
	if len(s) > reSubjRingMax {
		return
	}
	vm.reSubjRing[vm.reSubjNext] = reSubjEntry{bytes: s, dec: dec}
	vm.reSubjNext = (vm.reSubjNext + 1) % reSubjRingN
}

// buildMatchResultPlain is buildMatchResult for the common result -- no `d` flag, no named groups:
// the array of the group substrings, then own index, input and groups (undefined), in that order.
// The array is fresh and nothing else can reach it, so CreateDataPropertyOrThrow of each piece is
// exactly an append: the elements are written in one pass and the three names appended under their
// cached keys with the default data attributes, with no lookup for an existing entry (there is
// none) and no interning.
func (vm *VM) buildMatchResultPlain(m *regexp2.Match, sub *reSubject, in *reInput) (value.Value, error) {
	n := m.GroupCount()
	var buf [8]value.Value
	vals := buf[:0]
	for i := 0; i < n; i++ {
		gv := value.Undefined
		if g := m.GroupByNumber(i); g != nil && len(g.Captures) != 0 {
			s, err := vm.reSubstring(sub, in.unit(g.Index), in.unit(g.Index+g.Length))
			if err != nil {
				return value.Undefined, err
			}
			gv = s
		}
		vals = append(vals, gv)
	}
	arr, err := vm.reArrayIn(vals, value.ObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	inputStr, err := vm.subjectValue(sub) // S itself, shared by every match (see reSubject)
	if err != nil {
		return value.Undefined, err
	}
	vm.reAppendFresh(arr.Ref(), []uint32{vm.reIndexKey, vm.reInputKey, vm.reGroupsKey},
		[]value.Value{value.Number(float64(in.unit(m.Index))), inputStr, value.Undefined}, value.DefaultDataAttrs)
	return arr, nil
}

// reSubjectOf is ToString(v) followed by newSubject. When v is the very String cell the previous
// call decoded and no Sweep has run since (so the ref cannot have been freed and reused -- cells
// never move, and only a Sweep frees one), its contents are the ones already decoded: a String's
// contents never change. Then neither the copy out of the arena nor the content compare is paid,
// which is what a `re.test(s)` loop over one subject repeats.
func (vm *VM) reSubjectOf(v value.Value) (*reSubject, error) {
	return vm.reSubjectOfMode(v, false)
}

// reSubjectOfMode is reSubjectOf; scratch as for newSubjectMode.
func (vm *VM) reSubjectOfMode(v value.Value, scratch bool) (*reSubject, error) {
	if v.IsString() {
		ref, gen := v.Ref(), vm.mem.SweepGen()
		if last := &vm.reLastSubj; last.dec != nil && last.ref == ref && ref != 0 && last.gen == gen {
			dec := vm.reOwnDec(last.dec, scratch)
			return vm.reSubjTake(reSubject{units: dec.units, bytes: last.bytes, val: v, dec: dec}), nil
		}
		for i := range vm.reSubjRing { // the same, for the few recent short subjects
			if e := &vm.reSubjRing[i]; e.dec != nil && e.ref == ref && ref != 0 && e.gen == gen {
				return vm.reSubjTake(reSubject{units: e.dec.units, bytes: e.bytes, val: v, dec: e.dec}), nil
			}
		}
	}
	s, err := vm.reSubjectText(v)
	if err != nil {
		return nil, err
	}
	sub, err := vm.newSubjectMode(v, s, scratch)
	if err != nil {
		return nil, err
	}
	if v.IsString() {
		vm.reLastSubj.ref, vm.reLastSubj.gen = v.Ref(), vm.mem.SweepGen()
		for i := range vm.reSubjRing {
			if e := &vm.reSubjRing[i]; e.dec == sub.dec {
				e.ref, e.gen = v.Ref(), vm.mem.SweepGen()
			}
		}
	}
	return sub, nil
}

// reAppendFresh is appendProp of up to three data properties onto an object THIS builtin just
// allocated (count 0, no index, not a scope object) in a cell of at least three direct slots (a
// plain object's, or a function's), into direct slots 0.. appendProp's bookkeeping after the write (objHashAfterAppend)
// has nothing to do for the keys used here: none is "return" or "length", none is an array index,
// and three entries are far below propHashThreshold, so no hash index is built. What it skips is a
// copy of each key's text out of the arena to test it for being an index, per append.
func (vm *VM) reAppendFresh(o uint32, keys []uint32, vals []value.Value, flags uint32) {
	for i, k := range keys {
		off := value.ObjEntriesOff + i*value.PropEntrySize
		vm.writeU32(o, off+value.PropNameOff, k)
		vm.writeCellValue(o, off+value.PropValueOff, vals[i])
		vm.writeU32(o, off+value.PropFlagsOff, flags)
	}
	vm.writeU32(o, value.ObjCountOff, uint32(len(keys)))
}

// reSubstring is AllocString(sub.substring(start, end)): a piece of a match result. A piece of an
// all-ASCII subject is ASCII itself, so it skips AllocString's WTF-8 canonicalization (a scan for
// surrogate halves that cannot be there) and is born with the StrAsciiYes witness, which the inline
// string folds (charCodeAt, indexOf, slice, a later regexp literal's test) read without scanning.
func (vm *VM) reSubstring(sub *reSubject, start, end int) (value.Value, error) {
	if len(sub.bytes) != len(sub.units) {
		return vm.AllocString(sub.substring(start, end))
	}
	ref, err := vm.mem.AllocString(tagString, sub.bytes[start:end], uint32(end-start))
	if err != nil {
		return value.Undefined, err
	}
	h := vm.mem.Cell(ref)
	h.Aux = (h.Aux &^ value.StrAsciiMask) | value.StrAsciiYes
	return value.NewString(uint32(ref)), nil
}

// reSubjTake / reSubjDone recycle the reSubject a test or exec call works on (reSubjectOf's hit
// paths). A builtin takes one, uses it for the whole call and hands it back; a nested RegExp call
// (from a user exec or a valueOf) takes another, so a recycled struct is never live twice. Nothing
// keeps a reSubject past the builtin that took it: results carry the decoded forms (reDecoded).
func (vm *VM) reSubjTake(s reSubject) *reSubject {
	if n := len(vm.reSubjFree); n > 0 {
		p := vm.reSubjFree[n-1]
		vm.reSubjFree = vm.reSubjFree[:n-1]
		*p = s
		return p
	}
	p := new(reSubject)
	*p = s
	return p
}

func (vm *VM) reSubjDone(p *reSubject) {
	if p.dec != nil && p.dec.scr != nil {
		vm.reScr.busy--
	}
	if len(vm.reSubjFree) < 8 {
		*p = reSubject{}
		vm.reSubjFree = append(vm.reSubjFree, p)
	}
}

// reValsKeep is the largest split-result buffer (elements) the VM keeps for reuse (reFastSplit).
const reValsKeep = 4096

// buildMatchResultSpans is buildMatchResultPlain from execRegExpCore's group extents (pairs of
// start and length in runes, start -1 for a group that did not participate) instead of a Match.
//
// For an all-ASCII subject the whole result -- the array object, its elements cell and one string
// cell per participating group -- is born in ONE allocation (mem.AllocCells) and written in place:
// what reArrayOf, reSubstring and reAppendFresh leave behind, byte for byte.
func (vm *VM) buildMatchResultSpans(sp []int, sub *reSubject, in *reInput) (value.Value, error) {
	n := len(sp) / 2
	if len(sub.bytes) != len(sub.units) || n > reResultOneCellMax || vm.arrayProto == 0 || !reResultOneCell {
		if ZZRegExpResultHook != nil {
			ZZRegExpResultHook(false)
		}
		return vm.buildMatchResultSpansCells(sp, sub, in)
	}
	if ZZRegExpResultHook != nil {
		ZZRegExpResultHook(true)
	}
	inputStr, err := vm.subjectValue(sub) // S itself, shared by every match (see reSubject); may allocate
	if err != nil {
		return value.Undefined, err
	}
	return vm.buildMatchResultOne(sp, sub.bytes, in.unit(sp[0]), inputStr)
}

// buildMatchResultOne is buildMatchResultSpans' one allocation, for the all-ASCII subject inputStr
// whose bytes text holds (in Go memory: the allocation may move the arena) and a match at index.
func (vm *VM) buildMatchResultOne(sp []int, text string, index int, inputStr value.Value) (value.Value, error) {
	n := len(sp) / 2
	var tags [2 + reResultOneCellMax]uint8
	var totals [2 + reResultOneCellMax]uint32
	objTotal, elemTotal := mem.CellTotal(value.ObjBodySize), mem.CellTotal(value.ElemBodySize(uint32(n)))
	tags[0], totals[0] = value.TagObject, objTotal
	tags[1], totals[1] = value.TagElements, elemTotal
	k := 2
	for i := 0; i < n; i++ {
		if sp[2*i] >= 0 {
			tags[k], totals[k] = tagString, mem.CellTotal(mem.StringHeaderSize+uint32(sp[2*i+1]))
			k++
		}
	}
	base, err := vm.mem.AllocCells(tags[:k], totals[:k])
	if err != nil {
		return value.Undefined, err
	}
	// Written in place through one pointer to the block: every offset below is inside it, as
	// AllocCells sized it from the same totals.
	blk := unsafe.Pointer(&vm.mem.Bytes()[base])
	obj, elems := uint32(base), uint32(base)+objTotal
	// The elements: length = capacity = n, the format a string (or undefined) slot leaves in range
	// (setElemAt's holey mark), then the slots.
	eo := uintptr(objTotal)
	(*mem.CellHeader)(unsafe.Add(blk, eo)).Aux = value.ElemAux(value.ElemFmtHoley)
	eb := eo + mem.CellHeaderSize
	put64(blk, eb+value.ElemLengthOff, uint64(n)|uint64(n)<<32) // length | cap
	put64(blk, eb+value.ElemFlagsOff, 0)                        // flags, reserved
	so := eo + uintptr(elemTotal)
	for i := 0; i < n; i++ {
		slot := eb + value.ElemSlotsOff + uintptr(i)*value.ElemSlotSize
		if sp[2*i] < 0 {
			put64(blk, slot, value.KindUndefined)
			put64(blk, slot+8, 0)
			continue
		}
		// A piece of an all-ASCII subject: one byte per unit (rune == unit == byte index), born with
		// the StrAsciiYes witness as reSubstring's are.
		st, ln := sp[2*i], sp[2*i+1]
		(*mem.CellHeader)(unsafe.Add(blk, so)).Aux = value.StrAsciiYes
		put64(blk, so+mem.CellHeaderSize, uint64(ln)|uint64(ln)<<32) // len | cap (frozen)
		copy(unsafe.Slice((*byte)(unsafe.Add(blk, so+mem.CellHeaderSize+mem.StringHeaderSize)), ln), text[st:st+ln])
		put64(blk, slot, value.KindString)
		put64(blk, slot+8, uint64(uint32(base)+uint32(so)))
		so += uintptr(mem.CellTotal(mem.StringHeaderSize + uint32(ln)))
	}
	// The array object: count 3, extensible, no extension cell, %Array.prototype%, the elements, then
	// index, input and groups as plain data properties (reAppendFresh's entries) and the five unused
	// direct entries' name|flags words zero (the sparse birth rule, compile.birthZeroOffsets).
	const ob = mem.CellHeaderSize
	put64(blk, ob+value.ObjCountOff, 3)                        // count | flags
	put64(blk, ob+value.ObjNextOff, uint64(vm.arrayProto)<<32) // next | proto
	put64(blk, ob+value.ObjInternalOff, uint64(elems))         // internal | pad
	const e0 = ob + value.ObjEntriesOff
	const attrs = uint64(value.DefaultDataAttrs) << 32
	put64(blk, e0+value.PropNameOff, uint64(vm.reIndexKey)|attrs)
	put64(blk, e0+value.PropValueOff, value.KindNumber)
	put64(blk, e0+value.PropValueOff+8, math.Float64bits(float64(index))) // >= 0: never NaN
	put64(blk, e0+value.PropEntrySize+value.PropNameOff, uint64(vm.reInputKey)|attrs)
	put64(blk, e0+value.PropEntrySize+value.PropValueOff, inputStr.Kind)
	put64(blk, e0+value.PropEntrySize+value.PropValueOff+8, inputStr.Payload)
	put64(blk, e0+2*value.PropEntrySize+value.PropNameOff, uint64(vm.reGroupsKey)|attrs)
	put64(blk, e0+2*value.PropEntrySize+value.PropValueOff, value.KindUndefined)
	put64(blk, e0+2*value.PropEntrySize+value.PropValueOff+8, 0)
	for e := uintptr(3); e < value.DirectProps; e++ {
		put64(blk, e0+e*value.PropEntrySize+value.PropNameOff, 0)
	}
	// Fresh cells hold refs now; a cell born below the tenure line (a reused free block) must be
	// re-traced, as every store into one is (writeU32/writeCellValue).
	vm.mem.Barrier(mem.Ref(obj))
	vm.mem.Barrier(mem.Ref(elems))
	return value.NewObject(obj), nil
}

// ZZRegExpResultHook reports each buildMatchResultSpans: whether the result was born in one allocation.
// Probe seam, nil in production.
var ZZRegExpResultHook func(oneCell bool)

// put64 stores v at byte offset off of the block p points into (an AllocCells block the caller sized).
func put64(p unsafe.Pointer, off uintptr, v uint64) { *(*uint64)(unsafe.Add(p, off)) = v }

// reResultOneCellMax is the most groups (group 0 included) buildMatchResultSpans births in one
// allocation; a pattern with more takes the cell-by-cell builder.
const reResultOneCellMax = 16

// reResultOneCell gates the one-allocation match result (SetRegExpResultOneCellForTest).
var reResultOneCell = true

// SetRegExpResultOneCellForTest toggles the one-allocation match result; off, every result is built
// cell by cell (buildMatchResultSpansCells).
func SetRegExpResultOneCellForTest(on bool) (restore func()) {
	old := reResultOneCell
	reResultOneCell = on
	return func() { reResultOneCell = old }
}

// buildMatchResultSpansCells is buildMatchResultSpans one allocation per cell: a subject with a
// non-ASCII unit (whose pieces are re-encoded), or more groups than the one-allocation form takes.
func (vm *VM) buildMatchResultSpansCells(sp []int, sub *reSubject, in *reInput) (value.Value, error) {
	var buf [8]value.Value
	vals := buf[:0]
	for i := 0; i+1 < len(sp); i += 2 {
		gv := value.Undefined
		if sp[i] >= 0 {
			s, err := vm.reSubstring(sub, in.unit(sp[i]), in.unit(sp[i]+sp[i+1]))
			if err != nil {
				return value.Undefined, err
			}
			gv = s
		}
		vals = append(vals, gv)
	}
	arr, err := vm.reArrayIn(vals, value.ObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	inputStr, err := vm.subjectValue(sub) // S itself, shared by every match (see reSubject)
	if err != nil {
		return value.Undefined, err
	}
	vm.reAppendFresh(arr.Ref(), []uint32{vm.reIndexKey, vm.reInputKey, vm.reGroupsKey},
		[]value.Value{value.Number(float64(in.unit(sp[0]))), inputStr, value.Undefined}, value.DefaultDataAttrs)
	return arr, nil
}

// reInternKeys interns, on first use, the four keys the fast paths write and compare by ref --
// "lastIndex", "index", "input", "groups" -- and returns the "lastIndex" ref (0 when interning failed,
// which every caller treats as "take the spec path"). Lazily rather than at InstallBuiltins: a
// program that never touches a RegExp then allocates exactly what it did before, and one that does
// interns them at its first regexp, as the spec path always has.
func (vm *VM) reInternKeys() uint32 {
	if vm.reGroupsKey != 0 {
		return vm.lastIndexKey
	}
	var keys [4]uint32
	for i, name := range [...]string{"lastIndex", "index", "input", "groups"} {
		k, err := vm.internPropKey(name)
		if err != nil || k == 0 {
			return 0
		}
		keys[i] = k
	}
	vm.lastIndexKey, vm.reIndexKey, vm.reInputKey, vm.reGroupsKey = keys[0], keys[1], keys[2], keys[3]
	return vm.lastIndexKey
}

// RegExpExecUnmodified reports whether RegExpExec(rx, S) runs the realm's %RegExp.prototype.exec%
// and no JS, as V8's RegExpUtils::IsUnmodifiedRegExp tells: rx is pristine for exec and its
// lastIndex holds a Number, whose ToLength runs nothing.
func (vm *VM) RegExpExecUnmodified(rx value.Value) bool { return vm.reUnmodified(rx, reNeedExec) }

// RegExpReplaceUnmodified is RegExpExecUnmodified for RegExp.prototype[@@replace], which reads rx's
// flags too: the flag getters are the realm's own.
func (vm *VM) RegExpReplaceUnmodified(rx value.Value) bool { return vm.reUnmodified(rx, reNeedReplace) }

func (vm *VM) reUnmodified(rx value.Value, need uint32) bool {
	if _, ok := vm.rePristine(rx, need); !ok {
		return false
	}
	_, ok := vm.reLastIndexNumber(rx)
	return ok
}
