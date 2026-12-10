package warpfile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// ── helpers ──────────────────────────────────────────────────────────────────

// compileSrc drives parser → compiler and returns the artifact, failing on any
// error along the way.
func compileSrc(t *testing.T, src string) *bytecode.Artifact {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse(%q): %v", src, err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile(%q): %v", src, err)
	}
	return art
}

// retCode is a one-instruction body (RETURN r0), the minimal valid Code for a
// hand-built artifact.
func retCode() []byte {
	code := make([]byte, bytecode.InstrSize)
	bytecode.EncodeInto(code, bytecode.OpReturn, 0, 0, 0)
	return code
}

// setCRC recomputes and writes the trailing checksum after a test has mutated
// the body, so the mutation is exercised against a CRC-valid file.
func setCRC(data []byte) {
	binary.LittleEndian.PutUint32(data[len(data)-crcSize:], crc32.ChecksumIEEE(data[:len(data)-crcSize]))
}

// dirEntryBase returns the byte index of the directory entry for section id, or
// -1 if absent.
func dirEntryBase(data []byte, id uint16) int {
	secCount := int(binary.LittleEndian.Uint16(data[8:10]))
	for i := range secCount {
		base := headerSize + i*dirEntrySize
		if binary.LittleEndian.Uint16(data[base:]) == id {
			return base
		}
	}
	return -1
}

// sectionOffset returns the absolute offset of section id's payload.
func sectionOffset(data []byte, id uint16) int {
	base := dirEntryBase(data, id)
	if base < 0 {
		return -1
	}
	return int(binary.LittleEndian.Uint32(data[base+4:]))
}

// ── reader ───────────────────────────────────────────────────────────────────

func TestReaderBoundsNeverPanics(t *testing.T) {
	r := &reader{b: []byte{0x01, 0x02, 0x03}} // 3 bytes
	if _, err := r.u32(); !errors.Is(err, ErrMalformed) {
		t.Fatalf("u32 on 3 bytes: err = %v, want ErrMalformed", err)
	}
	if v, err := r.u16(); err != nil || v != 0x0201 {
		t.Fatalf("u16 = %#x, %v, want 0x0201, nil", v, err)
	}
	if _, err := r.u16(); !errors.Is(err, ErrMalformed) {
		t.Fatalf("u16 with 1 byte left: err = %v, want ErrMalformed", err)
	}
	if _, err := r.bytes(-1); !errors.Is(err, ErrMalformed) {
		t.Fatalf("bytes(-1): err = %v, want ErrMalformed", err)
	}
}

// ── round-trip (the gate) ──────────────────────────────────────────────────────

func TestRoundTripByteIdentical(t *testing.T) {
	for _, src := range []string{
		"", "1", "-5", "1 + 2 * 3", "10 - 4 / 2", "7 % 3", "1; 2 + 3",
		`"foo" + "bar"`, `"x" + "x"`, // the string pool must round-trip too
	} {
		art := compileSrc(t, src)

		blob1, err := EncodeCode(art)
		if err != nil {
			t.Fatalf("encode(%q): %v", src, err)
		}
		art2, err := DecodeCode(blob1)
		if err != nil {
			t.Fatalf("decode(%q): %v", src, err)
		}
		blob2, err := EncodeCode(art2)
		if err != nil {
			t.Fatalf("re-encode(%q): %v", src, err)
		}
		if !reflect.DeepEqual(blob1, blob2) {
			t.Fatalf("encode→decode→encode not byte-identical for %q", src)
		}
		if !reflect.DeepEqual(art, art2) {
			t.Fatalf("decoded artifact differs from original for %q:\n got %+v\nwant %+v", src, art2, art)
		}
	}
}

// ── string pool ──────────────────────────────────────────────────────────────

// The string pool survives a round-trip, and the constants stay StringConst
// placeholders (the loader, not the codec, resolves them to heap strings).
// The fixture is a pair of PROPERTY names, since constant folding collapses `"foo" + "bar"`. The
// assertion is round-trip fidelity (decoded == original) with a length check so a codec that dropped
// the section cannot pass with both sides empty.
func TestStringSectionRoundTrip(t *testing.T) {
	art := compileSrc(t, `({}).foo; ({}).bar;`)
	blob, err := EncodeCode(art)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := DecodeCode(blob)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(art.Strings) < 2 {
		t.Fatalf("fixture no longer produces a multi-entry pool (%q) — it cannot test the section", art.Strings)
	}
	if !reflect.DeepEqual(got.Strings, art.Strings) {
		t.Fatalf("Strings = %q, want %q", got.Strings, art.Strings)
	}
	for i, k := range got.Constants {
		if !k.IsStringConst() {
			t.Fatalf("const %d = %v, want a StringConst", i, k)
		}
	}
}

