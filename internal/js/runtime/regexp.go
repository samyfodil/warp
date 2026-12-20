package runtime

// RegExp object + prototype. A RegExp is an exotic object (proto = %RegExp.prototype%) whose
// ObjInternalOff -> TagRegExp cell holds the interned source string ref and the flag bits; lastIndex is
// an ordinary writable own data property. exec drives the regexp2 matcher (regexp_engine.go) and builds
// the spec result array (captures + index/input/groups).

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/samyfodil/warp/internal/regexp2"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// hostRegExpEscape is RegExp.escape(S) (ES2025): returns a copy of S in which every code point that
// could be interpreted as a RegExp pattern character is escaped, so `new RegExp(RegExp.escape(s))`
// matches s literally. Spec algorithm = first-code-point alnum special case + EncodeForRegExpEscape.
func hostRegExpEscape(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	s := arg(args, 0)
	if s.Kind != value.KindString {
		return value.Undefined, wrapTypeError(vm, notInputString)
	}
	str, err := vm.toStringErr(s)
	if err != nil {
		return value.Undefined, err
	}
	units := wtf8.Decode(str)
	var b strings.Builder
	for i := 0; i < len(units); i++ {
		u := units[i]
		cp := rune(u)
		if isHighSurrogate(u) && i+1 < len(units) && isLowSurrogate(units[i+1]) {
			cp = 0x10000 + (rune(u-0xD800) << 10) + rune(units[i+1]-0xDC00)
			i++
		}
		// First code point: an ASCII letter or decimal digit is hex-escaped so the result can never
		// begin with a character that combines with a preceding token (e.g. "\\x31" not "1").
		// "escaped is empty" ⇔ nothing written yet ⇔ this is the first code point.
		if b.Len() == 0 && isAsciiAlnum(cp) {
			fmt.Fprintf(&b, `\x%02x`, cp)
			continue
		}
		encodeForRegExpEscape(&b, cp)
	}
	return vm.AllocString(b.String())
}

func isAsciiAlnum(cp rune) bool {
	return (cp >= '0' && cp <= '9') || (cp >= 'a' && cp <= 'z') || (cp >= 'A' && cp <= 'Z')
}

func encodeForRegExpEscape(b *strings.Builder, cp rune) {
	if regexp2.IsSyntaxChar(cp) || cp == '/' {
		b.WriteByte('\\')
		b.WriteRune(cp)
		return
	}
	switch cp {
	case 0x09:
		b.WriteString(`\t`)
		return
	case 0x0A:
		b.WriteString(`\n`)
		return
	case 0x0B:
		b.WriteString(`\v`)
		return
	case 0x0C:
		b.WriteString(`\f`)
		return
	case 0x0D:
		b.WriteString(`\r`)
		return
	}
	if regExpEscapeNeedsHex(cp) {
		if cp <= 0xFF {
			fmt.Fprintf(b, `\x%02x`, cp)
			return
		}
		for _, cu := range utf16Encode(cp) {
			fmt.Fprintf(b, `\u%04x`, cu)
		}
		return
	}
	b.WriteRune(cp)
}

// regExpEscapeNeedsHex reports whether cp is one of the "other punctuators", a WhiteSpace or
// LineTerminator code point, or a surrogate — the code points EncodeForRegExpEscape hex-escapes.
func regExpEscapeNeedsHex(cp rune) bool {
	switch cp {
	case ',', '-', '=', '<', '>', '#', '&', '!', '%', ':', ';', '@', '~', '\'', '`', '"':
		return true
	case 0x2028, 0x2029: // LineSeparator / ParagraphSeparator (LF/CR handled as control escapes)
		return true
	case 0xFEFF: // ZWNBSP (not in Unicode Zs)
		return true
	}
	if cp >= 0xD800 && cp <= 0xDFFF { // lone surrogate
		return true
	}
	return unicode.Is(unicode.Zs, cp) // WhiteSpace: space-separator category (incl. SP, NBSP, NNBSP)
}

// utf16Encode returns the UTF-16 code units of a code point (1 unit for BMP, a surrogate pair for astral).
func utf16Encode(cp rune) []uint16 {
	if cp <= 0xFFFF {
		return []uint16{uint16(cp)}
	}
	cp -= 0x10000
	return []uint16{uint16(0xD800 + (cp >> 10)), uint16(0xDC00 + (cp & 0x3FF))}
}

// ── flags ─────────────────────────────────────────────────────────────────────────

// parseRegExpFlags turns a flags string into the [[OriginalFlags]] bit set, erroring on an unknown or
// duplicate flag (or u+v together).
func parseRegExpFlags(flags string) (uint32, error) {
	var bits uint32
	for _, f := range flags {
		var bit uint32
		switch f {
		case 'd':
			bit = value.ReHasIndices
		case 'g':
			bit = value.ReGlobal
		case 'i':
			bit = value.ReIgnoreCase
		case 'm':
			bit = value.ReMultiline
		case 's':
			bit = value.ReDotAll
		case 'u':
			bit = value.ReUnicode
		case 'v':
			bit = value.ReUnicodeSets
		case 'y':
			bit = value.ReSticky
		default:
			return 0, errBadFlag
		}
		if bits&bit != 0 {
			return 0, errBadFlag
		}
		bits |= bit
	}
	if bits&value.ReUnicode != 0 && bits&value.ReUnicodeSets != 0 {
		return 0, errBadFlag
	}
	return bits, nil
}

var errBadFlag = errSentinel("bad flag")

type errSentinel string

func (e errSentinel) Error() string { return string(e) }

// regExpFlagsString renders the flag bits in the canonical `flags` getter order d,g,i,m,s,u,v,y.
func regExpFlagsString(bits uint32) string {
	var b strings.Builder
	for _, fb := range [...]struct {
		bit uint32
		ch  byte
	}{
		{value.ReHasIndices, 'd'}, {value.ReGlobal, 'g'}, {value.ReIgnoreCase, 'i'}, {value.ReMultiline, 'm'},
		{value.ReDotAll, 's'}, {value.ReUnicode, 'u'}, {value.ReUnicodeSets, 'v'}, {value.ReSticky, 'y'},
	} {
		if bits&fb.bit != 0 {
			b.WriteByte(fb.ch)
		}
	}
	return b.String()
}

// ── construction ──────────────────────────────────────────────────────────────────

// regExpInternal brand-checks v as a RegExp and returns its TagRegExp cell.
func (vm *VM) regExpInternal(v value.Value) (uint32, bool) {
	if v.IsObjectLike() {
		if cell := vm.objInternal(v.Ref()); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagRegExp {
			return cell, true
		}
	}
	return 0, false
}

// regExpInitialize attaches a TagRegExp cell (source + flags) and a lastIndex=0 own property to objRef,
// validating flags and compiling the pattern (both surface as SyntaxError).
func (vm *VM) regExpInitialize(objRef uint32, source, flags string) error {
	bits, slot, err := vm.regExpValidate(source, flags)
	if err != nil {
		return err
	}
	cell, err := vm.mem.Alloc(value.TagRegExp, value.ReBodySize)
	if err != nil {
		return err
	}
	sv, err := vm.AllocString(source)
	if err != nil {
		return err
	}
	vm.fillRegExpCell(uint32(cell), sv.Ref(), bits, slot)
	vm.setObjInternal(objRef, uint32(cell))
	return vm.defineOwnProp(objRef, vm.mustKey("lastIndex"), value.Number(0), value.PropWritable)
}

// reInitKey / reInitEntry memoize regExpValidate: every early error it raises is a function of the
// source and flags strings alone, so a pair that passed once passes again (a regexp LITERAL in a loop is
// a fresh RegExp per evaluation) by an engine without the same syntax. Only successes are kept (an
// error re-derives its message), and only while the program table has room, so the map is bounded by
// reProgMax.
type reInitKey struct {
	source, flags string
	without       regexp2.Without
}

type reInitEntry struct{ bits, slot uint32 }

// regExpCheck is RegExpInitialize's validation as a pure function of the source and flags strings
// and the syntax the engine is without: the flag bits, or the SyntaxError message. It parses the
// pattern as compileRegex would, so a pattern it accepts compiles.
func regExpCheck(source, flags string, without regexp2.Without) (bits uint32, msg string) {
	bits, ferr := parseRegExpFlags(flags)
	if ferr != nil {
		return 0, "Invalid flags supplied to RegExp constructor '" + flags + "'"
	}
	unicode := bits&(value.ReUnicode|value.ReUnicodeSets) != 0
	err := regexp2.ValidateECMAScript(source, bits&value.ReUnicode != 0, bits&value.ReUnicodeSets != 0, without)
	if err == nil {
		err = regexp2.Check(rePatternForMatcher(source, unicode), reCompileOpts(bits))
	}
	if err != nil {
		return 0, "Invalid regular expression: /" + source + "/" + regExpFlagsString(bits) + ": " + err.Error()
	}
	return bits, ""
}

// regExpValidate parses flags and validates source, returning the flag bits and the ReProgOff slot of
// its matcher, which the first search compiles (reProg), as V8 checks a pattern's syntax when a RegExp
// is made and compiles it when one first runs; every failure is the SyntaxError RegExpInitialize
// throws.
func (vm *VM) regExpValidate(source, flags string) (bits, slot uint32, err error) {
	key := reInitKey{source, flags, regExpWithout(vm.disabled)}
	if e, ok := vm.reInitCache[key]; ok {
		return e.bits, e.slot, nil
	}
	bits, msg := regExpCheck(source, flags, key.without)
	if msg != "" {
		return 0, 0, &ThrownError{Value: mustError(vm, "SyntaxError", msg)}
	}
	slot = vm.reProgSlot(source, bits)
	if slot != 0 {
		if vm.reInitCache == nil {
			vm.reInitCache = map[reInitKey]reInitEntry{}
		}
		vm.reInitCache[key] = reInitEntry{bits, slot}
	}
	return bits, slot, nil
}

// reProgMax bounds the VM's matcher table: a program that generates patterns without end (new
// RegExp(String(i))) must not grow it without end, so past this a cell gets slot 0 and its execs
// go back to compileRegex's global cache.
const reProgMax = 4096

// A reProgEntry is a slot of the VM's matcher table: the matcher once a search compiled it, and until
// then the source and flag bits to compile it from.
type reProgEntry struct {
	prog   *regexp2.Regexp
	source string
	bits   uint32
	scan   uint32 // the byte-scan program (value.TagReScan) once a cell needed it (reNoteScan)
}

