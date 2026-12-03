// Package warpfile is the .warp code store: the serialized, on-disk form of a
// compiled *bytecode.Artifact.
//
// A .warp file is the *code* artifact and nothing else — never a heap snapshot,
// never a paused VM. It exists only so compiled code can be distributed or
// loaded ahead of time; the default path stays compile-and-run in process and
// nothing depends on serialization existing.
//
// Layout (all integers little-endian, matching the bytecode operand encoding):
//
//	magic[4]="WARP" | version u16 | flags u16 | secCount u16 | lang u16
//	directory: secCount × { id u16, _pad u16, offset u32, length u32 }
//	section payloads (referenced by directory offsets, absolute from file start)
//	crc32 u32   // IEEE checksum over every preceding byte
//
// Version is the container's compatibility lever: a decoder that meets an
// unknown version refuses the file rather than guessing. Pre-1.0 the format is
// frozen, so a layout change is a regen, not an epoch. New sections get new ids
// (the ids are append-only, with gaps reserved exactly like opcode numbers), so
// adding an optional section is backward-compatible and never bumps the
// version.
//
// Version moves only when the encoding does, not when what the bytecode means
// does, so every file also carries the fingerprint of the build that wrote it
// (secFingerprint; bytecode.BuildFingerprint): the opcode set, the tables bytecode
// operands index, the layout of Artifact and the compiler's generation. A
// decoder refuses a file whose fingerprint is missing or differs, with the same
// ErrUnknownVersion, and checks it before it decodes any other section, so a
// file from another build is reported as that and not as malformed.
//
// The lang field names the source language (bytecode.Lang: 0 JavaScript, 1 Python; docs/56). It is the
// authority over the file name's extension (.wjs, .wpy): the decoder refuses a file whose header and
// artifact disagree, and runs bytecode.Verify, so no op of the other language gets through.
//
// EncodeCode is a pure, deterministic function of the artifact and the build's
// fingerprint, so an encode → decode → encode round-trip is byte-identical and a
// built artifact is reproducible. The CRC is an integrity check, not a security
// boundary: the trust model is the same as any compiled binary (trusted
// producer). Decode is nonetheless hardened so that no crafted or truncated
// file can panic or read out of bounds — every length is validated against the
// bytes that remain before it is used, and a malformed file is reported as an
// error, not mis-decoded.
package warpfile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
	"reflect"
	"sort"
	"sync"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// Errors returned by DecodeCode. All are matchable with errors.Is.
var (
	// ErrBadMagic means the file does not start with the "WARP" magic.
	ErrBadMagic = errors.New("warpfile: bad magic")
	// ErrUnknownVersion means the version field names a format this build does
	// not know, or the file's bytecode fingerprint is missing or is not this
	// build's; the file is refused rather than guessed at. Wrapped with the
	// version number or the fingerprints.
	ErrUnknownVersion = errors.New("warpfile: unknown version")
	// ErrBadCRC means the trailing checksum does not match the body — the file
	// is corrupt or truncated mid-stream.
	ErrBadCRC = errors.New("warpfile: crc mismatch")
	// ErrMalformed is the single bucket for structural failures: a short or
	// truncated file, a length field that overruns the data, a missing
	// mandatory section, or a function body that does not lie on instruction
	// boundaries within Code.
	ErrMalformed = errors.New("warpfile: malformed artifact")
)

const (
	magicWARP    = "WARP"
	headerSize   = 12 // magic[4] + version[2] + flags[2] + secCount[2] + lang[2]
	dirEntrySize = 12 // id[2] + pad[2] + offset[4] + length[4]
	crcSize      = 4

	maxNameLen = 0xFFFF // the name length field is a u16
)

// Version is the format version this build writes and reads.
const Version uint16 = 16

