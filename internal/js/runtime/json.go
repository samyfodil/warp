package runtime

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// The JSON namespace: JSON.parse and JSON.stringify, implemented as host builtins over the
// existing object/array/coercion machinery (no new opcodes). Both follow the ECMAScript
// algorithms (SerializeJSONProperty / InternalizeJSONProperty) closely enough for test262's
// built-ins/JSON corpus: cycle detection, replacer (function and array), space/gap indentation,
// toJSON, wrapper-object unwrapping, and reviver walks. The parser is a hand-written recursive
// descent over the strict JSON grammar — encoding/json can't be reused because it loses object
// key order (reviver/enumeration order is observable) and diverges on the grammar's edges.

func (vm *VM) installJSON() error {
	jsonObj, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.defineMethods(jsonObj, map[string]HostFunc{
		"parse":     hostJSONParse,
		"stringify": hostJSONStringify,
		"rawJSON":   hostJSONRawJSON,
		"isRawJSON": jSONIsRawJSONFn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(jsonObj.Ref(), map[string]int{"parse": 2, "stringify": 3, "rawJSON": 1, "isRawJSON": 1}); err != nil {
		return err
	}
	// JSON[Symbol.toStringTag] = "JSON" {writable:false, enumerable:false, configurable:true}.
	if vm.symToStringTag != 0 {
		tag, err := vm.AllocString("JSON")
		if err != nil {
			return err
		}
		if err := vm.appendProp(jsonObj.Ref(), vm.symToStringTag, tag, value.PropConfigurable); err != nil {
			return err
		}
	}
	return vm.DefineGlobal("JSON", jsonObj)
}

// ── JSON.stringify ───────────────────────────────────────────────────────────────

type jsonStringifier struct {
	vm          *VM
	gap         []byte      // the indent unit (in gapBuf), empty when not pretty-printing
	gapBuf      [40]byte    // ten code units of a string space, at most four bytes each
	depth       int         // the nesting level the indent repeats gap for
	stack       []uint32    // object refs currently being serialized — for cycle detection
	frames      []mem.Ref   // one call frame per nesting level, parallel to stack — see enter
	replacer    value.Value // a function replacer, or Undefined
	propList    []uint32    // an array replacer's key list (interned keys), or nil
	hasPropList bool
	buf         jsonBuf     // the output is written here directly — no intermediate per-value strings
	keys        []uint32    // key refs of the objects being serialized, one segment per nesting level
	root        value.Value // the holder wrapper the serialization starts from
	toJSONKey   uint32      // the interned "toJSON"
	// live is writeValue's value, key and holder at each level: with stack, keys, root and replacer, what
	// the stringifier holds while the JS it runs (a getter, toJSON, the replacer) may collect (markRoots).
	live []value.Value
	// locs is, parallel to keys, where each key's own entry was when serializeObject listed it (cell 0:
	// not recorded). runs counts the steps that may have run JS (a Get through the general path, a
	// toJSON or replacer call, a wrapper's unwrapping): while it is unchanged nothing has touched an
	// object since it was read, so its entries, elements and the prototypes' lack of toJSON still hold.
	// protoRuns+1 is runs when the prototypes were last found without a toJSON (0: never).
	locs      []jsonLoc
	runs      int
	protoRuns int
	at        int // hostCallDepth while it is active (unwindHost)
}

// jsonBuf is the stringifier's output, the bytes.Buffer methods it writes with over a plain slice,
// whose appends inline. wide records that something other than printable ASCII may have gone in.
type jsonBuf struct {
	b    []byte
	wide bool
}

func (j *jsonBuf) writeByte(c byte)        { j.b = append(j.b, c) }
func (j *jsonBuf) WriteString(s string)    { j.b = append(j.b, s...) }
func (j *jsonBuf) Write(p []byte)          { j.b = append(j.b, p...) }
func (j *jsonBuf) WriteRune(r rune)        { j.b = utf8.AppendRune(j.b, r) }
func (j *jsonBuf) Len() int                { return len(j.b) }
func (j *jsonBuf) Cap() int                { return cap(j.b) }
func (j *jsonBuf) Truncate(n int)          { j.b = j.b[:n] }
func (j *jsonBuf) Reset()                  { j.b, j.wide = j.b[:0], false }
func (j *jsonBuf) Bytes() []byte           { return j.b }
func (j *jsonBuf) AvailableBuffer() []byte { return j.b[len(j.b):] }

// jsonLoc is an own entry's place: its cell and offset.
type jsonLoc struct {
	cell uint32
	off  int
}

// markRoots marks what a running stringifier holds in Go: the collector's roots while it runs JS.
func (s *jsonStringifier) markRoots() {
	vm := s.vm
	vm.markReachable(s.root)
	vm.markReachable(s.replacer)
	for _, ref := range s.stack {
		vm.markObjRef(ref)
	}
	for _, k := range s.keys {
		vm.markReachable(value.Value{Kind: value.KindString, Payload: uint64(k)})
	}
	for _, v := range s.live {
		vm.markReachable(v)
	}
}

// jsonStringifierTake / jsonStringifierDone recycle the stringifier, so its output buffer and stacks
// keep their capacity across calls instead of regrowing from nothing each time. A nested
// JSON.stringify (from a toJSON or a replacer) takes another one. A buffer past 1 MiB is dropped rather
// than kept, so one huge document does not pin its memory for the VM's life.
func (vm *VM) jsonStringifierTake() *jsonStringifier {
	if n := len(vm.jsonFree); n > 0 {
		s := vm.jsonFree[n-1]
		vm.jsonFree = vm.jsonFree[:n-1]
		return s
	}
	return &jsonStringifier{vm: vm}
}

func (vm *VM) jsonStringifierDone(s *jsonStringifier) {
	if len(vm.jsonFree) >= 4 || s.buf.Cap() > 1<<20 {
		return
	}
	buf, stack, frames, keys, live, locs := s.buf, s.stack[:0], s.frames[:0], s.keys[:0], s.live[:0], s.locs[:0]
	buf.Reset()
	*s = jsonStringifier{vm: vm, buf: buf, stack: stack, frames: frames, keys: keys, live: live, locs: locs}
	vm.jsonFree = append(vm.jsonFree, s)
}

// hostJSONStringify recycles the stringifier with a plain call, not a defer: jsonStringify has too
// many returns for an open-coded defer, and the runtime's defer path cost more than the rest of a
// small object's serialization. A panic just leaves it unrecycled.
func hostJSONStringify(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	s := vm.jsonStringifierTake()
	v, err := vm.jsonStringify(s, args)
	vm.jsonStringifierDone(s)
	return v, err
}

// jsonResult is the string of the stringifier's output. Bytes the stringifier wrote as printable
// ASCII need neither canonicalizing nor an ASCII scan.
func (vm *VM) jsonResult(b *jsonBuf) (value.Value, error) {
	str := unsafe.String(unsafe.SliceData(b.b), len(b.b))
	if b.wide {
		return vm.AllocString(str)
	}
	ref, err := vm.mem.AllocString(tagString, str, uint32(len(str)))
	if err != nil {
		return value.Undefined, err
	}
	vm.heap.SetStrASCII(uint32(ref), true)
	return value.NewString(ref), nil
}

func (vm *VM) jsonStringify(s *jsonStringifier, args []value.Value) (value.Value, error) {
	if v := arg(args, 0); v.IsString() && !arg(args, 1).IsObjectLike() && !arg(args, 2).IsObjectLike() {
		// No replacer, and a space that is at most a gap: a String serializes as QuoteJSONString(value),
		// with no holder object to build and nothing observable on the way.
		if err := vm.writeQuoteJSONRef(&s.buf, v.Ref()); err != nil {
			return value.Undefined, err
		}
		return vm.jsonResult(&s.buf)
	}
	s.replacer = value.Undefined
	if vm.jsonKeys[1] == 0 {
		for i, name := range [...]string{"toJSON", ""} {
			k, err := vm.internPropKey(name)
			if err != nil {
				return value.Undefined, err
			}
			vm.jsonKeys[i] = k
		}
	}
	s.toJSONKey = vm.jsonKeys[0]
	var err error

	replacer := arg(args, 1)
	replacerIsArray := false
	if replacer.IsObjectLike() && !replacer.IsFunction() {
		var err error
		if replacerIsArray, err = vm.isArray(replacer); err != nil { // IsArray: proxy-aware
			return value.Undefined, err
		}
	}
	switch {
	case replacer.IsFunction():
		s.replacer = replacer
	case replacerIsArray:
		s.hasPropList = true
		length, err := vm.lengthOfArrayLike(replacer) // PropertyList build: LengthOfArrayLike + Get-driven
		if err != nil {
			return value.Undefined, err
		}
		for i := range uint32(length) {
			item, err := vm.getIndexValue(replacer, value.Number(float64(i)))
			if err != nil {
				return value.Undefined, err
			}
			var key uint32
			switch {
			case item.IsString():
				key, err = vm.heap.InternPropKeyRef(item.Ref())
			case item.IsNumber():
				var b [32]byte
				d := value.AppendNumber(b[:0], item.Number())
				key, err = vm.internPropKey(unsafe.String(&d[0], len(d)))
			case item.IsObjectLike():
				if prim, ok := vm.boxedPrimitive(item.Ref()); ok && (prim.IsString() || prim.IsNumber()) {
					sv, serr := vm.toStringValue(item) // ToString(v) — String/Number wrapper, string hint
					if serr != nil {
						return value.Undefined, serr
					}
					key, err = vm.heap.InternPropKeyRef(sv.Ref())
				}
			}
			if err != nil {
				return value.Undefined, err
			}
			if key != 0 && !slices.Contains(s.propList, key) { // an interned key is the text's one ref
				s.propList = append(s.propList, key)
			}
		}
	}

	// space → gap (a Number wrapper unwraps via ToNumber, a String wrapper via ToString).
	space := arg(args, 2)
	if space.IsObjectLike() {
		if prim, ok := vm.boxedPrimitive(space.Ref()); ok {
			switch {
			case prim.IsNumber():
				n, err := vm.toNumberErr(space)
				if err != nil {
					return value.Undefined, err
				}
				space = value.Number(n)
			case prim.IsString():
				sv, serr := vm.toStringValue(space)
				if serr != nil {
					return value.Undefined, serr
				}
				space = sv
			default:
				space = prim
			}
		}
	}
	switch {
	case space.IsNumber():
		f := space.Number()
		n := 0
		if !math.IsNaN(f) { // ToInteger, clamped to [0,10]
			switch {
			case f > 10:
				n = 10
			case f >= 1:
				n = int(f)
			}
		}
		for i := range n {
			s.gapBuf[i] = ' '
		}
		s.gap = s.gapBuf[:n]
	case space.IsString():
		str, err := vm.stringArgView(space)
		if err != nil {
			return value.Undefined, err
		}
		s.gap = jsonGap(s.gapBuf[:0], str)
		s.buf.wide = !asciiNoEscapeBytes(s.gap)
	}

	// The holder wrapper is what a replacer is called on; with none, nothing can see it, and the value
	// is serialized under the key "" without one.
	empty := vm.jsonKeys[1]
	wrapper := arg(args, 0)
	if s.replacer.IsFunction() {
		if wrapper, err = vm.newObject(); err != nil {
			return value.Undefined, err
		}
		// CreateDataPropertyOrThrow(wrapper, "", value): a [[DefineOwnProperty]], not [[Set]], so an
		// inherited "" setter on Object.prototype is never invoked when building the holder wrapper.
		if err := vm.defineOwnProp(wrapper.Ref(), empty, arg(args, 0), value.DefaultDataAttrs); err != nil {
			return value.Undefined, err
		}
	}
	// From here the collector marks everything the serialization holds (markRoots), so the JS it runs
	// collects as JS called from JS does: the builtin's hold on collection lifts. A replacer serializing
	// a large document makes its garbage there.
	s.root, s.at = wrapper, vm.hostCallDepth
	vm.jsonActive = append(vm.jsonActive, s)
	vm.hostLifted++
	var ok bool
	if s.replacer.IsFunction() {
		ok, err = s.writeStrRef(empty, wrapper)
	} else {
		ok, err = s.writeValue(wrapper, value.Value{Kind: value.KindString, Payload: uint64(empty)}, value.Undefined)
	}
	vm.hostLifted--
	vm.jsonActive = vm.jsonActive[:len(vm.jsonActive)-1]
	s.reclaimFrames() // the only pop an ABRUPT exit gets — see enter/leave
	if err != nil {
		return value.Undefined, err
	}
	if !ok {
		return value.Undefined, nil
	}
	return vm.jsonResult(&s.buf) // copied into the arena; the buffer is reused afterwards
}

// jsonGap is the first ten code units of the string space str, appended to dst: a surrogate pair
// the tenth unit splits leaves its high half, in WTF-8.
func jsonGap(dst []byte, str string) []byte {
	units := 0
	for i := 0; i < len(str) && units < 10; {
		n := 1
		switch c := str[i]; {
		case c >= 0xF0:
			n = 4
		case c >= 0xE0:
			n = 3
		case c >= 0xC0:
			n = 2
		}
		if n == 4 {
			if units == 9 {
				r, _ := utf8.DecodeRuneInString(str[i:])
				hi := 0xD800 + (r-0x10000)>>10
				return append(dst, byte(0xE0|hi>>12), byte(0x80|(hi>>6)&0x3F), byte(0x80|hi&0x3F))
			}
			units++
		}
		dst = append(dst, str[i:i+n]...)
		units++
		i += n
	}
	return dst
}

// writeIndent writes the newline and the current indent of a pretty-printed member.
func (s *jsonStringifier) writeIndent(depth int) {
	s.buf.writeByte('\n')
	for range depth {
		s.buf.Write(s.gap)
	}
}

// writeStrRef / writeIndex are SerializeJSONProperty: serialize holder[key], returning (false) when
// the value is undefined / a function / a symbol (omitted). writeStrRef takes an interned key ref,
// which is the key argument toJSON and the replacer get; writeIndex an array element, its key the
// interned index string.
func (s *jsonStringifier) writeIndex(i uint32, holder value.Value) (bool, error) {
	s.runs++
	v, err := s.vm.getIndexValue(holder, value.Number(float64(i)))
	if err != nil {
		return false, err
	}
	return s.writeValue(v, value.Number(float64(i)), holder)
}

// plainDenseElem reports whether index i of the dense elements cell elems is an element in a plain
// slot: below both length and capacity, neither a hole nor a promoted (attributed or accessor) slot,
// so an own data property with every attribute true.
func (vm *VM) plainDenseElem(elems uint32, i int64) bool {
	if i < 0 || i >= int64(vm.readU32(elems, value.ElemLengthOff)) || i >= int64(vm.readU32(elems, value.ElemCapOff)) {
		return false
	}
	s := vm.rawSlot(elems, uint32(i))
	return !s.IsElemDesc() && !s.IsMissing()
}

// keyString is the key argument toJSON and the replacer take. writeIndex passes an array index as its
// number, made a string only when one of them is called; the string is rooted in its live slot.
func (s *jsonStringifier) keyString(keyVal value.Value, at int) (value.Value, error) {
	if !keyVal.IsNumber() {
		return keyVal, nil
	}
	k, err := s.vm.indexString(uint32(keyVal.Number()))
	if err != nil {
		return value.Undefined, err
	}
	keyVal = value.NewString(k)
	s.live[at+1] = keyVal
	return keyVal, nil
}

func (s *jsonStringifier) writeStrRef(keyRef uint32, holder value.Value) (bool, error) {
	s.runs++
	v, err := s.vm.getMemberValue(holder, keyRef)
	if err != nil {
		return false, err
	}
	// An interned key ref IS a string value, so the toJSON/replacer key argument needs no allocation.
	return s.writeValue(v, value.Value{Kind: value.KindString, Payload: uint64(keyRef)}, holder)
}

// writeValue applies toJSON / the replacer / wrapper-unwrapping to v (keyVal is the key as a string
// value, holder the replacer receiver), then writes the result into s.buf; returns whether it wrote.
func (s *jsonStringifier) writeValue(v, keyVal, holder value.Value) (bool, error) {
	at := len(s.live)
	s.live = append(s.live, v, keyVal, holder)
	wrote, err := s.writeLive(v, keyVal, holder, at)
	s.live = s.live[:at]
	return wrote, err
}

// writeLive is writeValue with v, keyVal and holder at s.live[at:].
func (s *jsonStringifier) writeLive(v, keyVal, holder value.Value, at int) (bool, error) {
	vm := s.vm
	if err := vm.poll(); err != nil {
		return false, err
	}
	var err error

	// toJSON(key): consult it for an Object, and — per the BigInt proposal — for a BigInt primitive
	// too (GetV looks toJSON up on BigInt.prototype and calls it with the primitive as receiver).
	if (v.IsObjectLike() && !s.noToJSON(v)) || v.IsBigInt() {
		s.runs++
		var toJSON value.Value
		if v.IsObjectLike() {
			toJSON, err = vm.getMemberValue(v, s.toJSONKey)
		} else {
			toJSON, err = vm.primitiveMemberRef(v, s.toJSONKey)
		}
		if err != nil {
			return false, err
		}
		if toJSON.IsFunction() {
			if keyVal, err = s.keyString(keyVal, at); err != nil {
				return false, err
			}
			if v, err = vm.call1(toJSON, v, keyVal); err != nil {
				return false, err
			}
			s.live[at] = v
		}
	}

	// Replacer function: holder[key] -> replacer.call(holder, key, value).
	if s.replacer.IsFunction() {
		s.runs++
		if keyVal, err = s.keyString(keyVal, at); err != nil {
			return false, err
		}
		if v, err = vm.call2(s.replacer, holder, keyVal, v); err != nil {
			return false, err
		}
		s.live[at] = v
	}

	// Unwrap wrapper objects per SerializeJSONProperty step 4: a [[NumberData]] wrapper via ToNumber,
	// a [[StringData]] wrapper via ToString (both invoke a user valueOf/toString), [[BooleanData]] and
	// [[BigIntData]] straight from the slot. Step 4 lists exactly those four slots: a Symbol wrapper is
	// an ordinary object and must fall through to step 10 and serialize as `{}`.
	if v.IsObjectLike() {
		if prim, ok := vm.boxedPrimitive(v.Ref()); ok {
			s.runs++
			switch {
			case prim.IsNumber():
				n, err := vm.toNumberErr(v)
				if err != nil {
					return false, err
				}
				v = value.Number(n)
			case prim.IsString() || prim.IsStringConst():
				if v, err = vm.toStringValue(v); err != nil {
					return false, err
				}
			case prim.IsBool() || prim.IsBigInt() || prim.IsBigIntConst():
				v = prim
			}
			s.live[at] = v
		}
	}

	switch v.Kind {
	case value.KindNull:
		s.buf.WriteString("null")
		return true, nil
	case value.KindBool:
		if v.Payload != 0 {
			s.buf.WriteString("true")
		} else {
			s.buf.WriteString("false")
		}
		return true, nil
	case value.KindString:
		if err := vm.writeQuoteJSONRef(&s.buf, v.Ref()); err != nil {
			return false, err
		}
		return true, nil
	case value.KindNumber, value.KindSmi:
		f := v.Number()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			s.buf.WriteString("null")
		} else {
			s.buf.Write(value.AppendNumber(s.buf.AvailableBuffer(), f))
		}
		return true, nil
	case value.KindObject:
		if raw, ok, err := vm.rawJSONSource(v.Ref()); err != nil {
			return false, err
		} else if ok { // a JSON.rawJSON wrapper → emit its source verbatim
			s.buf.wide = true
			s.buf.WriteString(raw)
			return true, nil
		}
		isArr, err := vm.isArray(v) // IsArray: proxy-aware (a proxy-of-array serializes as an array)
		if err != nil {
			return false, err
		}
		if isArr {
			return true, s.serializeArray(v)
		}
		return true, s.serializeObject(v)
	}
	if v.IsBigInt() || v.IsBigIntConst() {
		return false, vm.throwType("Do not know how to serialize a BigInt")
	}
	return false, nil // undefined, function, symbol → omitted
}

// enter/leave bracket one nesting level of SerializeJSONObject / SerializeJSONArray: the [[Stack]]
// check of 25.5.2.4 step 1 (a repeat visit is the circular TypeError), and a call-stack charge for the
// level. The charge is here because serializeObject → writeValue → serializeObject recurses in Go with
// no vm.Call, so nothing else counts the levels, and an acyclic deep nest must still end in a
// RangeError. It charges the metadata slots and no register window, as a host activation does
// (hostActivationSlots).
//
// leave is deliberately not deferred: an abrupt exit (a throwing toJSON or replacer, the circular
// TypeError, this level's overflow) abandons the stringifier mid-nest with every level still pushed;
// reclaimFrames, at the top-level call, pops them. This must be the stringifier's own job: a builtin
// reached from JS pushes no host frame to sweep them, so they would stay on the call stack for good.
func (s *jsonStringifier) enter(ref uint32) error {
	if slices.Contains(s.stack, ref) {
		return s.vm.throwType("Converting circular structure to JSON")
	}
	f, ferr := s.vm.pushFrame(hostActivationSlots)
	if ferr != nil {
		return ferr
	}
	s.stack = append(s.stack, ref)
	s.frames = append(s.frames, f)
	return nil
}

func (s *jsonStringifier) leave() {
	s.vm.mem.PopFrame(s.frames[len(s.frames)-1])
	s.frames = s.frames[:len(s.frames)-1]
	s.stack = s.stack[:len(s.stack)-1]
}

// reclaimFrames returns the call stack to where the stringifier found it. A no-op on the normal path;
// on the abrupt path the outermost level's frame is still pushed, and popping it reclaims every level
// above it.
func (s *jsonStringifier) reclaimFrames() {
	if len(s.frames) == 0 {
		return
	}
	s.vm.mem.PopFrame(s.frames[0])
	s.frames, s.stack = s.frames[:0], s.stack[:0]
}

// serializeObject writes v's members into s.buf. Members are emitted directly; because a member is
// omitted only after serializing its value (an undefined/function/symbol value, a replacer that drops
// it), the key prefix and separator are written tentatively and rolled back with buf.Truncate when the
// value turns out empty — so no per-value or per-member intermediate string is built.
func (s *jsonStringifier) serializeObject(v value.Value) error {
	vm := s.vm
	if err := s.enter(v.Ref()); err != nil {
		return err
	}
	s.depth++

	// The keys: an array replacer's list, or EnumerableOwnPropertyNames, as interned key refs on
	// s.keys above this level's mark (a nested object pushes its segment above this one).
	base := len(s.keys)
	direct := false
	if s.hasPropList {
		s.keys = append(s.keys, s.propList...)
	} else if direct = s.ownEntries(v.Ref()); !direct {
		var err error
		if s.keys, err = vm.appendJSONOwnKeys(s.keys, v.Ref()); err != nil {
			return err
		}
	}
	for len(s.locs) < len(s.keys) {
		s.locs = append(s.locs, jsonLoc{})
	}
	runs := s.runs
	s.buf.writeByte('{')
	wroteAny := false
	for i := base; i < len(s.keys); i++ {
		keyRef := s.keys[i]
		mark := s.buf.Len()
		s.memberSep(wroteAny)
		if err := vm.writeQuoteJSONRef(&s.buf, keyRef); err != nil {
			return err
		}
		s.memberColon()
		var ok bool
		var err error
		if loc := s.locs[i]; direct && s.runs == runs && vm.readU32(loc.cell, loc.off+value.PropFlagsOff)&value.PropAccessor == 0 && !vm.entryRaw(loc.cell, loc.off).IsBox() {
			// Get(value, key) of an own data property nothing has touched since it was listed.
			ok, err = s.writeValue(vm.entryRaw(loc.cell, loc.off), value.Value{Kind: value.KindString, Payload: uint64(keyRef)}, v)
		} else {
			ok, err = s.writeStrRef(keyRef, v)
		}
		if err != nil {
			return err
		}
		if ok {
			wroteAny = true
		} else {
			s.buf.Truncate(mark) // value omitted: undo this member's separator + key prefix
		}
	}
	s.keys, s.locs = s.keys[:base], s.locs[:base]
	s.depth--
	if wroteAny && len(s.gap) != 0 {
		s.writeIndent(s.depth)
	}
	s.buf.writeByte('}')
	s.leave()
	return nil
}

// plainElem is element i of the dense elements cell elems (0: none) when nothing may have run JS
// since runs and it is a plain slot (plainDenseElem): Get(array, i) without the lookup.
func (s *jsonStringifier) plainElem(elems, i uint32, runs int) (value.Value, bool) {
	vm := s.vm
	if elems == 0 || s.runs != runs || i >= vm.readU32(elems, value.ElemLengthOff) || i >= vm.readU32(elems, value.ElemCapOff) {
		return value.Undefined, false
	}
	e := vm.rawSlot(elems, i)
	if e.IsElemDesc() || e.IsMissing() {
		return value.Undefined, false
	}
	if e.Kind == value.KindSmi {
		return value.Number(float64(int32(e.Payload))), true
	}
	return e, true
}

// ownEntries lists ref's enumerable own string keys on s.keys, and where each one's entry is on
// s.locs, when ref is an ordinary object whose keys are all entries and none is an array index (entry
// order is then the spec's key order, as jsonOwnKeyRefs relies on): false, having listed nothing,
// otherwise.
func (s *jsonStringifier) ownEntries(ref uint32) bool {
	vm := s.vm
	if _, _, isProxy := vm.proxyParts(ref); isProxy || vm.arrayElements(ref) != 0 || vm.typedArrayParts(ref) != 0 {
		return false
	}
	for len(s.locs) < len(s.keys) {
		s.locs = append(s.locs, jsonLoc{})
	}
	base := len(s.keys)
	ok := true
	vm.forEachEntry(ref, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if vm.isSymbolKey(nameRef) || vm.readU32(cellRef, eOff+value.PropFlagsOff)&value.PropEnumerable == 0 {
			return true
		}
		if _, isIndex := vm.canonicalIndexKeyRef(nameRef); isIndex {
			ok = false
			return false
		}
		s.keys = append(s.keys, nameRef)
		s.locs = append(s.locs, jsonLoc{cellRef, eOff})
		return true
	})
	if !ok {
		s.keys, s.locs = s.keys[:base], s.locs[:base]
	}
	return ok
}

