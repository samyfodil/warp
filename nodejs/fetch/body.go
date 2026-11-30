package fetch

import (
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/blob"
	"github.com/samyfodil/warp/nodejs/internal/textcodec"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/webstreams"
)

// body is a Request's or Response's body record. Its stream (and, for a Blob or FormData body, its
// source object) are private values of the object that owns the body; bytes holds a byte source.
type body struct {
	has    bool
	bytes  []byte // the source when it is bytes (a string's UTF-8, a copied BufferSource)
	kind   int    // what the source is
	length int64  // -1 for null
}

// Body source kinds.
const (
	srcNone = iota
	srcBytes
	srcBlob
	srcFormData
	srcStream
)

var (
	bodyStream = js.NewPrivate("fetch.bodyStream")
	bodySource = js.NewPrivate("fetch.bodySource")
)

// extracted is a body just extracted: the record, its stream and source, and the Content-Type it
// implies ("" for none).
type extracted struct {
	b      body
	stream js.Value
	source js.Value
	typ    string
}

// extractBody is undici's extractBody over a BodyInit.
func (s *state) extractBody(object js.Value, keepalive bool) (extracted, error) {
	r := s.r
	ex := extracted{b: body{has: true, length: -1}}
	switch {
	case object.IsString():
		str := webidl.ToWellFormed(object.String())
		ex.b.kind, ex.b.bytes, ex.typ = srcBytes, []byte(str), "text/plain;charset=UTF-8"
	case s.isURLSearchParams(object):
		str, err := object.ToString()
		if err != nil {
			return ex, err
		}
		ex.b.kind, ex.b.bytes, ex.typ = srcBytes, []byte(str), "application/x-www-form-urlencoded;charset=UTF-8"
	case s.isBufferSource(object):
		b, _ := r.Bytes(object)
		ex.b.kind, ex.b.bytes = srcBytes, append([]byte(nil), b...)
	case s.isFormData(object):
		fd, _ := webidl.Data[*formData](r, object)
		boundary, parts, length, err := s.serializeFormData(fd, object)
		if err != nil {
			return ex, err
		}
		ex.b.kind, ex.b.length, ex.source, ex.typ = srcFormData, length, object, "multipart/form-data; boundary="+boundary
		stream, err := s.formDataStream(parts)
		if err != nil {
			return ex, err
		}
		ex.stream = stream
		return ex, nil
	default:
		if d, ok := blob.Of(r, object); ok {
			ex.b.kind, ex.b.length, ex.source = srcBlob, d.Size(), object
			ex.typ = d.Type()
			stream, err := s.callMethod(object, "stream")
			if err != nil {
				return ex, err
			}
			ex.stream = stream
			return ex, nil
		}
		if webstreams.IsReadableStream(r, object) || s.isAsyncIterable(object) {
			if keepalive {
				return ex, webidl.Throw(r, "TypeError", "keepalive")
			}
			if webstreams.IsReadableStream(r, object) {
				if webstreams.IsDisturbed(r, object) || webstreams.IsLocked(r, object) {
					return ex, webidl.Throw(r, "TypeError", "Response body object should not be disturbed or locked")
				}
				ex.stream = object
			} else {
				stream, err := s.readableFrom(object)
				if err != nil {
					return ex, err
				}
				ex.stream = stream
			}
			ex.b.kind = srcStream
			return ex, nil
		}
		str, err := webidl.USVString(object)
		if err != nil {
			return ex, err
		}
		ex.b.kind, ex.b.bytes, ex.typ = srcBytes, []byte(str), "text/plain;charset=UTF-8"
	}
	ex.b.length = int64(len(ex.b.bytes))
	stream, err := s.bytesStream(ex.b.bytes)
	if err != nil {
		return ex, err
	}
	ex.stream = stream
	return ex, nil
}