// Section ids. Append-only and grouped, with gaps reserved for the sections
// later slices add — a value, once assigned, never changes, so an older decoder
// keeps reading the sections it knows and skips the ones it does not.
const (
	secCode      uint16 = 1
	secConstants uint16 = 2
	secFuncs     uint16 = 3
	secStrings   uint16 = 6 // string-literal pool; optional (absent when empty)
	secBigInts   uint16 = 7 // BigInt-literal pool (decimal/literal strings); optional
	secMeta      uint16 = 8 // every other Artifact field, structurally encoded (reflect.go)
	// secFingerprint is a u64: bytecode.BuildFingerprint of the build that wrote the file. Mandatory since
	// Version 4, and checked before any other section is decoded.
	secFingerprint uint16 = 9
	secWideConsts  uint16 = 10 // the constants past an operand's reach (WideConstants); optional
)

// EncodeCode serializes art into a .warp blob. It is a pure function of art and
// the build's fingerprint: every field is written positionally (no map
// iteration), constants are stored as their raw NaN-boxed bits, and nothing is
// canonicalized at encode time, so the result is deterministic and reproducible.
func EncodeCode(art *bytecode.Artifact) ([]byte, error) {
	for _, f := range art.Funcs {
		if len(f.Name) > maxNameLen {
			return nil, fmt.Errorf("warpfile: function name too long (%d bytes)", len(f.Name))
		}
	}

	payloads := [][]byte{
		fingerprintPayload(),
		encodeCodeSection(art.Code),
		encodeConstSection(art.Constants),
		encodeFuncSection(art.Funcs, art.Source),
		encodeMetaSection(art),
	}
	ids := []uint16{secFingerprint, secCode, secConstants, secFuncs, secMeta}
	// The string pool is optional: omitted when empty.
	if len(art.Strings) > 0 {
		payloads = append(payloads, encodeStringSection(art.Strings))
		ids = append(ids, secStrings)
	}
	// The BigInt-literal pool, likewise optional, reuses the string-section codec (it is []string).
	if len(art.BigInts) > 0 {
		payloads = append(payloads, encodeStringSection(art.BigInts))
		ids = append(ids, secBigInts)
	}
	if len(art.WideConstants) > 0 {
		payloads = append(payloads, encodeConstSection(art.WideConstants))
		ids = append(ids, secWideConsts)
	}

	dirSize := len(payloads) * dirEntrySize
	total := headerSize + dirSize + crcSize
	for _, p := range payloads {
		total += len(p)
	}

	out := make([]byte, 0, total)
	out = append(out, magicWARP...)
	out = binary.LittleEndian.AppendUint16(out, Version)
	out = binary.LittleEndian.AppendUint16(out, 0) // flags
	out = binary.LittleEndian.AppendUint16(out, uint16(len(payloads)))
	out = binary.LittleEndian.AppendUint16(out, uint16(art.Lang))

	off := headerSize + dirSize
	for i, p := range payloads {
		out = binary.LittleEndian.AppendUint16(out, ids[i])
		out = binary.LittleEndian.AppendUint16(out, 0) // pad
		out = binary.LittleEndian.AppendUint32(out, uint32(off))
		out = binary.LittleEndian.AppendUint32(out, uint32(len(p)))
		off += len(p)
	}
	for _, p := range payloads {
		out = append(out, p...)
	}
	out = binary.LittleEndian.AppendUint32(out, crc32.ChecksumIEEE(out))
	return out, nil
}