// noToJSON reports that Get(v, "toJSON") is undefined, found with no step that could run JS: v is an
// ordinary object whose prototype is the running realm's Object.prototype or Array.prototype, it has
// no own toJSON, and neither prototype has one (Array.prototype's prototype being Object.prototype,
// whose prototype is null). The prototypes' answer is kept while s.runs is unchanged.
func (s *jsonStringifier) noToJSON(v value.Value) bool {
	vm := s.vm
	if v.Kind != value.KindObject || vm.objectProto == 0 || vm.arrayProto == 0 {
		return false
	}
	o := v.Ref()
	if p := vm.readU32(o, value.ObjProtoOff); p != vm.objectProto && p != vm.arrayProto {
		return false
	}
	if _, _, isProxy := vm.proxyParts(o); isProxy {
		return false
	}
	if s.protoRuns != s.runs+1 {
		if !vm.chainAbsent(vm.arrayProto, s.toJSONKey) || !vm.chainAbsent(vm.objectProto, s.toJSONKey) {
			if vm.hasOwnEntry(vm.objectProto, s.toJSONKey) || vm.readU32(vm.objectProto, value.ObjProtoOff) != 0 ||
				vm.hasOwnEntry(vm.arrayProto, s.toJSONKey) || vm.readU32(vm.arrayProto, value.ObjProtoOff) != vm.objectProto {
				return false
			}
			// The chain cache keeps the answer for the next stringify, until a sweep or a change to
			// either prototype.
			vm.chainFill(vm.arrayProto, 0, s.toJSONKey, 0, 0)
			vm.chainFill(vm.objectProto, 0, s.toJSONKey, 0, 0)
		}
		s.protoRuns = s.runs + 1
	}
	return vm.readU32(o, value.ObjCountOff) == 0 || !vm.hasOwnEntry(o, s.toJSONKey)
}