// reProgSlot returns the ReProgOff value for the matcher of source with flag bits bits: 1 + its index
// in vm.reProgs, shared by the patterns that compile alike, or 0 when the table is full.
func (vm *VM) reProgSlot(source string, bits uint32) uint32 {
	k := regexCacheKey{rePatternForMatcher(source, bits&(value.ReUnicode|value.ReUnicodeSets) != 0), reCompileOpts(bits)}
	if i, ok := vm.reProgIdx[k]; ok {
		return i + 1
	}
	if len(vm.reProgs) >= reProgMax {
		return 0
	}
	if vm.reProgIdx == nil {
		vm.reProgIdx = map[regexCacheKey]uint32{}
	}
	i := uint32(len(vm.reProgs))
	vm.reProgs = append(vm.reProgs, reProgEntry{source: source, bits: bits})
	vm.reProgIdx[k] = i
	return i + 1
}

// reProg is the matcher of table slot slot, compiled now if no search has asked for it before.
func (vm *VM) reProg(slot uint32) (*regexp2.Regexp, error) {
	e := &vm.reProgs[slot-1]
	if e.prog == nil {
		prog, err := compileRegex(e.source, e.bits)
		if err != nil {
			return nil, err
		}
		e.prog, e.source = prog, ""
	}
	return e.prog, nil
}

// regExpOwned is the VM's own runner for a TagRegExp cell's matcher (regexp2.Owned: a search on it
// takes no atomic), or nil for a cell with no matcher-table slot or whose matcher does not compile,
// whose caller uses regExpProg. A VM
// runs on one goroutine and a search never calls back into JS, so one per program is never in use
// twice at once.
func (vm *VM) regExpOwned(cell uint32) *regexp2.Owned {
	slot := vm.readU32(cell, value.ReProgOff)
	if slot == 0 {
		return nil
	}
	if int(slot) > len(vm.reOwned) {
		vm.reOwned = append(vm.reOwned, make([]*regexp2.Owned, int(slot)-len(vm.reOwned))...)
	}
	o := vm.reOwned[slot-1]
	if o == nil {
		prog, err := vm.reProg(slot)
		if err != nil {
			return nil
		}
		o = prog.Own()
		vm.reOwned[slot-1] = o
	}
	return o
}

// regExpProg is the compiled matcher of a TagRegExp cell.
func (vm *VM) regExpProg(cell uint32) (*regexp2.Regexp, error) {
	if slot := vm.readU32(cell, value.ReProgOff); slot != 0 {
		return vm.reProg(slot)
	}
	return compileRegex(vm.strContentBE(vm.readU32(cell, value.ReSourceOff)), vm.readU32(cell, value.ReFlagsOff))
}

// newRegExp creates a fresh RegExp object (proto = %RegExp.prototype%). Used by the /re/ literal opcode.
func (vm *VM) newRegExp(source, flags string) (value.Value, error) {
	obj, err := vm.newObjectSized(value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	if vm.regexpProto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.regexpProto)
	}
	if err := vm.regExpInitialize(obj.Ref(), source, flags); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// hostRegExpCtor is RegExp(pattern, flags): a RegExp pattern copies its source/flags (flags override);
// otherwise ToString(pattern) (undefined -> ""). `new` initializes `this`; a plain call builds a fresh
// object.
func hostRegExpCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	pattern, flagsArg := arg(args, 0), arg(args, 1)
	patternIsRegExp, err := vm.isRegExp(pattern) // observable Get(pattern, @@match)
	if err != nil {
		return value.Undefined, err
	}
	// RegExp(pattern, flags) called as a function (NewTarget undefined): when pattern is RegExp-like,
	// flags is absent, and pattern.constructor is %RegExp%, return pattern unchanged (same object).
	if !vm.hostNewTarget.IsFunction() && patternIsRegExp && flagsArg == value.Undefined {
		ctor, e := vm.getMember(pattern.Ref(), "constructor")
		if e != nil {
			return value.Undefined, e
		}
		if ctor == vm.regexpCtorValue() {
			return pattern, nil
		}
	}
	var source, flags string
	if cell, ok := vm.regExpInternal(pattern); ok {
		source = vm.strContentBE(vm.readU32(cell, value.ReSourceOff))
		if flagsArg == value.Undefined {
			flags = regExpFlagsString(vm.readU32(cell, value.ReFlagsOff))
		} else if flags, err = vm.toStringInline(flagsArg); err != nil {
			return value.Undefined, err
		}
	} else if patternIsRegExp { // regexp-like (truthy @@match, no internal slot): read source/flags props
		// 22.2.4.1 step 5 only READS the two properties — P and F stay VALUES, and RegExpInitialize
		// (steps 1-2) maps an undefined P/F to the EMPTY String and ToStrings only what is present.
		// Both Gets precede both ToStrings (step 5 → step 8): a throwing `source.toString` must not
		// skip the observable Get(pattern, "flags").
		sv, e := vm.getMember(pattern.Ref(), "source")
		if e != nil {
			return value.Undefined, e
		}
		fa := flagsArg
		if fa == value.Undefined {
			if fa, e = vm.getMember(pattern.Ref(), "flags"); e != nil {
				return value.Undefined, e
			}
		}
		if sv != value.Undefined {
			if source, e = vm.toStringInline(sv); e != nil {
				return value.Undefined, e
			}
		}
		if fa != value.Undefined {
			if flags, e = vm.toStringInline(fa); e != nil {
				return value.Undefined, e
			}
		}
	} else {
		if pattern != value.Undefined {
			if source, err = vm.toStringInline(pattern); err != nil {
				return value.Undefined, err
			}
		}
		if flagsArg != value.Undefined {
			if flags, err = vm.toStringInline(flagsArg); err != nil {
				return value.Undefined, err
			}
		}
	}
	// 22.2.4.1 steps 5-6 branch on NewTarget, not on the receiver: a plain call always allocates a
	// fresh RegExp from %RegExp%, even when the receiver is an object (initializing it would overwrite
	// its single ObjInternalOff slot); construct() has already built `this` from newTarget.prototype.
	if vm.hostNewTarget.IsFunction() {
		return value.Undefined, vm.regExpInitialize(this.Ref(), source, flags)
	}
	return vm.newRegExp(source, flags)
}

// ── exec ──────────────────────────────────────────────────────────────────────────

// setRegExpLastIndex is Set(rx, "lastIndex", v, true): a failed [[Set]] (e.g. lastIndex made
// non-writable) throws a TypeError. Using a plain non-throwing set here would let a global exec loop
// forever (lastIndex never advances) — so this is also what stops that runaway.
func (vm *VM) setRegExpLastIndex(rx, v value.Value) error {
	ok, err := vm.setMemberResult(rx.Ref(), "lastIndex", v)
	if err != nil {
		return err
	}
	if !ok {
		k, err := vm.internPropKey("lastIndex")
		if err != nil {
			return err
		}
		return vm.setFailure(rx, rx, k)
	}
	return nil
}

// reSubject is one RegExp operation's subject string: the UTF-16 units every matcher and index works
// in, plus the SINGLE String value that every match result's `input` property gets. RegExpBuiltinExec
// step 24 is CreateDataPropertyOrThrow(A, "input", S) — S itself, not a copy — so M matches over an
// N-unit subject cost O(N) in total, not O(M·N).
//
// A host builtin never reaches a dispatch safe point, so the collector cannot run between matches and a
// copy per match would stay live all at once.
type reSubject struct {
	units []uint16    // the decoded subject: what the matcher walks and what every index counts
	bytes string      // its WTF-8 form, kept only to build val on demand
	val   value.Value // S; value.Undefined until first needed, then allocated ONCE for the whole operation
	dec   *reDecoded  // units plus the matcher-input forms derived from them, shared (see vm.newSubject)
	// ref, gen: on vm.reLastSubj only, the String cell this subject was read from and mem.SweepGen()
	// at that time (0 when unknown); see vm.reSubjectOf.
	ref uint32
	gen uint64
}

// reDecoded is a subject's decoded forms, derived once per distinct subject string: the UTF-16 units
// and, per unicode mode, the matcher input. Everything in it is immutable once built.
type reDecoded struct {
	units []uint16
	in    [2]*reInput // [0] non-unicode, [1] unicode (/u or /v)
	scr   *reScratch  // non-nil: this is vm.reScr.dec, rewritten by the next first-sight subject
}

// reScratch holds the decoded forms of a subject seen for the first time by an operation that
// releases its subject (test, the native driver's quick exec, replace): a fresh string per call --
// re.test('abc'+i) -- then decodes into reused buffers instead of allocating four Go objects. busy
// counts the operations holding it; it is rewritten only at zero, so JS a holder runs (a replacer)
// decodes its own first-sight subjects elsewhere. Anyone else who meets it through the memo gets an
// owned copy (reOwnDec), so nothing outlives an operation still pointing into it.
type reScratch struct {
	dec    reDecoded
	in     [2]reInput
	runes  [2][]rune
	unitAt [2][]int
	busy   int
}

// input is the subject as the matcher walks it in the given mode, converted on first use.
// reInputOf is sub.input for a pattern with flag bits, its Subject wired to this VM's interrupt flag
// so a runaway backtrack stops with the run (vm.reErr).
func (vm *VM) reInputOf(sub *reSubject, bits uint32) (*reInput, error) {
	in, err := vm.reInput(sub, bits&(value.ReUnicode|value.ReUnicodeSets) != 0)
	if err != nil {
		return nil, err
	}
	in.subj.Interrupt = vm.mem.InterruptFlag()
	return in, nil
}

// reScanBuf is the input reScanInputOf converts a subject into, with the buffers it keeps for the
// next conversion.
type reScanBuf struct {
	in     reInput
	runes  []rune
	unitAt []int
}

// reScanInputOf is reInputOf for a scan that keeps nothing of the input past its return and runs no
// JS (reFastScan in spans mode): the input sub has, else the subject converted into vm.reScan's
// buffers, which sub does not keep. A replace by a function of each fresh string then converts it
// with no allocation.
func (vm *VM) reScanInputOf(sub *reSubject, bits uint32) (*reInput, error) {
	unicode := bits&(value.ReUnicode|value.ReUnicodeSets) != 0
	k := 0
	if unicode {
		k = 1
	}
	if sub.dec.in[k] != nil || sub.dec.scr != nil {
		return vm.reInputOf(sub, bits)
	}
	b := &vm.reScan
	r, u, err := vm.utf16ToRunes(b.runes[:0], b.unitAt[:0], sub.units, unicode)
	if err != nil {
		return nil, err
	}
	b.runes = r
	if u != nil {
		b.unitAt = u
	}
	b.in = reInput{runes: r, unitAt: u, subj: regexp2.Subject{Runes: r, Interrupt: vm.mem.InterruptFlag()}}
	if len(sub.bytes) == len(sub.units) {
		b.in.subj.ASCII, b.in.subj.IsASCII = sub.bytes, true
	}
	return &b.in, nil
}

