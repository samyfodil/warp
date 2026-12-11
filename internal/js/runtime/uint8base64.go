package runtime

// Uint8Array base64/hex (proposal-arraybuffer-base64): the statics
// Uint8Array.fromBase64 / fromHex and the prototype methods toBase64 / toHex / setFromBase64 /
// setFromHex. ENCODE reuses encoding/base64 + encoding/hex; DECODE is hand-rolled because the
// spec's chunk-by-chunk read/written counts, lastChunkHandling modes, and write-up-to-error
// behaviour can't be expressed via the stdlib all-or-nothing decoders.

import (
	"encoding/base64"
	"encoding/hex"

	"github.com/samyfodil/warp/internal/value"
)

const (
	lcLoose             = 0
	lcStrict            = 1
	lcStopBeforePartial = 2
	noMax               = 1 << 53 // "maxLength absent" sentinel; bytes never exceed 3/4 of the input
)

const (
	base64StdAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	base64UrlAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
)

var b64Dec [256]int8 // standard-alphabet decode table; -1 = not a base64 character

func init() {
	for i := range b64Dec {
		b64Dec[i] = -1
	}
	for i := 0; i < 64; i++ {
		b64Dec[base64StdAlphabet[i]] = int8(i)
	}
}

// b64Value maps a byte to its 6-bit sextet, or -1 if illegal in the chosen alphabet. base64url
// rejects '+'/'/' and accepts '-'/'_'; standard rejects '-'/'_' (they're -1 in the table).
func b64Value(c byte, url bool) int {
	if url {
		switch c {
		case '+', '/':
			return -1
		case '-':
			return 62
		case '_':
			return 63
		}
	}
	return int(b64Dec[c])
}

func hexValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// decodeResult mirrors the spec's FromBase64/FromHex record: how many input code units were
// consumed, the bytes produced, and the message of the SyntaxError decoding ended on, if any.
type decodeResult struct {
	read    int
	bytes   []byte
	syntErr string
}

// V8's messages for the ways a decode fails.
const (
	b64BadChar = "Found a character that cannot be part of a valid base64 string."
	b64Single  = "The base64 input terminates with a single character, excluding padding (=)."
	b64PadBits = "The base64 input terminates with non-zero padding bits."
	hexBad     = "Input string must contain hex characters in even length"

	notInputString = "input argument must be a string"
)

func isB64Whitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

func skipB64WS(s string, i int) int {
	for i < len(s) && isB64Whitespace(s[i]) {
		i++
	}
	return i
}

// decodeBase64Chunk turns 2/3/4 accumulated sextets into 1/2/3 bytes. throwExtra (strict mode)
// fails when the unused low bits of the final sextet are non-zero.
func decodeBase64Chunk(chunk []int, throwExtra bool) ([]byte, bool) {
	switch len(chunk) {
	case 2:
		if throwExtra && chunk[1]&0x0F != 0 {
			return nil, false
		}
		return []byte{byte(chunk[0]<<2 | chunk[1]>>4)}, true
	case 3:
		if throwExtra && chunk[2]&0x03 != 0 {
			return nil, false
		}
		return []byte{byte(chunk[0]<<2 | chunk[1]>>4), byte((chunk[1]&0x0F)<<4 | chunk[2]>>2)}, true
	default: // 4
		return []byte{byte(chunk[0]<<2 | chunk[1]>>4), byte((chunk[1]&0x0F)<<4 | chunk[2]>>2), byte((chunk[2]&0x03)<<6 | chunk[3])}, true
	}
}

