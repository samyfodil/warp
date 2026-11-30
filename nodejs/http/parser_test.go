package http

import (
	"crypto/sha256"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"testing"
)

func (p *parser) snapshot() string {
	return fmt.Sprintf("m=%d s=%d v=%d.%d up=%d ka=%v f=%x cl=%d fin=%d", p.method, p.statusCode, p.httpMajor, p.httpMinor, p.upgrade, p.shouldKeepAlive(), p.flags, p.contentLength, p.finish)
}

// drive parses chunks with callbacks whose answers come from seed, resuming after pauses as
// node does, and logs everything observable.
func drive(typ uint8, lenient uint16, seed uint64, chunks [][]byte) string {
	var log strings.Builder
	r := rand.New(rand.NewPCG(seed, 7))
	var p parser
	answer := func(name string, headers bool) int {
		v := 0
		switch x := r.IntN(40); {
		case x == 0:
			v = hpePaused
		case x == 1:
			v = -1
		case x == 2:
			v = 7
		case headers && x < 6:
			v = 1
		case headers && x < 8:
			v = 2
		}
		fmt.Fprintf(&log, "%s=%d [%s]\n", name, v, p.snapshot())
		return v
	}
	data := func(name string) func([]byte) int {
		return func(b []byte) int {
			fmt.Fprintf(&log, "%s %q ", name, b)
			return answer("", false)
		}
	}
	st := &settings{
		onMessageBegin:       func() int { return answer("begin", false) },
		onURL:                data("url"),
		onStatus:             data("status"),
		onHeaderField:        data("field"),
		onHeaderValue:        data("value"),
		onChunkExtensionName: data("extname"),
		onChunkExtValue:      data("extvalue"),
		onHeadersComplete:    func() int { return answer("headers", true) },
		onBody:               data("body"),
		onMessageComplete:    func() int { return answer("complete", false) },
		onChunkHeader:        func() int { return answer("chunk", false) },
		onChunkComplete:      func() int { return answer("chunkdone", false) },
	}
	p.init(typ, st)
	p.lenientFlags = lenient
	for _, c := range chunks {
		for tries := 0; ; tries++ {
			err := p.execute(c)
			fmt.Fprintf(&log, "exec %d err=%d", len(c), err)
			if err == 0 {
				log.WriteString("\n")
				break
			}
			fmt.Fprintf(&log, " at=%d %q [%s]\n", p.errorPos, p.reason, p.snapshot())
			if tries > 50 {
				return log.String()
			}
			switch err {
			case hpePaused:
				p.resume()
			case hpePausedUpgrade:
				p.resumeAfterUpgrade()
			default:
				return log.String()
			}
			c = c[p.errorPos:]
		}
	}
	fmt.Fprintf(&log, "finish %d", p.finishParse())
	return log.String()
}

func pick(r *rand.Rand, s ...string) string { return s[r.IntN(len(s))] }