// reErr is the error a matcher error aborts the operation with: an interrupt becomes the run's
// uncatchable interrupt error; a matcher reports nothing else (no match timeout is set).
func (vm *VM) reErr(err error) error {
	if err == regexp2.ErrInterrupted {
		return vm.interruptErr()
	}
	return nil
}

// reInput is sub's input in the given mode, converted on first use.
func (vm *VM) reInput(sub *reSubject, unicode bool) (*reInput, error) {
	k := 0
	if unicode {
		k = 1
	}
	if sub.dec.in[k] == nil {
		var in *reInput
		if scr := sub.dec.scr; scr != nil {
			r, u, err := vm.utf16ToRunes(scr.runes[k][:0], scr.unitAt[k][:0], sub.units, unicode)
			if err != nil {
				return nil, err
			}
			scr.runes[k], scr.unitAt[k] = r, u
			in = &scr.in[k]
			*in = reInput{runes: r, unitAt: u, subj: regexp2.Subject{Runes: r}}
			if u == nil {
				in.unitAt = nil
			}
		} else {
			r, u, err := vm.utf16ToRunes(nil, nil, sub.units, unicode)
			if err != nil {
				return nil, err
			}
			in = &reInput{runes: r, unitAt: u, subj: regexp2.Subject{Runes: r}}
		}
		if len(sub.bytes) == len(sub.units) { // one byte per unit: all ASCII, so rune i is byte i
			in.subj.ASCII, in.subj.IsASCII = sub.bytes, true
		}
		sub.dec.in[k] = in
	}
	return sub.dec.in[k], nil
}

// substring is the WTF-8 bytes of units [start, end). An all-ASCII subject has one byte per unit
// (WTF-8 spends two or more on every unit >= 0x80), so its bytes slice directly with no re-encode.
func (sub *reSubject) substring(start, end int) string {
	if len(sub.bytes) == len(sub.units) {
		return sub.bytes[start:end]
	}
	return wtf8.Encode(sub.units[start:end])
}

// newSubject builds the subject from a ToString result. When the argument was ALREADY a String, that
// value IS S (ToString is the identity on a String), so the existing cell is reused and a match never
// copies the subject at all — the common path, since every String.prototype forwarder passes its own
// receiver through.
//
// The decoded forms are shared with the previous call when the string is the same: `re.test(s)` in a
// loop, a matchAll iterator's next(), and every exec a split or replace drives all re-present one
// subject. Keyed by CONTENT (a string compare, the cheap part), never by a cell ref a collection could
// recycle.
func (vm *VM) newSubject(v value.Value, s string) (*reSubject, error) {
	return vm.newSubjectMode(v, s, false)
}

// newSubjectMode is newSubject; scratch says the caller hands the subject back with reSubjDone, so a
// first-sight subject may decode into vm.reScr (see reScratch).
func (vm *VM) newSubjectMode(v value.Value, s string, scratch bool) (*reSubject, error) {
	var dec *reDecoded
	if last := &vm.reLastSubj; last.dec != nil && last.bytes == s {
		dec = vm.reOwnDec(last.dec, scratch)
	} else if d := vm.reSubjRingFind(s); d != nil {
		dec = d
		vm.reLastSubj = reSubject{bytes: s, dec: d}
	} else if scratch && vm.reScr.busy == 0 && !vm.reSubjRingSeen(s) {
		// First sight: decode into the scratch and note the contents, so a second sight (an
		// alternating subject the ring exists for) takes the owned path below and is kept. The memo
		// lets go of the scratch first: a decode an interrupt stops leaves it half written.
		d := &vm.reScr.dec
		if vm.reLastSubj.dec == d {
			vm.reLastSubj = reSubject{}
		}
		units, err := vm.reDecode(d.units[:0], s)
		if err != nil {
			return nil, err
		}
		*d = reDecoded{units: units, scr: &vm.reScr}
		vm.reScr.busy++
		dec = d
		vm.reLastSubj = reSubject{bytes: s, dec: d}
		vm.reSubjRingAdd(s, nil)
	} else {
		units, err := vm.reDecode(nil, s)
		if err != nil {
			return nil, err
		}
		dec = &reDecoded{units: units}
		vm.reLastSubj = reSubject{bytes: s, dec: dec}
		vm.reSubjRingAdd(s, dec)
	}
	sub := vm.reSubjTake(reSubject{units: dec.units, bytes: s, val: value.Undefined, dec: dec})
	if v.IsString() {
		sub.val = v
	}
	return sub, nil
}

// reDecodeBlock is the most bytes of a subject reDecode decodes between two polls.
const reDecodeBlock = 1 << 16

// reDecode is wtf8.AppendDecode(units, s), polling after each reDecodeBlock bytes: a subject of
// hundreds of MB takes seconds. Each block ends where a character starts. The room for every unit
// is made first, so no block grows the buffer by a copy of what came before it.
func (vm *VM) reDecode(units []uint16, s string) ([]uint16, error) {
	units = slices.Grow(units, len(s))
	for len(s) > reDecodeBlock {
		k := reDecodeBlock
		for s[k]&0xC0 == 0x80 {
			k--
		}
		units = wtf8.AppendDecode(units, s[:k])
		s = s[k:]
		if err := vm.pollBy(builtinPollEvery); err != nil {
			return nil, err
		}
	}
	return wtf8.AppendDecode(units, s), nil
}

// reSubjectText is ToString(v) for a subject, a String's bytes copied out with reCopy.
func (vm *VM) reSubjectText(v value.Value) (string, error) {
	p, err := vm.toPrimitiveInline(v, hintString)
	if err != nil {
		return "", err
	}
	if p.IsString() {
		return vm.reCopy(p.Ref())
	}
	return vm.toStringErr(p)
}

// reCopy is the bytes of string ref copied out of the arena, polling after each reDecodeBlock: tens
// of MB take a large share of a deadline to copy on a slow machine, most of it the faults of the new
// string's pages, which the Builder leaves for the copy to touch rather than zeroing them first.
func (vm *VM) reCopy(ref uint32) (string, error) {
	flat, err := vm.flattenStr(ref)
	if err != nil {
		return "", err
	}
	s := vm.mem.ViewString(flat)
	if len(s) <= reDecodeBlock {
		return strings.Clone(s), nil
	}
	var b strings.Builder
	b.Grow(len(s))
	for {
		b.WriteString(s[b.Len():min(b.Len()+reDecodeBlock, len(s))])
		if b.Len() == len(s) {
			return b.String(), nil
		}
		if err := vm.pollBy(builtinPollEvery); err != nil {
			return "", err
		}
	}
}

// subjectValue is S as a JS value, allocated on first use — a subject that never matches never pays
// for one. Safe to cache across the whole operation: GC is suppressed for the duration of a host
// builtin (hostCallDepth), including any JS it drives, so the ref cannot be swept under us.
func (vm *VM) subjectValue(sub *reSubject) (value.Value, error) {
	if sub.val == value.Undefined {
		v, err := vm.AllocString(sub.bytes)
		if err != nil {
			return value.Undefined, err
		}
		sub.val = v
	}
	return sub.val, nil
}

// execRegExp is RegExpBuiltinExec: matches the subject (UTF-16 units) from lastIndex (global/sticky
// only), builds the result array, and updates lastIndex. Returns value.Null on no match.
func (vm *VM) execRegExp(reObj value.Value, sub *reSubject) (value.Value, error) {
	var spans *[]int
	if vm.reInternKeys() != 0 { // buildMatchResultSpans appends under the cached keys
		spans = &vm.reSpans
	}
	m, hit, in, bits, err := vm.execRegExpCore(reObj, sub, false, spans)
	if err != nil || !hit {
		return value.Null, err
	}
	if m == nil { // the extents were taken without a Match (execRegExpCore's spans mode)
		return vm.buildMatchResultSpans(vm.reSpans, sub, in)
	}
	return vm.buildMatchResult(m, sub, in, bits&value.ReHasIndices != 0)
}

// execRegExpMatch is RegExpBuiltinExec up to, but not including, building the result array (steps
// 16-33): every observable step -- the brand check, Get and ToLength of lastIndex, the lastIndex
// writes -- runs here, in spec order, so a caller that can prove nobody will see the array (test,
// search, and replace/split/match when exec is the intrinsic) may skip allocating it. m is nil on no
// match.
//
// existsOnly (test) may leave m nil and report the outcome in hit alone, when nothing else is owed:
// neither g nor y is set, so no lastIndex is written and the match's extent is never needed.
func (vm *VM) execRegExpMatch(reObj value.Value, sub *reSubject, existsOnly bool) (m *regexp2.Match, hit bool, in *reInput, bits uint32, err error) {
	return vm.execRegExpCore(reObj, sub, existsOnly, nil)
}