// hasOwnEntry reports an own, not deleted, entry of objRef under keyRef.
func (vm *VM) hasOwnEntry(objRef, keyRef uint32) bool {
	_, _, flags, found := vm.ownEntry(objRef, keyRef)
	return found && flags&value.PropDeleted == 0
}

// memberSep writes a member's leading separator (a comma before all but the first) and, when pretty-
// printing, the newline + current indent. memberColon writes the ":" (and a space when pretty-printing).
func (s *jsonStringifier) memberSep(wroteAny bool) {
	if wroteAny {
		s.buf.writeByte(',')
	}
	if len(s.gap) != 0 {
		s.writeIndent(s.depth)
	}
}

func (s *jsonStringifier) memberColon() {
	s.buf.writeByte(':')
	if len(s.gap) != 0 {
		s.buf.writeByte(' ')
	}
}

// serializeArray writes v's elements into s.buf (a hole / undefined element serializes to null).
func (s *jsonStringifier) serializeArray(v value.Value) error {
	vm := s.vm
	if err := s.enter(v.Ref()); err != nil {
		return err
	}
	s.depth++
	// SerializeJSONArray step 6: LengthOfArrayLike. A dense array's own length is its elements' length.
	elems := uint32(0)
	if _, _, isProxy := vm.proxyParts(v.Ref()); !isProxy {
		elems = vm.arrayElements(v.Ref())
	}
	var length int64
	if elems != 0 {
		length = int64(vm.readU32(elems, value.ElemLengthOff))
	} else {
		var err error
		s.runs++
		if length, err = vm.lengthOfArrayLike(v); err != nil {
			return err
		}
	}
	runs := s.runs
	s.buf.writeByte('[')
	for i := range uint32(length) {
		if i > 0 {
			s.buf.writeByte(',')
		}
		if len(s.gap) != 0 {
			s.writeIndent(s.depth)
		}
		var ok bool
		var err error
		if e, plain := s.plainElem(elems, i, runs); plain {
			ok, err = s.writeValue(e, value.Number(float64(i)), v)
		} else {
			ok, err = s.writeIndex(i, v)
		}
		if err != nil {
			return err
		}
		if !ok {
			s.buf.WriteString("null") // a hole / undefined element serializes to null in an array
		}
	}
	s.depth--
	if length > 0 && len(s.gap) != 0 {
		s.writeIndent(s.depth)
	}
	s.buf.writeByte(']')
	s.leave()
	return nil
}

