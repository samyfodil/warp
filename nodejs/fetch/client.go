package fetch

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/nodejs/internal/hostnet"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
	nodetls "github.com/samyfodil/warp/nodejs/tls"
)

// The HTTP/1.1 client fetch sends with: requests written as undici writes them (host, then
// connection, then the header list in its order and case, then content-length), responses read
// with net/http's parser, connections kept alive per origin. Every connection is dialed through the
// host.

var badPorts = map[int]bool{}

func init() {
	for _, p := range []int{1, 7, 9, 11, 13, 15, 17, 19, 20, 21, 22, 23, 25, 37, 42, 43, 53, 69, 77, 79, 87, 95, 101,
		102, 103, 104, 109, 110, 111, 113, 115, 117, 119, 123, 135, 137, 139, 143, 161, 179, 389, 427, 465, 512, 513, 514,
		515, 526, 530, 531, 532, 540, 548, 554, 556, 563, 587, 601, 636, 989, 990, 993, 995, 1719, 1720, 1723, 2049, 3659,
		4045, 4190, 5060, 5061, 6000, 6566, 6665, 6666, 6667, 6668, 6669, 6679, 6697, 10080} {
		badPorts[p] = true
	}
}

// netErr is a fetch network error with undici's message for its cause.
type netErr struct{ msg string }

func (e *netErr) Error() string { return e.msg }

// clientConn is a kept-alive connection.
type clientConn struct {
	c  net.Conn
	br *bufio.Reader
}

// client is one runtime's connection pool.
type client struct {
	h    *hostos.Host
	mu   sync.Mutex
	idle map[string][]*clientConn
}

func (cl *client) get(key string) *clientConn {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	list := cl.idle[key]
	if len(list) == 0 {
		return nil
	}
	c := list[len(list)-1]
	cl.idle[key] = list[:len(list)-1]
	return c
}

func (cl *client) put(key string, c *clientConn) {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	if len(cl.idle[key]) >= 64 {
		c.c.Close()
		return
	}
	cl.idle[key] = append(cl.idle[key], c)
}

// target is where a URL's request goes.
type target struct {
	https         bool
	host          string // the host for dialing and SNI
	port          int
	hostHeader    string
	requestTarget string
}

func targetOf(u *whatwgurl.URL) (target, error) {
	var t target
	switch u.Scheme {
	case "http":
	case "https":
		t.https = true
	default:
		return t, &netErr{"unknown scheme"}
	}
	t.host = strings.TrimSuffix(strings.TrimPrefix(u.Host, "["), "]")
	t.port = u.Port
	t.hostHeader = u.Host
	if t.port < 0 {
		t.port = 80
		if t.https {
			t.port = 443
		}
	} else {
		t.hostHeader += ":" + strconv.Itoa(t.port)
	}
	if badPorts[t.port] {
		return t, &netErr{"bad port"}
	}
	t.requestTarget = u.Pathname()
	if u.Query != nil {
		t.requestTarget += "?" + *u.Query
	}
	return t, nil
}

func (t target) key() string {
	return strconv.FormatBool(t.https) + "|" + t.host + "|" + strconv.Itoa(t.port)
}

func (cl *client) dial(ctx context.Context, t target) (*clientConn, error) {
	c, err := hostnet.Dial(ctx, cl.h, "tcp", net.JoinHostPort(t.host, strconv.Itoa(t.port)))
	if err != nil {
		return nil, err
	}
	if t.https {
		tc := tls.Client(c, &tls.Config{
			ServerName: t.host, RootCAs: nodetls.BundledRootPool(), NextProtos: []string{"http/1.1"},
			Rand: hostos.EntropyReader(cl.h),
		})
		if err := tc.HandshakeContext(ctx); err != nil {
			c.Close()
			return nil, err
		}
		c = tc
	}
	return &clientConn{c: c, br: bufio.NewReader(c)}, nil
}

