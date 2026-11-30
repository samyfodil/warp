package bytecode

import (
	"go/ast"
	"go/parser"
	"go/token"
	"hash/fnv"
	"os"
	"reflect"
	"testing"
)

func TestFingerprintStable(t *testing.T) {
	if Fingerprint(1) != Fingerprint(1) {
		t.Fatal("Fingerprint(1) differs between calls")
	}
	if Fingerprint(1) == Fingerprint(2) {
		t.Fatal("the generation does not reach the fingerprint")
	}
}

// TestFingerprintMovesWithTables ablates one entry of each hashed table and requires the fingerprint
// to move, and leaves a row's prose alone and requires it not to.
func TestFingerprintMovesWithTables(t *testing.T) {
	free := Op(NumOps - 1)
	for ; free > 0; free-- {
		if _, used := ops[free]; !used {
			break
		}
	}
	cases := []struct {
		name   string
		mutate func() (restore func())
		moves  bool
	}{
		{"op renamed", func() func() {
			old := ops[OpNop]
			ops[OpNop] = opInfo{"NOP2", old.form}
			return func() { ops[OpNop] = old }
		}, true},
		{"op form changed", func() func() {
			old := ops[OpNop]
			ops[OpNop] = opInfo{old.name, formABC}
			return func() { ops[OpNop] = old }
		}, true},
		{"op renumbered", func() func() {
			old := ops[OpAdd]
			delete(ops, OpAdd)
			ops[free] = old
			return func() { delete(ops, free); ops[OpAdd] = old }
		}, true},
		{"op added", func() func() {
			ops[free] = opInfo{"NEW", formNone}
			return func() { delete(ops, free) }
		}, true},
		{"fold row method", func() func() {
			old := foldRows[FoldArrayPop].Method
			foldRows[FoldArrayPop].Method = "push"
			return func() { foldRows[FoldArrayPop].Method = old }
		}, true},
		{"fold row ref", func() func() {
			old := foldRows[FoldObjectHasOwn].Refs[0].Name
			foldRows[FoldObjectHasOwn].Refs[0].Name = "isPrototypeOf"
			return func() { foldRows[FoldObjectHasOwn].Refs[0].Name = old }
		}, true},
		{"fold row arm", func() func() {
			old := foldRows[FoldArrayShift].Next
			foldRows[FoldArrayShift].Next = FoldArrayIndexOf
			return func() { foldRows[FoldArrayShift].Next = old }
		}, true},
		{"fold row doc", func() func() {
			old := foldRows[FoldArrayPop].Doc
			foldRows[FoldArrayPop].Doc = "reworded"
			return func() { foldRows[FoldArrayPop].Doc = old }
		}, false},
		{"method guard holder", func() func() {
			old := methodGuardRows[MGMathFloor].Holder
			methodGuardRows[MGMathFloor].Holder = "Reflect"
			return func() { methodGuardRows[MGMathFloor].Holder = old }
		}, true},
		{"method guard receiver class", func() func() {
			old := methodGuardRows[MGArrayPush].Recv
			methodGuardRows[MGArrayPush].Recv = MGRecvProtoScan
			return func() { methodGuardRows[MGArrayPush].Recv = old }
		}, true},
		{"method guard doc", func() func() {
			old := methodGuardRows[MGMathFloor].Doc
			methodGuardRows[MGMathFloor].Doc = "reworded"
			return func() { methodGuardRows[MGMathFloor].Doc = old }
		}, false},
		{"array method name", func() func() {
			old := ArrayMethodNames[ArrayMethodMap]
			ArrayMethodNames[ArrayMethodMap] = "flatMap"
			return func() { ArrayMethodNames[ArrayMethodMap] = old }
		}, true},
	}
	base := Fingerprint(1)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			restore := tc.mutate()
			moved := Fingerprint(1) != base
			restore()
			if moved != tc.moves {
				t.Fatalf("fingerprint moved = %v, want %v", moved, tc.moves)
			}
			if Fingerprint(1) != base {
				t.Fatal("the case did not restore the table")
			}
		})
	}
}

var fingerprintSink uint64

// BenchmarkFingerprint is the one-time cost of the first BytecodeVersion call.
func BenchmarkFingerprint(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		fingerprintSink += Fingerprint(1)
	}
}

type (
	shapeAB   struct{ A, B uint16 }
	shapeBA   struct{ B, A uint16 }
	shapeWide struct{ A, B uint32 }
	shapeRec  struct {
		Next *shapeRec
		N    uint8
	}
)

// TestFingerprintShape: warpfile encodes a struct by position, so the walk must see a field swap or
// a retyped field, and must end on a type that refers to itself.
func TestFingerprintShape(t *testing.T) {
	hash := func(v any) uint64 {
		w := &fpWriter{h: fnv.New64a()}
		w.shape(reflect.TypeOf(v), map[reflect.Type]bool{})
		return w.h.Sum64()
	}
	if hash(shapeAB{}) == hash(shapeBA{}) {
		t.Error("swapped fields hash alike")
	}
	if hash(shapeAB{}) == hash(shapeWide{}) {
		t.Error("retyped fields hash alike")
	}
	if hash(shapeAB{}) == hash([]shapeAB{}) {
		t.Error("a slice hashes like its element")
	}
	if hash(shapeRec{}) != hash(shapeRec{}) {
		t.Error("a recursive type hashes differently between calls")
	}
}

// TestEveryOpHasAnOpsEntry: Fingerprint reads opcodes from the ops table, so an opcode constant
// missing there would change nothing when it was renumbered. It reads bytecode.go, so it skips where
// the sources are absent.
func TestEveryOpHasAnOpsEntry(t *testing.T) {
	src, err := os.ReadFile("bytecode.go")
	if err != nil {
		t.Skip("bytecode.go is not beside the test binary")
	}
	f, err := parser.ParseFile(token.NewFileSet(), "bytecode.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	consts := map[string]bool{}
	inOps := map[string]bool{}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			if id, ok := vs.Type.(*ast.Ident); ok && gd.Tok == token.CONST && id.Name == "Op" {
				for _, n := range vs.Names {
					consts[n.Name] = true
				}
			}
			if gd.Tok == token.VAR && len(vs.Names) == 1 && vs.Names[0].Name == "ops" {
				for _, e := range vs.Values[0].(*ast.CompositeLit).Elts {
					inOps[e.(*ast.KeyValueExpr).Key.(*ast.Ident).Name] = true
				}
			}
		}
	}
	if len(consts) == 0 || len(inOps) == 0 {
		t.Fatalf("parsed %d opcode constants and %d ops entries: the file changed shape", len(consts), len(inOps))
	}
	for name := range consts {
		if !inOps[name] && name != "UnassignedOp" {
			t.Errorf("%s has no ops entry, so Fingerprint cannot see it", name)
		}
	}
}
