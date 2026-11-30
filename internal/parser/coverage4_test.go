package parser

// patternNames (validate.go) operates on ast.Pat; this test covers its default branch.

import (
	"testing"

	"github.com/samyfodil/warp/internal/ast"
)

// ── validate.go: patternNames default (MemberPat) ───────────────────────

func TestPatternNamesMemberPat(t *testing.T) {
	// patternNames only collects bindable names from IdentPat/ArrayPat/ObjectPat.
	// MemberPat is a valid ast.Pat but has no binding name to collect.
	result := patternNames(&ast.MemberPat{})
	if result != nil {
		t.Errorf("expected nil from patternNames(MemberPat), got %v", result)
	}
}
