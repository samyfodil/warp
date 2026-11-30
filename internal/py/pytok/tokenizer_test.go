package pytok

import (
	"bytes"
	"io"
	"testing"
)

type tokRow struct {
	typ                    int
	text                   string
	line, col, eline, ecol int
}

func collect(t *Tok) ([]tokRow, int, error) {
	var rows []tokRow
	for {
		var tok Token
		typ := t.Get(&tok)
		if typ == ERRORTOKEN {
			return rows, t.Done(), t.Err
		}
		rows = append(rows, tokRow{typ, string(t.Text(&tok)), tok.Lineno, tok.ColOffset, tok.EndLineno, tok.EndColOffset})
		if typ == ENDMARKER {
			return rows, t.Done(), nil
		}
	}
}

func lines(src string) func() ([]byte, error) {
	rest := []byte(src)
	return func() ([]byte, error) {
		if len(rest) == 0 {
			return nil, io.EOF
		}
		n := bytes.IndexByte(rest, '\n') + 1
		if n == 0 {
			n = len(rest)
		}
		line := rest[:n]
		rest = rest[n:]
		return line, nil
	}
}

// TestStringModeMatchesReadline checks the string-input path (_PyTokenizer_FromUTF8, the parser's)
// against the readline path _tokenize uses, which matches CPython token for token.
func TestStringModeMatchesReadline(t *testing.T) {
	for _, src := range []string{
		"def f(a, b=1):\n    \"\"\"doc\"\"\"\n    x = a + b  # c\n    return f\"{x!r:>{b}} and {a=}\"\n\nclass C:\n    pass\n",
		"x = (1,\n     2)\nif x:\n\ty = '''a\nb'''\n",
		"x = 0x1f + 0o7 + 0b1 + 1_000.5e-3j + .5 + ...\n",
		"été = 1\nasync def g():\n    await h()\n",
		"x = 'abc\n",
		"if x:\n  a\n b\n",
		"x = $\n",
		"f'{x'\n",
	} {
		want, wdone, werr := collect(FromReadline(lines(src), "utf-8", true))
		got, gdone, gerr := collect(FromUTF8([]byte(src), true, false))
		if len(got) != len(want) || gdone != wdone || (gerr == nil) != (werr == nil) {
			t.Fatalf("%q: string mode %v (done %d, %v), readline %v (done %d, %v)", src, got, gdone, gerr, want, wdone, werr)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%q token %d: string mode %+v, readline %+v", src, i, got[i], want[i])
			}
		}
		if gerr != nil && gerr.Error() != werr.Error() {
			t.Fatalf("%q: string mode %v, readline %v", src, gerr, werr)
		}
	}
}

func TestMarshalRoundTrip(t *testing.T) {
	src := "def f():\n    return f'{1:{2}}'  # x\n"
	a := FromReadline(lines(src), "", false)
	b := FromReadline(nil, "", false)
	b.Readline = lines(src)
	for i := 0; ; i++ {
		var ta, tb Token
		ya := a.Get(&ta)
		state := b.Marshal()
		nb, err := Unmarshal(state)
		if err != nil {
			t.Fatal(err)
		}
		nb.Readline = b.Readline
		b = nb
		yb := b.Get(&tb)
		if ya != yb || string(a.Text(&ta)) != string(b.Text(&tb)) || ta.ColOffset != tb.ColOffset || ta.Lineno != tb.Lineno {
			t.Fatalf("token %d: %d %q vs %d %q", i, ya, a.Text(&ta), yb, b.Text(&tb))
		}
		if ya == ENDMARKER || ya == ERRORTOKEN {
			return
		}
	}
}