// writeQuoteJSON is QuoteJSONString: write s to b wrapped in double quotes, escaped per the JSON string
// grammar. It operates on UTF-16 code units (the spec's unit of iteration): a valid surrogate pair emits
// the supplementary scalar, an unpaired surrogate emits \udXXX (well-formed JSON.stringify, ES2019).
// It takes s in the blocks next hands it, next(lo, n) being where the block from byte lo ends, and an
// error from next ends it.
func writeQuoteJSON(b *jsonBuf, s string, next func(lo, n int) (int, error)) error {
	// A string of plain ASCII with nothing to escape is written verbatim between quotes, the common
	// case for JSON keys and most values.
	lo := 0
	for lo < len(s) {
		hi, err := next(lo, len(s))
		if err != nil {
			return err
		}
		if !asciiNoEscape(s[lo:hi]) {
			break
		}
		lo = hi
	}
	b.writeByte('"')
	i, start := lo, 0
	for i < len(s) {
		hi, err := next(i, len(s))
		if err != nil {
			return err
		}
		i, start = quoteJSONRun(b, s, i, start, hi)
	}
	b.WriteString(s[start:])
	b.writeByte('"')
	return nil
}

// quoteJSONRun is writeQuoteJSON's escaping of s from byte i on, until it reaches byte hi: it writes
// to b the bytes from start that need no escape before each one that does, and the escape, and
// returns where it stopped (hi, or past it by the rest of a surrogate pair) and the start of the run
// it has not written. Runs of bytes that need no escape are copied as they are: the string's WTF-8 is
// its UTF-8 but for a surrogate's three bytes, which are escaped as a lone code unit, or joined with a
// low surrogate right after them into the code point.
func quoteJSONRun(b *jsonBuf, s string, i, start, hi int) (int, int) {
	for i < hi {
		c := s[i]
		if c >= 0x20 && c < 0x80 && c != '"' && c != '\\' {
			i++
			continue
		}
		if c >= 0x80 {
			b.wide = true
			if c != 0xED || i+3 > len(s) || s[i+1] < 0xA0 {
				i++
				continue
			}
			b.WriteString(s[start:i])
			u := surrogateUnit(s[i:])
			if u <= 0xDBFF && i+6 <= len(s) && s[i+3] == 0xED && s[i+4] >= 0xB0 {
				b.WriteRune(0x10000 + (rune(u-0xD800) << 10) + rune(surrogateUnit(s[i+3:])-0xDC00))
				i += 6
			} else {
				writeHex4(b, u)
				i += 3
			}
			start = i
			continue
		}
		b.WriteString(s[start:i])
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			writeHex4(b, uint16(c))
		}
		i++
		start = i
	}
	return i, start
}

// surrogateUnit is the code unit of the surrogate whose three WTF-8 bytes s starts with.
func surrogateUnit(s string) uint16 {
	return uint16(s[0]&0x0F)<<12 | uint16(s[1]&0x3F)<<6 | uint16(s[2]&0x3F)
}

// asciiNoEscape reports whether s is entirely printable ASCII (0x20–0x7E) with no '"' or '\\' — i.e.
// it needs no JSON escaping and can be emitted verbatim. Eight bytes at a time: a word has such a byte
// when one has its top bit set, is below 0x20, or is zero after an XOR with '"' or '\\' (each test
// exact for "some byte", the borrows it may spill reaching only bytes above one that has it).
func asciiNoEscape(s string) bool {
	const ones, tops = 0x0101010101010101, 0x8080808080808080
	for len(s) >= 8 {
		w := *(*uint64)(unsafe.Pointer(unsafe.StringData(s)))
		q, bs := w^(ones*'"'), w^(ones*'\\')
		if (w|(w-ones*0x20)&^w|(q-ones)&^q|(bs-ones)&^bs)&tops != 0 {
			return false
		}
		s = s[8:]
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c >= 0x80 || c == '"' || c == '\\' {
			return false
		}
	}
	return true
}

func asciiNoEscapeBytes(b []byte) bool {
	for _, c := range b {
		if c < 0x20 || c >= 0x80 || c == '"' || c == '\\' {
			return false
		}
	}
	return true
}

// writeQuoteJSONRef quotes the string cell at ref into b, reading its bytes in place: no Go-string
// copy. It flattens a cons string first (a no-op for an already-flat cell), and polls every pollBlock
// bytes of a long string.
func (vm *VM) writeQuoteJSONRef(b *jsonBuf, ref uint32) error {
	flat, err := vm.flattenStr(ref)
	if err != nil {
		return err
	}
	n := int(vm.readU32(flat, 0))
	content := vm.mem.Body(flat)[mem.StringHeaderSize : mem.StringHeaderSize+n]
	s := unsafe.String(unsafe.SliceData(content), n)
	if n <= pollBlock && asciiNoEscape(s) {
		// One block, nothing to escape: no poll and no escaping pass.
		b.writeByte('"')
		b.WriteString(s)
		b.writeByte('"')
		return nil
	}
	return writeQuoteJSON(b, s, vm.pollBlockAt)
}

func writeHex4(b *jsonBuf, u uint16) {
	const hex = "0123456789abcdef"
	b.WriteString(`\u`)
	b.writeByte(hex[(u>>12)&0xf])
	b.writeByte(hex[(u>>8)&0xf])
	b.writeByte(hex[(u>>4)&0xf])
	b.writeByte(hex[u&0xf])
}

// jsonOwnKeys returns objRef's own enumerable string keys in spec order — EnumerableOwnPropertyNames
// over OrdinaryOwnPropertyKeys: integer-index keys in ascending numeric order first, then the
// remaining string keys in insertion order (the property store is insertion-ordered, so the spec
// ordering is rebuilt here).
// appendJSONOwnKeys appends EnumerableOwnPropertyNames(ref) to dst as interned key refs: a proxy's
// through its traps, in trap order; otherwise the integer keys ascending (array elements, a typed
// array's indexes, index-named entries), then the string keys in insertion order.
func (vm *VM) appendJSONOwnKeys(dst []uint32, ref uint32) ([]uint32, error) {
	if keys, ok := vm.jsonOwnKeyRefs(dst, ref); ok {
		return keys, nil
	}
	if _, _, ok := vm.proxyParts(ref); ok {
		keys, err := vm.proxyEnumerableStringKeys(ref)
		if err != nil {
			return dst, err
		}
		for _, k := range keys {
			kr, err := vm.heap.InternPropKeyRef(k.Ref())
			if err != nil {
				return dst, err
			}
			dst = append(dst, kr)
		}
		return dst, nil
	}
	var intKeys []idxKeyRef
	if elems := vm.arrayElements(ref); elems != 0 {
		for i := range vm.readU32(elems, value.ElemLengthOff) {
			if vm.elemFlags(elems, i)&value.PropEnumerable != 0 {
				intKeys = append(intKeys, idxKeyRef{idx: i})
			}
		}
	}
	// An Integer-Indexed exotic's own keys are 0..length-1 (10.4.5.6 step 1), each an enumerable data
	// property. They live in the backing buffer, not the entry chain.
	if ta := vm.typedArrayParts(ref); ta != 0 {
		for i := uint32(0); i < vm.taLength(ta); i++ {
			intKeys = append(intKeys, idxKeyRef{idx: i})
		}
	}
	base := len(dst)
	vm.forEachEntry(ref, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if vm.isSymbolKey(nameRef) || vm.readU32(cellRef, eOff+value.PropFlagsOff)&value.PropEnumerable == 0 {
			return true
		}
		if idx, ok := vm.canonicalIndexKeyRef(nameRef); ok {
			intKeys = append(intKeys, idxKeyRef{idx, nameRef})
		} else {
			dst = append(dst, nameRef)
		}
		return true
	})
	if len(intKeys) == 0 {
		return dst, nil
	}
	slices.SortFunc(intKeys, func(a, b idxKeyRef) int { return int(a.idx) - int(b.idx) })
	named := slices.Clone(dst[base:])
	dst = dst[:base]
	for _, ik := range intKeys {
		if ik.ref == 0 {
			k, err := vm.indexKey(ik.idx)
			if err != nil {
				return dst, err
			}
			ik.ref = k
		}
		dst = append(dst, ik.ref)
	}
	return append(dst, named...), nil
}

// jsonOwnKeyList pushes EnumerableOwnPropertyNames(ref), as interned keys, on vm.refStack.
func (vm *VM) jsonOwnKeyList(ref uint32) error {
	keys, err := vm.appendJSONOwnKeys(vm.refStack, ref)
	vm.refStack = keys
	return err
}

// indexKey is the interned key of array index i; the first indexKeyCache are kept (interned keys
// are never freed).
func (vm *VM) indexKey(i uint32) (uint32, error) {
	if i < indexKeyCache {
		if int(i) < len(vm.indexKeys) && vm.indexKeys[i] != 0 {
			return vm.indexKeys[i], nil
		}
		k, err := vm.heap.InternIndexKey(i)
		if err != nil {
			return 0, err
		}
		if int(i) >= len(vm.indexKeys) {
			vm.indexKeys = append(vm.indexKeys, make([]uint32, int(i)+1-len(vm.indexKeys))...)
		}
		vm.indexKeys[i] = k
		return k, nil
	}
	return vm.heap.InternIndexKey(i)
}

