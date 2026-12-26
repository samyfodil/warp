//go:build arm64 || amd64

package baseline

import (
	"os"
	"slices"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/parser"
)

// coldOps is the ops whose templates have a cold part.
var coldOps = map[bytecode.Op]bool{bytecode.OpGetProp: true, bytecode.OpGetGlobal: true, bytecode.OpGetGlobalLex: true,
	bytecode.OpGetBox: true, bytecode.OpGetUpval: true, bytecode.OpSetBox: true, bytecode.OpGetCtx: true,
	bytecode.OpStrictEq: true, bytecode.OpStrictNeq: true, bytecode.OpJumpIfStrictEq: true, bytecode.OpJumpIfStrictNeq: true,
	bytecode.OpJumpIfTrue: true, bytecode.OpJumpIfFalse: true,
	bytecode.OpAdd: true, bytecode.OpSub: true, bytecode.OpMul: true, bytecode.OpDiv: true, bytecode.OpInc: true,
	bytecode.OpNeg: true, bytecode.OpBitAnd: true, bytecode.OpBitOr: true, bytecode.OpBitXor: true, bytecode.OpShl: true,
	bytecode.OpShr: true, bytecode.OpUShr: true, bytecode.OpBitNot: true,
	bytecode.OpMod: true, bytecode.OpEq: true, bytecode.OpNeq: true, bytecode.OpCall: true,
	bytecode.OpLt: true, bytecode.OpLte: true, bytecode.OpGt: true, bytecode.OpGte: true,
	bytecode.OpJumpIfNotLt: true, bytecode.OpJumpIfNotLte: true, bytecode.OpJumpIfNotGt: true, bytecode.OpJumpIfNotGte: true,
	bytecode.OpNot: true, bytecode.OpSetUpval: true, bytecode.OpCtxParent: true, bytecode.OpLoadClosureCtx: true}

// TestIslandHoldsColdParts: a baseline link gathers its templates' cold parts (TemplateBuf.Cold) in
// islands between instructions, at most islandSpan of code apart (none past a span longer than the
// code), and after the rest of the code, so the code its instructions run shrinks by them;
// Linked.ColdOffs and ColdPCs map each part to its instruction and mark where each island ends.
// Every function of linkBenchFiles is linked split and
// whole (unsplit).
func TestIslandHoldsColdParts(t *testing.T) {
	var k Linker
	run, whole, instrs, parts, islands, between := 0, 0, 0, 0, 0, 0
	for _, f := range linkBenchFiles {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		prog, err := parser.Parse(f, "(function (exports, require, module, process, internalBinding, primordials) {"+string(src)+"\n})")
		if err != nil {
			t.Fatal(err)
		}
		art, err := compiler.Compile(prog)
		if err != nil {
			t.Fatal(err)
		}
		for fi, fn := range art.Funcs {
			n := int(fn.Length) / bytecode.InstrSize
			k.unsplit = true
			w, err := k.Link(art, fi, fi)
			if err != nil {
				continue
			}
			wEnd, wLen := int(w.Offsets[n]), len(w.Code)
			k.unsplit = false
			l, err := k.Link(art, fi, fi)
			if err != nil {
				t.Fatalf("%s function %d: split %v, whole links", f, fi, err)
			}
			instrs, whole = instrs+n, whole+wEnd
			if len(l.ColdOffs) == 0 {
				if len(l.Code) != wLen {
					t.Fatalf("%s function %d: no part, %d bytes split, %d whole", f, fi, len(l.Code), wLen)
				}
				run += wEnd
				continue
			}
			last := len(l.ColdOffs) - 1
			if len(l.ColdPCs) != len(l.ColdOffs) || l.ColdPCs[last] != -1 || int(l.ColdOffs[last]) > len(l.Code) ||
				!slices.IsSorted(l.ColdOffs) {
				t.Fatalf("%s function %d: parts at %v of %v, code %d", f, fi, l.ColdOffs, l.ColdPCs, len(l.Code))
			}
			body := art.Code[fn.Entry : fn.Entry+fn.Length]
			// The code the instructions run: theirs, less the islands between them.
			r, start, prev := int(l.Offsets[n]), -1, int32(-1)
			for i, pc := range l.ColdPCs {
				switch {
				case pc < 0:
					if start < 0 || l.ColdOffs[i] <= l.ColdOffs[start] {
						t.Fatalf("%s function %d: an empty island at %d: %v of %v", f, fi, i, l.ColdOffs, l.ColdPCs)
					}
					if l.ColdOffs[i] <= l.Offsets[n] {
						r -= int(l.ColdOffs[i] - l.ColdOffs[start])
						if !slices.Contains(l.Offsets, l.ColdOffs[i]) {
							t.Fatalf("%s function %d: an island ends at %d, no instruction's start", f, fi, l.ColdOffs[i])
						}
						between++
					}
					start, islands = -1, islands+1
				default:
					if op, _, _, _ := bytecode.DecodeAt(body, int(pc)*bytecode.InstrSize); !coldOps[op] || pc <= prev {
						t.Fatalf("%s function %d: part %d is %v's, pc %d after %d", f, fi, i, op, pc, prev)
					}
					if start < 0 {
						start = i
					}
					prev, parts = pc, parts+1
				}
			}
			if r > wEnd {
				t.Fatalf("%s function %d: code %d split, %d whole", f, fi, r, wEnd)
			}
			run += r
		}
	}
	if parts == 0 || between == 0 && whole > islandSpan || run >= whole {
		t.Fatalf("%d parts, %d islands between instructions; %d bytes where the instructions run, %d whole", parts, between, run, whole)
	}
	t.Logf("%d instructions, %d cold parts in %d islands, %d between instructions: %.1f bytes per instruction where they run, %.1f whole",
		instrs, parts, islands, between, float64(run)/float64(instrs), float64(whole)/float64(instrs))
}