// encodeCodeSection writes the bytecode as shapes from a table and the operands they name: the code's
// length (0 for none), the table (its length, then each shape's first word and operand byte), then per
// instruction an index into the table (codeEscape: the shape follows) and its non-zero operands, each a
// uvarint, and last the bytes past the final whole instruction. A shape is an instruction's first word
// (its opcode and a branch target's high bits) and which of its three operands are non-zero; the table
// holds the most used first. About three bytes an instruction, against the eight it takes in memory.
func encodeCodeSection(code []byte) []byte {
	if len(code) == 0 {
		return []byte{0}
	}
	n := len(code) / bytecode.InstrSize
	counts := map[codeShape]int{}
	for i := range n {
		counts[codeShapeAt(code[i*bytecode.InstrSize:])]++
	}
	table := make([]codeShape, 0, len(counts))
	for s := range counts {
		table = append(table, s)
	}
	sort.Slice(table, func(i, j int) bool {
		a, b := table[i], table[j]
		if counts[a] != counts[b] {
			return counts[a] > counts[b]
		}
		return a.word < b.word || a.word == b.word && a.operands < b.operands
	})
	table = table[:min(len(table), codeEscape)]
	index := make(map[codeShape]byte, len(table))
	out := binary.AppendUvarint(make([]byte, 0, 4*n), uint64(len(code)))
	out = binary.AppendUvarint(out, uint64(len(table)))
	for i, s := range table {
		index[s] = byte(i)
		out = binary.LittleEndian.AppendUint16(out, s.word)
		out = append(out, s.operands)
	}
	for i := range n {
		w := code[i*bytecode.InstrSize:]
		s := codeShapeAt(w)
		if k, ok := index[s]; ok {
			out = append(out, k)
		} else {
			out = append(out, codeEscape)
			out = binary.LittleEndian.AppendUint16(out, s.word)
			out = append(out, s.operands)
		}
		for f := range 3 {
			if x := binary.LittleEndian.Uint16(w[2+2*f:]); x != 0 {
				out = binary.AppendUvarint(out, uint64(x))
			}
		}
	}
	return append(out, code[n*bytecode.InstrSize:]...)
}

// codeEscape is the index byte of an instruction whose shape is not in the table, which holds at most
// codeEscape shapes.
const codeEscape = 0xFF

type codeShape struct {
	word     uint16
	operands byte // bit f: operand f is non-zero
}

func codeShapeAt(w []byte) codeShape {
	s := codeShape{word: binary.LittleEndian.Uint16(w)}
	for f := range 3 {
		if binary.LittleEndian.Uint16(w[2+2*f:]) != 0 {
			s.operands |= 1 << f
		}
	}
	return s
}

// encodeConstSection: count u32 then each constant as two u64 words — the value's
// (kind, payload) pair, word 0 then word 1.
func encodeConstSection(consts []value.Value) []byte {
	out := make([]byte, 0, 4+len(consts)*16)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(consts)))
	for _, v := range consts {
		out = binary.LittleEndian.AppendUint64(out, v.Kind)
		out = binary.LittleEndian.AppendUint64(out, v.Payload)
	}
	return out
}

// encodeStringSection: count u32 then each string as len u32 + raw bytes.
func encodeStringSection(strs []string) []byte {
	out := binary.LittleEndian.AppendUint32(nil, uint32(len(strs)))
	for _, s := range strs {
		out = binary.LittleEndian.AppendUint32(out, uint32(len(s)))
		out = append(out, s...)
	}
	return out
}

// encodeFuncSection: the FuncProto slice, structurally, then each function's [[SourceText]] as a
// reference into the program text (Artifact.Source, in the meta section): offset+2 and length; 1 and
// the text before and after the program for a wrapper's (a CommonJS module function's is the whole
// program inside its header); or 0 for a text kept in the function. A function's text is a slice of
// the program's, nested functions' of their parents', so stored whole they add up to several times
// the program.
func encodeFuncSection(funcs []bytecode.FuncProto, source string) []byte {
	var stored []bytecode.FuncProto
	if funcs != nil {
		stored = make([]bytecode.FuncProto, len(funcs))
	}
	refs := make([]uint64, len(funcs))
	wraps := make([][2]string, len(funcs))
	for i, f := range funcs {
		if off, ok := sourceOffset(f.SourceText, source); ok {
			refs[i] = uint64(off) + 2
			f.SourceText = ""
		} else if pre, post, ok := sourceWrap(f.SourceText, source); ok {
			refs[i], wraps[i] = 1, [2]string{pre, post}
			f.SourceText = ""
		}
		stored[i] = f
	}
	out := encodeValue(nil, reflect.ValueOf(stored))
	for i, ref := range refs {
		out = binary.AppendUvarint(out, ref)
		switch {
		case ref == 1:
			out = encodeValue(out, reflect.ValueOf(wraps[i]))
		case ref != 0:
			out = binary.AppendUvarint(out, uint64(len(funcs[i].SourceText)))
		}
	}
	return out
}