const indexKeyCache = 1024

// indexString is the string of array index i, as a value: the interned key below indexKeyCache, else
// a fresh string, as V8's number-string cache answers (an interned key is never freed).
func (vm *VM) indexString(i uint32) (uint32, error) {
	if i < indexKeyCache {
		return vm.indexKey(i)
	}
	var b [10]byte
	d := strconv.AppendUint(b[:0], uint64(i), 10)
	s, err := vm.AllocString(unsafe.String(&d[0], len(d)))
	return s.Ref(), err
}

// jsonOwnKeyRefs is appendJSONOwnKeys for a plain object, from its entries alone. ok is false for a
// proxy, an object with array-element storage, or an Integer-Indexed exotic (whose index keys have no
// entry ref); appendJSONOwnKeys's other arms take those.
type idxKeyRef struct{ idx, ref uint32 }

func (vm *VM) jsonOwnKeyRefs(dst []uint32, ref uint32) ([]uint32, bool) {
	if _, _, isProxy := vm.proxyParts(ref); isProxy {
		return dst, false
	}
	if vm.arrayElements(ref) != 0 {
		return dst, false
	}
	// A typed array's elements are not entries; bail out so jsonOwnKeys' integer-indexed arm handles it.
	if vm.typedArrayParts(ref) != 0 {
		return dst, false
	}
	var intKeys []idxKeyRef
	base := len(dst)
	strKeys := dst
	vm.forEachEntry(ref, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if vm.isSymbolKey(nameRef) || vm.readU32(cellRef, eOff+value.PropFlagsOff)&value.PropEnumerable == 0 {
			return true
		}
		if idx, ok := vm.canonicalIndexKeyRef(nameRef); ok {
			intKeys = append(intKeys, idxKeyRef{idx, nameRef})
		} else {
			strKeys = append(strKeys, nameRef)
		}
		return true
	})
	if len(intKeys) == 0 {
		return strKeys, true // common case: no integer-index keys, so entry (insertion) order is spec order
	}
	slices.SortFunc(intKeys, func(a, b idxKeyRef) int { return int(a.idx) - int(b.idx) }) // idx ≤ MaxArrayIndex
	named := slices.Clone(strKeys[base:])
	refs := strKeys[:base]
	for _, ik := range intKeys {
		refs = append(refs, ik.ref)
	}
	return append(refs, named...), true
}

// canonicalIndexKeyRef reports whether the property name at ref is a canonical array index, inspecting
// the cell bytes in place — the common non-digit-led key is rejected after one byte, with no Go-string copy.
func (vm *VM) canonicalIndexKeyRef(ref uint32) (uint32, bool) {
	// An interned key that is not a canonical numeric string is no index: every index string is one.
	if c := vm.mem.Cell(mem.Ref(ref)); c.Tag == value.TagString && c.Aux&(value.StrInterned|value.StrCanonNumeric) == value.StrInterned {
		return 0, false
	}
	flat, err := vm.flattenStr(ref)
	if err != nil {
		return 0, false
	}
	n := vm.readU32(flat, 0)
	if n == 0 || n > 10 {
		return 0, false
	}
	if c := vm.mem.Body(flat)[mem.StringHeaderSize]; c < '0' || c > '9' {
		return 0, false
	}
	return canonicalIndexString(vm.mem.ViewString(flat)) // immediate parse, no copy
}

// ── JSON.parse ───────────────────────────────────────────────────────────────────

