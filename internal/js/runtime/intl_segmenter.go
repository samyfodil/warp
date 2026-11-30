package runtime

import (
	"sort"
	"unicode"

	"github.com/samyfodil/warp/internal/uax29"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// Intl.Segmenter (ECMA-402 §18) — the same host-builtin + private-slot idiom as ListFormat.
//
// Segmentation itself is internal/uax29: the default UAX #29 grapheme cluster / word / sentence rules
// over the checked-in UCD tables. [[RelevantExtensionKeys]] is « », so the resolved locale never
// carries a -u- keyword and resolveLocale (the no-keys ResolveLocale) is the whole locale story.
//
// No locale TAILORING is implemented: UAX #29's defaults are locale-independent, so a language whose
// words are not space-delimited (Thai, Khmer, Lao, Chinese, Japanese) segments by the default rules
// rather than by a CLDR/ICU dictionary. That is a real difference from ICU for granularity:"word" on
// those scripts; it is not derivable from the UCD, so it is left undone rather than faked.

const (
	segLocale      = "\x00seg.locale"      // [[Locale]]
	segGranularity = "\x00seg.granularity" // [[SegmenterGranularity]]
	segBrand       = "\x00seg.brand"       // [[InitializedSegmenter]]

	segsSegmenter = "\x00segs.segmenter" // [[SegmentsSegmenter]] — the Segmenter OBJECT, not its fields
	segsString    = "\x00segs.string"    // [[SegmentsString]]

	segiSegmenter = "\x00segi.segmenter" // [[IteratingSegmenter]]
	segiString    = "\x00segi.string"    // [[IteratedString]]
	segiIndex     = "\x00segi.index"     // [[IteratedStringNextSegmentCodeUnitIndex]]
)

func (vm *VM) installSegmenter(intlObj value.Value) error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.segmenterProto = proto.Ref()
	fn, err := vm.DefineHostFunc(hostSegmenterCtor)
	if err != nil {
		return err
	}
	vm.segmenterCtor = fn
	if err := vm.setFuncLength(fn.Ref(), 0); err != nil {
		return err
	}
	if err := vm.setFuncName(fn.Ref(), "Segmenter"); err != nil {
		return err
	}
	protoKey, err := vm.internPropKey("prototype")
	if err != nil {
		return err
	}
	if err := vm.defineOwnProp(fn.Ref(), protoKey, proto, 0); err != nil {
		return err
	}
	if err := vm.setHidden(proto, "constructor", fn); err != nil {
		return err
	}
	if err := vm.setToStringTag(proto.Ref(), "Intl.Segmenter"); err != nil {
		return err
	}
	if err := vm.defineMethods(fn, map[string]HostFunc{"supportedLocalesOf": hostNFSupportedLocalesOf}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(fn.Ref(), map[string]int{"supportedLocalesOf": 1}); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"segment":         hostSegmenterSegment,
		"resolvedOptions": hostSegmenterResolvedOptions,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"segment": 1, "resolvedOptions": 0}); err != nil {
		return err
	}
	// %SegmentsPrototype% — an ordinary object (proto %Object.prototype%), never exposed by name.
	segsProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.segmentsProto = segsProto.Ref()
	if err := vm.defineMethods(segsProto, map[string]HostFunc{"containing": hostSegmentsContaining}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(segsProto.Ref(), map[string]int{"containing": 1}); err != nil {
		return err
	}
	if vm.symIterator != 0 {
		if err := vm.installSymbolMethod(segsProto, vm.symIterator, "[Symbol.iterator]", hostSegmentsIterator, 0); err != nil {
			return err
		}
	}
	// %SegmentIteratorPrototype%. Its [[Prototype]] is %Iterator.prototype% — set HERE rather than in
	// installIteratorHelpers' reparenting loop, because that loop has already run by now: it is the
	// last thing installWrappers does, and installWrappers is called before installIntl. Adding this
	// prototype to that list looks right and does nothing, since the field is still 0 when it runs.
	segIterProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.segmentIterProto = segIterProto.Ref()
	if vm.iteratorProto != 0 {
		vm.writeU32(segIterProto.Ref(), value.ObjProtoOff, vm.iteratorProto)
		vm.shapeDemote(segIterProto.Ref())
	}
	if err := vm.defineMethods(segIterProto, map[string]HostFunc{"next": hostSegmentIterNext}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(segIterProto.Ref(), map[string]int{"next": 0}); err != nil {
		return err
	}
	if err := vm.setToStringTag(segIterProto.Ref(), "Segmenter String Iterator"); err != nil {
		return err
	}
	return vm.setHidden(intlObj, "Segmenter", fn)
}

// thisSegmenter is RequireInternalSlot(this, [[InitializedSegmenter]]).
func (vm *VM) thisSegmenter(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if _, ok := vm.getSlot(this.Ref(), segBrand); ok {
			return this.Ref(), nil
		}
	}
	return 0, vm.throwType(method + " called on a value that is not an Intl.Segmenter")
}