// execRegExpCore is execRegExpMatch, with one more mode: when spans is non-nil and the result will
// be the plain kind (no `d` flag, no named group -- buildMatchResultSpans), a match is reported as
// hit with m nil and every group's (start, length) in runes written to *spans, so no Match is built.
// Every observable step is the same in both modes.
func (vm *VM) execRegExpCore(reObj value.Value, sub *reSubject, existsOnly bool, spans *[]int) (m *regexp2.Match, hit bool, in *reInput, bits uint32, err error) {
	cell, ok := vm.regExpInternal(reObj)
	if !ok {
		return nil, false, nil, 0, vm.incompatibleReceiver("RegExp.prototype.exec", reObj)
	}
	bits = vm.readU32(cell, value.ReFlagsOff)
	prog, cerr := vm.regExpProg(cell)
	if cerr != nil {
		return nil, false, nil, 0, &ThrownError{Value: mustError(vm, "SyntaxError", cerr.Error())}
	}
	global := bits&value.ReGlobal != 0
	sticky := bits&value.ReSticky != 0

	liVal, err := vm.reGetLastIndex(reObj)
	if err != nil {
		return nil, false, nil, 0, err
	}
	li, lerr := vm.toLengthErr(liVal) // ToLength(Get(R,"lastIndex")): coerces via valueOf (once) and may throw
	if lerr != nil {
		return nil, false, nil, 0, lerr
	}
	lastIndex := int(li)
	if !global && !sticky {
		lastIndex = 0
	}

	resetAndFail := func() (*regexp2.Match, bool, *reInput, uint32, error) {
		if global || sticky {
			if serr := vm.reSetLastIndex(reObj, value.Number(0)); serr != nil {
				return nil, false, nil, 0, serr
			}
		}
		return nil, false, nil, bits, nil
	}
	if lastIndex > len(sub.units) {
		return resetAndFail()
	}
	if in, err = vm.reInputOf(sub, bits); err != nil {
		return nil, false, nil, 0, err
	}
	startRune := in.runeAt(lastIndex)
	own := vm.regExpOwned(cell)
	var rerr error
	if existsOnly && !global && !sticky {
		if own != nil {
			hit, rerr = own.MatchSubject(&in.subj, startRune)
		} else {
			hit, rerr = prog.MatchSubject(&in.subj, startRune)
		}
		if hit {
			vm.reMatched(prog, bits, sub, lastIndex, false)
		}
		return nil, hit, in, bits, vm.reErr(rerr)
	}
	if spans != nil && bits&value.ReHasIndices == 0 && !prog.NamedGroups() {
		var sp []int
		if own != nil {
			sp, rerr = own.FindGroupSpans(&in.subj, startRune, sticky, *spans)
		} else {
			sp, rerr = prog.FindGroupSpans(&in.subj, startRune, sticky, *spans)
		}
		if err := vm.reErr(rerr); err != nil {
			return nil, false, nil, 0, err
		}
		if sp == nil {
			return resetAndFail()
		}
		*spans = sp
		vm.reMatched(prog, bits, sub, lastIndex, sticky)
		if global || sticky {
			if err := vm.reSetLastIndex(reObj, value.Number(float64(in.unit(sp[0]+sp[1])))); err != nil {
				return nil, false, nil, 0, err
			}
		}
		return nil, true, in, bits, nil
	}
	m, rerr = prog.FindSubject(&in.subj, startRune, sticky)
	if err := vm.reErr(rerr); err != nil {
		return nil, false, nil, 0, err
	}
	if m == nil {
		return resetAndFail()
	}
	vm.reMatched(prog, bits, sub, lastIndex, sticky)
	if global || sticky {
		if err := vm.reSetLastIndex(reObj, value.Number(float64(in.unit(m.Index+m.Length)))); err != nil {
			return nil, false, nil, 0, err
		}
	}
	return m, true, in, bits, nil
}

// nullProtoObject creates an ordinary object with a null [[Prototype]] (used for the result/indices
// `groups` objects, which the spec builds via OrdinaryObjectCreate(null)).
func (vm *VM) nullProtoObject() (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, 0)
	return obj, nil
}

// createDataPropStr is CreateDataPropertyOrThrow(obj, name, v) for a string key: a [[DefineOwnProperty]]
// of a default (writable/enumerable/configurable) data property — NOT [[Set]]. The match result's
// index/input/groups and the named-group properties use this so an inherited setter (e.g. one on
// Array.prototype.groups) isn't invoked and a `__proto__` group name becomes an own data property
// rather than re-targeting the prototype.
func (vm *VM) createDataPropStr(ref uint32, name string, v value.Value) error {
	kr, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	return vm.defineOwnProp(ref, kr, v, value.DefaultDataAttrs)
}

// buildMatchResult turns a regexp2 match into the spec Array result: element i = group i's substring
// (undefined for a non-participating group), plus own `index`, `input`, and `groups`. When hasIndices
// (the `d` flag) is set it also builds the `indices` array of [start,end] unit pairs (+ its `groups`).
func (vm *VM) buildMatchResult(m *regexp2.Match, sub *reSubject, in *reInput, hasIndices bool) (value.Value, error) {
	if !hasIndices && !m.HasNamedGroups() && vm.reInternKeys() != 0 {
		return vm.buildMatchResultPlain(m, sub, in)
	}
	n := m.GroupCount()
	arr, err := vm.newArray(uint32(n))
	if err != nil {
		return value.Undefined, err
	}
	groupsObj, indicesGroups := value.Undefined, value.Undefined
	indicesArr := value.Undefined
	// ES2025 duplicate named groups (`(?<x>a)|(?<x>b)`): several slots share a name, at most one
	// participates. The groups object key must exist (even if none matched) and the PARTICIPATING
	// (non-undefined) sibling must win — not last-wins. groupHasValue marks a name already filled.
	groupHasValue := map[string]bool{}
	if hasIndices {
		ia, ierr := vm.newArray(uint32(n))
		if ierr != nil {
			return value.Undefined, ierr
		}
		indicesArr = ia
	}
	for i := 0; i < n; i++ {
		g := m.GroupByNumber(i)
		gv, pair := value.Undefined, value.Undefined
		if g != nil && len(g.Captures) != 0 {
			start, end := in.unit(g.Index), in.unit(g.Index+g.Length)
			s, serr := vm.AllocString(sub.substring(start, end))
			if serr != nil {
				return value.Undefined, serr
			}
			gv = s
			if hasIndices {
				p, perr := vm.valueArray([]value.Value{value.Number(float64(start)), value.Number(float64(end))})
				if perr != nil {
					return value.Undefined, perr
				}
				pair = p
			}
		}
		if err := vm.idxCreateDataThrow(arr.Ref(), int64(i), gv); err != nil { // CreateDataProperty (match result)
			return value.Undefined, err
		}
		if hasIndices {
			if err := vm.idxCreateDataThrow(indicesArr.Ref(), int64(i), pair); err != nil {
				return value.Undefined, err
			}
		}
		if i > 0 && g != nil && !isAllDigits(g.Name) && !groupHasValue[g.Name] {
			if groupsObj == value.Undefined {
				if groupsObj, err = vm.nullProtoObject(); err != nil {
					return value.Undefined, err
				}
			}
			if err := vm.createDataPropStr(groupsObj.Ref(), g.Name, gv); err != nil {
				return value.Undefined, err
			}
			if hasIndices {
				if indicesGroups == value.Undefined {
					if indicesGroups, err = vm.nullProtoObject(); err != nil {
						return value.Undefined, err
					}
				}
				if err := vm.createDataPropStr(indicesGroups.Ref(), g.Name, pair); err != nil {
					return value.Undefined, err
				}
			}
			if gv != value.Undefined {
				groupHasValue[g.Name] = true // a participating sibling won; later undefined siblings won't clobber it
			}
		}
	}
	if err := vm.createDataPropStr(arr.Ref(), "index", value.Number(float64(in.unit(m.Index)))); err != nil {
		return value.Undefined, err
	}
	inputStr, err := vm.subjectValue(sub) // step 24: S ITSELF — shared by every match, never re-copied
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.createDataPropStr(arr.Ref(), "input", inputStr); err != nil {
		return value.Undefined, err
	}
	if err := vm.createDataPropStr(arr.Ref(), "groups", groupsObj); err != nil {
		return value.Undefined, err
	}
	if hasIndices {
		if err := vm.createDataPropStr(indicesArr.Ref(), "groups", indicesGroups); err != nil {
			return value.Undefined, err
		}
		if err := vm.createDataPropStr(arr.Ref(), "indices", indicesArr); err != nil {
			return value.Undefined, err
		}
	}
	return arr, nil
}

func hostRegExpExec(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cell, ok := vm.regExpInternal(this)
	if !ok {
		return value.Undefined, vm.incompatibleReceiver("RegExp.prototype.exec", this)
	}
	if v, ok, err := vm.reSimpleExec(this, arg(args, 0), cell); ok || err != nil {
		return v, err
	}
	sub, err := vm.reSubjectOf(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	r, err := vm.execRegExp(this, sub)
	vm.reSubjDone(sub)
	return r, err
}

func hostRegExpTest(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("RegExp.prototype.test", this)
	}
	// Any object will do: RegExpExec calls its exec, and only an intrinsic exec needs a RegExp.
	if _, ok := vm.regExpInternal(this); ok {
		if hit, ok, err := vm.reSimpleTest(this, arg(args, 0)); ok || err != nil {
			return value.Bool(hit), err
		}
	}
	sub, err := vm.reSubjectOfMode(arg(args, 0), true)
	if err != nil {
		return value.Undefined, err
	}
	res, err := vm.regExpExecRaw(this, sub, true)
	vm.reSubjDone(sub)
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(!res.null()), nil
}

// ── accessors + toString ─────────────────────────────────────────────────────────

// regExpFlagBits returns the flag bits, with isProto true when `this` is %RegExp.prototype% itself
// (where the flag getters return undefined per spec). vm.regexpProto is the ACTIVE realm's — correct
// here because calleeRealmSwitch (func.go) already put this getter's OWN realm active for the
// duration of the call, per spec 10.3.1 (a built-in [[Call]] runs under F.[[Realm]], not the caller's).
func (vm *VM) regExpFlagBits(this value.Value, flag string) (bits uint32, isProto bool, err error) {
	if cell, ok := vm.regExpInternal(this); ok {
		return vm.readU32(cell, value.ReFlagsOff), false, nil
	}
	if this.IsObjectLike() && this.Ref() == vm.regexpProto {
		return 0, true, nil
	}
	return 0, false, vm.throwType("RegExp.prototype." + flag + " getter called on non-RegExp object")
}

// regExpFlags are RegExp.prototype's flag getters, in the order of their whole ids
// (coreout.WholeRegExpFlag), and regExpFlagFns theirs.
var regExpFlags = [...]struct {
	name string
	bit  uint32
}{
	{"global", value.ReGlobal}, {"ignoreCase", value.ReIgnoreCase}, {"multiline", value.ReMultiline},
	{"dotAll", value.ReDotAll}, {"unicode", value.ReUnicode}, {"sticky", value.ReSticky},
	{"hasIndices", value.ReHasIndices}, {"unicodeSets", value.ReUnicodeSets},
}

var regExpFlagFns [len(regExpFlags)]HostFunc

func init() {
	regExpFlagFns = [len(regExpFlags)]HostFunc{regExpPrototypeGetGlobalFn, regExpPrototypeGetIgnoreCaseFn, regExpPrototypeGetMultilineFn,
		regExpPrototypeGetDotAllFn, regExpPrototypeGetUnicodeFn, regExpPrototypeGetStickyFn, regExpPrototypeGetHasIndicesFn,
		regExpPrototypeGetUnicodeSetsFn}
}

// regExpFlag is the getter of regExpFlags[i] of this.
func (vm *VM) regExpFlag(this value.Value, i uint64) (value.Value, error) {
	f := &regExpFlags[i]
	bits, isProto, err := vm.regExpFlagBits(this, f.name)
	if err != nil {
		return value.Undefined, err
	}
	if isProto {
		return value.Undefined, nil
	}
	return value.Bool(bits&f.bit != 0), nil
}