func hostJSONParse(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	// A view of a String argument: the parser only scans it, and every string it produces is copied out
	// through AllocString or internPropKey.
	text, err := vm.stringArgView(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	reviver := arg(args, 1)
	p := &jsonParser{vm: vm, s: text, src: arg(args, 0), records: reviver.IsFunction()}
	recBase, kidBase := len(vm.jsonRecs), len(vm.jsonKids)
	defer func() {
		vm.jsonRecs, vm.jsonKids = vm.jsonRecs[:recBase], vm.jsonKids[:kidBase]
	}()
	result, err := p.parse()
	if err != nil || !reviver.IsFunction() {
		return result, err
	}
	root, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	empty := vm.mustKey("")
	// CreateDataPropertyOrThrow(root, "", value): a [[DefineOwnProperty]], NOT [[Set]] — so an
	// Object.prototype setter for "" is never invoked when building the reviver's holder wrapper.
	if err := vm.defineOwnProp(root.Ref(), empty, result, value.DefaultDataAttrs); err != nil {
		return value.Undefined, err
	}
	vm.jsonRecs = append(vm.jsonRecs, vm.jsonKids[len(vm.jsonKids)-1])
	w := jsonWalk{vm: vm, reviver: reviver, text: arg(args, 0), sourceKey: vm.mustKey("source"), ctxSeen: !vm.argUnseen(reviver, 2)}
	return w.internalize(root, empty, len(vm.jsonRecs)-1)
}

// jsonRec is one node of a reviver's parse record tree (json-parse-with-source) on vm.jsonRecs: a
// primitive's span of the source text, or a container's children, recs[first:first+n] (an array's
// elements by index, an object's entries in parse order, each under its interned key). Nothing in it
// is a value the collector must see: interned keys are pinned, and the context's SameValue test
// re-derives a primitive's parsed value from its span.
type jsonRec struct {
	kind       uint8
	key        uint32 // an object entry's interned key
	start, end uint32 // a primitive's span
	first, n   uint32 // a container's children
}

const (
	jsonRecNone uint8 = iota // a parse without records
	jsonRecString
	jsonRecNumber
	jsonRecLiteral
	jsonRecArray
	jsonRecObject
)

// jsonWalk is InternalizeJSONProperty's state: the reviver, and the source text, which the call's
// arguments root.
type jsonWalk struct {
	vm        *VM
	reviver   value.Value
	text      value.Value
	sourceKey uint32 // the interned "source", the context's one key
	ctxSeen   bool   // the reviver can observe its third argument, the context (argUnseen)
}

// internalize is InternalizeJSONProperty(holder, key): a post-order reviver walk that lets the reviver
// transform (or, by returning undefined, delete) each value bottom-up. rec is the index on
// vm.jsonRecs of the node's record, -1 for none; records are read by index, since a reviver's own
// JSON.parse stacks its records above this parse's and can move the stack.
func (w *jsonWalk) internalize(holder value.Value, keyRef uint32, rec int) (value.Value, error) {
	vm := w.vm
	val, err := vm.getMemberValue(holder, keyRef)
	if err != nil {
		return value.Undefined, err
	}
	if val.IsObjectLike() {
		isArr, err := vm.isArray(val) // IsArray: proxy-aware (decides array-index vs own-key recursion)
		if err != nil {
			return value.Undefined, err
		}
		if isArr {
			length, err := vm.lengthOfArrayLike(val) // Get "length" → ToLength (both may throw via a proxy)
			if err != nil {
				return value.Undefined, err
			}
			for i := range uint32(length) {
				k, err := vm.indexKey(i)
				if err != nil {
					return value.Undefined, err
				}
				if err := w.internalizeKey(val, k, int64(i), w.childElem(rec, i)); err != nil {
					return value.Undefined, err
				}
			}
		} else {
			// EnumerableOwnPropertyNames, snapshotted on vm.refStack above this call's mark: the reviver
			// may add and delete keys while the walk visits them.
			base := len(vm.refStack)
			err := vm.jsonOwnKeyList(val.Ref())
			for i := base; err == nil && i < len(vm.refStack); i++ {
				k := vm.refStack[i]
				err = w.internalizeKey(val, k, -1, w.childEntry(rec, k))
			}
			vm.refStack = vm.refStack[:base]
			if err != nil {
				return value.Undefined, err
			}
		}
	}
	ctx := value.Undefined // unobservable: nothing is made for a reviver that cannot see it
	if w.ctxSeen {
		if ctx, err = w.context(rec, val); err != nil {
			return value.Undefined, err
		}
	}
	return vm.call3(w.reviver, holder, value.NewString(keyRef), val, ctx)
}

// internalizeKey recurses into val[key], then applies the reviver result per
// InternalizeJSONProperty: undefined → ? val.[[Delete]](key), otherwise → ? CreateDataProperty. Both
// route through the proxy traps, so a throwing deleteProperty/defineProperty trap propagates and an
// existing non-configurable property is respected (the create silently fails, leaving it in place).
// idx is the key as an array index when val is walked as an array, -1 otherwise.
func (w *jsonWalk) internalizeKey(val value.Value, keyRef uint32, idx int64, rec int) error {
	ne, err := w.internalize(val, keyRef, rec)
	if err != nil {
		return err
	}
	if ne.Kind == value.KindUndefined {
		_, err := w.vm.deletePropertyKey(val.Ref(), keyRef)
		return err
	}
	if w.vm.reviveWrite(val.Ref(), keyRef, idx, ne) {
		return nil
	}
	_, err = w.vm.createDataProperty(val.Ref(), keyRef, w.vm.mem.ViewString(keyRef), ne)
	return err
}

// reviveWrite is the CreateDataProperty(holder, key, v) ending each key of a reviver walk, for the case
// it meets almost always: the key is still an own data property whose attributes are all true -- a plain
// slot of a dense array (idx >= 0) or an entry of an object that is not an array -- so
// [[DefineOwnProperty]] only replaces its value. ok false: the generic path decides.
func (vm *VM) reviveWrite(objRef, keyRef uint32, idx int64, v value.Value) bool {
	if _, _, ok := vm.proxyParts(objRef); ok {
		return false
	}
	if idx >= 0 {
		elems := vm.arrayElements(objRef)
		if elems == 0 || !vm.plainDenseElem(elems, idx) {
			return false
		}
		vm.setElemAt(elems, uint32(idx), v)
		return true
	}
	if cell, _ := vm.arrayInternal(objRef); cell != 0 {
		return false
	}
	cell, off, flags, found := vm.ownEntry(objRef, keyRef)
	if !found || flags&(value.PropAccessor|value.PropDeleted|value.PropPrivate) != 0 ||
		flags&value.DefaultDataAttrs != value.DefaultDataAttrs {
		return false
	}
	vm.setEntryValue(objRef, cell, off, v)
	return true
}

// childElem / childEntry find a container record's child by array index or object key: -1 for a key
// the reviver added (not in the parse), which then reports no source, as the spec has it.
func (w *jsonWalk) childElem(rec int, i uint32) int {
	if rec < 0 {
		return -1
	}
	if r := w.vm.jsonRecs[rec]; r.kind == jsonRecArray && i < r.n {
		return int(r.first + i)
	}
	return -1
}

func (w *jsonWalk) childEntry(rec int, keyRef uint32) int {
	if rec < 0 {
		return -1
	}
	r := w.vm.jsonRecs[rec]
	if r.kind != jsonRecObject {
		return -1
	}
	for i := r.first + r.n; i > r.first; i-- { // the last duplicate wins, as in the parsed object
		if w.vm.jsonRecs[i-1].key == keyRef {
			return int(i - 1)
		}
	}
	return -1
}

// context builds the reviver's context argument (json-parse-with-source): a fresh ordinary object
// that carries a "source" data property only when this node was a primitive in the parse and the live
// value still SameValue-matches what was parsed (a forward modification by the reviver detaches it).
func (w *jsonWalk) context(rec int, val value.Value) (value.Value, error) {
	vm := w.vm
	ctx, err := vm.newObject()
	if err != nil || rec < 0 {
		return ctx, err
	}
	r := vm.jsonRecs[rec]
	if r.kind != jsonRecString && r.kind != jsonRecNumber && r.kind != jsonRecLiteral {
		return ctx, nil
	}
	text, err := vm.stringArgView(w.text)
	if err != nil {
		return value.Undefined, err
	}
	src := text[r.start:r.end]
	if !w.parsedValueIs(r.kind, src, val) {
		return ctx, nil
	}
	sv, err := vm.AllocString(src)
	if err != nil {
		return value.Undefined, err
	}
	vm.reAppendFresh(ctx.Ref(), []uint32{w.sourceKey}, []value.Value{sv}, value.DefaultDataAttrs)
	return ctx, nil
}

// parsedValueIs reports whether SameValue(val, the value the primitive src parsed to).
func (w *jsonWalk) parsedValueIs(kind uint8, src string, val value.Value) bool {
	switch kind {
	case jsonRecNumber:
		f, err := value.ParseFloat(src)
		return (err == nil || errors.Is(err, strconv.ErrRange)) && w.vm.sameValue(value.Number(f), val)
	case jsonRecLiteral:
		switch src[0] {
		case 't':
			return val == value.True
		case 'f':
			return val == value.False
		}
		return val == value.Null
	}
	if !val.IsString() {
		return false
	}
	live, err := w.vm.stringArgView(val)
	if err != nil {
		return false
	}
	p := jsonParser{vm: w.vm, s: src}
	parsed, err := p.string()
	return err == nil && parsed == live
}

// jsonParser is a recursive-descent parser over the strict JSON grammar (ECMA-404).
type jsonParser struct {
	vm  *VM
	s   string
	src value.Value // s as a string value, when it was one
	pos int
	// records builds the parse record tree on vm.jsonRecs, which only a reviver's
	// json-parse-with-source context reads; the common no-reviver JSON.parse makes none.
	records bool
	// buf is the scratch an escaped string decodes into, reused: each string() result is copied into
	// the arena before the next is decoded.
	buf []byte
	// err is what a poll in a run of white space returned. The run stops there, at white space, where
	// the parse expects a token, so the parse fails at once: errf returns err.
	err error
}

// parse parses the whole text; with records, the root's record is left on top of vm.jsonKids.
func (p *jsonParser) parse() (value.Value, error) {
	p.ws()
	v, err := p.value()
	if err != nil {
		return value.Undefined, err
	}
	p.ws()
	if p.pos != len(p.s) {
		return value.Undefined, p.failAt("Unexpected non-whitespace character after JSON")
	}
	return v, nil
}

// close makes a container's record: its children, which value pushed on vm.jsonKids from kids, move
// to vm.jsonRecs in one contiguous block, and the container's own record takes their place.
func (p *jsonParser) close(kind uint8, kids int) {
	if !p.records {
		return
	}
	vm := p.vm
	first := len(vm.jsonRecs)
	vm.jsonRecs = append(vm.jsonRecs, vm.jsonKids[kids:]...)
	vm.jsonKids = append(vm.jsonKids[:kids], jsonRec{kind: kind, first: uint32(first), n: uint32(len(vm.jsonRecs) - first)})
}

// errf is the SyntaxError msg, thrown at the cursor of the text as V8 throws it: at that place in a
// script of the text (JsonParser::ReportUnexpectedToken's MessageLocation).
func (p *jsonParser) errf(msg string) error {
	if p.err != nil {
		return p.err
	}
	v := mustError(p.vm, "SyntaxError", msg)
	src := p.src
	if !src.IsString() {
		if s, err := p.vm.AllocString(p.s); err == nil {
			src = s
		}
	}
	if src.IsString() {
		p.vm.noteTextThrow(v, src, p.pos)
	}
	return &ThrownError{Value: v}
}

// The parse errors are V8's (JsonParser::ReportUnexpectedToken): positions count UTF-16 code units
// from the start of the text, lines break at \n, \r and \r\n, and a column counts from 1.

// failAt is the error msg names, at the cursor. Its position and line take a scan of the text before
// the cursor, which polls as the parse's own scans do.
func (p *jsonParser) failAt(msg string) error {
	if p.err != nil {
		return p.err
	}
	s := p.s[:min(p.pos, len(p.s))]
	units, line, lineUnits := 0, 1, 0
	for i, next := 0, pollBlock; i < len(s); i++ {
		if i >= next {
			if err := p.vm.pollBy(pollBlock); err != nil {
				return err
			}
			next += pollBlock
		}
		switch c := s[i]; {
		case c == '\r':
			units++
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
				units++
			}
			line, lineUnits = line+1, units
		case c == '\n':
			units++
			line, lineUnits = line+1, units
		case c >= 0xF0:
			units += 2
		case c < 0x80 || c >= 0xC0:
			units++
		}
	}
	return p.errf(msg + " at position " + strconv.Itoa(units) + " (line " + strconv.Itoa(line) + " column " +
		strconv.Itoa(1+units-lineUnits) + ")")
}

// units is the number of UTF-16 code units in the text from byte from to byte to, polling before each
// pollBlock bytes past the first.
func (p *jsonParser) units(from, to int) (int, error) {
	n := 0
	for lo := from; lo < to; lo += pollBlock {
		if lo > from {
			if err := p.vm.pollBy(pollBlock); err != nil {
				return 0, err
			}
		}
		n += utf16Length(p.s[lo:min(lo+pollBlock, to)])
	}
	return n, nil
}

// unexpected is the error for the character at the cursor, which no JSON may have there: the end of
// the text, a number, a string, or any other character, which the message quotes with up to
// jsonErrorContext code units of the text on each side of it (all of a short text).
func (p *jsonParser) unexpected() error {
	if p.err != nil {
		return p.err
	}
	if p.pos >= len(p.s) {
		return p.errf("Unexpected end of JSON input")
	}
	switch c := p.s[p.pos]; {
	case c == '-' || c >= '0' && c <= '9':
		return p.failAt("Unexpected number in JSON")
	case c == '"':
		return p.failAt("Unexpected string in JSON")
	}
	switch p.s {
	case "[object Object]", "undefined", "Infinity", "NaN": // what String() makes of a common wrong argument
		return p.errf(`"` + p.s + `" is not valid JSON`)
	}
	hi, _, _ := wtf8.PointUnits(p.s, p.pos)
	head := "Unexpected token '" + wtf8.Encode([]uint16{hi}) + "', "
	pos, err := p.units(0, p.pos)
	if err != nil {
		return err
	}
	rest, err := p.units(p.pos, len(p.s))
	if err != nil {
		return err
	}
	n := pos + rest
	switch {
	case n < 2*jsonErrorContext+1:
		return p.errf(head + `"` + p.s + `" is not valid JSON`)
	case pos < jsonErrorContext:
		return p.errf(head + `"` + p.around(pos, 0, pos+jsonErrorContext) + `"... is not valid JSON`)
	case pos < n-jsonErrorContext:
		return p.errf(head + `..."` + p.around(pos, pos-jsonErrorContext, pos+jsonErrorContext) + `"... is not valid JSON`)
	}
	return p.errf(head + `..."` + p.around(pos, pos-jsonErrorContext, n) + `" is not valid JSON`)
}

// around is the text's code units from up to to, within jsonErrorContext units of the cursor (code unit
// pos): read from the bytes around the cursor rather than seeked from the start of the text. A code unit
// takes at most 3 bytes.
func (p *jsonParser) around(pos, from, to int) string {
	lo := max(0, p.pos-3*jsonErrorContext)
	for lo > 0 && p.s[lo]&0xC0 == 0x80 {
		lo--
	}
	base := pos - utf16Length(p.s[lo:p.pos])
	return unitSlice(p.s[lo:], from-base, to-base)
}

const jsonErrorContext = 10

// unitSlice is code units from up to to of the WTF-8 text s; a surrogate pair either end cuts leaves
// its half.
func unitSlice(s string, from, to int) string {
	u, off := wtf8.Seek(s, 0, 0, from)
	it := wtf8.NewUnits(s, off)
	var units []uint16
	for ; u < to; u++ {
		c, ok := it.Next()
		if !ok {
			break
		}
		if u >= from {
			units = append(units, c)
		}
	}
	return wtf8.Encode(units)
}

// ws skips JSON whitespace (space, tab, LF, CR only). Small enough to inline: a byte past ' ' is
// none, and a run goes to wsRun.
func (p *jsonParser) ws() {
	if p.pos < len(p.s) && p.s[p.pos] > ' ' {
		return
	}
	p.wsRun()
}