// decodeBase64 implements the spec FromBase64 abstract op, reading the interrupt word once per
// pollBlock characters past the first block. s may be a view of the arena (strViewBE): nothing here
// allocates in it.
func (vm *VM) decodeBase64(s string, url bool, lastChunk, maxLen int) (decodeResult, error) {
	if maxLen == 0 {
		return decodeResult{}, nil
	}
	read := 0
	var bytes []byte
	var chunk []int
	index := 0
	length := len(s)
	overflow := false
	nextPoll := pollBlock
	for {
		if index >= nextPoll {
			nextPoll = index + pollBlock
			if err := vm.pollSlow(); err != nil {
				return decodeResult{}, err
			}
		}
		index = skipB64WS(s, index)
		if index == length {
			if len(chunk) > 0 {
				switch lastChunk {
				case lcStopBeforePartial:
					return decodeResult{read: read, bytes: bytes}, nil
				case lcLoose:
					if len(chunk) == 1 {
						return decodeResult{read: read, bytes: bytes, syntErr: b64Single}, nil
					}
					if overflow {
						return decodeResult{read: read, bytes: bytes}, nil
					}
					dec, _ := decodeBase64Chunk(chunk, false)
					bytes = append(bytes, dec...)
				default: // strict: a partial trailing chunk is an error
					return decodeResult{read: read, bytes: bytes, syntErr: b64Single}, nil
				}
			}
			return decodeResult{read: length, bytes: bytes}, nil
		}
		c := s[index]
		index++
		if c == '=' {
			if len(chunk) < 2 {
				return decodeResult{read: read, bytes: bytes, syntErr: b64BadChar}, nil
			}
			index = skipB64WS(s, index)
			if len(chunk) == 2 {
				if index == length {
					switch lastChunk {
					case lcStopBeforePartial:
						return decodeResult{read: read, bytes: bytes}, nil
					case lcStrict:
						return decodeResult{read: read, bytes: bytes, syntErr: b64Single}, nil
					}
					return decodeResult{read: read, bytes: bytes, syntErr: b64BadChar}, nil
				}
				if s[index] == '=' {
					index = skipB64WS(s, index+1)
				} else {
					return decodeResult{read: read, bytes: bytes, syntErr: b64BadChar}, nil
				}
			}
			if index < length { // anything after the padding is illegal
				return decodeResult{read: read, bytes: bytes, syntErr: b64BadChar}, nil
			}
			dec, ok := decodeBase64Chunk(chunk, lastChunk == lcStrict)
			if !ok {
				return decodeResult{read: read, bytes: bytes, syntErr: b64PadBits}, nil
			}
			if overflow {
				return decodeResult{read: read, bytes: bytes}, nil
			}
			return decodeResult{read: length, bytes: append(bytes, dec...)}, nil
		}
		v := b64Value(c, url)
		if v < 0 {
			return decodeResult{read: read, bytes: bytes, syntErr: b64BadChar}, nil
		}
		// A chunk the target can't hold is still read to its end, which must be valid (as V8 does), but
		// its bytes and the characters after it are not taken.
		remaining := maxLen - len(bytes)
		if remaining == 0 || (remaining == 1 && len(chunk) == 2) || (remaining == 2 && len(chunk) == 3) {
			overflow = true
		}
		chunk = append(chunk, v)
		if len(chunk) == 4 {
			if overflow {
				return decodeResult{read: read, bytes: bytes}, nil
			}
			dec, _ := decodeBase64Chunk(chunk, false)
			bytes = append(bytes, dec...)
			chunk = chunk[:0]
			read = index
		}
	}
}

// utf16Length is the number of UTF-16 code units of the WTF-8 string s.
func utf16Length(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 0xF0:
			n += 2
		case c < 0x80 || c >= 0xC0:
			n++
		}
	}
	return n
}

