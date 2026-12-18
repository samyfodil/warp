package js

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/warpfile"
)

//go:embed testdata/bytecode_corpus.js
var bytecodeCorpus string

const goldenFile = "testdata/bytecode.golden"

// corpusEntry is one snippet of testdata/bytecode_corpus.js. A "//// name" line starts a snippet and
// names it; the name's prefix picks the compiler entry point: "module: " compiles a module and
// "eval: " a direct-eval unit, anything else a script as the public Compile does.
type corpusEntry struct{ name, src string }

func corpusEntries(t testing.TB) []corpusEntry {
	t.Helper()
	text := strings.ReplaceAll(bytecodeCorpus, "\r\n", "\n") // a checkout may have converted the file
	var out []corpusEntry
	for _, part := range strings.Split("\n"+text, "\n//// ")[1:] {
		name, src, _ := strings.Cut(part, "\n")
		if rest, ok := strings.CutPrefix(name, "repeat "); ok {
			count, _, _ := strings.Cut(rest, ":")
			n, err := strconv.Atoi(count)
			if err != nil {
				t.Fatalf("snippet %q: %v", name, err)
			}
			var b strings.Builder
			for i := range n {
				b.WriteString(strings.ReplaceAll(src, "$i", strconv.Itoa(i)))
			}
			src = b.String()
		}
		out = append(out, corpusEntry{name, src})
	}
	if len(out) == 0 {
		t.Fatal("testdata/bytecode_corpus.js holds no snippet")
	}
	return out
}

// compileEntry compiles e the way its kind says and returns the marshaled bytes with the artifact.
func compileEntry(e corpusEntry, vcode bool) ([]byte, *bytecode.Artifact, error) {
	switch {
	case strings.HasPrefix(e.name, "module: "):
		prog, err := parser.ParseModule(e.name+".mjs", e.src)
		if err != nil {
			return nil, nil, err
		}
		art, err := compiler.CompileModule(prog)
		if err != nil {
			return nil, nil, err
		}
		blob, err := warpfile.EncodeCode(art)
		return blob, art, err
	case strings.HasPrefix(e.name, "eval: "):
		prog, err := parser.ParseEval(e.name+".js", e.src, false)
		if err != nil {
			return nil, nil, err
		}
		art, err := compiler.CompileEvalEnv(prog, false, false, false, false, false, nil)
		if err != nil {
			return nil, nil, err
		}
		blob, err := warpfile.EncodeCode(art)
		return blob, art, err
	}
	// As Compile does, less its cache of compiled scripts: a source compiled again must be compiled
	// again, with the switches thrown since and by this build's compiler.
	prog, err := parser.Parse(e.name+".js", e.src)
	if err != nil {
		return nil, nil, err
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		return nil, nil, err
	}
	p := &Program{name: e.name + ".js", art: art}
	if !vcode {
		blob, err := warpfile.EncodeCode(p.art)
		return blob, p.art, err
	}
	blob, err := p.Marshal()
	return blob, p.art, err
}

// corpusRun compiles every snippet once: the marshaled bytes of each, and the opcodes emitted. With
// vcode the bytes are Marshal's, the stored virtual machine code included; else the bytecode alone.
func corpusRun(t testing.TB, vcode bool) (blobs [][]byte, ops map[bytecode.Op]bool) {
	t.Helper()
	ops = map[bytecode.Op]bool{}
	for _, e := range corpusEntries(t) {
		blob, art, err := compileEntry(e, vcode)
		if err != nil {
			t.Fatalf("snippet %q does not compile: %v", e.name, err)
		}
		blobs = append(blobs, blob)
		for pc := 0; pc < len(art.Code); pc += bytecode.InstrSize {
			op, _, _, _ := bytecode.DecodeAt(art.Code, pc)
			ops[op] = true
		}
	}
	return blobs, ops
}

// corpusHash is the digest the golden records: every snippet's name and marshaled bytes.
func corpusHash(t testing.TB, blobs [][]byte) string {
	t.Helper()
	h := sha256.New()
	for i, e := range corpusEntries(t) {
		h.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(e.name))))
		h.Write([]byte(e.name))
		h.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(blobs[i]))))
		h.Write(blobs[i])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// goldenAction decides what to do about the golden record: whether to write the current pair, and