// jsonSpace has bit c set for each JSON whitespace byte c.
const jsonSpace = 1<<' ' | 1<<'\t' | 1<<'\n' | 1<<'\r'

// wsRun is ws over a run, polling after each pollBlock bytes of it; a poll's error stops it (p.err).
func (p *jsonParser) wsRun() {
	if p.err != nil {
		return
	}
	s, i := p.s, p.pos
	for {
		for end := min(i+pollBlock, len(s)); i < end; i++ {
			if c := s[i]; c > ' ' || jsonSpace>>c&1 == 0 {
				p.pos = i
				return
			}
		}
		p.pos = i
		if i == len(s) {
			return
		}
		if err := p.vm.pollBy(pollBlock); err != nil {
			p.err = err
			return
		}
	}
}

// value parses one value; with records, it pushes the value's record on vm.jsonKids.
func (p *jsonParser) value() (value.Value, error) {
	if err := p.vm.poll(); err != nil {
		return value.Undefined, err
	}
	if p.pos >= len(p.s) {
		return value.Undefined, p.unexpected()
	}
	c := p.s[p.pos]
	switch {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	}
	// A primitive: its record is its raw source span (start..pos), for the reviver context.
	start := p.pos
	var v value.Value
	kind := jsonRecLiteral
	switch {
	case c == '"':
		s, err := p.string()
		if err != nil {
			return value.Undefined, err
		}
		sv, err := p.vm.AllocString(s)
		if err != nil {
			return value.Undefined, err
		}
		v, kind = sv, jsonRecString
	case c == '-' || (c >= '0' && c <= '9'):
		nv, err := p.number()
		if err != nil {
			return value.Undefined, err
		}
		v, kind = nv, jsonRecNumber
	case c == 't':
		if err := p.literal("true"); err != nil {
			return value.Undefined, err
		}
		v = value.True
	case c == 'f':
		if err := p.literal("false"); err != nil {
			return value.Undefined, err
		}
		v = value.False
	case c == 'n':
		if err := p.literal("null"); err != nil {
			return value.Undefined, err
		}
		v = value.Null
	default:
		return value.Undefined, p.unexpected()
	}
	if p.records {
		p.vm.jsonKids = append(p.vm.jsonKids, jsonRec{kind: kind, start: uint32(start), end: uint32(p.pos)})
	}
	return v, nil
}

// literal steps over lit, which the text has at the cursor or fails at the first character it differs.
func (p *jsonParser) literal(lit string) error {
	if strings.HasPrefix(p.s[p.pos:], lit) {
		p.pos += len(lit)
		return nil
	}
	return p.badLiteral(lit)
}

func (p *jsonParser) badLiteral(lit string) error {
	p.pos++
	for i := 1; i < len(lit) && p.pos < len(p.s) && p.s[p.pos] == lit[i]; i++ {
		p.pos++
	}
	return p.unexpected()
}

func (p *jsonParser) object() (value.Value, error) {
	p.pos++ // '{'
	obj, err := p.vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	kids := len(p.vm.jsonKids)
	p.ws()
	if p.pos < len(p.s) && p.s[p.pos] == '}' {
		p.pos++
		p.close(jsonRecObject, kids)
		return obj, nil
	}
	noKey := "Expected property name or '}' in JSON"
	for {
		p.ws()
		if p.pos >= len(p.s) || p.s[p.pos] != '"' {
			return value.Undefined, p.failAt(noKey)
		}
		key, err := p.string()
		if err != nil {
			return value.Undefined, err
		}
		keyRef, err := p.vm.internPropKey(key) // before the value decodes another string over key's bytes
		if err != nil {
			return value.Undefined, err
		}
		p.ws()
		if p.pos >= len(p.s) || p.s[p.pos] != ':' {
			return value.Undefined, p.failAt("Expected ':' after property name in JSON")
		}
		p.pos++
		p.ws()
		v, err := p.value()
		if err != nil {
			return value.Undefined, err
		}
		if p.records {
			p.vm.jsonKids[len(p.vm.jsonKids)-1].key = keyRef
		}
		// CreateDataProperty (last duplicate wins, in place): a [[DefineOwnProperty]], not [[Set]], so a
		// "__proto__" key becomes an own data property instead of mutating the object's [[Prototype]].
		if err := p.vm.defineOwnProp(obj.Ref(), keyRef, v, value.DefaultDataAttrs); err != nil {
			return value.Undefined, err
		}
		p.ws()
		if p.pos >= len(p.s) {
			return value.Undefined, p.failAt("Expected ',' or '}' after property value in JSON")
		}
		switch p.s[p.pos] {
		case ',':
			p.pos++
			noKey = "Expected double-quoted property name in JSON"
		case '}':
			p.pos++
			p.close(jsonRecObject, kids)
			return obj, nil
		default:
			return value.Undefined, p.failAt("Expected ',' or '}' after property value in JSON")
		}
	}
}

func (p *jsonParser) array() (value.Value, error) {
	p.pos++ // '['
	kids := len(p.vm.jsonKids)
	p.ws()
	if p.pos < len(p.s) && p.s[p.pos] == ']' {
		p.pos++
		arr, err := p.vm.newArray(0)
		p.close(jsonRecArray, kids)
		return arr, err
	}
	// Elements collect on vm.valStack: an inner array pushes above the outer one's mark and
	// truncates back on exit, so no parse allocates a slice per array.
	base := len(p.vm.valStack)
	defer func() { p.vm.valStack = p.vm.valStack[:base] }()
	for {
		p.ws()
		v, err := p.value()
		if err != nil {
			return value.Undefined, err
		}
		p.vm.valStack = append(p.vm.valStack, v)
		p.ws()
		if p.pos >= len(p.s) {
			return value.Undefined, p.failAt("Expected ',' or ']' after array element in JSON")
		}
		switch p.s[p.pos] {
		case ',':
			p.pos++
		case ']':
			p.pos++
			elems := p.vm.valStack[base:]
			arr, err := p.vm.newArray(uint32(len(elems)))
			if err != nil {
				return value.Undefined, err
			}
			e := p.vm.arrayElements(arr.Ref())
			for i, v := range elems {
				p.vm.setElemAt(e, uint32(i), v)
			}
			p.close(jsonRecArray, kids)
			return arr, nil
		default:
			return value.Undefined, p.failAt("Expected ',' or ']' after array element in JSON")
		}
	}
}

// number parses a JSON number per the grammar, then converts via ParseFloat. The grammar is
// validated by hand because ParseFloat is too lenient (it accepts "1.", "+1", ".5", "01").
func (p *jsonParser) number() (value.Value, error) {
	start := p.pos
	if p.pos < len(p.s) && p.s[p.pos] == '-' {
		p.pos++
	}
	// int part: a single 0, or a non-zero digit followed by digits.
	if p.pos < len(p.s) && p.s[p.pos] == '0' {
		p.pos++
		if p.atDigit() {
			return value.Undefined, p.unexpected()
		}
	} else if p.pos < len(p.s) && p.s[p.pos] >= '1' && p.s[p.pos] <= '9' {
		p.digits()
		if p.atDigit() {
			if err := p.longDigits(); err != nil {
				return value.Undefined, err
			}
		}
	} else {
		return value.Undefined, p.failAt("No number after minus sign in JSON")
	}
	intEnd := p.pos
	// fraction
	if p.pos < len(p.s) && p.s[p.pos] == '.' {
		p.pos++
		if !p.atDigit() {
			return value.Undefined, p.failAt("Unterminated fractional number in JSON")
		}
		p.digits()
		if p.atDigit() {
			if err := p.longDigits(); err != nil {
				return value.Undefined, err
			}
		}
	}
	mantEnd := p.pos
	// exponent
	if p.pos < len(p.s) && (p.s[p.pos] == 'e' || p.s[p.pos] == 'E') {
		p.pos++
		if p.pos < len(p.s) && (p.s[p.pos] == '+' || p.s[p.pos] == '-') {
			p.pos++
		}
		if !p.atDigit() {
			return value.Undefined, p.failAt("Exponent part is missing a number in JSON")
		}
		p.digits()
		if p.atDigit() {
			if err := p.longDigits(); err != nil {
				return value.Undefined, err
			}
		}
	}
	// The grammar was validated above, so the only error ParseFloat can still report is ErrRange, and on
	// overflow it returns ±Inf, which is the rounded MV the spec asks for (25.5.1.1, 6.1.6.1): `1e400`
	// is a value, not a syntax error.
	tok := p.s[start:p.pos]
	if len(tok) > pollBlock {
		var err error
		if tok, err = p.shortNumber(start, intEnd, mantEnd); err != nil {
			return value.Undefined, err
		}
	}
	f, err := value.ParseFloat(tok)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return value.Undefined, p.errf("Invalid number in JSON")
	}
	return value.Number(f), nil
}

// jsonNumberDigits is the most significant digits shortNumber keeps: a float64 halfway between two
// neighbours has at most 767, so digits past these move a value between two of them only.
const jsonNumberDigits = 800