func regExpFlagGetter(i uint64) HostFunc {
	return func(vm *VM, this value.Value, _ []value.Value) (value.Value, error) { return vm.regExpFlag(this, i) }
}

func hostRegExpFlags(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	// Spec GetFlags: ToBoolean(Get(R, <flag>)) for each flag IN ORDER, so the individual flag getters
	// (or a user object's getters) fire and an abrupt completion propagates — not a read of internal bits.
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType("RegExp.prototype.flags getter called on non-object " + vm.NoSideEffectsToString(this))
	}
	var b strings.Builder
	for _, f := range []struct {
		name string
		ch   byte
	}{
		{"hasIndices", 'd'}, {"global", 'g'}, {"ignoreCase", 'i'}, {"multiline", 'm'},
		{"dotAll", 's'}, {"unicode", 'u'}, {"unicodeSets", 'v'}, {"sticky", 'y'},
	} {
		fv, err := vm.getMember(this.Ref(), f.name)
		if err != nil {
			return value.Undefined, err
		}
		if vm.toBoolean(fv) {
			b.WriteByte(f.ch)
		}
	}
	return vm.AllocString(b.String())
}

func hostRegExpSource(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if cell, ok := vm.regExpInternal(this); ok {
		// A view, not a copy: nothing allocates in the arena until the escape is written.
		src := vm.strViewBE(vm.readU32(cell, value.ReSourceOff))
		if src == "" {
			return vm.AllocString("(?:)")
		}
		var b strings.Builder
		b.Grow(len(src))
		for i := 0; i < len(src); {
			hi, err := vm.pollBlockAt(i, len(src))
			if err != nil {
				return value.Undefined, err
			}
			i = escapeRegExpRun(&b, src, i, hi)
		}
		return vm.AllocString(b.String())
	}
	if this.IsObjectLike() && this.Ref() == vm.regexpProto {
		return vm.AllocString("(?:)")
	}
	return value.Undefined, vm.throwType("RegExp.prototype.source getter called on non-RegExp object")
}

// escapeRegExpSource implements EscapeRegExpPattern: empty -> "(?:)" and `/` plus line terminators are
// escaped so the result is a valid RegularExpressionLiteral body.
func escapeRegExpSource(s string) string {
	if s == "" {
		return "(?:)"
	}
	var b strings.Builder
	escapeRegExpRun(&b, s, 0, len(s))
	return b.String()
}

// escapeRegExpRun writes the escaped source s from byte i on to b until it reaches byte hi, and
// returns where it stopped: hi, or past it by the rest of the escape or character there.
//
// Byte-wise over WTF-8, NOT []rune: a pattern may hold a lone surrogate, which []rune decodes as
// THREE U+FFFD. Every character this rewrites is ASCII or U+2028/U+2029, none of which can occur
// inside another sequence's bytes, so the default arm copies the ORIGINAL bytes verbatim.
func escapeRegExpRun(b *strings.Builder, s string, i, hi int) int {
	for i < hi {
		r, size := wtf8.DecodeRuneInString(s[i:])
		if r == '\\' && i+1 < len(s) { // an escape: copy `\x` verbatim so an already-escaped `/` isn't re-escaped
			_, n2 := wtf8.DecodeRuneInString(s[i+1:])
			b.WriteString(s[i : i+1+n2])
			i += 1 + n2
			continue
		}
		switch r {
		case '/':
			b.WriteString("\\/")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\u2028':
			b.WriteString("\\u2028")
		case '\u2029':
			b.WriteString("\\u2029")
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return i
}

func hostRegExpToString(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("RegExp.prototype.toString", this)
	}
	src, err := vm.getMember(this.Ref(), "source")
	if err != nil {
		return value.Undefined, err
	}
	flags, err := vm.getMember(this.Ref(), "flags")
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString("/" + vm.toString(src) + "/" + vm.toString(flags))
}

// ── @@match / @@search / @@replace / @@split protocols ─────────────────────────────

// getMethod is GetMethod(V, key): the property if it is callable, undefined if absent/null, else a
// thrown TypeError. Only object receivers carry these symbol methods (the regex-dispatch use sites pass
// a separator/searchValue that is a RegExp object when the protocol applies).
func (vm *VM) getMethod(v value.Value, keyRef uint32) (value.Value, error) {
	if !v.IsObjectLike() {
		return value.Undefined, nil
	}
	fn, err := vm.readMember(v, v.Ref(), keyRef)
	if err != nil {
		return value.Undefined, err
	}
	if fn == value.Undefined || fn == value.Null {
		return value.Undefined, nil
	}
	if !fn.IsFunction() {
		return value.Undefined, vm.throwType("method is not a function")
	}
	return fn, nil
}

// regExpExec is the abstract operation RegExpExec(R, S): Get(R, "exec"); if it is callable, call it
// (honouring a user-overridden exec) and require an Object-or-null result; otherwise RegExpBuiltinExec.
func (vm *VM) regExpExec(rx value.Value, sub *reSubject) (value.Value, error) {
	res, err := vm.regExpExecRaw(rx, sub, false)
	if err != nil {
		return value.Undefined, err
	}
	return vm.reResultValue(sub, res)
}

// reResult is one RegExpExec(R, S) result. When exec was the intrinsic, raw is set and the match is
// held as regexp2 produced it (m == nil: no match); the spec's result array is built only if a caller
// asks for it (reResultValue). Otherwise r is what the user's exec returned: an Object or null.
type reResult struct {
	raw  bool
	hit  bool // raw: there was a match (m may be nil when only its existence was asked for)
	m    *regexp2.Match
	in   *reInput
	bits uint32
	r    value.Value
}

// null reports RegExpExec returning null.
func (res *reResult) null() bool {
	if res.raw {
		return !res.hit
	}
	return res.r == value.Null
}

// reResultValue is the result as the spec's value: the array RegExpBuiltinExec would have built, or
// null, or the user exec's own result.
func (vm *VM) reResultValue(sub *reSubject, res reResult) (value.Value, error) {
	if !res.raw {
		return res.r, nil
	}
	if res.m == nil {
		return value.Null, nil
	}
	return vm.buildMatchResult(res.m, sub, res.in, res.bits&value.ReHasIndices != 0)
}

// isIntrinsicExec reports whether fn is the CURRENT realm's %RegExp.prototype.exec%. Calling it does
// nothing RegExpBuiltinExec does not also do when run directly with this same S (its brand check is
// execRegExpMatch's; ToString of a String is the String), and every property of the array it builds is
// an own data property of a fresh object, which no code can have seen -- so reading index, length,
// groups and the captures out of the match instead of out of that array is unobservable. The host id
// (kept for good: keepHostID) is the identity, not the object ref, which a collection could recycle; another realm's
// exec would build its result in that realm, so it takes the ordinary call.
func (vm *VM) isIntrinsicExec(fn value.Value) bool {
	if !fn.IsFunction() {
		return false
	}
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return false
	}
	id := vm.readU32(cell, value.FuncTargetOff)
	for _, h := range vm.reExecHosts {
		if h == id {
			return !vm.crossRealmCallee(fn)
		}
	}
	return false
}

// regExpExecRaw is RegExpExec(R, S) returning a reResult (see there).
//
// existsOnly: the caller reads only null() (see execRegExpMatch).
func (vm *VM) regExpExecRaw(rx value.Value, sub *reSubject, existsOnly bool) (reResult, error) {
	exec := value.Undefined
	fast := vm.reFastExec(rx) // Get(rx, "exec") would return the installed exec (regexp_fast.go)
	if !fast {
		var err error
		if exec, err = vm.getMember(rx.Ref(), "exec"); err != nil {
			return reResult{}, err
		}
	}
	if fast || vm.isIntrinsicExec(exec) {
		m, hit, in, bits, merr := vm.execRegExpMatch(rx, sub, existsOnly)
		if merr != nil {
			return reResult{}, merr
		}
		return reResult{raw: true, hit: hit, m: m, in: in, bits: bits}, nil
	}
	r, err := vm.regExpExecCall(rx, exec, sub)
	return reResult{r: r}, err
}

// regExpExecCall is RegExpExec's steps 2-6 once exec has been read: call it when callable, else
// RegExpBuiltinExec.
func (vm *VM) regExpExecCall(rx, exec value.Value, sub *reSubject) (value.Value, error) {
	if exec.IsFunction() {
		sv, serr := vm.subjectValue(sub) // the exec argument is S, so it shares the subject's one cell
		if serr != nil {
			return value.Undefined, serr
		}
		r, cerr := vm.call1(exec, rx, sv)
		if cerr != nil {
			return value.Undefined, cerr
		}
		if r != value.Null && !r.IsObjectLike() {
			return value.Undefined, vm.throwType("RegExp exec method returned something other than an Object or null")
		}
		return r, nil
	}
	return vm.execRegExp(rx, sub) // not callable → RegExpBuiltinExec (requires a real RegExp)
}

// regExpAllMatches runs exec repeatedly (resetting lastIndex first when global) and returns each match
// result array. A non-global regex yields at most one; a global match of "" advances lastIndex by one
// to make progress. inline converts a match as @@match does, in Torque (arraytostring.go).
func (vm *VM) regExpAllMatches(rx value.Value, sub *reSubject, global, fullUnicode, inline bool) ([]reResult, error) {
	if global {
		if err := vm.reSetLastIndex(rx, value.Number(0)); err != nil {
			return nil, err
		}
	}
	var results []reResult
	for {
		if err := vm.poll(); err != nil {
			return nil, err
		}
		res, err := vm.regExpExecRaw(rx, sub, false)
		if err != nil {
			return nil, err
		}
		if res.null() {
			break
		}
		results = append(results, res)
		if !global {
			break
		}
		empty := false
		if res.raw {
			empty = res.m.Length == 0
		} else {
			m0, err := vm.idxGet(res.r.Ref(), 0)
			if err != nil {
				return nil, err
			}
			toString := vm.toStringErr
			if inline {
				toString = vm.toStringInline
			}
			ms, err := toString(m0)
			if err != nil {
				return nil, err
			}
			empty = ms == ""
		}
		if empty {
			li, err := vm.reGetLastIndex(rx)
			if err != nil {
				return nil, err
			}
			liN, err := vm.toLengthErr(li)
			if err != nil {
				return nil, err
			}
			if err := vm.reSetLastIndex(rx, value.Number(float64(advanceStringIndex(sub.units, int(liN), fullUnicode)))); err != nil {
				return nil, err
			}
		}
	}
	return results, nil
}

