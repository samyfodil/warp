package expat

import (
	"fmt"
	"strings"
	"testing"
)

// TestMemoryCharge feeds documents whose parser state grows without bound, a chunk at a time: what
// the parser is granted stays within the budget and the parse fails with XML_ERROR_NO_MEMORY. A parse
// stopped part way keeps failing so, as after a failed allocation in a processor; a parse buffer that
// cannot grow fails only the call that needed it, as XML_GetBuffer does.
func TestMemoryCharge(t *testing.T) {
	const budget = 1 << 20
	for _, c := range []struct {
		name        string
		head, chunk string
		sticky      bool
	}{
		{"nesting", "<r>", strings.Repeat("<abcdefgh>", 100), true},
		{"unfinished token", "<r a='", strings.Repeat("x", 1000), false},
		{"entities", "<!DOCTYPE r [", strings.Repeat("<!ENTITY e%d 'some replacement text'>", 50), true},
		{"element names", "<r>", strings.Repeat("<e%d/>", 100), true},
		{"namespaces", "<r>", strings.Repeat("<e xmlns:p%d='urn:%d'>", 50), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			granted := 0
			p := ParserCreateNS(nil, ' ')
			p.SetMemoryCharge(func(n int) bool {
				if granted+n > budget {
					return false
				}
				granted += n
				return true
			})
			if p.Parse([]byte(c.head), false) != StatusOK {
				t.Fatalf("head: %v", p.ErrorCode())
			}
			k := 0
			for i := 0; ; i++ {
				chunk := c.chunk
				if strings.Contains(chunk, "%d") {
					args := make([]any, strings.Count(chunk, "%d"))
					for j := range args {
						args[j] = k + j/2
					}
					chunk = fmt.Sprintf(chunk, args...)
					k += len(args)
				}
				if p.Parse([]byte(chunk), false) == StatusError {
					break
				}
				if i > 100000 {
					t.Fatalf("still parsing, %d bytes granted", granted)
				}
			}
			if p.ErrorCode() != ErrorNoMemory {
				t.Fatalf("error %v, want XML_ERROR_NO_MEMORY", p.ErrorCode())
			}
			if granted > budget {
				t.Fatalf("granted %d, budget %d", granted, budget)
			}
			if c.sticky && (p.Parse([]byte("<x/>"), true) != StatusError || p.ErrorCode() != ErrorNoMemory) {
				t.Fatalf("after the failure: %v", p.ErrorCode())
			}
		})
	}
}

// TestMemoryChargeExternalParser checks that an external entity parser is charged for its copy of
// the DTD, and is not made when that copy exceeds the budget.
func TestMemoryChargeExternalParser(t *testing.T) {
	granted, budget := 0, 1<<30
	p := ParserCreate(nil)
	p.SetMemoryCharge(func(n int) bool {
		if granted+n > budget {
			return false
		}
		granted += n
		return true
	})
	var b strings.Builder
	b.WriteString("<!DOCTYPE r [")
	for i := range 2000 {
		fmt.Fprintf(&b, "<!ENTITY e%d '%s'>", i, strings.Repeat("v", 100))
	}
	b.WriteString("<!ENTITY x SYSTEM 'x.xml'>]><r>&x;</r>")
	called := false
	p.ExternalEntityRefHandler = func(context, base, systemID, publicID *string) bool {
		called = true
		before := granted
		if p.ExternalEntityParserCreate(context, nil) == nil {
			t.Errorf("no external parser within the budget")
		}
		if granted-before < 2000*100 {
			t.Errorf("the external parser was charged %d for a copy of 2000 entities", granted-before)
		}
		budget = granted + 1000
		if p.ExternalEntityParserCreate(context, nil) != nil {
			t.Errorf("an external parser past the budget was made")
		}
		return true
	}
	if p.Parse([]byte(b.String()), true) != StatusOK {
		t.Fatalf("parse: %v", p.ErrorCode())
	}
	if !called {
		t.Fatal("the external entity was not referenced")
	}
}
