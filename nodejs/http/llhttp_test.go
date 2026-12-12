package http

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// callbacks runs the parser over the chunks and records what it called back, as llhttp's own test
// fixtures record them.
func callbacks(typ uint8, lenient uint16, chunks ...[]byte) string {
	var log []string
	var p parser
	st := &settings{
		onMessageBegin: func() int { log = append(log, "begin"); return 0 },
		onURL:          func(b []byte) int { log = append(log, "url "+string(b)); return 0 },
		onStatus:       func(b []byte) int { log = append(log, "status "+string(b)); return 0 },
		onHeaderField:  func(b []byte) int { log = append(log, "field "+string(b)); return 0 },
		onHeaderValue:  func(b []byte) int { log = append(log, "value "+string(b)); return 0 },
		onHeadersComplete: func() int {
			log = append(log, fmt.Sprintf("headers %d.%d method=%d status=%d upgrade=%d keepalive=%v",
				p.httpMajor, p.httpMinor, p.method, p.statusCode, p.upgrade, p.shouldKeepAlive()))
			return 0
		},
		onBody:            func(b []byte) int { log = append(log, "body "+string(b)); return 0 },
		onMessageComplete: func() int { log = append(log, "complete"); return 0 },
		onChunkHeader:     func() int { log = append(log, fmt.Sprintf("chunk %d", p.contentLength)); return 0 },
		onChunkComplete:   func() int { log = append(log, "chunk done"); return 0 },
	}
	p.init(typ, st)
	p.lenientFlags = lenient
	for _, c := range chunks {
		if err := p.execute(c); err != 0 {
			return strings.Join(log, "|") + "|" + fmt.Sprintf("error %s \"%s\" at %d", errnoNames[err], p.reason, p.errorPos)
		}
	}
	if err := p.finishParse(); err != 0 {
		log = append(log, fmt.Sprintf("finish %s", errnoNames[err]))
	}
	return strings.Join(log, "|") + "|"
}

// unescape decodes a case's \\r, \\n and \\xHH, as the oracle harness does.
func unescape(s string) []byte {
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case 'r':
				out = append(out, '\r')
				i++
				continue
			case 'n':
				out = append(out, '\n')
				i++
				continue
			case 'x':
				v, err := strconv.ParseUint(s[i+2:i+4], 16, 8)
				if err == nil {
					out = append(out, byte(v))
					i += 3
					continue
				}
			}
		}
		out = append(out, s[i])
	}
	return out
}

// TestLLHTTP runs each case of testdata/llhttp_cases.txt (type, lenient flags, the chunks given to
// execute one by one) and compares the callbacks with what node's llhttp C build recorded for it.
func TestLLHTTP(t *testing.T) {
	data, err := os.ReadFile("testdata/llhttp_cases.txt")
	if err != nil {
		t.Fatal(err)
	}
	for n, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		f := strings.Split(line, "\t")
		k := slices.Index(f, "=>")
		typ, err := strconv.Atoi(f[0])
		if err != nil {
			t.Fatal(err)
		}
		lenient, err := strconv.Atoi(f[1])
		if err != nil {
			t.Fatal(err)
		}
		var chunks [][]byte
		for _, c := range f[2:k] {
			chunks = append(chunks, unescape(c))
		}
		want := strings.Join(f[k+1:], "\t")
		if got := callbacks(uint8(typ), uint16(lenient), chunks...); got != want {
			t.Errorf("case %d %q:\n got %s\nwant %s", n+1, f[2:k], got, want)
		}
	}
}