// genMessage makes a message from pieces that hit llhttp's edge cases. A clean one mostly
// takes each piece's first, valid choice, so that it gets as far as its body.
func genMessage(r *rand.Rand, typ uint8, clean bool) string {
	var b strings.Builder
	pk := func(s ...string) string {
		if clean && r.IntN(10) != 0 {
			return s[0]
		}
		return pick(r, s...)
	}
	eol := func() string { return pk("\r\n", "\r\n", "\r\n", "\r\n", "\n", "\r", "\rX", "") }
	isReq := typ == typeRequest || (typ == typeBoth && r.IntN(2) == 0)
	if isReq {
		b.WriteString(pk("GET", "POST", "PUT", "HEAD", "CONNECT", "OPTIONS", "M-SEARCH", "PRI", "SOURCE",
			"DESCRIBE", "GET_PARAMETER", "SET_PARAMETER", "GET_", "GE", "GOT", "H", "HE", "HTTP/", "get", "QUERY",
			"PROPFIND", "PROPPATCH", "UNSUBSCRIBE", "UNLINK", "MKCALENDAR", "PURGE", "SETUP", "FLUSH", "ACL", ""))
		b.WriteString(pk(" ", " ", "  ", "", "\t"))
		b.WriteString(pk("/", "/", "*", "/a?b=1#f", "http://user@host:80/p?q#f", "host:443", "http://a@b@c/",
			"HTTP://[::1]:8/x", "/\t", "/\x7f", "a", "/a b", "", "http:/x", "http//x", "/p?x?y#z#w", "/\x80",
			"h:\r", "http://h?x", "/x\f", "http://u:p@h/", "/x\r\n", "/x\n", "/x\rY", "http:", "http:/"))
		if !clean && r.IntN(8) == 0 {
			b.WriteString(eol())
		} else {
			b.WriteString(pk(" ", " ", "  "))
			b.WriteString(pk("HTTP/1.1", "HTTP/1.1", "HTTP/1.1", "HTTP/1.0", "HTTP/0.9", "HTTP/2.0", "HTTP/3.0",
				"RTSP/1.0", "ICE/1.0", "HTTP/1.", "HTTP/x.1", "HTTP/1.1 ", "HTTP/12", "HTP/1.1", "HTTP/2.0\r\n\r\nSM\r\n\r\n",
				"HTTP/2.0\r\n\r\nSX"))
			b.WriteString(eol())
		}
	} else {
		b.WriteString(pk("HTTP/1.1", "HTTP/1.1", "HTTP/1.0", "HTTP/2.0", "HTTP/0.9", "HTTP/1.", "HTP/1.1", "HTTP/9.9"))
		b.WriteString(pk(" ", " ", "", "  "))
		b.WriteString(pk("200", "200", "101", "100", "204", "304", "102", "103", "2000", "20", "abc", "999"))
		b.WriteString(pk(" OK", " OK", "", " ", " a b\tc", "\tX", " OK\n", "\n"))
		b.WriteString(eol())
	}
	if r.IntN(15) == 0 {
		b.WriteString(" ")
	}
	chunked := false
	for range r.IntN(6) {
		name := pick(r, "Host", "Content-Length", "content-length", "Transfer-Encoding", "Transfer-Encoding",
			"Connection", "Proxy-Connection", "Upgrade", "X-A", "Connection-Duration", "Content-Lengthy",
			"Transfer-Encodin", "Host ", " Host", "", "X\x01", "CONTENT-LENGTH", "transfer-encoding", "Connectio", "UPGRADE")
		b.WriteString(name)
		b.WriteString(pk(": ", ":", ": ", ":  ", " :", ":\t", ":\r\n", ":\n", ":\r\n ", ":\r\r"))
		var vals []string
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "content-length":
			vals = []string{"5", "0", "10", "abc", "1 ", "1 2", "", "18446744073709551615", "18446744073709551616", "3\t", "3"}
		case "transfer-encoding":
			vals = []string{"chunked", "chunked", "gzip", "gzip, chunked", "chunked, gzip", "Chunked", "chunked ", "chunkedx",
				"gzip,chunked", "chunked,", " ,chunked", "chunked , chunked", "chun", "identity\t, chunked"}
		case "connection", "proxy-connection":
			vals = []string{"keep-alive", "close", "upgrade", "Upgrade, keep-alive", "close,upgrade", "foo, close",
				"keep-alive ,x", "\tclose", "clos", "close x", "KEEP-ALIVE", "upgrade\x01", "x,,close"}
		default:
			vals = []string{"x", "v ", "a\x01b", "\x80\xff", "", " a", "websocket", "a\x7fb", "a\rb"}
		}
		v := vals[r.IntN(len(vals))]
		if clean && r.IntN(2) == 0 {
			v = vals[0]
		}
		chunked = chunked || strings.Contains(strings.ToLower(v), "chunked")
		b.WriteString(v)
		b.WriteString(pk("\r\n", "\r\n", "\r\n", "\n", "\r", "\r\n ", "\r\n\t", "\rx", "\r\n \r\n"))
	}
	b.WriteString(eol())
	if chunked || (clean && r.IntN(3) == 0) {
		for range r.IntN(4) {
			b.WriteString(pick(r, "3\r\nabc\r\n", "5;ext=1;q=\"a\\\"b\"\r\nhello\r\n", "1 \r\nx\r\n", "1\t\r\nx\r\n",
				"ffffffffffffffffff\r\n", "fffffffffffffff\r\n", "3\nabc\n", "2\r\nabX", "z\r\n", "2;a\r\nab\r\n",
				"2;a=\"x\r\nab", "2;=\r\n", "2; a\r\n", "2;\r\n", "2;a=b c\r\nab\r\n", "1\r\nab\r\n", "1\r\na\n",
				"2;a=\"\\\x01\"\r\n", "1;a\nx\r\n", "1;a=\"q\"\nx\r\n", "1;a=\"q\"x", "1;a=\"q\";b\r\nx\r\n",
				"1;a=b;c=\"d\"\r\nx\r\n", "1;a;b=c\r\nx\r\n", "1;a=b\nx\r\n", "1;a=\"\\q\"\r\nx\r\n", "1;a@\r\n", "1;a=b@\r\n",
				"1;a=\"\x7f\"\r\n", "1;a=\"q\"\rx", "1\r\nx\rY", "1\r\nxY", "A\r\n0123456789\r\n", "1\rx"))
		}
		b.WriteString(pick(r, "0\r\n\r\n", "0\r\nT: x\r\n\r\n", "0\n\n", "0\r\n\n", "0\r\nT: x\n\r\n", "0;e\r\n\r\n", ""))
	} else {
		b.WriteString(pick(r, "", "", "hello", "hel", "helloworld!", "\r\n"))
	}
	return b.String()
}