// A string-free program emits no string section (no Strings field set on decode).
func TestNoStringSectionWhenEmpty(t *testing.T) {
	blob, err := EncodeCode(compileSrc(t, "1 + 2"))
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := DecodeCode(blob)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Strings != nil {
		t.Fatalf("Strings = %q, want nil for a string-free program", got.Strings)
	}
}

// A string section whose record length overruns the remaining bytes is refused,
// not mis-decoded or panicked.
func TestStringSectionMalformed(t *testing.T) {
	// count=1, then a declared length of 0xffff with no content bytes following.
	payload := []byte{1, 0, 0, 0, 0xff, 0xff, 0, 0}
	if _, err := decodeStringSection(payload); !errors.Is(err, ErrMalformed) {
		t.Fatalf("decodeStringSection(truncated) = %v, want ErrMalformed", err)
	}
}

// ── value preservation ──────────────────────────────────────────────────────────

func TestValuePreservation(t *testing.T) {
	consts := []value.Value{
		value.Number(0),
		value.Number(math.Copysign(0, -1)), // -0.0 (distinct bits from +0.0)
		value.Number(1),
		value.Number(-5),
		value.Number(3.141592653589793),
		value.Number(math.Inf(1)),
		value.Number(math.Inf(-1)),
		value.Number(math.NaN()), // canonicalized at construction
		value.Number(math.MaxFloat64),
		value.Number(math.SmallestNonzeroFloat64),
		value.Undefined,
		value.Null,
		value.True,
		value.False,
	}
	art := &bytecode.Artifact{
		Code:      retCode(),
		Constants: consts,
		Funcs:     []bytecode.FuncProto{{Name: "<main>", NumRegs: 1, Entry: 0, Length: bytecode.InstrSize}},
	}

	blob, err := EncodeCode(art)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := DecodeCode(blob)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Constants) != len(consts) {
		t.Fatalf("got %d constants, want %d", len(got.Constants), len(consts))
	}
	for i, want := range consts {
		if got.Constants[i] != want {
			t.Errorf("const[%d] = {%d,%#x}, want {%d,%#x}", i, got.Constants[i].Kind, got.Constants[i].Payload, want.Kind, want.Payload)
		}
	}
}

// ── refusal paths ──────────────────────────────────────────────────────────────

func TestBadMagicRefused(t *testing.T) {
	blob, _ := EncodeCode(compileSrc(t, "1"))
	blob[0] = 'X'
	if _, err := DecodeCode(blob); !errors.Is(err, ErrBadMagic) {
		t.Fatalf("bad magic: err = %v, want ErrBadMagic", err)
	}
}

func TestUnknownVersionRefused(t *testing.T) {
	blob, _ := EncodeCode(compileSrc(t, "1"))
	binary.LittleEndian.PutUint16(blob[4:6], Version+1)
	setCRC(blob) // make it a CRC-valid file so we're testing version, not CRC
	if _, err := DecodeCode(blob); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("unknown version: err = %v, want ErrUnknownVersion", err)
	}
}

// TestLanguageHeader pins the header's language field: it travels with the artifact, a file whose
// header and artifact disagree is refused, and so is one carrying an op of the other language.
func TestLanguageHeader(t *testing.T) {
	var e bytecode.Emitter
	e.Emit(bytecode.OpLoadConst, 0, 0, 0)
	e.Emit(bytecode.OpReturn, 0, 0, 0)
	py := &bytecode.Artifact{Lang: bytecode.LangPy, Code: e.Code(), Constants: []value.Value{value.Null},
		Funcs:   []bytecode.FuncProto{{Name: "<module>", NumRegs: 1, Length: uint32(len(e.Code()))}},
		PyFuncs: make([]bytecode.PyFunc, 1)}
	blob, err := EncodeCode(py)
	if err != nil {
		t.Fatal(err)
	}
	if got := bytecode.Lang(binary.LittleEndian.Uint16(blob[10:12])); got != bytecode.LangPy {
		t.Fatalf("header language %v, want py", got)
	}
	back, err := DecodeCode(blob)
	if err != nil || back.Lang != bytecode.LangPy {
		t.Fatalf("decode: %v, language %v", err, back.Lang)
	}

	binary.LittleEndian.PutUint16(blob[10:12], uint16(bytecode.LangJS))
	setCRC(blob)
	if _, err := DecodeCode(blob); !errors.Is(err, ErrMalformed) {
		t.Errorf("header js over a py artifact: err = %v, want ErrMalformed", err)
	}
	binary.LittleEndian.PutUint16(blob[10:12], 7)
	setCRC(blob)
	if _, err := DecodeCode(blob); !errors.Is(err, ErrMalformed) {
		t.Errorf("unknown language: err = %v, want ErrMalformed", err)
	}

	bad := *py
	bad.Code = append([]byte(nil), py.Code...)
	bytecode.EncodeInto(bad.Code, bytecode.OpAdd, 0, 0, 0)
	if blob, err = EncodeCode(&bad); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeCode(blob); !errors.Is(err, ErrMalformed) {
		t.Errorf("js op in a py file: err = %v, want ErrMalformed", err)
	}
}