// encodeMetaSection encodes art without the fields that have a section of their own.
func encodeMetaSection(art *bytecode.Artifact) []byte {
	m := *art
	m.Code, m.Constants, m.WideConstants, m.Funcs, m.Strings, m.BigInts = nil, nil, nil, nil, nil, nil
	return encodeValue(nil, reflect.ValueOf(&m).Elem())
}

// DecodeCode parses a .warp blob back into an Artifact. It validates in the
// order magic → version → CRC → fingerprint before trusting any length field or
// decoding any section, so a corrupt directory can never drive an out-of-bounds
// read and a file from another build is refused as that. Unknown sections are
// skipped for forward compatibility; the three mandatory sections (code,
// constants, funcs) must all be present.
func DecodeCode(data []byte) (*bytecode.Artifact, error) { return decodeCode(data, true) }

// DecodeCompiled is DecodeCode without bytecode.Verify, for bytes whose holder proves this build's
// compiler produced them (a sealed unit of a unit cache). Any other bytes go through DecodeCode.
func DecodeCompiled(data []byte) (*bytecode.Artifact, error) { return decodeCode(data, false) }

func decodeCode(data []byte, verify bool) (*bytecode.Artifact, error) {
	if len(data) < headerSize+crcSize {
		return nil, ErrMalformed
	}
	if string(data[:4]) != magicWARP {
		return nil, ErrBadMagic
	}
	if ver := binary.LittleEndian.Uint16(data[4:6]); ver != Version {
		return nil, fmt.Errorf("%w: %d", ErrUnknownVersion, ver)
	}
	body := data[:len(data)-crcSize]
	if crc32.ChecksumIEEE(body) != binary.LittleEndian.Uint32(data[len(data)-crcSize:]) {
		return nil, ErrBadCRC
	}

	secCount := int(binary.LittleEndian.Uint16(body[8:10])) // body holds at least the header
	lang := bytecode.Lang(binary.LittleEndian.Uint16(body[10:12]))
	if lang != bytecode.LangJS && lang != bytecode.LangPy {
		return nil, fmt.Errorf("%w: language %d", ErrMalformed, lang)
	}
	if err := checkFingerprint(body, secCount); err != nil {
		return nil, err
	}

	// Walk the directory. Section payloads are sliced from body (which excludes
	// the CRC trailer) by their absolute offset, each bounds-checked first.
	var (
		art                                              bytecode.Artifact
		haveFingerprint, haveCode, haveConsts, haveFuncs bool
		haveStrings, haveBigInts, haveWide               bool
		meta                                             []byte
		sourceRefs                                       []sourceRef
	)
	for i := range secCount {
		id, payload, err := dirEntry(body, i)
		if err != nil {
			return nil, err
		}

		switch id {
		case secFingerprint:
			if haveFingerprint {
				return nil, ErrMalformed
			}
			haveFingerprint = true // its value was checked before the walk
		case secCode:
			if haveCode {
				return nil, ErrMalformed
			}
			if art.Code, err = decodeCodeSection(payload); err != nil {
				return nil, err
			}
			haveCode = true
		case secConstants:
			if haveConsts {
				return nil, ErrMalformed
			}
			if art.Constants, err = decodeConstSection(payload); err != nil {
				return nil, err
			}
			haveConsts = true
		case secFuncs:
			if haveFuncs {
				return nil, ErrMalformed
			}
			if art.Funcs, sourceRefs, err = decodeFuncSection(payload); err != nil {
				return nil, err
			}
			haveFuncs = true
		case secStrings:
			if haveStrings {
				return nil, ErrMalformed
			}
			if art.Strings, err = decodeStringSection(payload); err != nil {
				return nil, err
			}
			haveStrings = true
		case secBigInts:
			if haveBigInts {
				return nil, ErrMalformed
			}
			if art.BigInts, err = decodeStringSection(payload); err != nil {
				return nil, err
			}
			haveBigInts = true
		case secWideConsts:
			if haveWide {
				return nil, ErrMalformed
			}
			if art.WideConstants, err = decodeConstSection(payload); err != nil {
				return nil, err
			}
			haveWide = true
		case secMeta:
			if meta != nil {
				return nil, ErrMalformed
			}
			meta = payload
			if meta == nil {
				meta = []byte{}
			}
		default:
			// Unknown section from a newer producer: skip it.
		}
	}
	if !haveCode || !haveConsts || !haveFuncs {
		return nil, ErrMalformed
	}

	if meta != nil {
		if err := decodeMetaSection(meta, &art); err != nil {
			return nil, err
		}
	}
	source, err := resolveSourceText(art.Funcs, sourceRefs, art.Source)
	if err != nil {
		return nil, err
	}
	art.Source = source

	// Structural check: every function body must lie within Code on instruction
	// boundaries. This protects every downstream consumer (the VM, Disassemble)
	// from a body range that would index mid-instruction or past the end.
	for _, f := range art.Funcs {
		if uint64(f.Entry)+uint64(f.Length) > uint64(len(art.Code)) {
			return nil, ErrMalformed
		}
		if f.Entry%bytecode.InstrSize != 0 || f.Length%bytecode.InstrSize != 0 {
			return nil, ErrMalformed
		}
	}
	if art.Lang != lang {
		return nil, fmt.Errorf("%w: header language %v, artifact %v", ErrMalformed, lang, art.Lang)
	}
	if verify {
		if err := bytecode.Verify(&art); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrMalformed, err)
		}
	}
	return &art, nil
}