func hostRegExpMatch(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("RegExp.prototype.@@match", this)
	}
	s, err := vm.reSubjectText(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	sub, err := vm.newSubject(arg(args, 0), s)
	if err != nil {
		return value.Undefined, err
	}
	var results []reResult
	if cell, ok := vm.rePristine(this, reNeedMatch); ok { // flags are the bits, exec the installed one
		if vm.readU32(cell, value.ReFlagsOff)&value.ReGlobal == 0 {
			return vm.regExpExec(this, sub)
		}
		if results, _, err = vm.reFastAllMatches(this, cell, sub, true); err != nil { // global: never refuses
			return value.Undefined, err
		}
	} else {
		flags, ferr := vm.regExpFlagsOf(this, true)
		if ferr != nil {
			return value.Undefined, ferr
		}
		if !strings.ContainsRune(flags, 'g') {
			return vm.regExpExec(this, sub)
		}
		fullUnicode := strings.ContainsRune(flags, 'u') || strings.ContainsRune(flags, 'v')
		if results, err = vm.regExpAllMatches(this, sub, true, fullUnicode, true); err != nil {
			return value.Undefined, err
		}
	}
	if len(results) == 0 {
		return value.Null, nil
	}
	arr, err := vm.newArrayLen(0)
	if err != nil {
		return value.Undefined, err
	}
	for i, res := range results {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		var sv value.Value
		if res.raw {
			sv, err = vm.AllocString(sub.substring(res.in.unit(res.m.Index), res.in.unit(res.m.Index+res.m.Length)))
		} else {
			m0, gerr := vm.idxGet(res.r.Ref(), 0)
			if gerr != nil {
				return value.Undefined, gerr
			}
			sv, err = vm.AllocString(vm.toString(m0))
		}
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.idxCreateDataThrow(arr.Ref(), int64(i), sv); err != nil { // CreateDataProperty (split result)
			return value.Undefined, err
		}
	}
	return arr, nil
}

func hostRegExpSearch(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("RegExp.prototype.@@search", this)
	}
	s, err := vm.reSubjectText(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	prevLi, err := vm.getMember(this.Ref(), "lastIndex")
	if err != nil {
		return value.Undefined, err
	}
	if !vm.sameValue(prevLi, value.Number(0)) { // only write lastIndex when it isn't already +0
		if err := vm.setRegExpLastIndex(this, value.Number(0)); err != nil {
			return value.Undefined, err
		}
	}
	sub, err := vm.newSubject(arg(args, 0), s)
	if err != nil {
		return value.Undefined, err
	}
	res, err := vm.regExpExecRaw(this, sub, false)
	if err != nil {
		return value.Undefined, err
	}
	curLi, err := vm.getMember(this.Ref(), "lastIndex")
	if err != nil {
		return value.Undefined, err
	}
	if !vm.sameValue(curLi, prevLi) { // restore only if exec changed it
		if err := vm.setRegExpLastIndex(this, prevLi); err != nil {
			return value.Undefined, err
		}
	}
	if res.null() {
		return value.Number(-1), nil
	}
	if res.raw {
		return value.Number(float64(res.in.unit(res.m.Index))), nil
	}
	return vm.getMember(res.r.Ref(), "index")
}

func hostRegExpReplace(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("RegExp.prototype.@@replace", this)
	}
	if v, ok, err := vm.reSimpleReplace(this, arg(args, 0), arg(args, 1)); ok || err != nil {
		return v, err
	}
	return vm.regExpReplace(this, args)
}

// regExpReplace is @@replace past reSimpleReplace. The defer is here, not in hostRegExpReplace: a
// function with more returns than open-coded defers allow runs deferreturn on every return, the
// fast path's too.
func (vm *VM) regExpReplace(this value.Value, args []value.Value) (value.Value, error) {
	// A subject seen first here decodes into the scratch, which a replacer's nested match finds busy
	// and leaves alone (reScratch).
	sub, err := vm.reSubjectOfMode(arg(args, 0), true)
	if err != nil {
		return value.Undefined, err
	}
	defer vm.reSubjDone(sub)
	units := sub.units
	repl := arg(args, 1)
	functional := repl.IsFunction()
	var tmpl []uint16
	switch {
	case repl.IsString():
		var err error
		if tmpl, err = vm.StringUnits(nil, repl); err != nil {
			return value.Undefined, err
		}
	case !functional:
		// V8 converts it inline on its fast path, a pristine regexp's, and in C++ on the other.
		toString := vm.toStringErr
		if _, ok := vm.rePristineCheck(this, reNeedReplace); ok {
			toString = vm.toStringInline
		}
		rs, rerr := toString(repl)
		if rerr != nil {
			return value.Undefined, rerr
		}
		tmpl = wtf8.Decode(rs)
	}
	// Past every coercion that can run user code (ToString(S), ToString(replaceValue)), so the
	// pristine proof below still holds when the matches are taken. A replacer function runs only
	// after all of them, as the spec's result list does. A replacer's results convert inline only for
	// a pristine global regexp: V8 replaces through a non-global one in C++.
	var results []reResult
	fastDone := false
	toString := vm.toStringErr
	if cell, ok := vm.rePristine(this, reNeedReplace); ok {
		global := vm.readU32(cell, value.ReFlagsOff)&value.ReGlobal != 0
		if global {
			toString = vm.toStringInline
		}
		if prog, perr := vm.regExpProg(cell); perr == nil && prog.GroupCount() == 1 {
			var v value.Value
			var done bool
			var rerr error
			if functional {
				v, done, rerr = vm.reFastReplaceFnSpans(this, cell, sub, global, repl)
			} else {
				v, done, rerr = vm.reFastReplaceSpans(this, cell, sub, global, tmpl)
			}
			if done || rerr != nil {
				return v, rerr
			}
		}
		if results, fastDone, err = vm.reFastAllMatches(this, cell, sub, global); err != nil {
			return value.Undefined, err
		}
	}
	if !fastDone {
		flags, ferr := vm.regExpFlagsOf(this, false)
		if ferr != nil {
			return value.Undefined, ferr
		}
		global := strings.ContainsRune(flags, 'g')
		fullUnicode := strings.ContainsRune(flags, 'u') || strings.ContainsRune(flags, 'v')
		if results, err = vm.regExpAllMatches(this, sub, global, fullUnicode, false); err != nil {
			return value.Undefined, err
		}
	}
	out := make([]uint16, 0, len(units))
	nextPos := 0
	for _, res := range results {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		var (
			matchedStr string
			matched    []uint16
			position   int
			captures   []value.Value
			groups     = value.Undefined
			err        error
		)
		if res.raw && !res.m.HasNamedGroups() {
			matchedStr, matched, position, captures, err = vm.rawReplaceParts(sub, res)
		} else {
			matchedStr, matched, position, captures, groups, err = vm.replaceParts(sub, res, len(units))
		}
		if err != nil {
			return value.Undefined, err
		}
		var replacement []uint16
		if functional {
			matchedVal, merr := vm.AllocString(matchedStr) // arg 0 is ToString(matched), not the raw result[0]
			if merr != nil {
				return value.Undefined, merr
			}
			callArgs := make([]value.Value, 0, len(captures)+4)
			callArgs = append(callArgs, matchedVal)
			callArgs = append(callArgs, captures...)
			callArgs = append(callArgs, value.Number(float64(position)))
			sv, serr := vm.subjectValue(sub) // the replacer's last argument is S, same cell every call
			if serr != nil {
				return value.Undefined, serr
			}
			callArgs = append(callArgs, sv)
			if groups != value.Undefined {
				callArgs = append(callArgs, groups)
			}
			res, cerr := vm.Call(repl, value.Undefined, callArgs)
			if cerr != nil {
				return value.Undefined, cerr
			}
			rs, serr := toString(res)
			if serr != nil {
				return value.Undefined, serr
			}
			replacement = wtf8.Decode(rs)
		} else {
			if groups != value.Undefined { // GetSubstitution: namedCaptures = ToObject(namedCaptures)
				groups, err = vm.toObject(groups)
				if err != nil {
					return value.Undefined, err
				}
			}
			replacement, err = vm.regexpSubstitute(matched, units, position, captures, groups, tmpl)
			if err != nil {
				return value.Undefined, err
			}
		}
		if position >= nextPos {
			out = append(out, units[nextPos:position]...)
			out = append(out, replacement...)
			nextPos = position + len(matched)
		}
	}
	if nextPos < len(units) {
		out = append(out, units[nextPos:]...)
	}
	return vm.AllocString(wtf8.Encode(out))
}

// replaceParts reads @@replace's per-result values (steps 14.a-14.k) out of a result object, in spec
// order with every coercion observable: ToLength(length), ToString(result[0]), ToIntegerOrInfinity(index)
// clamped to [0, size], ToString of each capture that is not undefined, and Get(groups).
func (vm *VM) replaceParts(sub *reSubject, res reResult, size int) (matchedStr string, matched []uint16, position int, captures []value.Value, groups value.Value, err error) {
	groups = value.Undefined
	r, err := vm.reResultValue(sub, res)
	if err != nil {
		return
	}
	lenV, err := vm.getMember(r.Ref(), "length")
	if err != nil {
		return
	}
	lenN, err := vm.toLengthErr(lenV) // ToLength(Get(result,"length"))
	if err != nil {
		return
	}
	nCaps := max(int(lenN)-1, 0)
	m0, err := vm.idxGet(r.Ref(), 0)
	if err != nil {
		return
	}
	matchedStr, err = vm.toStringErr(m0) // ToString(Get(result,0))
	if err != nil {
		return
	}
	matched = wtf8.Decode(matchedStr)
	idxV, err := vm.getMember(r.Ref(), "index")
	if err != nil {
		return
	}
	idxN, err := vm.toIntegerErr(idxV) // ToIntegerOrInfinity(Get(result,"index"))
	if err != nil {
		return
	}
	position = min(max(int(idxN), 0), size)
	captures = make([]value.Value, nCaps)
	for i := 1; i <= nCaps; i++ {
		cv, cerr := vm.idxGet(r.Ref(), int64(i))
		if cerr != nil {
			return "", nil, 0, nil, value.Undefined, cerr
		}
		if cv != value.Undefined { // ToString(capN); undefined captures stay undefined ("")
			cs, serr := vm.toStringErr(cv)
			if serr != nil {
				return "", nil, 0, nil, value.Undefined, serr
			}
			if cv, serr = vm.AllocString(cs); serr != nil {
				return "", nil, 0, nil, value.Undefined, serr
			}
		}
		captures[i-1] = cv
	}
	groups, err = vm.getMember(r.Ref(), "groups")
	return
}