// decodeHex implements the spec FromHex abstract op, reading the interrupt word once per pollBlock
// characters past the first block. s may be a view of the arena (strViewBE): nothing here allocates
// in it. Whitespace is not allowed; an input of an odd number of code units is an error before any
// byte is produced (so setFromHex writes nothing in that case).
func (vm *VM) decodeHex(s string, maxLen int) (decodeResult, error) {
	length := len(s)
	units := 0
	for lo := 0; lo < length; lo += pollBlock * 16 {
		if lo > 0 {
			if err := vm.pollSlow(); err != nil {
				return decodeResult{}, err
			}
		}
		units += utf16Length(s[lo:min(lo+pollBlock*16, length)])
	}
	if units%2 != 0 {
		return decodeResult{syntErr: hexBad}, nil
	}
	var bytes []byte
	read := 0
	for read+2 <= length && len(bytes) < maxLen {
		if read > 0 && read%pollBlock == 0 {
			if err := vm.pollSlow(); err != nil {
				return decodeResult{}, err
			}
		}
		hi, lo := hexValue(s[read]), hexValue(s[read+1])
		if hi < 0 || lo < 0 {
			return decodeResult{read: read, bytes: bytes, syntErr: hexBad}, nil
		}
		bytes = append(bytes, byte(hi<<4|lo))
		read += 2
	}
	return decodeResult{read: read, bytes: bytes}, nil
}

func base64Encoding(url, omitPad bool) *base64.Encoding {
	switch {
	case url && omitPad:
		return base64.RawURLEncoding
	case url:
		return base64.URLEncoding
	case omitPad:
		return base64.RawStdEncoding
	}
	return base64.StdEncoding
}

func (vm *VM) throwSyntax(msg string) error {
	return &ThrownError{Value: mustError(vm, "SyntaxError", msg)}
}

// thisUint8Array enforces ValidateUint8Array: the receiver must be a (kind == Uint8) typed array.
func (vm *VM) thisUint8Array(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if ta := vm.typedArrayParts(this.Ref()); ta != 0 {
			if vm.readU32(ta, value.TAKindOff) == value.TAUint8 {
				return ta, nil
			}
			return 0, vm.incompatibleReceiver(method, value.Undefined) // sic: V8 prints a typed array of another kind so
		}
	}
	return 0, vm.incompatibleReceiver(method, this)
}

// optionsObject implements GetOptionsObject: undefined → no options (0), object → its ref, else TypeError.
func (vm *VM) optionsObject(opts value.Value) (uint32, error) {
	if opts == value.Undefined {
		return 0, nil
	}
	if opts.IsObjectLike() {
		return opts.Ref(), nil
	}
	return 0, vm.throwType("invalid_argument") // sic: V8's
}

// getOptionString implements GetOption for a string-valued enum: undefined → fallback, and a
// non-String value (no ToString) or a string outside the allowed set is a TypeError.
func (vm *VM) getOptionString(objRef uint32, name string, allowed []string, fallback string) (string, error) {
	if objRef == 0 {
		return fallback, nil
	}
	v, err := vm.getMember(objRef, name)
	if err != nil {
		return "", err
	}
	if v == value.Undefined {
		return fallback, nil
	}
	if v.IsString() {
		s := vm.toString(v)
		for _, a := range allowed {
			if s == a {
				return s, nil
			}
		}
	}
	return "", vm.throwType("invalid option " + vm.NoSideEffectsToString(v))
}

func (vm *VM) getOptionBool(objRef uint32, name string) (bool, error) {
	if objRef == 0 {
		return false, nil
	}
	v, err := vm.getMember(objRef, name)
	if err != nil {
		return false, err
	}
	return vm.toBoolean(v), nil
}

// taByteSlice returns the typed array's live data window. Reloaded from the arena each call — never
// hold it across an allocation or user-code call.
func (vm *VM) taByteSlice(taCell uint32) []byte {
	ab := vm.objInternal(vm.readU32(taCell, value.TABufferOff))
	off := int(vm.readU32(taCell, value.TAOffsetOff))
	n := int(vm.taLength(taCell)) * int(taCodecs[vm.readU32(taCell, value.TAKindOff)].width)
	return vm.abData(ab)[off : off+n]
}