var (
	fingerprintOnce sync.Once
	fingerprintWord [8]byte
)

// fingerprintPayload is the fingerprint section's body: bytecode.BuildFingerprint, little-endian. It is
// built once, so a Marshal allocates nothing for it, and it is only ever read after that.
func fingerprintPayload() []byte {
	fingerprintOnce.Do(func() { binary.LittleEndian.PutUint64(fingerprintWord[:], bytecode.BuildFingerprint()) })
	return fingerprintWord[:]
}

// dirEntry reads directory entry i of body: its section id and the payload it names. Both the
// entry and the payload it points at are bounds-checked against body.
func dirEntry(body []byte, i int) (id uint16, payload []byte, err error) {
	base := headerSize + i*dirEntrySize
	if base+dirEntrySize > len(body) {
		return 0, nil, ErrMalformed
	}
	e := body[base : base+dirEntrySize]
	off, ln := uint64(binary.LittleEndian.Uint32(e[4:])), uint64(binary.LittleEndian.Uint32(e[8:]))
	if off+ln > uint64(len(body)) {
		return 0, nil, ErrMalformed
	}
	return binary.LittleEndian.Uint16(e), body[off : off+ln], nil
}

// checkFingerprint refuses a file whose fingerprint section is missing or is not this build's,
// before any other section is decoded, so a file from another build matches ErrUnknownVersion
// even when its other sections would no longer decode.
func checkFingerprint(body []byte, secCount int) error {
	found := false
	for i := range secCount {
		id, payload, err := dirEntry(body, i)
		if err != nil {
			return err
		}
		if id != secFingerprint {
			continue
		}
		if len(payload) != len(fingerprintWord) {
			return ErrMalformed
		}
		if !bytes.Equal(payload, fingerprintPayload()) {
			return fmt.Errorf("%w: bytecode fingerprint %016x, this build's is %016x",
				ErrUnknownVersion, binary.LittleEndian.Uint64(payload), bytecode.BuildFingerprint())
		}
		found = true
	}
	if !found {
		return fmt.Errorf("%w: no bytecode fingerprint", ErrUnknownVersion)
	}
	return nil
}