// TestFingerprintRefused covers every way the fingerprint section can fail to vouch for the file.
// Each mutation runs on a CRC-valid blob, so the refusal is the fingerprint check and not the CRC.
func TestFingerprintRefused(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(b []byte)
		want    error
		message string
	}{
		{"differs", func(b []byte) { b[sectionOffset(b, secFingerprint)] ^= 1 }, ErrUnknownVersion, "bytecode fingerprint"},
		{"missing", func(b []byte) { binary.LittleEndian.PutUint16(b[dirEntryBase(b, secFingerprint):], 99) }, ErrUnknownVersion, "no bytecode fingerprint"},
		{"wrong size", func(b []byte) { binary.LittleEndian.PutUint32(b[dirEntryBase(b, secFingerprint)+8:], 4) }, ErrMalformed, ""},
		{"duplicated", func(b []byte) { binary.LittleEndian.PutUint16(b[dirEntryBase(b, secCode):], secFingerprint) }, ErrMalformed, ""},
		// The version error outranks a structural one: a file whose other sections no longer decode
		// must still be reported as written by another build.
		{"outranks a malformed section", func(b []byte) {
			b[sectionOffset(b, secFingerprint)] ^= 1
			binary.LittleEndian.PutUint32(b[sectionOffset(b, secFuncs):], 0xFFFFFFFF)
		}, ErrUnknownVersion, "bytecode fingerprint"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			blob, _ := EncodeCode(compileSrc(t, "1 + 2"))
			tc.mutate(blob)
			setCRC(blob)
			_, err := DecodeCode(blob)
			if !errors.Is(err, tc.want) || !strings.Contains(fmt.Sprint(err), tc.message) {
				t.Fatalf("err = %v, want %v mentioning %q", err, tc.want, tc.message)
			}
		})
	}
}

// TestFingerprintSectionIsThisBuilds pins what EncodeCode writes: bytecode.BuildFingerprint, in a section
// that precedes the rest of the directory.
func TestFingerprintSectionIsThisBuilds(t *testing.T) {
	blob, _ := EncodeCode(compileSrc(t, "1 + 2"))
	base := dirEntryBase(blob, secFingerprint)
	if base != headerSize {
		t.Fatalf("fingerprint directory entry at %d, want %d (first)", base, headerSize)
	}
	off := sectionOffset(blob, secFingerprint)
	if got := binary.LittleEndian.Uint64(blob[off:]); got != bytecode.BuildFingerprint() {
		t.Fatalf("fingerprint section = %016x, want bytecode.BuildFingerprint() = %016x", got, bytecode.BuildFingerprint())
	}
}

func TestBadCRCRefused(t *testing.T) {
	blob, _ := EncodeCode(compileSrc(t, "1"))
	blob[len(blob)-crcSize-1] ^= 0xFF // flip the last payload byte, leave CRC stale
	if _, err := DecodeCode(blob); !errors.Is(err, ErrBadCRC) {
		t.Fatalf("bad crc: err = %v, want ErrBadCRC", err)
	}
}

// ── bounds safety on hostile input ──────────────────────────────────────────────

func TestTruncationNeverPanics(t *testing.T) {
	blob, _ := EncodeCode(compileSrc(t, "1 + 2 * 3"))
	for n := range len(blob) {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("DecodeCode(blob[:%d]) panicked: %v", n, r)
				}
			}()
			if _, err := DecodeCode(blob[:n]); err == nil {
				t.Fatalf("DecodeCode(blob[:%d]) = nil error, want refusal", n)
			}
		}()
	}
}