// thisSegments is RequireInternalSlot(this, [[SegmentsSegmenter]]); it answers with the Segments
// object's segmenter and string.
func (vm *VM) thisSegments(this value.Value, method string) (segmenter value.Value, units []uint16, str value.Value, err error) {
	if this.IsObjectLike() {
		if sv, ok := vm.getSlot(this.Ref(), segsSegmenter); ok {
			s, _ := vm.getSlot(this.Ref(), segsString)
			return sv, wtf8.Decode(vm.strContentBE(s.Ref())), s, nil
		}
	}
	return value.Undefined, nil, value.Undefined, vm.throwType(method + " called on a value that is not a Segments object")
}

func hostSegmenterCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	// Step 1 is the NewTarget check, and it comes before CanonicalizeLocaleList: `Intl.Segmenter("bad")`
	// is a TypeError, never the RangeError the bad tag would otherwise produce.
	if !vm.hostNewTarget.IsFunction() {
		return value.Undefined, vm.throwType("Constructor Intl.Segmenter requires 'new'")
	}
	obj, err := vm.ordinaryCreateFromConstructor(vm.hostNewTarget, vm.segmenterCtor)
	if err != nil {
		return value.Undefined, err
	}
	requested, err := vm.canonicalizeLocaleList(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	optsRef, err := vm.coerceOptions(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	// Read order: localeMatcher (and its ToString), then granularity (and its ToString). There is no
	// third option — an earlier draft's `lineBreakStyle` must not be read at all.
	if _, _, err := vm.getEnumOption(optsRef, "localeMatcher", []string{"lookup", "best fit"}, "best fit"); err != nil {
		return value.Undefined, err
	}
	locale := vm.resolveLocale(requested)
	granularity, _, err := vm.getEnumOption(optsRef, "granularity", []string{"grapheme", "word", "sentence"}, "grapheme")
	if err != nil {
		return value.Undefined, err
	}
	for k, s := range map[string]string{segLocale: locale, segGranularity: granularity} {
		sv, err := vm.AllocString(s)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.setSlot(obj.Ref(), k, sv); err != nil {
			return value.Undefined, err
		}
	}
	if err := vm.setSlot(obj.Ref(), segBrand, value.True); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

func hostSegmenterResolvedOptions(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ref, err := vm.thisSegmenter(this, "Intl.Segmenter.prototype.resolvedOptions")
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	da := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	// Key order is [locale, granularity]; there is no lineBreakStyle in the resolved options.
	for _, p := range [][2]string{{"locale", segLocale}, {"granularity", segGranularity}} {
		v, ok := vm.getSlot(ref, p[1])
		if !ok {
			continue
		}
		k, err := vm.internPropKey(p[0])
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.defineOwnProp(out.Ref(), k, v, da); err != nil {
			return value.Undefined, err
		}
	}
	return out, nil
}

// hostSegmenterSegment is Intl.Segmenter.prototype.segment: CreateSegmentsObject over ToString(string).
func hostSegmenterSegment(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if _, err := vm.thisSegmenter(this, "Intl.Segmenter.prototype.segment"); err != nil {
		return value.Undefined, err
	}
	s, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	sv, err := vm.AllocString(s)
	if err != nil {
		return value.Undefined, err
	}
	segs, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if vm.segmentsProto != 0 {
		vm.writeU32(segs.Ref(), value.ObjProtoOff, vm.segmentsProto)
	}
	if err := vm.setSlot(segs.Ref(), segsSegmenter, this); err != nil {
		return value.Undefined, err
	}
	if err := vm.setSlot(segs.Ref(), segsString, sv); err != nil {
		return value.Undefined, err
	}
	return segs, nil
}

// hostSegmentsIterator is %SegmentsPrototype%[@@iterator]: a FRESH iterator every call, each owning its
// own cursor — two loops over one Segments object, or a containing() in the middle of a loop, must not
// share state.
func hostSegmentsIterator(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	segmenter, _, str, err := vm.thisSegments(this, "%SegmentsPrototype%[Symbol.iterator]")
	if err != nil {
		return value.Undefined, err
	}
	it, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if vm.segmentIterProto != 0 {
		vm.writeU32(it.Ref(), value.ObjProtoOff, vm.segmentIterProto)
	}
	if err := vm.setSlot(it.Ref(), segiSegmenter, segmenter); err != nil {
		return value.Undefined, err
	}
	if err := vm.setSlot(it.Ref(), segiString, str); err != nil {
		return value.Undefined, err
	}
	if err := vm.setSlot(it.Ref(), segiIndex, value.Number(0)); err != nil {
		return value.Undefined, err
	}
	return it, nil
}

func hostSegmentIterNext(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType("%SegmentIteratorPrototype%.next called on a non-object")
	}
	segmenter, ok := vm.getSlot(this.Ref(), segiSegmenter)
	if !ok {
		return value.Undefined, vm.throwType("next called on an object without Segment Iterator internal slots")
	}
	strv, _ := vm.getSlot(this.Ref(), segiString)
	// The cursor is advanced THROUGH ITS BOX. addPrivate appends a fresh element every call and
	// privateEntry answers with the first match, so re-setSlot-ing the index would stack duplicates and
	// leave every read seeing the original 0 — an iterator that never finishes.
	idxKey, err := vm.internPropKey(segiIndex)
	if err != nil {
		return value.Undefined, err
	}
	idxBox, ok := vm.privateEntry(this.Ref(), idxKey)
	if !ok {
		return value.Undefined, vm.throwType("next called on an object without Segment Iterator internal slots")
	}
	units := wtf8.Decode(vm.strContentBE(strv.Ref()))
	start := int(vm.readBox(idxBox).Number())
	if start >= len(units) {
		return vm.iterResult(value.Undefined, true)
	}
	end := vm.findBoundary(segmenter, units, start, true)
	vm.writeBox(idxBox, value.Number(float64(end)))
	data, err := vm.segmentDataObject(segmenter, units, strv, start, end)
	if err != nil {
		return value.Undefined, err
	}
	return vm.iterResult(data, false)
}

func hostSegmentsContaining(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	segmenter, units, strv, err := vm.thisSegments(this, "%SegmentsPrototype%.containing")
	if err != nil {
		return value.Undefined, err
	}
	// ToIntegerOrInfinity: a Symbol or a BigInt throws out of ToNumber; ±Infinity saturates and so
	// lands out of range, which is the same answer the spec's ℝ comparison gives.
	n, err := vm.toIntegerErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	if n < 0 || n >= int64(len(units)) {
		return value.Undefined, nil
	}
	start := vm.findBoundary(segmenter, units, int(n), false)
	end := vm.findBoundary(segmenter, units, int(n), true)
	return vm.segmentDataObject(segmenter, units, strv, start, end)
}

// segGranularityOf reads [[SegmenterGranularity]] off the segmenter object. A Segments object built by
// a subclass instance still resolves through the object, which is why the slot lives there and not in
// the Segments object.
func (vm *VM) segGranularityOf(segmenter value.Value) uax29.Granularity {
	switch vm.slotStr(segmenter.Ref(), segGranularity, "grapheme") {
	case "word":
		return uax29.Word
	case "sentence":
		return uax29.Sentence
	}
	return uax29.Grapheme
}

// findBoundary is FindBoundary(segmenter, string, n, direction): the boundary at or before n
// (after=false), or the first boundary strictly after n (after=true).
//
// Re-segments the whole string on every call, so a full iteration is O(n²) — the same trade
// stringIteratorNext makes, and for the same reason: the alternative is a cached boundary list, and a
// cache would have to live in the mem arena rather than in a Go map. Incremental segmentation is
// possible but not free — SB8 scans forward without a bound, GB9c and WB7 scan backward — so it is
// worth writing only once a real workload asks for it.
func (vm *VM) findBoundary(segmenter value.Value, units []uint16, n int, after bool) int {
	b := uax29.Boundaries(units, vm.segGranularityOf(segmenter))
	if after {
		// first boundary > n
		i := sort.SearchInts(b, n+1)
		if i < len(b) {
			return b[i]
		}
		return len(units)
	}
	// last boundary <= n
	i := sort.SearchInts(b, n+1) - 1
	if i < 0 {
		return 0
	}
	return b[i]
}

// segmentDataObject is CreateSegmentDataObject: an ordinary object carrying segment/index/input, plus
// isWordLike when and only when the granularity is "word". The property order is observable.
func (vm *VM) segmentDataObject(segmenter value.Value, units []uint16, input value.Value, start, end int) (value.Value, error) {
	out, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	seg := units[start:end]
	segv, err := vm.AllocString(wtf8.Encode(seg))
	if err != nil {
		return value.Undefined, err
	}
	da := uint32(value.PropWritable | value.PropEnumerable | value.PropConfigurable)
	props := []struct {
		name string
		v    value.Value
	}{
		{"segment", segv},
		{"index", value.Number(float64(start))},
		{"input", input},
	}
	if vm.segGranularityOf(segmenter) == uax29.Word {
		props = append(props, struct {
			name string
			v    value.Value
		}{"isWordLike", value.Bool(isWordLike(seg))})
	}
	for _, p := range props {
		k, err := vm.internPropKey(p.name)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.defineOwnProp(out.Ref(), k, p.v, da); err != nil {
			return value.Undefined, err
		}
	}
	return out, nil
}

// isWordLike answers CreateSegmentDataObject step 9.a. UAX #29 separates words from the runs between
// them but does not label them, so the label is derived from the segment's own content: a word segment
// is word-like when it carries a letter or a number, which is exactly what distinguishes ICU's
// letter/number/kana/ideographic word statuses from its "none" (whitespace and punctuation) status.
func isWordLike(units []uint16) bool {
	for _, r := range []rune(wtf8.Encode(units)) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
	}
	return false
}