// decodeCodeSection rebuilds the bytecode encodeCodeSection wrote. Every count is checked against
// what remains before anything is allocated, and an operand past 16 bits is refused.
func decodeCodeSection(payload []byte) ([]byte, error) {
	r := &valueReader{b: payload}
	size, err := r.uvarint()
	if err != nil {
		return nil, err
	}
	if size == 0 {
		if len(r.b) != 0 {
			return nil, ErrMalformed
		}
		return nil, nil
	}
	n := size / bytecode.InstrSize
	if n > uint64(len(r.b)) { // every instruction takes at least its index byte
		return nil, ErrMalformed
	}
	nt, err := r.uvarint()
	if err != nil || nt > codeEscape || nt > uint64(len(r.b))/3 {
		return nil, ErrMalformed
	}
	shapeAt := func() (codeShape, error) {
		if len(r.b) < 3 || r.b[2] > 7 {
			return codeShape{}, ErrMalformed
		}
		s := codeShape{word: binary.LittleEndian.Uint16(r.b), operands: r.b[2]}
		r.b = r.b[3:]
		return s, nil
	}
	table := make([]codeShape, nt)
	for i := range table {
		if table[i], err = shapeAt(); err != nil {
			return nil, err
		}
	}
	code := make([]byte, size)
	for i := range n {
		if len(r.b) == 0 {
			return nil, ErrMalformed
		}
		k := r.b[0]
		r.b = r.b[1:]
		var s codeShape
		switch {
		case uint64(k) < nt:
			s = table[k]
		case k == codeEscape:
			if s, err = shapeAt(); err != nil {
				return nil, err
			}
		default:
			return nil, ErrMalformed
		}
		w := code[i*bytecode.InstrSize:]
		binary.LittleEndian.PutUint16(w, s.word)
		for f := range 3 {
			if s.operands&(1<<f) == 0 {
				continue
			}
			x, err := r.uvarint()
			if err != nil || x == 0 || x > math.MaxUint16 {
				return nil, ErrMalformed
			}
			binary.LittleEndian.PutUint16(w[2+2*f:], uint16(x))
		}
	}
	tail := int(size % bytecode.InstrSize)
	if len(r.b) != tail {
		return nil, ErrMalformed
	}
	copy(code[n*bytecode.InstrSize:], r.b)
	return code, nil
}

// decodeConstSection reads count u32 then count two-word (kind, payload) values.
// Validating the whole run with one bytes call (before make) means an oversized
// count is refused without allocating, and the fill loop needs no per-element check.
func decodeConstSection(payload []byte) ([]value.Value, error) {
	r := &reader{b: payload}
	n, err := r.u32()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	raw, err := r.bytes(int(n) * 16) // int is 64-bit on every target, so no overflow
	if err != nil {
		return nil, err
	}
	consts := make([]value.Value, n)
	for i := range consts {
		consts[i] = value.Value{
			Kind:    binary.LittleEndian.Uint64(raw[i*16:]),
			Payload: binary.LittleEndian.Uint64(raw[i*16+8:]),
		}
	}
	return consts, nil
}