// rawReplaceParts is replaceParts for a match the intrinsic exec produced with no named groups, read
// straight from the match: every value is what the array would have held (the matched substring, the
// unit index, each participating group's substring and undefined for the rest, no groups object) and
// every coercion replaceParts applies is the identity on those values.
func (vm *VM) rawReplaceParts(sub *reSubject, res reResult) (matchedStr string, matched []uint16, position int, captures []value.Value, err error) {
	m, in := res.m, res.in
	position = in.unit(m.Index)
	end := in.unit(m.Index + m.Length)
	matched = sub.units[position:end]
	matchedStr = sub.substring(position, end)
	captures = make([]value.Value, m.GroupCount()-1)
	for i := range captures {
		captures[i] = value.Undefined
		if g := m.GroupByNumber(i + 1); g != nil && len(g.Captures) != 0 {
			cv, cerr := vm.AllocString(sub.substring(in.unit(g.Index), in.unit(g.Index+g.Length)))
			if cerr != nil {
				return "", nil, 0, nil, cerr
			}
			captures[i] = cv
		}
	}
	return
}

// regexpSubstitute expands a replacement template's $-patterns: $$ $& $` $' plus $n/$nn (capture group,
// 1-based) and $<name> (named group, when a groups object is present).
func (vm *VM) regexpSubstitute(matched, s []uint16, position int, captures []value.Value, groups value.Value, tmpl []uint16) ([]uint16, error) {
	// tailPos = position + matchLength, clamped: GetSubstitution's `$'` is the substring from
	// min(tailPos, stringLength), normative because a user exec can report a match longer than what is
	// left after position, and an unclamped s[tailPos:] panics the Go runtime.
	tailPos := min(position+len(matched), len(s))
	out := make([]uint16, 0, len(tmpl))
	for i := 0; i < len(tmpl); i++ {
		c := tmpl[i]
		if c != '$' || i+1 >= len(tmpl) {
			out = append(out, c)
			continue
		}
		next := tmpl[i+1]
		switch {
		case next == '$':
			out, i = append(out, '$'), i+1
		case next == '&':
			out, i = append(out, matched...), i+1
		case next == '`':
			out, i = append(out, s[:position]...), i+1
		case next == '\'':
			out, i = append(out, s[tailPos:]...), i+1
		case next >= '0' && next <= '9':
			n, consumed := int(next-'0'), 1
			if i+2 < len(tmpl) && tmpl[i+2] >= '0' && tmpl[i+2] <= '9' {
				if two := n*10 + int(tmpl[i+2]-'0'); two >= 1 && two <= len(captures) {
					n, consumed = two, 2
				}
			}
			if n >= 1 && n <= len(captures) {
				if cv := captures[n-1]; cv != value.Undefined {
					out = append(out, wtf8.Decode(vm.toString(cv))...)
				}
				i += consumed
			} else {
				out = append(out, c) // not a valid group reference → literal '$'
			}
		case next == '<' && groups != value.Undefined:
			end := -1
			for j := i + 2; j < len(tmpl); j++ {
				if tmpl[j] == '>' {
					end = j
					break
				}
			}
			if end < 0 {
				out = append(out, c)
			} else {
				v, gerr := vm.getMember(groups.Ref(), wtf8.Encode(tmpl[i+2:end]))
				if gerr != nil {
					return nil, gerr
				}
				if v != value.Undefined {
					vs, serr := vm.toStringErr(v)
					if serr != nil {
						return nil, serr
					}
					out = append(out, wtf8.Decode(vs)...)
				}
				i = end
			}
		default:
			out = append(out, c)
		}
	}
	return out, nil
}

// speciesConstructor implements SpeciesConstructor(O, defaultConstructor): O.constructor, then its
// @@species, defaulting to defaultConstructor; a present-but-non-constructor @@species is a TypeError.
func (vm *VM) speciesConstructor(o, defaultCtor value.Value) (value.Value, error) {
	c, err := vm.readMember(o, o.Ref(), vm.ctorKeyRef())
	if err != nil {
		return value.Undefined, err
	}
	if c == value.Undefined {
		return defaultCtor, nil
	}
	if !c.IsObjectLike() {
		return value.Undefined, vm.throwType(ctorNotObject)
	}
	s := value.Undefined
	if vm.symSpecies != 0 {
		if s, err = vm.readMember(c, c.Ref(), vm.symSpecies); err != nil {
			return value.Undefined, err
		}
	}
	if s == value.Undefined || s == value.Null {
		return defaultCtor, nil
	}
	if vm.isConstructor(s) {
		return s, nil
	}
	return value.Undefined, vm.throwType(speciesNotCtor)
}

// V8's messages for a constructor property SpeciesConstructor and ArraySpeciesCreate cannot use.
const (
	ctorNotObject  = "The .constructor property is not an object"
	speciesNotCtor = "object.constructor[Symbol.species] is not a constructor"
)

// isRegExp implements IsRegExp(argument): an object whose @@match is present-and-truthy, or (absent
// @@match) one carrying a [[RegExpMatcher]] internal slot. Reading @@match is an observable Get.
func (vm *VM) isRegExp(v value.Value) (bool, error) {
	if !v.IsObjectLike() {
		return false, nil
	}
	if vm.symMatch != 0 {
		m, err := vm.readMember(v, v.Ref(), vm.symMatch)
		if err != nil {
			return false, err
		}
		if m != value.Undefined {
			return vm.toBoolean(m), nil
		}
	}
	_, ok := vm.regExpInternal(v)
	return ok, nil
}

// regExpFlagsOf is ToString(Get(rx, "flags")): reads the (possibly user-overridden) flags accessor, the
// way @@split/@@matchAll derive newFlags / global / fullUnicode rather than reading internal bits.
// inline is the conversion of a method V8 writes in Torque (@@match, @@matchAll; arraytostring.go).
func (vm *VM) regExpFlagsOf(rx value.Value, inline bool) (string, error) {
	fv, err := vm.getMember(rx.Ref(), "flags")
	if err != nil {
		return "", err
	}
	if inline {
		return vm.toStringInline(fv)
	}
	return vm.toStringErr(fv)
}

// regexpCtorValue returns the current realm's %RegExp% (the default for SpeciesConstructor, and the
// active function object @@split's/RegExp()'s identity tests compare against). It reads the captured
// intrinsic, NOT Get(RegExp.prototype, "constructor"), which is writable+configurable and would make a
// replaced constructor the SpeciesConstructor fallback when @@species is absent.
func (vm *VM) regexpCtorValue() value.Value {
	if vm.regexpIntrinsicCtor == 0 {
		return value.Undefined // before installRegExp there is no %RegExp% yet
	}
	return value.NewFunction(vm.regexpIntrinsicCtor)
}

func hostRegExpSplit(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("RegExp.prototype.@@split", this)
	}
	rx := this
	s, err := vm.reSubjectText(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	// The pristine path (regexp_fast.go) only when ToUint32(limit) cannot run user code: the spec
	// converts it AFTER building the splitter and BEFORE the first exec lookup, so a valueOf there
	// could patch the exec the loop would use.
	if lim := arg(args, 1); lim == value.Undefined || lim.IsNumber() {
		if cell, ok := vm.rePristine(rx, reNeedSplit); ok {
			sub, err := vm.newSubject(arg(args, 0), s)
			if err != nil {
				return value.Undefined, err
			}
			return vm.reFastSplit(cell, sub, lim)
		}
	}
	ctor, err := vm.speciesConstructor(rx, vm.regexpCtorValue())
	if err != nil {
		return value.Undefined, err
	}
	flags, err := vm.regExpFlagsOf(rx, false)
	if err != nil {
		return value.Undefined, err
	}
	unicodeMatching := strings.ContainsRune(flags, 'u') || strings.ContainsRune(flags, 'v')
	newFlags := flags
	if !strings.ContainsRune(flags, 'y') {
		newFlags += "y" // the splitter matches only at the search position
	}
	nfv, err := vm.AllocString(newFlags)
	if err != nil {
		return value.Undefined, err
	}
	splitter, err := vm.construct(ctor, []value.Value{rx, nfv}, ctor)
	if err != nil {
		return value.Undefined, err
	}
	sub, err := vm.newSubject(arg(args, 0), s)
	if err != nil {
		return value.Undefined, err
	}
	units := sub.units
	lim := int64(1)<<32 - 1
	if a := arg(args, 1); a != value.Undefined {
		n, e := vm.toNumberErr(a)
		if e != nil {
			return value.Undefined, e
		}
		lim = int64(value.ToUint32(n))
	}
	arr, err := vm.newArrayLen(0)
	if err != nil {
		return value.Undefined, err
	}
	count := int64(0)
	addVal := func(v value.Value) (bool, error) {
		if e := vm.idxCreateDataThrow(arr.Ref(), count, v); e != nil { // CreateDataProperty (fresh result array)
			return false, e
		}
		count++
		return count >= lim, nil
	}
	addUnits := func(from, to int) (bool, error) {
		sv, e := vm.AllocString(sub.substring(from, to))
		if e != nil {
			return false, e
		}
		return addVal(sv)
	}
	if lim == 0 {
		return arr, nil
	}
	size := len(units)
	if size == 0 { // "" → [] if the regex matches empty, else [""]
		if err := vm.setRegExpLastIndex(splitter, value.Number(0)); err != nil {
			return value.Undefined, err
		}
		res, rerr := vm.regExpExecRaw(splitter, sub, false)
		if rerr != nil {
			return value.Undefined, rerr
		}
		if !res.null() {
			return arr, nil
		}
		_, err = addUnits(0, 0)
		return arr, err
	}
	p, q := 0, 0
	for q < size {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if err := vm.setRegExpLastIndex(splitter, value.Number(float64(q))); err != nil {
			return value.Undefined, err
		}
		res, rerr := vm.regExpExecRaw(splitter, sub, false)
		if rerr != nil {
			return value.Undefined, rerr
		}
		if res.null() {
			q = advanceStringIndex(units, q, unicodeMatching)
			continue
		}
		liV, lerr := vm.getMember(splitter.Ref(), "lastIndex")
		if lerr != nil {
			return value.Undefined, lerr
		}
		li, lerr := vm.toLengthErr(liV)
		if lerr != nil {
			return value.Undefined, lerr
		}
		e := min(int(li), size)
		if e == p {
			q = advanceStringIndex(units, q, unicodeMatching)
			continue
		}
		if done, derr := addUnits(p, q); derr != nil {
			return value.Undefined, derr
		} else if done {
			return arr, nil
		}
		if res.raw { // the intrinsic's captures, read from the match (see isIntrinsicExec)
			m, in := res.m, res.in
			for i := 1; i < m.GroupCount(); i++ {
				cv := value.Undefined
				if g := m.GroupByNumber(i); g != nil && len(g.Captures) != 0 {
					if cv, err = vm.AllocString(sub.substring(in.unit(g.Index), in.unit(g.Index+g.Length))); err != nil {
						return value.Undefined, err
					}
				}
				if done, derr := addVal(cv); derr != nil {
					return value.Undefined, derr
				} else if done {
					return arr, nil
				}
			}
			p, q = e, e
			continue
		}
		r := res.r
		lenV, verr := vm.getMember(r.Ref(), "length")
		if verr != nil {
			return value.Undefined, verr
		}
		numCaptures, verr := vm.toLengthErr(lenV)
		if verr != nil {
			return value.Undefined, verr
		}
		for i := 1; i <= int(numCaptures)-1; i++ {
			cv, cerr := vm.idxGet(r.Ref(), int64(i))
			if cerr != nil {
				return value.Undefined, cerr
			}
			if done, derr := addVal(cv); derr != nil {
				return value.Undefined, derr
			} else if done {
				return arr, nil
			}
		}
		p, q = e, e
	}
	_, err = addUnits(p, size)
	return arr, err
}

