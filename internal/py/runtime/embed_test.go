package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// The embedding API's Repr is repr(v): a container's items, and a cycle's ellipsis.
func TestEmbedRepr(t *testing.T) {
	art, err := compiler.CompileWith("", "<repr>", testLoader)
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.StartEmbedded(); err != nil {
		t.Fatal(err)
	}
	v, err := r.Eval("<repr>", "(lambda l: (l.append(l), l)[1])([1, 'a', (2,), {3: [4]}])")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := r.Repr(v); err != nil || got != "[1, 'a', (2,), {3: [4]}, [...]]" {
		t.Errorf("Repr = %q, %v", got, err)
	}
}