// exchange sends one request over a kept-alive or fresh connection and reads the response's head;
// the response's body gives the connection back when it is read to its end.
func (cl *client) exchange(ctx context.Context, method string, t target, hl *headerList, body []byte, hasBody bool) (*http.Response, error) {
	var b strings.Builder
	b.WriteString(method + " " + t.requestTarget + " HTTP/1.1\r\n")
	b.WriteString("host: " + t.hostHeader + "\r\n")
	b.WriteString("connection: keep-alive\r\n")
	for _, e := range hl.entries {
		if e.lower == "set-cookie" {
			for _, c := range hl.cookies {
				b.WriteString(e.name + ": " + c + "\r\n")
			}
			continue
		}
		b.WriteString(e.name + ": " + e.value + "\r\n")
	}
	expectsPayload := method == "PUT" || method == "POST" || method == "PATCH"
	if hasBody && (len(body) > 0 || expectsPayload) || !hasBody && expectsPayload {
		b.WriteString("content-length: " + strconv.Itoa(len(body)) + "\r\n")
	}
	b.WriteString("\r\n")
	head := b.String()
	for attempt := 0; ; attempt++ {
		cc := cl.get(t.key())
		reused := cc != nil
		if cc == nil {
			var err error
			if cc, err = cl.dial(ctx, t); err != nil {
				return nil, err
			}
		}
		stop := context.AfterFunc(ctx, func() { cc.c.Close() })
		resp, err := cl.send(cc, method, head, body)
		if err != nil {
			stop()
			cc.c.Close()
			if reused && attempt == 0 && ctx.Err() == nil {
				continue // a kept-alive connection the server had closed: once more on a fresh one
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}
		resp.Body = &connBody{rc: resp.Body, cc: cc, cl: cl, key: t.key(), keep: !resp.Close, stop: stop}
		return resp, nil
	}
}

func (cl *client) send(cc *clientConn, method, head string, body []byte) (*http.Response, error) {
	if _, err := io.WriteString(cc.c, head); err != nil {
		return nil, err
	}
	if len(body) > 0 {
		if _, err := cc.c.Write(body); err != nil {
			return nil, err
		}
	}
	for {
		resp, err := http.ReadResponse(cc.br, &http.Request{Method: method})
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 100 && resp.StatusCode < 200 && resp.StatusCode != 101 {
			resp.Body.Close()
			continue // an interim response
		}
		return resp, nil
	}
}

// connBody is a response body that returns its connection to the pool once read to the end.
type connBody struct {
	rc   io.ReadCloser
	cc   *clientConn
	cl   *client
	key  string
	keep bool
	stop func() bool
	done bool
}

func (b *connBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if errors.Is(err, io.EOF) && !b.done {
		b.done = true
		if b.stop() && b.keep {
			b.cl.put(b.key, b.cc)
		} else {
			b.cc.c.Close()
		}
	}
	return n, err
}

func (b *connBody) Close() error {
	if !b.done {
		b.done = true
		b.stop()
		b.cc.c.Close()
	}
	return nil
}

// redirectOutcome is a fetch's network part: the final response and the URLs it went through.
type redirectOutcome struct {
	resp *http.Response
	urls []string
}

// fetchHTTP is HTTP fetch with HTTP-redirect fetch: follow (at most 20), error, or manual.
func (cl *client) fetchHTTP(ctx context.Context, method, rawURL, redirect string, hl *headerList, body []byte, hasBody bool) (redirectOutcome, error) {
	urls := []string{rawURL}
	for count := 0; ; count++ {
		u, ok := whatwgurl.Parse(urls[len(urls)-1], nil)
		if !ok {
			return redirectOutcome{}, &netErr{"invalid URL"}
		}
		t, err := targetOf(u)
		if err != nil {
			return redirectOutcome{}, err
		}
		resp, err := cl.exchange(ctx, method, t, hl, body, hasBody)
		if err != nil {
			return redirectOutcome{}, err
		}
		loc := resp.Header.Get("Location")
		if !redirectStatus[resp.StatusCode] || loc == "" {
			return redirectOutcome{resp, urls}, nil
		}
		switch redirect {
		case "error":
			resp.Body.Close()
			return redirectOutcome{}, &netErr{"unexpected redirect"}
		case "manual":
			return redirectOutcome{resp, urls}, nil
		}
		next, ok := whatwgurl.Parse(loc, u)
		if !ok {
			resp.Body.Close()
			return redirectOutcome{}, &netErr{"invalid URL"}
		}
		if next.Scheme != "http" && next.Scheme != "https" {
			resp.Body.Close()
			return redirectOutcome{}, &netErr{"URL scheme must be a HTTP(S) scheme"}
		}
		if count+1 > 20 {
			resp.Body.Close()
			return redirectOutcome{}, &netErr{"redirect count exceeded"}
		}
		io.Copy(io.Discard, resp.Body) // drain so the connection can be reused
		resp.Body.Close()
		if (resp.StatusCode == 301 || resp.StatusCode == 302) && method == "POST" || resp.StatusCode == 303 && method != "GET" && method != "HEAD" {
			method, body, hasBody = "GET", nil, false
			hl = hl.clone()
			for _, n := range []string{"content-encoding", "content-language", "content-location", "content-type", "content-length"} {
				hl.delete(n)
			}
		}
		if u.Origin() != next.Origin() {
			hl = hl.clone()
			hl.delete("authorization")
			hl.delete("proxy-authorization")
			hl.delete("cookie")
			hl.delete("host")
		}
		urls = append(urls, next.Href())
	}
}
