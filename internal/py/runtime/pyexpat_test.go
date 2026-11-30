package runtime

import (
	"bytes"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestXMLParsersFreed checks that the parsers a program drops lose their Go side when they are
// collected, and that one it keeps, part way through a document, still parses.
func TestXMLParsersFreed(t *testing.T) {
	src := "import gc, pyexpat\n" +
		"kept = pyexpat.ParserCreate()\nkept.StartElementHandler = lambda n, a: print(n)\nkept.Parse(b'<r>', False)\n" +
		"for i in range(1000):\n    p = pyexpat.ParserCreate()\n    p.StartElementHandler = lambda n, a: None\n    p.Parse(b'<a/>', True)\n" +
		"del p\ngc.collect()\nkept.Parse(b'<s/></r>', True)\n"
	art, err := compiler.Compile(src, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{Out: &out, Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "r\ns\n" {
		t.Errorf("printed %q", got)
	}
	if n := len(r.xmlParsers); n != 1 {
		t.Errorf("%d parsers left, want the one kept", n)
	}
}

// TestXMLParserMemoryCap checks that what an expat parser holds counts against the memory cap: a
// document that grows it without end fails with "out of memory" instead of growing the host's
// memory, and the arena it reserved is free again once the parser is collected. The parser grows
// to the cap, so while it is held no 4MB fits; the request stays well under what it frees because
// cells do not move, and one allocated beside its garbage, as print's buffer is, splits the hole.
func TestXMLParserMemoryCap(t *testing.T) {
	src := "import gc, pyexpat\n" +
		"def fill():\n    p = pyexpat.ParserCreate()\n    p.Parse(b'<r>', False)\n    chunk = b'<abcdefgh>' * 1000\n" +
		"    try:\n        for i in range(2000):\n            p.Parse(chunk, False)\n    except pyexpat.ExpatError as e:\n        return str(e).split(':')[0]\n" +
		"for i in range(3):\n    print(fill())\n    gc.collect()\n    x = b'y' * (4 << 20)\n    print(len(x))\n    del x\n"
	art, err := compiler.Compile(src, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{Out: &out, Host: hostos.Real(), MemCap: 16 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), strings.Repeat("out of memory\n4194304\n", 3); got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
}