// TestMalformedRefused mutates a CRC-valid blob in every structurally-invalid
// way the decoder must reject, and asserts each is refused as ErrMalformed
// without panicking. Each mutation runs on a fresh blob and the CRC is refreshed
// after, so the test exercises the structural checks rather than the CRC check.
func TestMalformedRefused(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(b []byte)
	}{
		// Directory-level corruption.
		{"inflated section count", func(b []byte) { binary.LittleEndian.PutUint16(b[8:10], 0xFFFF) }},
		{"section length overruns file", func(b []byte) {
			binary.LittleEndian.PutUint32(b[dirEntryBase(b, secConstants)+8:], 0xFFFFFFFF)
		}},
		// A section sliced down below its own count/length prefix.
		{"code section under 4 bytes", func(b []byte) { binary.LittleEndian.PutUint32(b[dirEntryBase(b, secCode)+8:], 2) }},
		{"const section under 4 bytes", func(b []byte) { binary.LittleEndian.PutUint32(b[dirEntryBase(b, secConstants)+8:], 2) }},
		{"funcs section under 4 bytes", func(b []byte) { binary.LittleEndian.PutUint32(b[dirEntryBase(b, secFuncs)+8:], 2) }},
		// An inner count/length that overruns the (honest) section payload.
		{"inflated const count", func(b []byte) { binary.LittleEndian.PutUint32(b[sectionOffset(b, secConstants):], 0xFFFFFFFF) }},
		{"inflated code length", func(b []byte) { binary.LittleEndian.PutUint32(b[sectionOffset(b, secCode):], 0xFFFFFFFF) }},
		{"inflated funcs count", func(b []byte) { binary.LittleEndian.PutUint32(b[sectionOffset(b, secFuncs):], 0xFFFFFFFF) }},
		// A func record whose name length (a varint after the slice header) runs past the section.
		{"func name overruns section", func(b []byte) { b[sectionOffset(b, secFuncs)+1] = 0x7F }},
		// Directory id corruption: duplicate a mandatory section, or relabel one
		// to an unknown id so it is skipped and a mandatory section goes missing.
		{"duplicate code section", func(b []byte) { binary.LittleEndian.PutUint16(b[dirEntryBase(b, secConstants):], secCode) }},
		{"duplicate const section", func(b []byte) { binary.LittleEndian.PutUint16(b[dirEntryBase(b, secFuncs):], secConstants) }},
		{"unknown id drops mandatory section", func(b []byte) { binary.LittleEndian.PutUint16(b[dirEntryBase(b, secFuncs):], 99) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			blob, _ := EncodeCode(compileSrc(t, "1 + 2"))
			tc.mutate(blob)
			setCRC(blob)
			var err error
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("DecodeCode panicked: %v", r)
					}
				}()
				_, err = DecodeCode(blob)
			}()
			if !errors.Is(err, ErrMalformed) {
				t.Fatalf("err = %v, want ErrMalformed", err)
			}
		})
	}
}

// TestEmptyArtifactRoundTrips covers the degenerate artifact with no code, no
// constants, and no functions: every section is present but empty, and the
// zero-count paths must reconstruct it exactly.
func TestEmptyArtifactRoundTrips(t *testing.T) {
	art := &bytecode.Artifact{}
	blob, err := EncodeCode(art)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := DecodeCode(blob)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !reflect.DeepEqual(art, got) {
		t.Fatalf("empty artifact round-trip differs:\n got %+v\nwant %+v", got, art)
	}
}

// ── structural function-bounds check ────────────────────────────────────────────

func TestStructuralFuncBounds(t *testing.T) {
	mk := func(entry, length uint32, codeLen int) *bytecode.Artifact {
		code := make([]byte, codeLen)
		for pc := 0; pc+bytecode.InstrSize <= codeLen; pc += bytecode.InstrSize {
			bytecode.EncodeInto(code[pc:], bytecode.OpReturn, 0, 0, 0)
		}
		return &bytecode.Artifact{
			Code:  code,
			Funcs: []bytecode.FuncProto{{Name: "<main>", NumRegs: 1, Entry: entry, Length: length}},
		}
	}
	cases := []struct {
		name string
		art  *bytecode.Artifact
		ok   bool
	}{
		{"valid", mk(0, bytecode.InstrSize, bytecode.InstrSize), true},
		{"body past end", mk(0, 2*bytecode.InstrSize, bytecode.InstrSize), false},
		{"misaligned length", mk(0, 4, bytecode.InstrSize), false},
		{"misaligned entry", mk(4, bytecode.InstrSize, 2*bytecode.InstrSize), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			blob, err := EncodeCode(tc.art)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			_, err = DecodeCode(blob)
			if tc.ok && err != nil {
				t.Fatalf("decode = %v, want success", err)
			}
			if !tc.ok && !errors.Is(err, ErrMalformed) {
				t.Fatalf("decode = %v, want ErrMalformed", err)
			}
		})
	}
}