// the failure to report. golden is the file's text ("" when absent).
func goldenAction(golden, version, hash string, regenerate bool) (write bool, err error) {
	f := strings.Fields(golden)
	switch {
	case len(f) == 2 && f[0] == version && f[1] == hash:
		return false, nil
	case len(f) == 2 && f[0] == version:
		return false, fmt.Errorf("the bytecode changed but BytecodeVersion did not (%s): a Program marshaled by the previous build "+
			"would load into this one and run differently.\n"+
			"Bump Generation in internal/bytecode/generation.go (warpfile.Version instead, if only the encoding changed), "+
			"then regenerate the golden:\n"+
			"\tZZ_BYTECODE_GOLDEN=1 go test ./js -run TestBytecodeGolden\n"+
			"(an edit to testdata/bytecode_corpus.js moves the hash too, and takes the same bump)\n"+
			"(corpus hash %s, golden %s)", version, hash, f[1])
	case regenerate:
		return true, nil
	case len(f) == 2:
		return false, fmt.Errorf("the golden is stale: it was taken under %s and this build is %s.\n"+
			"Regenerate it:\n\tZZ_BYTECODE_GOLDEN=1 go test ./js -run TestBytecodeGolden", f[0], version)
	}
	return false, fmt.Errorf("%s is missing or unreadable. Generate it:\n\tZZ_BYTECODE_GOLDEN=1 go test ./js -run TestBytecodeGolden", goldenFile)
}