// decodeFuncSection reads the function table and its [[SourceText]] references (encodeFuncSection),
// which resolveSourceText applies once the program text is decoded.
func decodeFuncSection(payload []byte) ([]bytecode.FuncProto, []sourceRef, error) {
	var funcs []bytecode.FuncProto
	r := &valueReader{b: payload}
	if err := r.decode(reflect.ValueOf(&funcs).Elem()); err != nil {
		return nil, nil, err
	}
	refs := make([]sourceRef, len(funcs))
	for i := range refs {
		ref, err := r.uvarint()
		if err != nil {
			return nil, nil, err
		}
		switch {
		case ref == 1:
			if err := r.decode(reflect.ValueOf(&refs[i].wrap).Elem()); err != nil {
				return nil, nil, err
			}
		case ref != 0:
			n, err := r.uvarint()
			if err != nil {
				return nil, nil, err
			}
			refs[i].off, refs[i].n = ref, n
		}
		refs[i].kind = min(ref, 2)
	}
	if len(r.b) != 0 {
		return nil, nil, ErrMalformed
	}
	return funcs, refs, nil
}

// sourceRef is one function's [[SourceText]] as the Funcs section stores it (encodeFuncSection).
type sourceRef struct {
	kind   uint64 // 0 kept in the function, 1 a wrapper of the program, 2 a slice of it
	off, n uint64
	wrap   [2]string
}

// resolveSourceText gives each function its [[SourceText]] from the program text, and returns the
// program text to keep: a slice of the first wrapper's text, so the wrapper and the program share
// one copy in memory as they did when compiled.
func resolveSourceText(funcs []bytecode.FuncProto, refs []sourceRef, source string) (string, error) {
	var whole, pre, post string
	for i, ref := range refs {
		if ref.kind != 1 {
			continue
		}
		if whole == "" || ref.wrap != [2]string{pre, post} {
			pre, post = ref.wrap[0], ref.wrap[1]
			whole = pre + source + post
			source = whole[len(pre) : len(pre)+len(source)]
		}
		funcs[i].SourceText = whole
	}
	for i, ref := range refs {
		if ref.kind != 2 {
			continue
		}
		off := ref.off - 2
		if off > uint64(len(source)) || ref.n > uint64(len(source))-off {
			return "", ErrMalformed
		}
		funcs[i].SourceText = source[off : off+ref.n]
	}
	return source, nil
}

func decodeMetaSection(payload []byte, art *bytecode.Artifact) error {
	m := *art
	r := &valueReader{b: payload}
	if err := r.decode(reflect.ValueOf(&m).Elem()); err != nil {
		return err
	}
	if len(r.b) != 0 {
		return ErrMalformed
	}
	m.Code, m.Constants, m.WideConstants, m.Funcs, m.Strings, m.BigInts = art.Code, art.Constants, art.WideConstants, art.Funcs, art.Strings, art.BigInts
	*art = m
	return nil
}

// decodeStringSection reads count u32 then count {len u32, bytes} records. The
// count is bounded by the minimum record size (4 bytes, an empty string) before
// allocating, and each length is bounds-checked by the bytes call. string(b)
// copies, so a returned string never aliases the input buffer.
func decodeStringSection(payload []byte) ([]string, error) {
	r := &reader{b: payload}
	n, err := r.u32()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	if uint64(n)*4 > uint64(r.remaining()) {
		return nil, ErrMalformed
	}
	strs := make([]string, n)
	for i := range strs {
		ln, err := r.u32()
		if err != nil {
			return nil, err
		}
		b, err := r.bytes(int(ln))
		if err != nil {
			return nil, err
		}
		strs[i] = string(b)
	}
	return strs, nil
}

// reader is a cursor over a byte slice. Every accessor bounds-checks against the
// bytes that remain and returns ErrMalformed instead of panicking, so it is the
// single choke point that makes decode safe on truncated or crafted input.
type reader struct {
	b   []byte
	pos int
}

func (r *reader) remaining() int { return len(r.b) - r.pos }

func (r *reader) bytes(n int) ([]byte, error) {
	if n < 0 || n > r.remaining() {
		return nil, ErrMalformed
	}
	s := r.b[r.pos : r.pos+n]
	r.pos += n
	return s, nil
}

func (r *reader) u16() (uint16, error) {
	s, err := r.bytes(2)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint16(s), nil
}

func (r *reader) u32() (uint32, error) {
	s, err := r.bytes(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(s), nil
}