func (s *state) callMethod(o js.Value, name string, args ...js.Value) (js.Value, error) {
	f, err := o.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

func (s *state) isURLSearchParams(v js.Value) bool {
	if !v.IsObject() || !s.urlSearchParams.IsFunction() {
		return false
	}
	ok, err := s.r.InstanceOf(v, s.urlSearchParams)
	return err == nil && ok
}

func (s *state) isBufferSource(v js.Value) bool {
	if !v.IsObject() {
		return false
	}
	_, ok := s.r.Bytes(v)
	return ok
}

func (s *state) isFormData(v js.Value) bool {
	_, ok := webidl.Data[*formData](s.r, v)
	return ok
}

func (s *state) isAsyncIterable(v js.Value) bool {
	if !v.IsObject() {
		return false
	}
	sym, err := s.r.Symbol("asyncIterator")
	if err != nil {
		return false
	}
	f, err := v.GetKey(sym)
	return err == nil && f.IsFunction()
}

func (s *state) readableFrom(iterable js.Value) (js.Value, error) {
	from, err := s.readableStream.Get("from")
	if err != nil {
		return js.Value{}, err
	}
	return from.Call(s.readableStream, iterable)
}

// bytesState is a byte source's stream: the bytes, handed over at the first pull.
type bytesState struct {
	data []byte
	done bool
}

func (s *state) bytesStream(b []byte) (js.Value, error) {
	r := s.r
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	st, err := r.NewHostObject(null, &bytesState{data: b})
	if err != nil {
		return js.Value{}, err
	}
	pull, err := r.Bind(s.fns["bytesPull"], 1, st)
	if err != nil {
		return js.Value{}, err
	}
	return webstreams.NewByteStream(r, pull, js.Value{})
}

func (s *state) bytesPull(call js.FunctionCall) (js.Value, error) {
	r := s.r
	st, ok := webidl.Data[*bytesState](r, call.Argument(0))
	if !ok {
		return js.Value{}, nil
	}
	controller := call.Argument(1)
	if !st.done && len(st.data) > 0 {
		st.done = true
		chunk, err := s.uint8Array(st.data)
		if err != nil {
			return js.Value{}, err
		}
		if err := webstreams.Enqueue(r, controller, chunk); err != nil {
			return js.Value{}, err
		}
	}
	st.data = nil
	return js.Value{}, webstreams.Close(r, controller)
}

func (s *state) uint8Array(b []byte) (js.Value, error) {
	ab, err := s.r.NewArrayBuffer(b)
	if err != nil {
		return js.Value{}, err
	}
	return s.r.New(s.uint8ArrayCtor, ab)
}

// bodyOf is the body of a Request or Response.
func (s *state) bodyOf(v js.Value) (*body, bool) {
	if req, ok := webidl.Data[*request](s.r, v); ok {
		return &req.body, true
	}
	if res, ok := webidl.Data[*response](s.r, v); ok {
		return &res.body, true
	}
	return nil, false
}

// setBody makes ex the body of the object o.
func (s *state) setBody(o js.Value, b *body, ex extracted) error {
	*b = ex.b
	if err := o.SetPrivate(bodyStream, ex.stream); err != nil {
		return err
	}
	return o.SetPrivate(bodySource, ex.source)
}

func streamOf(o js.Value) js.Value {
	v, err := o.GetPrivate(bodyStream)
	if err != nil {
		return js.Value{}
	}
	return v
}

// unusable is bodyUnusable: a body whose stream is locked or was read.
func (s *state) unusable(o js.Value, b *body) bool {
	if !b.has {
		return false
	}
	st := streamOf(o)
	return webstreams.IsLocked(s.r, st) || webstreams.IsDisturbed(s.r, st)
}

// cloneBody tees o's body: o keeps one branch, the clone gets the other.
func (s *state) cloneBody(o js.Value, b *body) (extracted, error) {
	ex := extracted{b: *b}
	if !b.has {
		return ex, nil
	}
	b1, b2, err := webstreams.Tee(s.r, streamOf(o))
	if err != nil {
		return ex, err
	}
	if err := o.SetPrivate(bodyStream, b1); err != nil {
		return ex, err
	}
	src, err := o.GetPrivate(bodySource)
	if err != nil {
		return ex, err
	}
	ex.stream, ex.source = b2, src
	return ex, nil
}

// Body consumers.
const (
	consumeArrayBuffer = iota
	consumeBlob
	consumeBytes
	consumeFormData
	consumeJSON
	consumeText
)

// consume is undici's consumeBody: the body read fully and converted, as a promise.
func (s *state) consume(o js.Value, kind int) (js.Value, error) {
	r := s.r
	b, ok := s.bodyOf(o)
	if !ok {
		return s.rejectedWith(illegalInvocation(r))
	}
	if s.unusable(o, b) {
		return s.rejectedWith(webidl.Throw(r, "TypeError", "Body is unusable: Body has already been read"))
	}
	if req, ok := webidl.Data[*request](r, o); ok && req.aborted {
		e, err := s.domException("The operation was aborted.", "AbortError")
		if err != nil {
			return js.Value{}, err
		}
		return s.rejected(e)
	}
	if !b.has {
		v, err := s.convert(o, nil, kind)
		if err != nil {
			return s.rejectedWith(err)
		}
		return s.resolved(v)
	}
	all, err := webstreams.ReadAll(r, streamOf(o))
	if err != nil {
		return s.rejectedWith(err)
	}
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	onOK, err := r.Bind(s.fns["consumed"], 1, o, s.val(kind), p)
	if err != nil {
		return js.Value{}, err
	}
	onErr, err := r.Bind(s.fns["rejectLast"], 1, p)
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

// consumed(o, kind, promise, bytes) converts the bytes read and settles the consumer's promise.
func (s *state) consumed(call js.FunctionCall) (js.Value, error) {
	r := s.r
	o, p := call.Argument(0), call.Argument(2)
	kind, _ := call.Argument(1).ToInteger()
	b, _ := r.Bytes(call.Argument(3))
	v, err := s.convert(o, b, int(kind))
	if err != nil {
		if ex, ok := thrown(err); ok {
			return js.Value{}, r.RejectPromise(p, ex)
		}
		return js.Value{}, err
	}
	return js.Value{}, r.ResolvePromise(p, v)
}

func (s *state) convert(o js.Value, b []byte, kind int) (js.Value, error) {
	r := s.r
	switch kind {
	case consumeArrayBuffer:
		return r.NewArrayBuffer(append([]byte(nil), b...))
	case consumeBytes:
		return s.uint8Array(append([]byte(nil), b...))
	case consumeText:
		return r.ToValue(textcodec.DecodeUTF8(b))
	case consumeJSON:
		str, err := r.ToValue(textcodec.DecodeUTF8(b))
		if err != nil {
			return js.Value{}, err
		}
		return s.jsonParse.Call(js.Value{}, str)
	case consumeBlob:
		typ := ""
		if mt, ok := s.mimeTypeOf(o); ok {
			typ = mt.serialize()
		}
		return blob.FromBytes(r, append([]byte(nil), b...), typ)
	}
	mt, ok := s.mimeTypeOf(o)
	if ok {
		switch mt.essence() {
		case "multipart/form-data":
			return s.parseMultipart(b, mt)
		case "application/x-www-form-urlencoded":
			return s.parseURLEncoded(b)
		}
	}
	return js.Value{}, webidl.Throw(r, "TypeError", "Content-Type was not one of \"multipart/form-data\" or \"application/x-www-form-urlencoded\".")
}

func (s *state) headerListOf(o js.Value) *headerList {
	if req, ok := webidl.Data[*request](s.r, o); ok {
		return req.headers
	}
	if res, ok := webidl.Data[*response](s.r, o); ok {
		return res.headers
	}
	return nil
}

// mimeTypeOf is extract a MIME type from o's Content-Type.
func (s *state) mimeTypeOf(o js.Value) (mimeType, bool) {
	l := s.headerListOf(o)
	if l == nil {
		return mimeType{}, false
	}
	v, ok := l.get("content-type")
	if !ok {
		return mimeType{}, false
	}
	return extractMIMEType(v)
}

// defineBody gives a prototype the body mixin: body, bodyUsed and the consumers.
func (s *state) defineBody(c *webidl.Class) error {
	r := s.r
	if err := c.Attribute("body", func(call js.FunctionCall) (js.Value, error) {
		b, ok := s.bodyOf(call.This)
		if !ok {
			return js.Value{}, illegalInvocation(r)
		}
		if !b.has {
			return r.ToValue(nil)
		}
		return streamOf(call.This), nil
	}, nil); err != nil {
		return err
	}
	if err := c.Attribute("bodyUsed", func(call js.FunctionCall) (js.Value, error) {
		b, ok := s.bodyOf(call.This)
		if !ok {
			return js.Value{}, illegalInvocation(r)
		}
		return r.ToValue(b.has && webstreams.IsDisturbed(r, streamOf(call.This)))
	}, nil); err != nil {
		return err
	}
	for _, m := range []struct {
		name string
		kind int
	}{
		{"arrayBuffer", consumeArrayBuffer}, {"blob", consumeBlob}, {"bytes", consumeBytes},
		{"formData", consumeFormData}, {"json", consumeJSON}, {"text", consumeText},
	} {
		if err := c.Method(m.name, 0, func(call js.FunctionCall) (js.Value, error) {
			return s.consume(call.This, m.kind)
		}); err != nil {
			return err
		}
	}
	return nil
}

// ── MIME types ──────────────────────────────────────────────────────────────────────────────────

type mimeParam struct{ name, value string }

// mimeType is a MIME type record.
type mimeType struct {
	typ, subtype string
	params       []mimeParam
}

func (m mimeType) essence() string { return m.typ + "/" + m.subtype }

func (m mimeType) param(name string) (string, bool) {
	for _, p := range m.params {
		if p.name == name {
			return p.value, true
		}
	}
	return "", false
}

// serialize is the MIME Sniffing Standard's serialization.
func (m mimeType) serialize() string {
	var b strings.Builder
	b.WriteString(m.essence())
	for _, p := range m.params {
		b.WriteString(";" + p.name + "=")
		if p.value == "" || !allTokens(p.value) {
			b.WriteByte('"')
			for i := 0; i < len(p.value); i++ {
				if p.value[i] == '"' || p.value[i] == '\\' {
					b.WriteByte('\\')
				}
				b.WriteByte(p.value[i])
			}
			b.WriteByte('"')
		} else {
			b.WriteString(p.value)
		}
	}
	return b.String()
}

func allTokens(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isTokenChar(s[i]) {
			return false
		}
	}
	return true
}

func isQuotedStringTokenChar(c byte) bool { return c == '\t' || c >= 0x20 && c <= 0x7E || c >= 0x80 }

// parseMIMEType is the MIME Sniffing Standard's parse a MIME type.
func parseMIMEType(input string) (mimeType, bool) {
	input = normalizeValue(input)
	i := strings.IndexByte(input, '/')
	if i <= 0 {
		return mimeType{}, false
	}
	typ := input[:i]
	if !allTokens(typ) {
		return mimeType{}, false
	}
	rest := input[i+1:]
	j := strings.IndexByte(rest, ';')
	sub := rest
	if j >= 0 {
		sub, rest = rest[:j], rest[j:]
	} else {
		rest = ""
	}
	sub = strings.TrimRight(sub, " \t\r\n")
	if sub == "" || !allTokens(sub) {
		return mimeType{}, false
	}
	m := mimeType{typ: strings.ToLower(typ), subtype: strings.ToLower(sub)}
	for len(rest) > 0 {
		rest = rest[1:] // the ';'
		rest = strings.TrimLeft(rest, " \t\r\n")
		k := 0
		for k < len(rest) && rest[k] != ';' && rest[k] != '=' {
			k++
		}
		name := strings.ToLower(rest[:k])
		rest = rest[k:]
		if len(rest) > 0 && rest[0] == ';' {
			continue
		}
		if len(rest) == 0 {
			break
		}
		rest = rest[1:] // the '='
		var value string
		if len(rest) > 0 && rest[0] == '"' {
			var b strings.Builder
			k := 1
			for k < len(rest) {
				c := rest[k]
				if c == '\\' {
					k++
					if k < len(rest) {
						b.WriteByte(rest[k])
						k++
						continue
					}
					b.WriteByte('\\')
					break
				}
				if c == '"' {
					k++
					break
				}
				b.WriteByte(c)
				k++
			}
			value = b.String()
			e := strings.IndexByte(rest[k:], ';')
			if e < 0 {
				rest = ""
			} else {
				rest = rest[k+e:]
			}
		} else {
			e := strings.IndexByte(rest, ';')
			if e < 0 {
				value, rest = rest, ""
			} else {
				value, rest = rest[:e], rest[e:]
			}
			value = strings.TrimRight(value, " \t\r\n")
			if value == "" {
				continue
			}
		}
		if name == "" || !allTokens(name) {
			continue
		}
		ok := true
		for x := 0; x < len(value); x++ {
			if !isQuotedStringTokenChar(value[x]) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if _, dup := m.param(name); !dup {
			m.params = append(m.params, mimeParam{name, value})
		}
	}
	return m, true
}

// extractMIMEType is the Fetch Standard's extract a MIME type over a combined Content-Type value.
func extractMIMEType(value string) (mimeType, bool) {
	var mt mimeType
	found := false
	charset := ""
	hasCharset := false
	essence := ""
	for _, v := range splitHeaderValues(value) {
		temp, ok := parseMIMEType(v)
		if !ok || temp.essence() == "*/*" {
			continue
		}
		mt = temp
		found = true
		if mt.essence() != essence {
			charset, hasCharset = "", false
			if c, ok := mt.param("charset"); ok {
				charset, hasCharset = c, true
			}
			essence = mt.essence()
		} else if _, ok := mt.param("charset"); !ok && hasCharset {
			mt.params = append(mt.params, mimeParam{"charset", charset})
		}
	}
	return mt, found
}

// splitHeaderValues is "get, decode, and split": values split at commas outside quoted strings.
func splitHeaderValues(v string) []string {
	var out []string
	var b strings.Builder
	inQuote := false
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case inQuote && c == '\\' && i+1 < len(v):
			b.WriteByte(c)
			i++
			b.WriteByte(v[i])
			continue
		case c == '"':
			inQuote = !inQuote
		case c == ',' && !inQuote:
			out = append(out, strings.Trim(b.String(), " \t"))
			b.Reset()
			continue
		}
		b.WriteByte(c)
	}
	return append(out, strings.Trim(b.String(), " \t"))
}