// TestBytecodeGolden is the tripwire behind BytecodeVersion. The version is a hash of tables plus a
// hand-bumped counter (bytecode.Generation), and neither sees the compiler emit different
// instructions for the same source. This test does: it compiles a fixed corpus, marshals every
// snippet and hashes the bytes, and testdata/bytecode.golden records that hash beside the version it
// was taken under. A hash that moved under the same version is bytecode that changed without the
// version saying so, which would let a Program marshaled by the previous build load into this one
// and run with another meaning.
//
// ZZ_BYTECODE_GOLDEN=1 rewrites the golden, and refuses to when it would paper over exactly that.
func TestBytecodeGolden(t *testing.T) {
	blobs, ops := corpusRun(t, true)
	version, hash := BytecodeVersion(), corpusHash(t, blobs)
	t.Logf("%d snippets emit %d opcodes; %s %s", len(blobs), len(ops), version, hash)

	golden, _ := os.ReadFile(goldenFile)
	write, err := goldenAction(string(golden), version, hash, os.Getenv("ZZ_BYTECODE_GOLDEN") == "1")
	if err != nil {
		t.Fatal(err)
	}
	if write {
		if err := os.WriteFile(goldenFile, []byte(version+" "+hash+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", goldenFile)
	}
}

// goldenRounds is how many times TestBytecodeDeterministic compiles the corpus after the first.
const goldenRounds = 10

// TestBytecodeDeterministic: the golden is only meaningful if one build compiles the corpus to the
// same bytes every time, in any process and on any GOARCH. Go randomizes map iteration per range
// statement, so compiling repeatedly in one process finds an emission that depends on it.
func TestBytecodeDeterministic(t *testing.T) {
	first, _ := corpusRun(t, false)
	entries := corpusEntries(t)
	for round := range goldenRounds {
		again, _ := corpusRun(t, false)
		for i := range first {
			if !bytes.Equal(first[i], again[i]) {
				t.Fatalf("snippet %q marshals to different bytes on compile %d: the compiler's output is not deterministic", entries[i].name, round+2)
			}
		}
	}
}

// retiredOp reports the opcodes no compiler path emits yet: the closure context ops, until the
// compiler emits them (docs/72 increment 2).
func retiredOp(op bytecode.Op) bool {
	switch op {
	case bytecode.OpNewCtx, bytecode.OpCopyCtx, bytecode.OpCtxParent, bytecode.OpLoadClosureCtx, bytecode.OpGetCtx,
		bytecode.OpSetCtx:
		return true
	}
	return false
}

// TestBytecodeCorpusCoversEveryEmittedOp keeps the golden honest as opcodes arrive: an instruction
// no snippet makes the compiler emit is one whose emission the golden cannot see change.
func TestBytecodeCorpusCoversEveryEmittedOp(t *testing.T) {
	_, seen := corpusRun(t, false)
	for n := range 255 {
		op := bytecode.Op(n)
		if op.String() == fmt.Sprintf("Op(%d)", n) {
			continue // not an opcode
		}
		switch {
		case !seen[op] && !retiredOp(op):
			t.Errorf("no snippet of testdata/bytecode_corpus.js emits %v: add one, or list it in retiredOp if the compiler no longer emits it", op)
		case seen[op] && retiredOp(op):
			t.Errorf("%v is listed in retiredOp but the corpus emits it: delete it from the list", op)
		}
	}
}

// compilerKnobs are the compiler's optimization switches. Each changes what the compiler emits, so a
// corpus that exercises the optimization moves when its switch is thrown.
func compilerKnobs() map[string]func(bool) func() {
	return map[string]func(bool) func(){
		"ArrayMapInline":        compiler.SetArrayMapInlineForTest,
		"ArrayReserve":          compiler.SetArrayReserveForTest,
		"BuiltinFold":           compiler.SetBuiltinFoldForTest,
		"CallSplice":            compiler.SetCallSpliceForTest,
		"ClosureSplice":         compiler.SetClosureSpliceForTest,
		"ConstTripUnroll":       compiler.SetConstTripUnrollForTest,
		"FactorySRA":            compiler.SetFactorySRAForTest,
		"ForOfDropSlow":         compiler.SetForOfDropSlowForTest,
		"ForOfNoGuard":          compiler.SetForOfNoGuardForTest,
		"Inline":                compiler.SetInlineForTest,
		"LexUpSkipReadCheck":    compiler.SetLexUpSkipReadCheckForTest,
		"LexUpSplice":           compiler.SetLexUpSpliceForTest,
		"LiteralSplice":         compiler.SetLiteralSpliceForTest,
		"MapEntryDestructure":   compiler.SetMapEntryDestructureForTest,
		"MapForOf":              compiler.SetMapForOfForTest,
		"MapReduceFuse":         compiler.SetMapReduceFuseForTest,
		"MethodGuard":           compiler.SetMethodGuardForTest,
		"RegExpLitCall":         compiler.SetRegExpLitCallForTest,
		"SRANewArray":           compiler.SetSRANewArrayForTest,
		"SRASinks":              compiler.SetSRASinksForTest,
		"SRASpliceRefusal":      compiler.SetSRASpliceRefusalForTest,
		"SpliceCallerGuard":     compiler.SetSpliceCallerGuardForTest,
		"SpliceSinks":           compiler.SetSpliceSinksForTest,
		"UnrollNeedsIndex":      compiler.SetUnrollNeedsIndexForTest,
		"UnrollNoCounter":       compiler.SetUnrollNoCounterForTest,
		"ValueCapture":          compiler.SetValueCaptureForTest,
		"ValueCaptureUnchecked": compiler.SetValueCaptureUncheckedForTest,
	}
}

// TestBytecodeCorpusSeesEveryKnob ablates the corpus: with an optimization thrown off (or, for a test-only
// switch whose default is off, on) the corpus must hash differently, or it would not notice that
// optimization's output changing. A knob missing from compilerKnobs is not checked.
func TestBytecodeCorpusSeesEveryKnob(t *testing.T) {
	blobs, _ := corpusRun(t, false)
	base := corpusHash(t, blobs)
	for name, set := range compilerKnobs() {
		moved := false
		for _, on := range []bool{false, true} {
			restore := set(on)
			blobs, _ := corpusRun(t, false)
			restore()
			moved = moved || corpusHash(t, blobs) != base
		}
		if !moved {
			t.Errorf("no snippet exercises the %s optimization: throwing its switch leaves the corpus hash unchanged", name)
		}
	}
}

func TestGoldenAction(t *testing.T) {
	const v, h = "warp4-0000000000000001", "aa"
	cases := []struct {
		name       string
		golden     string
		regenerate bool
		write      bool
		err        string
	}{
		{"matches", v + " " + h, false, false, ""},
		{"matches, regenerating", v + " " + h, true, false, ""},
		{"hash moved under the same version", v + " bb", false, false, "BytecodeVersion did not"},
		{"regeneration refuses a hash moved under the same version", v + " bb", true, false, "BytecodeVersion did not"},
		{"stale golden", "warp4-0000000000000000 " + h, false, false, "stale"},
		{"regeneration accepts a stale golden", "warp4-0000000000000000 bb", true, true, ""},
		{"missing golden", "", false, false, "missing"},
		{"regeneration creates a missing golden", "", true, true, ""},
		{"unparseable golden", "garbage", false, false, "missing or unreadable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			write, err := goldenAction(tc.golden, v, h, tc.regenerate)
			if write != tc.write || (err == nil) != (tc.err == "") || (err != nil && !strings.Contains(err.Error(), tc.err)) {
				t.Fatalf("goldenAction = %v, %v; want write %v, error containing %q", write, err, tc.write, tc.err)
			}
		})
	}
}