// defineSymbolMethod installs a writable, non-enumerable, configurable @@-keyed method on protoRef.
func (vm *VM) defineSymbolMethod(protoRef, symRef uint32, name string, length int, fn HostFunc) error {
	if symRef == 0 {
		return nil
	}
	fv, err := vm.DefineHostFunc(fn)
	if err != nil {
		return err
	}
	if err := vm.setFuncName(fv.Ref(), name); err != nil {
		return err
	}
	if err := vm.setFuncLength(fv.Ref(), float64(length)); err != nil {
		return err
	}
	vm.markNonConstructor(fv)
	return vm.appendProp(protoRef, symRef, fv, value.PropWritable|value.PropConfigurable)
}

// ── install ──────────────────────────────────────────────────────────────────────

func (vm *VM) installRegExp() error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.regexpProto = proto.Ref()
	ctor, err := vm.installCtor("RegExp", proto, hostRegExpCtor, nil)
	if err != nil {
		return err
	}
	vm.regexpIntrinsicCtor = ctor.Ref() // %RegExp% by identity; see regexpCtorValue
	if err := vm.setFuncLength(ctor.Ref(), 2); err != nil {
		return err
	}
	if err := vm.installSpecies(ctor, regExpGetSpeciesFn); err != nil { // RegExp[@@species] returns the receiver
		return err
	}
	if err := vm.installRegExpLegacy(ctor); err != nil {
		return err
	}
	if err := vm.defineMethods(ctor, map[string]HostFunc{"escape": regExpEscapeFn}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{"escape": 1}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"exec":     hostRegExpExec,
		"test":     hostRegExpTest,
		"toString": hostRegExpToString,
		"compile":  hostRegExpCompile, // Annex B
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"exec": 1, "test": 1, "toString": 0, "compile": 2}); err != nil {
		return err
	}
	execFn, err := vm.getMember(proto.Ref(), "exec")
	if err != nil {
		return err
	}
	execID := vm.readU32(vm.objInternal(execFn.Ref()), value.FuncTargetOff)
	vm.keepHostID(execID)
	vm.reExecHosts = append(vm.reExecHosts, execID)
	if err := vm.installGetter(proto.Ref(), "source", regExpPrototypeGetSourceFn); err != nil {
		return err
	}
	if err := vm.installGetter(proto.Ref(), "flags", hostRegExpFlags); err != nil {
		return err
	}
	for i, fg := range regExpFlags {
		if err := vm.installGetter(proto.Ref(), fg.name, regExpFlagFns[i]); err != nil {
			return err
		}
	}
	for _, sm := range []struct {
		sym    uint32
		name   string
		length int
		fn     HostFunc
	}{
		{vm.symMatch, "[Symbol.match]", 1, hostRegExpMatch},
		{vm.symMatchAll, "[Symbol.matchAll]", 1, hostRegExpMatchAll},
		{vm.symSearch, "[Symbol.search]", 1, hostRegExpSearch},
		{vm.symReplace, "[Symbol.replace]", 2, hostRegExpReplace},
		{vm.symSplit, "[Symbol.split]", 2, hostRegExpSplit},
	} {
		if err := vm.defineSymbolMethod(proto.Ref(), sm.sym, sm.name, sm.length, sm.fn); err != nil {
			return err
		}
	}
	return nil
}

// ── matchAll + RegExpStringIterator ────────────────────────────────────────────────

const (
	reStrIterRegexpKey  = "\x00RegExpStringIterator.regexp"
	reStrIterStringKey  = "\x00RegExpStringIterator.string"
	reStrIterGlobalKey  = "\x00RegExpStringIterator.global"
	reStrIterUnicodeKey = "\x00RegExpStringIterator.unicode"
	reStrIterDoneKey    = "\x00RegExpStringIterator.done"
)

// newRegExpStringIterator builds a %RegExpStringIteratorPrototype% object carrying the matcher regexp, the
// target string, the global flag, and a done flag in private slots (like the array/string iterators).
func (vm *VM) newRegExpStringIterator(matcher, s value.Value, global, fullUnicode bool) (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if vm.regexpStringIterProto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.regexpStringIterProto)
	}
	flag := func(b bool) value.Value {
		if b {
			return value.Number(1)
		}
		return value.Number(0)
	}
	for _, slot := range []struct {
		key string
		v   value.Value
	}{
		{reStrIterRegexpKey, matcher}, {reStrIterStringKey, s}, {reStrIterGlobalKey, flag(global)},
		{reStrIterUnicodeKey, flag(fullUnicode)}, {reStrIterDoneKey, value.Number(0)},
	} {
		k, kerr := vm.internPropKey(slot.key)
		if kerr != nil {
			return value.Undefined, kerr
		}
		if err := vm.addPrivate(obj.Ref(), k, slot.v); err != nil {
			return value.Undefined, err
		}
	}
	return obj, nil
}

// regExpStringIteratorNext is %RegExpStringIteratorPrototype%.next: exec the matcher once, yield the
// result, and (when global) advance over an empty match. Goes done at the first null match or, when
// non-global, after the first result.
func regExpStringIteratorNext(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	const method = "%RegExpStringIterator%.prototype.next"
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver(method, this)
	}
	doneBox, okd := vm.privateEntry(this.Ref(), vm.mustKey(reStrIterDoneKey))
	rxBox, okr := vm.privateEntry(this.Ref(), vm.mustKey(reStrIterRegexpKey))
	strBox, oks := vm.privateEntry(this.Ref(), vm.mustKey(reStrIterStringKey))
	if !okd || !okr || !oks { // brand check: `this` must have the RegExp-String-Iterator internal slots
		return value.Undefined, vm.incompatibleReceiver(method, this)
	}
	if vm.readBox(doneBox).Number() != 0 {
		return vm.iterResult(value.Undefined, true)
	}
	rx := vm.readBox(rxBox)
	// The iterated string lives in the iterator's own slot, so it is already S, and the same cell each
	// step: reSubjectOf knows it by its ref and neither copies nor compares its bytes again.
	strVal := vm.readBox(strBox)
	sub, err := vm.reSubjectOf(strVal)
	if err != nil {
		return value.Undefined, err
	}
	units := sub.units
	r, err := vm.regExpExec(rx, sub)
	if err != nil {
		return value.Undefined, err
	}
	if r == value.Null {
		vm.writeBox(doneBox, value.Number(1))
		return vm.iterResult(value.Undefined, true)
	}
	globalBox, okg := vm.privateEntry(this.Ref(), vm.mustKey(reStrIterGlobalKey))
	if !okg || vm.readBox(globalBox).Number() == 0 { // non-global: one result then done
		vm.writeBox(doneBox, value.Number(1))
		return vm.iterResult(r, false)
	}
	m0, err := vm.idxGet(r.Ref(), 0)
	if err != nil {
		return value.Undefined, err
	}
	m0Str, err := vm.toStringInline(m0) // ToString(? Get(result, "0")) — a throwing toString propagates
	if err != nil {
		return value.Undefined, err
	}
	if m0Str == "" { // empty match: AdvanceStringIndex to make progress
		unicode := false
		if uBox, oku := vm.privateEntry(this.Ref(), vm.mustKey(reStrIterUnicodeKey)); oku {
			unicode = vm.readBox(uBox).Number() != 0
		}
		li, lerr := vm.getMember(rx.Ref(), "lastIndex")
		if lerr != nil {
			return value.Undefined, lerr
		}
		liN, lerr := vm.toLengthErr(li) // ToLength(? Get(rx, "lastIndex")) — fallible
		if lerr != nil {
			return value.Undefined, lerr
		}
		if err := vm.setRegExpLastIndex(rx, value.Number(float64(advanceStringIndex(units, int(liN), unicode)))); err != nil {
			return value.Undefined, err
		}
	}
	return vm.iterResult(r, false)
}

// hostRegExpMatchAll is RegExp.prototype[@@matchAll]: build a fresh matcher copy (so iteration doesn't
// disturb this regex's lastIndex), seed its lastIndex from this, and return a RegExpStringIterator.
func hostRegExpMatchAll(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("RegExp.prototype.@@matchAll", this)
	}
	s, err := vm.reSubjectText(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	ctor, err := vm.speciesConstructor(this, vm.regexpCtorValue())
	if err != nil {
		return value.Undefined, err
	}
	flags, err := vm.regExpFlagsOf(this, true)
	if err != nil {
		return value.Undefined, err
	}
	fv, err := vm.AllocString(flags)
	if err != nil {
		return value.Undefined, err
	}
	matcher, err := vm.construct(ctor, []value.Value{this, fv}, ctor)
	if err != nil {
		return value.Undefined, err
	}
	li, err := vm.getMember(this.Ref(), "lastIndex")
	if err != nil {
		return value.Undefined, err
	}
	lastIndex, err := vm.toLengthErr(li)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.setRegExpLastIndex(matcher, value.Number(float64(lastIndex))); err != nil {
		return value.Undefined, err
	}
	sv, err := vm.AllocString(s)
	if err != nil {
		return value.Undefined, err
	}
	global := strings.ContainsRune(flags, 'g')
	fullUnicode := strings.ContainsRune(flags, 'u') || strings.ContainsRune(flags, 'v')
	return vm.newRegExpStringIterator(matcher, sv, global, fullUnicode)
}
