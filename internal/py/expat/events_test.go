package expat

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestEventsMatchPyexpat replays testdata/docs.txt through the parser in every mode testdata/
// pyexpat_events.txt was recorded in from CPython 3.12.3's pyexpat (gen.py's run: all handlers, a
// default handler, a default handler with expansion; the whole document at once or byte by byte;
// with and without namespace processing) and compares the events.
func TestEventsMatchPyexpat(t *testing.T) {
	f, err := os.Open("testdata/pyexpat_events.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	var header string
	var want []string
	failures, runs := 0, 0
	check := func() {
		if header == "" {
			return
		}
		runs++
		var docHex, mode string
		var ns, chunk int
		fmt.Sscanf(header, "DOC %s %d %s %d", &docHex, &ns, &mode, &chunk)
		doc, _ := hex.DecodeString(docHex)
		got := runEvents(doc, mode, chunk == 1, ns == 1)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			failures++
			if failures <= 15 {
				i := 0
				for i < len(got) && i < len(want) && got[i] == want[i] {
					i++
				}
				g, w := "<end>", "<end>"
				if i < len(got) {
					g = got[i]
				}
				if i < len(want) {
					w = want[i]
				}
				t.Errorf("%s\n  event %d: got  %.200s\n            want %.200s", header[:min(len(header), 120)], i, g, w)
			}
		}
	}
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "DOC ") {
			check()
			header, want = line, nil
			continue
		}
		want = append(want, line)
	}
	check()
	if runs == 0 {
		t.Fatal("no recorded runs read")
	}
	t.Logf("%d runs compared", runs)
	if failures > 0 {
		t.Errorf("%d of the recorded runs differ", failures)
	}
}

func hx(s *string) string {
	if s == nil {
		return "-"
	}
	return hex.EncodeToString([]byte(*s))
}

func hs(s string) string { return hex.EncodeToString([]byte(s)) }

func b01(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func fmtModel(m *Content) string {
	parts := make([]string, len(m.Children))
	for i := range m.Children {
		parts[i] = fmtModel(&m.Children[i])
	}
	return fmt.Sprintf("(%d %d %s [%s])", m.Type, m.Quant, hx(m.Name), strings.Join(parts, " "))
}

func runEvents(doc []byte, mode string, chunk, ns bool) []string {
	var out []string
	var p *Parser
	if ns {
		p = ParserCreateNS(nil, ' ')
	} else {
		p = ParserCreate(nil)
	}
	ev := func(parts ...string) { out = append(out, strings.Join(parts, " ")) }
	switch mode {
	case "all":
		p.StartElementHandler = func(name string, atts []string) {
			parts := []string{"SE", hs(name)}
			for _, a := range atts {
				parts = append(parts, hs(a))
			}
			ev(parts...)
		}
		p.EndElementHandler = func(name string) { ev("EE", hs(name)) }
		p.CharacterDataHandler = func(s []byte) { ev("CD", hs(string(s))) }
		p.ProcessingInstructionHandler = func(target, data string) { ev("PI", hs(target), hs(data)) }
		p.CommentHandler = func(data string) { ev("CO", hs(data)) }
		p.StartCdataSectionHandler = func() { ev("SC") }
		p.EndCdataSectionHandler = func() { ev("EC") }
		p.StartDoctypeDeclHandler = func(name string, sysid, pubid *string, has bool) { ev("SD", hs(name), hx(sysid), hx(pubid), b01(has)) }
		p.EndDoctypeDeclHandler = func() { ev("ED") }
		p.EntityDeclHandler = func(name string, isParam bool, value *string, base, systemID, publicID, notation *string) {
			ev("EN", hs(name), b01(isParam), hx(value), hx(base), hx(systemID), hx(publicID), hx(notation))
		}
		p.NotationDeclHandler = func(name string, base, systemID, publicID *string) {
			ev("NO", hs(name), hx(base), hx(systemID), hx(publicID))
		}
		p.UnparsedEntityDeclHandler = func(name string, base, systemID, publicID *string, notation string) {
			ev("UE", hs(name), hx(base), hx(systemID), hx(publicID), hs(notation))
		}
		p.StartNamespaceDeclHandler = func(prefix, uri *string) { ev("SN", hx(prefix), hx(uri)) }
		p.EndNamespaceDeclHandler = func(prefix *string) { ev("EP", hx(prefix)) }
		p.XMLDeclHandler = func(version, encoding *string, standalone int) {
			ev("XD", hx(version), hx(encoding), fmt.Sprint(standalone))
		}
		p.ElementDeclHandler = func(name string, model *Content) { ev("EL", hs(name), fmtModel(model)) }
		p.AttlistDeclHandler = func(elname, attname, attType string, dflt *string, isRequired bool) {
			ev("AL", hs(elname), hs(attname), hs(attType), hx(dflt), b01(isRequired))
		}
		p.SkippedEntityHandler = func(name string, isParam bool) { ev("SK", hs(name), b01(isParam)) }
	case "default":
		p.SetDefaultHandler(func(s []byte) { ev("DF", hs(string(s))) })
	case "expand":
		p.SetDefaultHandlerExpand(func(s []byte) { ev("DX", hs(string(s))) })
		p.StartElementHandler = func(name string, atts []string) {
			parts := []string{"SE", hs(name)}
			for _, a := range atts {
				parts = append(parts, hs(a))
			}
			ev(parts...)
		}
	}
	st := StatusOK
	if chunk {
		for i := 0; i < len(doc) && st != StatusError; i++ {
			st = p.Parse(doc[i:i+1], false)
		}
		if st != StatusError {
			st = p.Parse(nil, true)
		}
	} else {
		st = p.Parse(doc, true)
	}
	if st == StatusError {
		code := p.ErrorCode()
		msg, _ := ErrorString(code)
		ev("ERR", fmt.Sprint(int(code)), hs(msg), fmt.Sprint(p.CurrentLineNumber()), fmt.Sprint(p.CurrentColumnNumber()), fmt.Sprint(p.CurrentByteIndex()))
	} else {
		ev("OK", fmt.Sprint(p.CurrentLineNumber()), fmt.Sprint(p.CurrentColumnNumber()), fmt.Sprint(p.CurrentByteIndex()))
	}
	return out
}
