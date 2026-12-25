package fetch

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/brotli"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/webstreams"
)

// netFetch is one fetch's network side. Its JS state (the fetch's promise, the Response, the body
// stream's controller, the pending pull's promise) is private values of the state object it is
// the Go data of.
type netFetch struct {
	cancel   context.CancelFunc
	handle   *eventloop.Handle
	body     io.ReadCloser
	pulls    chan struct{}
	settled  bool // the fetch's promise settled
	finished bool // the body ended, failed or was canceled
	aborted  bool
	req      *request // the request waiting for its body to be read
}

var (
	fetchPromise    = js.NewPrivate("fetch.promise")
	fetchController = js.NewPrivate("fetch.controller")
	fetchPull       = js.NewPrivate("fetch.pull")
	fetchSignal     = js.NewPrivate("fetch.signal")
)

// client is the runtime's HTTP/1.1 client.
func (s *state) client() *client {
	if s.cl == nil {
		s.cl = &client{h: s.r.Host(), idle: map[string][]*clientConn{}}
	}
	return s.cl
}

// fetch is fetch(input, init).
func (s *state) fetch(call js.FunctionCall) (js.Value, error) {
	r := s.r
	reqObj, err := r.Construct(s.requestClass.Ctor, js.Value{}, call.Arguments...)
	if err != nil {
		return s.rejectedWith(err)
	}
	q, _ := webidl.Data[*request](r, reqObj)
	signal, err := reqObj.GetPrivate(requestSignal)
	if err != nil {
		return js.Value{}, err
	}
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	if aborted, err := signal.Get("aborted"); err != nil {
		return js.Value{}, err
	} else if aborted.ToBoolean() {
		reason, err := s.abortReason(signal)
		if err != nil {
			return js.Value{}, err
		}
		return p, r.RejectPromise(p, reason)
	}
	loop := eventloop.Get(r)
	if loop == nil {
		return js.Value{}, webidl.Throw(r, "Error", "fetch needs an event loop")
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	nf := &netFetch{handle: loop.NewHandle(), pulls: make(chan struct{}, 1)}
	state, err := r.NewHostObject(null, nf)
	if err != nil {
		return js.Value{}, err
	}
	if err := state.SetPrivate(fetchPromise, p); err != nil {
		return js.Value{}, err
	}
	if err := state.SetPrivate(fetchSignal, signal); err != nil {
		return js.Value{}, err
	}
	listener, err := r.Bind(s.fns["fetchAbort"], 0, state)
	if err != nil {
		return js.Value{}, err
	}
	opts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.Set("once", true); err != nil {
		return js.Value{}, err
	}
	if _, err := s.callMethod(signal, "addEventListener", s.val("abort"), listener, opts); err != nil {
		return js.Value{}, err
	}
	if !q.body.has || q.body.kind == srcBytes && !webstreams.IsDisturbed(r, streamOf(reqObj)) {
		var data []byte
		if q.body.has {
			data = q.body.bytes
			// The stream the request carries is read, as the network would read it.
			if err := s.disturb(reqObj); err != nil {
				return js.Value{}, err
			}
		}
		s.start(state, nf, q, data, q.body.has)
		return p, nil
	}
	all, err := webstreams.ReadAll(r, streamOf(reqObj))
	if err != nil {
		return s.rejectedWith(err)
	}
	reqCopy := *q
	reqCopy.headers = q.headers.clone()
	nf.req = &reqCopy
	onOK, err := r.Bind(s.fns["fetchBodyRead"], 1, state)
	if err != nil {
		return js.Value{}, err
	}
	onErr, err := r.Bind(s.fns["fetchFail"], 1, state)
	if err != nil {
		return js.Value{}, err
	}
	d, err := r.PromiseThen(all, onOK, onErr)
	if err != nil {
		return js.Value{}, err
	}
	r.MarkPromiseHandled(d)
	return p, nil
}

// disturb reads a body's stream as fetch does when it sends the source instead: locked and read.
func (s *state) disturb(reqObj js.Value) error {
	p, err := webstreams.ReadAll(s.r, streamOf(reqObj))
	if err != nil {
		return err
	}
	s.r.MarkPromiseHandled(p)
	return nil
}

// start runs the HTTP exchange off the loop and posts its outcome back.
func (s *state) start(state js.Value, nf *netFetch, q *request, data []byte, hasBody bool) {
	ctx, cancel := context.WithCancel(context.Background())
	nf.cancel = cancel
	nf.handle.Ref()
	hl := q.headers.clone()
	if !hl.contains("accept") {
		hl.append("accept", "*/*")
	}
	if !hl.contains("accept-language") {
		hl.append("accept-language", "*")
	}
	if q.referrer != "client" && q.referrer != "no-referrer" {
		hl.append("referer", latin1(q.referrer))
	}
	hl.set("sec-fetch-mode", q.mode)
	if !hl.contains("user-agent") {
		hl.append("user-agent", "node")
	}
	if q.cache == "no-cache" && !hl.contains("cache-control") {
		hl.append("cache-control", "max-age=0")
	}
	if q.cache == "no-store" || q.cache == "reload" {
		if !hl.contains("pragma") {
			hl.append("pragma", "no-cache")
		}
		if !hl.contains("cache-control") {
			hl.append("cache-control", "no-cache")
		}
	}
	if hl.contains("range") {
		hl.append("accept-encoding", "identity")
	}
	if !hl.contains("accept-encoding") {
		if strings.HasPrefix(q.url(), "https:") {
			hl.append("accept-encoding", "br, gzip, deflate")
		} else {
			hl.append("accept-encoding", "gzip, deflate")
		}
	}
	hl.delete("host")
	cl := s.client()
	method, url, redirect := q.method, q.url(), q.redirect
	go func() {
		out, err := cl.fetchHTTP(ctx, method, url, redirect, hl, data, hasBody)
		nf.handle.PostCallback(func(*js.Runtime) error {
			if err != nil {
				return s.fail(state, nf, err)
			}
			return s.deliver(state, nf, method, out.resp, out.urls)
		})
	}()
}

// deliver makes the Response for resp and settles the fetch's promise with it.
func (s *state) deliver(state js.Value, nf *netFetch, method string, resp *http.Response, urls []string) error {
	r := s.r
	if nf.settled {
		resp.Body.Close()
		nf.handle.Unref()
		return nil
	}
	p := &response{typ: "basic", status: resp.StatusCode, urlList: urls, headers: &headerList{}}
	if i := strings.IndexByte(resp.Status, ' '); i >= 0 {
		p.statusText = resp.Status[i+1:]
	}
	for name, vals := range resp.Header {
		for _, v := range vals {
			p.headers.append(strings.ToLower(name), v)
		}
	}
	var ex extracted
	if method != "HEAD" && method != "CONNECT" && !nullBodyStatus[resp.StatusCode] {
		nf.body = decode(resp)
		pull, err := r.Bind(s.fns["fetchBodyPull"], 1, state)
		if err != nil {
			return err
		}
		cancel, err := r.Bind(s.fns["fetchBodyCancel"], 1, state)
		if err != nil {
			return err
		}
		stream, err := webstreams.NewByteStream(r, pull, cancel)
		if err != nil {
			return err
		}
		ex = extracted{b: body{has: true, kind: srcStream, length: -1}, stream: stream}
		go nf.readLoop(s, state)
	} else {
		resp.Body.Close()
		nf.finished = true
	}
	o, err := s.fromInnerResponse(p, ex, guardImmutable)
	if err != nil {
		return err
	}
	nf.settled = true
	nf.handle.Unref()
	fp, err := state.GetPrivate(fetchPromise)
	if err != nil {
		return err
	}
	return r.ResolvePromise(fp, o)
}

// decode is the response body with its Content-Encoding (the last of them) undone, as undici
// decodes it.
func decode(resp *http.Response) io.ReadCloser {
	enc := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding")))
	if i := strings.LastIndexByte(enc, ','); i >= 0 {
		enc = strings.TrimSpace(enc[i+1:])
	}
	var rd io.Reader
	switch enc {
	case "gzip", "x-gzip":
		g, err := gzip.NewReader(resp.Body)
		if err != nil {
			return &errReadCloser{err: err, c: resp.Body}
		}
		rd = g
	case "deflate":
		rd = &deflateReader{src: resp.Body}
	case "br":
		rd = brotli.NewReader(resp.Body)
	default:
		return resp.Body
	}
	return &decodedBody{Reader: rd, c: resp.Body}
}

type decodedBody struct {
	io.Reader
	c io.Closer
}

func (d *decodedBody) Close() error { return d.c.Close() }

type errReadCloser struct {
	err error
	c   io.Closer
}

func (e *errReadCloser) Read([]byte) (int, error) { return 0, e.err }
func (e *errReadCloser) Close() error             { return e.c.Close() }

// deflateReader is "deflate" as undici reads it: zlib-wrapped, or raw when the first byte says so.
type deflateReader struct {
	src io.Reader
	rd  io.Reader
}

func (d *deflateReader) Read(p []byte) (int, error) {
	if d.rd == nil {
		var first [1]byte
		n, err := io.ReadFull(d.src, first[:])
		if n == 0 {
			return 0, err
		}
		src := io.MultiReader(bytes.NewReader(first[:]), d.src)
		if first[0]&0x0F == 0x08 {
			z, err := zlib.NewReader(src)
			if err != nil {
				return 0, err
			}
			d.rd = z
		} else {
			d.rd = flate.NewReader(src)
		}
	}
	return d.rd.Read(p)
}

// readLoop reads the body a chunk per pull and posts each to the loop.
func (nf *netFetch) readLoop(s *state, state js.Value) {
	buf := make([]byte, 64<<10)
	for range nf.pulls {
		n, err := nf.body.Read(buf)
		chunk := append([]byte(nil), buf[:n]...)
		done := errors.Is(err, io.EOF)
		var fail error
		if err != nil && !done {
			fail = err
		}
		ok := nf.handle.PostCallback(func(*js.Runtime) error { return s.chunk(state, nf, chunk, done, fail) })
		if done || fail != nil || !ok {
			nf.body.Close()
			return
		}
	}
	nf.body.Close()
}

// chunk hands a read's outcome to the body stream: a chunk, its end, or its failure.
func (s *state) chunk(state js.Value, nf *netFetch, data []byte, done bool, fail error) error {
	r := s.r
	nf.handle.Unref()
	if nf.finished {
		return nil
	}
	controller, err := state.GetPrivate(fetchController)
	if err != nil {
		return err
	}
	pullP, err := state.GetPrivate(fetchPull)
	if err != nil {
		return err
	}
	if len(data) > 0 {
		u8, err := s.uint8Array(data)
		if err != nil {
			return err
		}
		if err := webstreams.Enqueue(r, controller, u8); err != nil {
			return err
		}
	}
	switch {
	case fail != nil:
		nf.finished = true
		close(nf.pulls)
		e, err := s.fetchError(fail)
		if err != nil {
			return err
		}
		if err := webstreams.Error(r, controller, e); err != nil {
			return err
		}
	case done:
		nf.finished = true
		close(nf.pulls)
		if err := webstreams.Close(r, controller); err != nil {
			return err
		}
	}
	return r.ResolvePromise(pullP, js.Value{})
}

// fail rejects the fetch's promise for a failed exchange: the abort's reason when it was aborted,
// else TypeError "fetch failed" with the error as its cause.
func (s *state) fail(state js.Value, nf *netFetch, ferr error) error {
	r := s.r
	nf.handle.Unref()
	if nf.settled {
		return nil
	}
	nf.settled = true
	fp, err := state.GetPrivate(fetchPromise)
	if err != nil {
		return err
	}
	if nf.aborted {
		return nil
	}
	cause, err := s.networkError(ferr)
	if err != nil {
		return err
	}
	e, err := s.errorWithCause("fetch failed", cause)
	if err != nil {
		return err
	}
	return r.RejectPromise(fp, e)
}

// fetchError is the error a body read failure errors the stream with.
func (s *state) fetchError(ferr error) (js.Value, error) {
	cause, err := s.networkError(ferr)
	if err != nil {
		return js.Value{}, err
	}
	return s.errorWithCause("terminated", cause)
}

// networkError is undici's cause: an Error with the system error's code, errno and where it failed.
func (s *state) networkError(ferr error) (js.Value, error) {
	r := s.r
	var ne *netErr
	if errors.As(ferr, &ne) {
		return r.NewError("Error", ne.msg)
	}
	var dns *hostos.GaiError
	var op *net.OpError
	if errors.As(ferr, &dns) {
		host := ""
		if errors.As(ferr, &op) && op.Addr != nil {
			if h, _, err := net.SplitHostPort(op.Addr.String()); err == nil {
				host = h
			}
		}
		e, err := r.NewError("Error", "getaddrinfo ENOTFOUND "+host)
		if err != nil {
			return js.Value{}, err
		}
		return e, setAll(e, "errno", -3008, "code", "ENOTFOUND", "syscall", "getaddrinfo", "hostname", host)
	}
	var errno syscall.Errno
	if errors.As(ferr, &errno) {
		code, num, _ := builtin.UVError(errno)
		addr, port := "", 0
		if errors.As(ferr, &op) {
			if ta, ok := op.Addr.(*net.TCPAddr); ok {
				addr, port = ta.IP.String(), ta.Port
			}
		}
		msg := "connect " + code
		if addr != "" {
			msg += " " + net.JoinHostPort(addr, strconv.Itoa(port))
		}
		e, err := r.NewError("Error", msg)
		if err != nil {
			return js.Value{}, err
		}
		if err := setAll(e, "errno", num, "code", code, "syscall", "connect"); err != nil {
			return js.Value{}, err
		}
		if addr != "" {
			return e, setAll(e, "address", addr, "port", port)
		}
		return e, nil
	}
	if errors.Is(ferr, io.ErrUnexpectedEOF) || errors.Is(ferr, io.EOF) {
		e, err := r.NewError("Error", "other side closed")
		if err != nil {
			return js.Value{}, err
		}
		return e, setAll(e, "code", "UND_ERR_SOCKET")
	}
	return r.NewError("Error", ferr.Error())
}

func setAll(o js.Value, kv ...any) error {
	for i := 0; i+1 < len(kv); i += 2 {
		if err := o.Set(kv[i].(string), kv[i+1]); err != nil {
			return err
		}
	}
	return nil
}

func (s *state) fetchFns() map[string]js.Func {
	r := s.r
	return map[string]js.Func{
		// fetchBodyRead(state, bytes): the request's body read; now send it.
		"fetchBodyRead": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			nf, ok := webidl.Data[*netFetch](r, state)
			if !ok || nf.settled {
				return js.Value{}, nil
			}
			q := nf.req
			nf.req = nil
			b, _ := r.Bytes(call.Argument(1))
			s.start(state, nf, q, append([]byte(nil), b...), true)
			return js.Value{}, nil
		},
		// fetchFail(state, reason): reading the request's body failed.
		"fetchFail": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			nf, ok := webidl.Data[*netFetch](r, state)
			if !ok || nf.settled {
				return js.Value{}, nil
			}
			nf.req = nil
			nf.settled = true
			fp, err := state.GetPrivate(fetchPromise)
			if err != nil {
				return js.Value{}, err
			}
			e, err := s.errorWithCause("fetch failed", call.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, r.RejectPromise(fp, e)
		},
		// fetchBodyPull(state, controller): ask the reader goroutine for the next chunk.
		"fetchBodyPull": func(call js.FunctionCall) (js.Value, error) {
			state, controller := call.Argument(0), call.Argument(1)
			nf, ok := webidl.Data[*netFetch](r, state)
			if !ok || nf.finished {
				return js.Value{}, nil
			}
			p, err := r.NewPendingPromise()
			if err != nil {
				return js.Value{}, err
			}
			if err := state.SetPrivate(fetchController, controller); err != nil {
				return js.Value{}, err
			}
			if err := state.SetPrivate(fetchPull, p); err != nil {
				return js.Value{}, err
			}
			nf.handle.Ref()
			nf.pulls <- struct{}{}
			return p, nil
		},
		// fetchBodyCancel(state, reason): the body stream was canceled; drop the connection's body.
		"fetchBodyCancel": func(call js.FunctionCall) (js.Value, error) {
			nf, ok := webidl.Data[*netFetch](r, call.Argument(0))
			if !ok || nf.finished {
				return js.Value{}, nil
			}
			nf.finished = true
			close(nf.pulls)
			if nf.cancel != nil {
				nf.cancel()
			}
			return js.Value{}, nil
		},
		// fetchAbort(state): the request's signal aborted.
		"fetchAbort": func(call js.FunctionCall) (js.Value, error) {
			state := call.Argument(0)
			nf, ok := webidl.Data[*netFetch](r, state)
			if !ok {
				return js.Value{}, nil
			}
			signal, err := state.GetPrivate(fetchSignal)
			if err != nil {
				return js.Value{}, err
			}
			reason, err := s.abortReason(signal)
			if err != nil {
				return js.Value{}, err
			}
			nf.aborted = true
			if nf.cancel != nil {
				nf.cancel()
			}
			if !nf.settled {
				nf.settled = true
				fp, err := state.GetPrivate(fetchPromise)
				if err != nil {
					return js.Value{}, err
				}
				return js.Value{}, r.RejectPromise(fp, reason)
			}
			if !nf.finished && nf.body != nil {
				nf.finished = true
				close(nf.pulls)
				controller, err := state.GetPrivate(fetchController)
				if err != nil {
					return js.Value{}, err
				}
				if !controller.IsUndefined() {
					return js.Value{}, webstreams.Error(r, controller, reason)
				}
			}
			return js.Value{}, nil
		},
	}
}

// abortReason is a signal's reason, or the AbortError DOMException undici rejects with.
func (s *state) abortReason(signal js.Value) (js.Value, error) {
	reason, err := signal.Get("reason")
	if err != nil {
		return js.Value{}, err
	}
	if !reason.IsUndefined() {
		return reason, nil
	}
	return s.domException("This operation was aborted", "AbortError")
}