func (vm *VM) newUint8ArrayFromBytes(b []byte) (value.Value, error) {
	arr, err := vm.newTypedArray(value.TAUint8, uint32(len(b)))
	if err != nil {
		return value.Undefined, err
	}
	if len(b) > 0 {
		copy(vm.taByteSlice(vm.typedArrayParts(arr.Ref())), b)
	}
	return arr, nil
}

func (vm *VM) makeReadWritten(read, written int) (value.Value, error) {
	return vm.newResult(value.ResultReadWritten, value.Number(float64(read)), value.Number(float64(written)))
}

func hostU8FromBase64(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	str := arg(args, 0)
	if !str.IsString() { // checked before options (no toString, options untouched)
		return value.Undefined, vm.throwType(notInputString)
	}
	url, _, lastChunk, err := vm.base64Options(arg(args, 1), true)
	if err != nil {
		return value.Undefined, err
	}
	res, err := vm.decodeBase64(vm.strViewBE(str.Ref()), url, lastChunk, noMax)
	if err != nil {
		return value.Undefined, err
	}
	if res.syntErr != "" {
		return value.Undefined, vm.throwSyntax(res.syntErr)
	}
	return vm.newUint8ArrayFromBytes(res.bytes)
}

func hostU8FromHex(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	str := arg(args, 0)
	if !str.IsString() {
		return value.Undefined, vm.throwType(notInputString)
	}
	res, err := vm.decodeHex(vm.strViewBE(str.Ref()), noMax)
	if err != nil {
		return value.Undefined, err
	}
	if res.syntErr != "" {
		return value.Undefined, vm.throwSyntax(res.syntErr)
	}
	return vm.newUint8ArrayFromBytes(res.bytes)
}

func hostU8ToBase64(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ta, err := vm.thisUint8Array(this, "Uint8Array.prototype.toBase64")
	if err != nil {
		return value.Undefined, err
	}
	url, omitPad, _, err := vm.base64Options(arg(args, 0), false) // option getters may detach the buffer
	if err != nil {
		return value.Undefined, err
	}
	if vm.taOutOfBounds(ta) {
		return value.Undefined, vm.detachedOperation("Uint8Array.prototype.toBase64")
	}
	enc := base64Encoding(url, omitPad)
	if enc.EncodedLen(int(vm.taLength(ta))) > maxStringLength {
		return value.Undefined, vm.throwType("Invalid string length")
	}
	return vm.AllocString(enc.EncodeToString(vm.taByteSlice(ta)))
}

func hostU8ToHex(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ta, err := vm.thisUint8Array(this, "Uint8Array.prototype.toHex")
	if err != nil {
		return value.Undefined, err
	}
	if vm.taOutOfBounds(ta) {
		return value.Undefined, vm.detachedOperation("Uint8Array.prototype.toHex")
	}
	if 2*int(vm.taLength(ta)) > maxStringLength {
		return value.Undefined, vm.throwType("Invalid string length")
	}
	return vm.AllocString(hex.EncodeToString(vm.taByteSlice(ta)))
}

func hostU8SetFromBase64(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ta, err := vm.thisUint8Array(this, "Uint8Array.prototype.setFromBase64")
	if err != nil {
		return value.Undefined, err
	}
	// ValidateUint8Array(into, ~write~): an immutable backing buffer is refused BEFORE the argument
	// and option reads, so no user getter observes a doomed call and no byte is written.
	if vm.taImmutable(ta) {
		return value.Undefined, vm.throwType("Uint8Array.prototype.setFromBase64 called on a Uint8Array backed by an immutable ArrayBuffer")
	}
	str := arg(args, 0)
	if !str.IsString() {
		return value.Undefined, vm.throwType(notInputString)
	}
	url, _, lastChunk, err := vm.base64Options(arg(args, 1), true)
	if err != nil {
		return value.Undefined, err
	}
	if vm.taOutOfBounds(ta) { // after the option getters, which may have detached the buffer
		return value.Undefined, vm.detachedOperation("Uint8Array.prototype.setFromBase64")
	}
	res, err := vm.decodeBase64(vm.strViewBE(str.Ref()), url, lastChunk, int(vm.taLength(ta)))
	if err != nil {
		return value.Undefined, err
	}
	copy(vm.taByteSlice(ta), res.bytes) // write valid bytes even when ending on an error
	if res.syntErr != "" {
		return value.Undefined, vm.throwSyntax(res.syntErr)
	}
	return vm.makeReadWritten(res.read, len(res.bytes))
}

