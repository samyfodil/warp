package ast

import (
	"bytes"
	"os"
	"testing"

	"github.com/samyfodil/warp/internal/ast/gen"
)

// TestWalkGeneratedUpToDate re-runs the generator (internal/ast/gen) against the committed ast.go
// and diffs the result against the committed walk_generated.go. If ast.go changes (a new node
// type, a new/removed/retyped field) without re-running `go generate ./internal/ast`, this test
// fails loudly instead of letting a stale walker silently under-collect — the failure mode the
// whole generated-visitor design exists to rule out.
func TestWalkGeneratedUpToDate(t *testing.T) {
	got, err := gen.Generate("ast.go")
	if err != nil {
		t.Fatalf("gen.Generate(ast.go): %v", err)
	}
	want, err := os.ReadFile("walk_generated.go")
	if err != nil {
		t.Fatalf("read walk_generated.go: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("walk_generated.go is stale relative to ast.go; run `go generate ./internal/ast` and commit the result.\n\n--- freshly generated ---\n%s", got)
	}
}