func mutate(r *rand.Rand, s string) string {
	b := []byte(s)
	special := []byte(" \t\r\n:,;\"\\@/?#\x00\x7f\x80\f0aH-_=")
	for range r.IntN(4) {
		if len(b) == 0 {
			break
		}
		i := r.IntN(len(b))
		switch r.IntN(3) {
		case 0:
			b[i] = special[r.IntN(len(special))]
		case 1:
			b = append(b[:i], append([]byte{special[r.IntN(len(special))]}, b[i:]...)...)
		case 2:
			b = append(b[:i], b[i+1:]...)
		}
	}
	return string(b)
}

func split(r *rand.Rand, s string) [][]byte {
	var chunks [][]byte
	b := []byte(s)
	for len(b) > 0 {
		n := len(b)
		switch r.IntN(4) {
		case 0:
			n = 1
		case 1, 2:
			n = 1 + r.IntN(len(b))
		}
		chunks = append(chunks, b[:n:n])
		b = b[n:]
	}
	if r.IntN(10) == 0 {
		chunks = append(chunks, nil)
	}
	return chunks
}

// golden are the SHA-256 prefixes of the logs of TestParserGolden's blocks of fuzz cases, as
// recorded from a machine translation of node's llhttp.c (llhttp 9.2.1) before this parser
// replaced it.
var golden = []string{"5475198d21d32bd1", "74e98e7ef3090240", "8db7bca34fde5e34", "5c0f8898f9f378e4",
	"5f98325c829e65bd", "37c74b070e9fabe6", "66c8d61ae683c4ef", "48db08cc0b5724d9", "222e22a254276cdb",
	"61adccfb47be24e7", "16c0fe40bb939234", "96c87517b45fe8e5", "499fb34e623c5849", "b2e44f47d0a6ace5",
	"30fc5e65bf2698e1", "e91a0580b93f06cc", "4098554a7e53c4f8", "0dfb4b19dc8b8b64", "babc5982d8e9b1c8",
	"de63d319b043dcc9", "0334557c904e20ed", "65bcc3f7116d9869", "7718138c4a2c204f", "5537e1cc90c67d58",
	"560d3b4bcf73da04", "ade0155a1ee7a9b3", "f9b7ecc28f3917db", "c1a5e818d44e9d8d", "f35de966c58a96df",
	"1f77b2d4964a4b32"}

// TestParserGolden runs the parser over random messages, splits, lenient flags and callback
// answers, in blocks of 10,000, and wants each block's log to hash as llhttp's did.
func TestParserGolden(t *testing.T) {
	blocks := len(golden)
	if testing.Short() {
		blocks = 2
	}
	r := rand.New(rand.NewPCG(3, 4))
	for b := range blocks {
		h := sha256.New()
		for range 10000 {
			io.WriteString(h, drive(fuzzCase(r)))
		}
		if got := fmt.Sprintf("%x", h.Sum(nil)[:8]); got != golden[b] {
			t.Errorf("block %d hashes to %s, want %s", b, got, golden[b])
		}
	}
}

func fuzzCase(r *rand.Rand) (typ uint8, lenient uint16, seed uint64, chunks [][]byte) {
	typ = uint8(r.IntN(3))
	var msg string
	clean := r.IntN(2) == 0
	for range 1 + r.IntN(3) {
		msg += genMessage(r, typ, clean)
	}
	if r.IntN(3) == 0 {
		msg = mutate(r, msg)
	}
	if r.IntN(3) == 0 {
		lenient = uint16(r.IntN(1 << 10))
	}
	chunks = split(r, msg)
	return typ, lenient, r.Uint64(), chunks
}