func hostU8SetFromHex(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ta, err := vm.thisUint8Array(this, "Uint8Array.prototype.setFromHex")
	if err != nil {
		return value.Undefined, err
	}
	// ValidateUint8Array(into, ~write~): an immutable backing buffer is refused BEFORE the argument
	// and option reads, so no user getter observes a doomed call and no byte is written.
	if vm.taImmutable(ta) {
		return value.Undefined, vm.throwType("Uint8Array.prototype.setFromHex called on a Uint8Array backed by an immutable ArrayBuffer")
	}
	str := arg(args, 0)
	if !str.IsString() {
		return value.Undefined, vm.throwType(notInputString)
	}
	if vm.taOutOfBounds(ta) {
		return value.Undefined, vm.detachedOperation("Uint8Array.prototype.setFromHex")
	}
	res, err := vm.decodeHex(vm.strViewBE(str.Ref()), int(vm.taLength(ta)))
	if err != nil {
		return value.Undefined, err
	}
	copy(vm.taByteSlice(ta), res.bytes)
	if res.syntErr != "" {
		return value.Undefined, vm.throwSyntax(res.syntErr)
	}
	return vm.makeReadWritten(res.read, len(res.bytes))
}

// base64Options reads the options of toBase64 (alphabet, omitPadding) or, when decode, of fromBase64
// and setFromBase64 (alphabet, lastChunkHandling), in the order the specification does; their
// getters may run code.
func (vm *VM) base64Options(opts value.Value, decode bool) (url, omitPad bool, lastChunk int, err error) {
	obj, err := vm.optionsObject(opts)
	if err != nil {
		return false, false, 0, err
	}
	alphabet, err := vm.getOptionString(obj, "alphabet", []string{"base64", "base64url"}, "base64")
	if err != nil {
		return false, false, 0, err
	}
	url = alphabet == "base64url"
	if decode {
		lch, err := vm.getOptionString(obj, "lastChunkHandling", []string{"loose", "strict", "stop-before-partial"}, "loose")
		return url, false, lchCode(lch), err
	}
	omitPad, err = vm.getOptionBool(obj, "omitPadding")
	return url, omitPad, 0, err
}

// base64OptionsWord is base64Options packed as a Number for a kernel: bit 0 the URL alphabet, bit 1
// omitPadding, bits 2 and 3 the lastChunkHandling.
func (vm *VM) base64OptionsWord(opts value.Value, decode bool) (value.Value, error) {
	url, omitPad, lastChunk, err := vm.base64Options(opts, decode)
	if err != nil {
		return value.Undefined, err
	}
	word := lastChunk << 2
	if url {
		word |= 1
	}
	if omitPad {
		word |= 2
	}
	return value.Number(float64(word)), nil
}

// u8FromBase64Word is Uint8Array.fromBase64 of string str with the options base64OptionsWord packed
// in word, which are not read again.
func (vm *VM) u8FromBase64Word(str value.Value, word int) (value.Value, error) {
	res, err := vm.decodeBase64(vm.toString(str), word&1 != 0, word>>2&3, noMax)
	if err != nil {
		return value.Undefined, err
	}
	if res.syntErr != "" {
		return value.Undefined, vm.throwSyntax(res.syntErr)
	}
	return vm.newUint8ArrayFromBytes(res.bytes)
}

func lchCode(s string) int {
	switch s {
	case "strict":
		return lcStrict
	case "stop-before-partial":
		return lcStopBeforePartial
	default:
		return lcLoose
	}
}
