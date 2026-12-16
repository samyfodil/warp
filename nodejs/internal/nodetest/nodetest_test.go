package nodetest

import "testing"

// print turns a lone surrogate into U+FFFD, as node's harness writes its lines, and keeps a pair.
//
// Ablate: write s.String() as it is in print (the lone surrogates stay WTF-8).
func TestPrintSurrogates(t *testing.T) { Check(t, "testdata/print_surrogates.js", nil) }