// shortNumber is the number token from start to p.pos, longer than pollBlock bytes, its integer part
// ending at intEnd and its fraction at mantEnd, made short for ParseFloat with the same value rounded:
// its first jsonNumberDigits significant digits, then a 1 when a later one is not 0, which keeps it on
// the same side of every halfway point, and the decimal exponent that places them.
func (p *jsonParser) shortNumber(start, intEnd, mantEnd int) (string, error) {
	s := p.s
	sign := ""
	if s[start] == '-' {
		sign = "-"
		start++
	}
	// The value is 0.d × 10^point for its significant digits d, which are lead then more. The
	// grammar's integer part is 0 or starts with one.
	lead, more := s[start:intEnd], ""
	if mantEnd > intEnd {
		more = s[intEnd+1 : mantEnd]
	}
	point := int64(len(lead))
	if lead == "0" {
		z, err := p.zeros(more)
		if err != nil {
			return "", err
		}
		if z == len(more) {
			return sign + "0", nil
		}
		lead, more, point = more[z:], "", -int64(z)
	}
	var keep string
	var rest [2]string
	if len(lead) >= jsonNumberDigits {
		keep, rest = lead[:jsonNumberDigits], [2]string{lead[jsonNumberDigits:], more}
	} else {
		n := min(len(more), jsonNumberDigits-len(lead))
		keep, rest[0] = lead+more[:n], more[n:]
	}
	sticky := ""
	for _, r := range rest {
		z, err := p.zeros(r)
		if err != nil {
			return "", err
		}
		if z < len(r) {
			sticky = "1"
			break
		}
	}
	var e int64
	if p.pos > mantEnd {
		exp := s[mantEnd+1 : p.pos]
		neg := exp[0] == '-'
		if neg || exp[0] == '+' {
			exp = exp[1:]
		}
		z, err := p.zeros(exp)
		if err != nil {
			return "", err
		}
		// Past 2^40 the value is 0 or Infinity whatever its digits: the exponent saturates there.
		if exp = exp[z:]; len(exp) > 13 {
			e = 1 << 40
		} else {
			for _, c := range []byte(exp) {
				e = e*10 + int64(c-'0')
			}
			e = min(e, 1<<40)
		}
		if neg {
			e = -e
		}
	}
	return sign + "0." + keep + sticky + "e" + strconv.FormatInt(point+e, 10), nil
}

// zeros is the length of the run of 0s s starts with, polling before each pollBlock of it.
func (p *jsonParser) zeros(s string) (int, error) {
	for lo := 0; lo < len(s); lo += pollBlock {
		if err := p.vm.pollBy(pollBlock); err != nil {
			return 0, err
		}
		block := s[lo:min(lo+pollBlock, len(s))]
		if rest := strings.TrimLeft(block, "0"); rest != "" {
			return lo + len(block) - len(rest), nil
		}
	}
	return len(s), nil
}

func (p *jsonParser) atDigit() bool {
	return p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9'
}

// digits skips a run of digits, pollBlock of them at most, inlined: number goes on with longDigits
// while more follow.
func (p *jsonParser) digits() {
	s, i := p.s, p.pos
	for end := min(i+pollBlock, len(s)); i < end && s[i]-'0' < 10; {
		i++
	}
	p.pos = i
}

// longDigits is the rest of a run of digits longer than pollBlock, polling after each pollBlock.
func (p *jsonParser) longDigits() error {
	for p.atDigit() {
		if err := p.vm.pollBy(pollBlock); err != nil {
			return err
		}
		p.digits()
	}
	return nil
}

// string parses a JSON string starting at the opening quote, returning its decoded contents.
func (p *jsonParser) string() (string, error) {
	p.pos++ // opening '"'
	// Most strings have no escape: return the span of the source itself. Every caller copies it into
	// the arena (AllocString, internPropKey) before p.s can go away, so no builder copy is needed; an
	// escaped one decodes into p.buf, which the next string() reuses.
	start := p.pos
	s, i := p.s, p.pos
plain:
	for {
		for end := min(i+pollBlock, len(s)); i < end; i++ {
			c := s[i]
			if c == '"' {
				p.pos = i + 1
				return s[start:i], nil
			}
			if c == '\\' || c < 0x20 {
				break plain
			}
		}
		if i == len(s) {
			break
		}
		if err := p.vm.pollBy(pollBlock); err != nil {
			return "", err
		}
	}
	p.pos = i
	b := append(p.buf[:0], p.s[start:p.pos]...)
	for next := p.pos + pollBlock; ; {
		if p.pos >= next {
			if err := p.vm.pollBy(pollBlock); err != nil {
				return "", err
			}
			next = p.pos + pollBlock
		}
		if p.pos >= len(p.s) {
			return "", p.failAt("Unterminated string in JSON")
		}
		c := p.s[p.pos]
		switch {
		case c == '"':
			p.pos++
			p.buf = b
			return unsafe.String(unsafe.SliceData(b), len(b)), nil
		case c == '\\':
			p.pos++
			if p.pos >= len(p.s) {
				return "", p.unexpected()
			}
			switch p.s[p.pos] {
			case '"':
				b = append(b, '"')
			case '\\':
				b = append(b, '\\')
			case '/':
				b = append(b, '/')
			case 'b':
				b = append(b, '\b')
			case 'f':
				b = append(b, '\f')
			case 'n':
				b = append(b, '\n')
			case 'r':
				b = append(b, '\r')
			case 't':
				b = append(b, '\t')
			case 'u':
				r, err := p.hex4()
				if err != nil {
					return "", err
				}
				// A high surrogate followed by a \uXXXX low surrogate → one supplementary scalar.
				if r >= 0xD800 && r <= 0xDBFF && p.pos+1 < len(p.s) && p.s[p.pos] == '\\' && p.s[p.pos+1] == 'u' {
					save := p.pos
					// Step over the '\' ONLY: hex4's entry contract is "p.pos sits ON the 'u'".
					p.pos++
					lo, err := p.hex4()
					if err != nil {
						return "", err
					}
					if lo >= 0xDC00 && lo <= 0xDFFF {
						b = utf8.AppendRune(b, rune(0x10000+(r-0xD800)<<10+(lo-0xDC00)))
						continue
					}
					p.pos = save // not a low surrogate — r is a lone high surrogate; re-scan the next escape
				}
				if r >= 0xD800 && r <= 0xDFFF {
					b = append(b, wtf8.Encode([]uint16{uint16(r)})...) // lone surrogate → WTF-8 (preserved)
				} else {
					b = utf8.AppendRune(b, rune(r))
				}
				continue
			default:
				if p.s[p.pos] > 0xC3 { // past Latin-1
					return "", p.unexpected()
				}
				return "", p.failAt("Bad escaped character in JSON")
			}
			p.pos++
		case c < 0x20:
			return "", p.failAt("Bad control character in string literal in JSON")
		default:
			b = append(b, c)
			p.pos++
		}
	}
}

// hex4 reads the four hex digits of a \uXXXX escape. On entry p.pos sits ON the 'u' (the digits are
// at p.pos+1..p.pos+4); on return it sits just past the fourth digit.
func (p *jsonParser) hex4() (uint32, error) {
	var v uint32
	for range 4 {
		p.pos++
		if p.pos >= len(p.s) {
			return 0, p.failAt("Bad Unicode escape in JSON")
		}
		c := uint32(p.s[p.pos])
		switch lower := c | 0x20; {
		case c >= '0' && c <= '9':
			v = v<<4 | (c - '0')
		case lower >= 'a' && lower <= 'f':
			v = v<<4 | (lower - 'a' + 10)
		default:
			return 0, p.failAt("Bad Unicode escape in JSON")
		}
	}
	p.pos++
	return v, nil
}

// ── JSON.rawJSON / JSON.isRawJSON (json-parse-with-source) ─────────────────────────

// rawJSONKey marks an object as having an [[IsRawJSON]] internal slot. It is a private property
// (PropPrivate) so it never appears in Object.keys / getOwnPropertyNames / JSON enumeration.
const rawJSONKey = "\x00IsRawJSON"

// rawJSONSource returns the stored source text of a JSON.rawJSON wrapper object, or ("", false).
func (vm *VM) rawJSONSource(objRef uint32) (string, bool, error) {
	if vm.readU32(objRef, value.ObjProtoOff) != 0 { // JSON.rawJSON makes a null-prototype object
		return "", false, nil
	}
	mk, err := vm.internPropKey(rawJSONKey)
	if err != nil {
		return "", false, err
	}
	if _, ok := vm.privateEntry(objRef, mk); !ok {
		return "", false, nil
	}
	rk, err := vm.internPropKey("rawJSON")
	if err != nil {
		return "", false, err
	}
	raw, err := vm.getMemberRef(objRef, rk)
	if err != nil || !raw.IsString() {
		return "", false, err
	}
	src, err := arenastr.View(vm.mem, raw.Ref())
	return src, err == nil, err // a view, written out before anything allocates
}

// hostJSONRawJSON is JSON.rawJSON(text): validates text as a single primitive JSON value and returns a
// frozen, null-prototype object carrying it (emitted verbatim by JSON.stringify).
func hostJSONRawJSON(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	jsonString, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	// One primitive JSON value, with no white space around it (V8's ParseRawJson).
	p := &jsonParser{vm: vm, s: jsonString, src: arg(args, 0)}
	if jsonString == "" {
		return value.Undefined, p.errf("Invalid value for JSON.rawJSON")
	}
	if c := jsonString[0]; c == '{' || c == '[' {
		return value.Undefined, p.unexpected()
	}
	if _, err := p.value(); err != nil {
		return value.Undefined, err
	}
	if p.pos != len(jsonString) {
		return value.Undefined, p.errf("Invalid value for JSON.rawJSON")
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, 0) // null [[Prototype]]
	mk, err := vm.internPropKey(rawJSONKey)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.addPrivate(obj.Ref(), mk, value.True); err != nil {
		return value.Undefined, err
	}
	src, err := vm.AllocString(jsonString)
	if err != nil {
		return value.Undefined, err
	}
	rk, err := vm.internPropKey("rawJSON")
	if err != nil {
		return value.Undefined, err
	}
	// frozen own data property: enumerable, non-writable, non-configurable.
	if err := vm.defineOwnProp(obj.Ref(), rk, src, value.PropEnumerable); err != nil {
		return value.Undefined, err
	}
	vm.preventExtensions(obj.Ref())
	return obj, nil
}

// hostJSONIsRawJSON is JSON.isRawJSON(O): whether O has an [[IsRawJSON]] internal slot.
func hostJSONIsRawJSON(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	v := arg(args, 0)
	if !v.IsObjectLike() {
		return value.False, nil
	}
	mk, err := vm.internPropKey(rawJSONKey)
	if err != nil {
		return value.Undefined, err
	}
	_, ok := vm.privateEntry(v.Ref(), mk)
	return value.Bool(ok), nil
}