// ── encode-side guard ──────────────────────────────────────────────────────────

func TestEncodeRejectsLongName(t *testing.T) {
	art := &bytecode.Artifact{
		Code:  retCode(),
		Funcs: []bytecode.FuncProto{{Name: strings.Repeat("a", maxNameLen+1), NumRegs: 1, Entry: 0, Length: bytecode.InstrSize}},
	}
	if _, err := EncodeCode(art); err == nil {
		t.Fatal("encode with over-long name: err = nil, want error")
	}
}

// TestWrapperSourceTextStoredOnce: a CommonJS module function's [[SourceText]] is the whole program
// inside its header, so the file holds the program text once, the decoded functions read the same
// texts, and the decoded program text is a slice of the wrapper's, one copy in memory.
//
// Ablate: drop the sourceWrap arm in encodeFuncSection and the program text is in the file twice.
func TestWrapperSourceTextStoredOnce(t *testing.T) {
	src := "var marker_9f3 = function inner(a) { return a + 1 }\nmodule.exports = marker_9f3(41)\n"
	prog, err := parser.ParseWrapped("m.js", src, []string{"exports", "require", "module"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	blob, err := EncodeCode(art)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(blob), src); n != 1 {
		t.Fatalf("the program text is stored %d times", n)
	}
	art2, err := DecodeCode(blob)
	if err != nil {
		t.Fatal(err)
	}
	wrapped := -1
	for i, f := range art.Funcs {
		if art2.Funcs[i].SourceText != f.SourceText {
			t.Fatalf("func %d: SourceText %q, want %q", i, art2.Funcs[i].SourceText, f.SourceText)
		}
		if len(f.SourceText) > len(src) {
			wrapped = i
		}
	}
	if wrapped < 0 {
		t.Fatal("no wrapper function")
	}
	if _, ok := ast.TextOffset(art2.Funcs[wrapped].SourceText, art2.Source); !ok || art2.Source != art.Source {
		t.Fatal("the decoded program text is not a slice of the wrapper's")
	}
	blob2, err := EncodeCode(art2)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(blob, blob2) {
		t.Fatal("encode→decode→encode not byte-identical")
	}
}

// TestCodeSectionCodec: bytecode round-trips through its section with more shapes than the table
// holds, operands of zero and of 0xFFFF, a length past the last whole instruction and none at all,
// and takes well under the bytes it does in memory; a truncated section, an operand past 16 bits
// and trailing bytes are refused.
//
// Ablate: drop the escape in encodeCodeSection and the 300-shape code does not round-trip.
func TestCodeSectionCodec(t *testing.T) {
	var code []byte
	for i := range 300 {
		code = binary.LittleEndian.AppendUint16(code, uint16(i))
		for f := range 3 {
			code = binary.LittleEndian.AppendUint16(code, uint16([]int{0, 1, 0xFFFF, i}[(i+f)%4]))
		}
	}
	for _, c := range [][]byte{nil, code, append(bytes.Clone(code), 1, 2, 3)} {
		enc := encodeCodeSection(c)
		got, err := decodeCodeSection(enc)
		if err != nil || !bytes.Equal(got, c) || (got == nil) != (c == nil) {
			t.Fatalf("%d bytes of code did not round-trip: %v", len(c), err)
		}
	}
	var src strings.Builder
	for i := range 40 {
		fmt.Fprintf(&src, "function f%d(a, b) { let s = %d; for (let i = 0; i < a; i++) s += b[i] * 2 + a.x; return s }\n", i, i)
	}
	art := compileSrc(t, src.String())
	if n, m := len(encodeCodeSection(art.Code)), len(art.Code); 2*n > m {
		t.Errorf("%d bytes of bytecode take %d stored", m, n)
	}
	enc := encodeCodeSection(code)
	tailed := encodeCodeSection(append(bytes.Clone(code), 1, 2, 3))
	for name, b := range map[string][]byte{
		"truncated":         enc[:len(enc)-3],
		"trailing bytes":    append(bytes.Clone(enc), 0),
		"operand past u16":  append(binary.AppendUvarint(binary.AppendUvarint(nil, 8), 1), 0, 0, 1, 0, 0x80, 0x80, 0x04),
		"short of its tail": tailed[:len(tailed)-1],
	} {
		if _, err := decodeCodeSection(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
