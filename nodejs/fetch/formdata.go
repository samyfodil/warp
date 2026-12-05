package fetch

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"io"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/blob"
	"github.com/samyfodil/warp/nodejs/internal/textcodec"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
	"github.com/samyfodil/warp/nodejs/webstreams"
)

// formData is a FormData's entry names; their values (strings and Files) are the same indices of
// the object's values array.
type formData struct {
	names []string
}

var formValues = js.NewPrivate("fetch.formValues")

func (s *state) fdValues(o js.Value) js.Value {
	v, err := o.GetPrivate(formValues)
	if err != nil {
		return js.Value{}
	}
	return v
}

func (s *state) newFormData() (js.Value, *formData, error) {
	fd := &formData{}
	o, err := s.formDataClass.New(fd)
	if err != nil {
		return js.Value{}, nil, err
	}
	vals, err := s.r.NewArray()
	if err != nil {
		return js.Value{}, nil, err
	}
	return o, fd, o.SetPrivate(formValues, vals)
}

// entryValue is undici's makeEntry's value: a string as it is; a Blob made a File (named "blob" or
// filename).
func (s *state) entryValue(value js.Value, filename *string) (js.Value, error) {
	r := s.r
	d, ok := blob.Of(r, value)
	if !ok {
		str, err := webidl.USVString(value)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(str)
	}
	isFile := false
	if f, ok := blob.Of(r, value); ok {
		isFile = f.IsFile()
	}
	if isFile && filename == nil {
		return value, nil
	}
	name := "blob"
	if filename != nil {
		name = *filename
	}
	parts, err := r.NewArray(value)
	if err != nil {
		return js.Value{}, err
	}
	opts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.Set("type", d.Type()); err != nil {
		return js.Value{}, err
	}
	if isFile {
		lm, err := value.Get("lastModified")
		if err != nil {
			return js.Value{}, err
		}
		if err := opts.Set("lastModified", lm); err != nil {
			return js.Value{}, err
		}
	}
	return r.New(s.fileCtor, parts, s.val(name), opts)
}

func (s *state) defineFormData() error {
	r := s.r
	var err error
	if s.formDataClass, err = webidl.NewScopedClassAs(r, "_FormData", "FormData", 1, func(call js.FunctionCall) (any, error) {
		if form := call.Argument(0); !form.IsUndefined() {
			return nil, typeError(r, "FormData constructor", "Argument 1 could not be converted to: undefined.")
		}
		if err := r.SetHostData(call.This, &formData{}); err != nil {
			return nil, err
		}
		vals, err := r.NewArray()
		if err != nil {
			return nil, err
		}
		return nil, call.This.SetPrivate(formValues, vals)
	}); err != nil {
		return err
	}
	this := func(call js.FunctionCall) (*formData, error) {
		fd, ok := webidl.Data[*formData](r, call.This)
		if !ok {
			return nil, illegalInvocation(r)
		}
		return fd, nil
	}
	c := s.formDataClass
	addOrSet := func(set bool, prefix, verb string) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			fd, err := this(call)
			if err != nil {
				return js.Value{}, err
			}
			if err := argCount(r, call, 2, prefix); err != nil {
				return js.Value{}, err
			}
			value := call.Argument(1)
			_, isBlob := blob.Of(r, value)
			if len(call.Arguments) == 3 && !isBlob {
				return js.Value{}, webidl.Throw(r, "TypeError", "Failed to execute '"+verb+"' on 'FormData': parameter 2 is not of type 'Blob'")
			}
			name, err := webidl.USVString(call.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			var filename *string
			if len(call.Arguments) == 3 {
				f, err := webidl.USVString(call.Argument(2))
				if err != nil {
					return js.Value{}, err
				}
				filename = &f
			}
			v, err := s.entryValue(value, filename)
			if err != nil {
				return js.Value{}, err
			}
			vals := s.fdValues(call.This)
			if set {
				if i := indexOf(fd.names, name); i >= 0 {
					keepNames := []string{}
					keepVals := []js.Value{}
					for j, n := range fd.names {
						switch {
						case j == i:
							keepNames, keepVals = append(keepNames, name), append(keepVals, v)
						case n != name:
							keepNames, keepVals = append(keepNames, n), append(keepVals, s.index(vals, j))
						}
					}
					fd.names = keepNames
					arr, err := r.NewArray(keepVals...)
					if err != nil {
						return js.Value{}, err
					}
					return js.Value{}, call.This.SetPrivate(formValues, arr)
				}
			}
			fd.names = append(fd.names, name)
			return js.Value{}, vals.SetKey(s.val(len(fd.names)-1), v)
		}
	}
	if err := c.Method("append", 2, addOrSet(false, "FormData.append", "append")); err != nil {
		return err
	}
	if err := c.Method("set", 2, addOrSet(true, "FormData.set", "set")); err != nil {
		return err
	}
	nameOnly := func(call js.FunctionCall, prefix string) (*formData, string, error) {
		fd, err := this(call)
		if err != nil {
			return nil, "", err
		}
		if err := argCount(r, call, 1, prefix); err != nil {
			return nil, "", err
		}
		name, err := webidl.USVString(call.Argument(0))
		return fd, name, err
	}
	if err := c.Method("delete", 1, func(call js.FunctionCall) (js.Value, error) {
		fd, name, err := nameOnly(call, "FormData.delete")
		if err != nil {
			return js.Value{}, err
		}
		vals := s.fdValues(call.This)
		var keepNames []string
		var keepVals []js.Value
		for j, n := range fd.names {
			if n != name {
				keepNames, keepVals = append(keepNames, n), append(keepVals, s.index(vals, j))
			}
		}
		fd.names = keepNames
		arr, err := r.NewArray(keepVals...)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, call.This.SetPrivate(formValues, arr)
	}); err != nil {
		return err
	}
	if err := c.Method("get", 1, func(call js.FunctionCall) (js.Value, error) {
		fd, name, err := nameOnly(call, "FormData.get")
		if err != nil {
			return js.Value{}, err
		}
		if i := indexOf(fd.names, name); i >= 0 {
			return s.index(s.fdValues(call.This), i), nil
		}
		return r.ToValue(nil)
	}); err != nil {
		return err
	}
	if err := c.Method("getAll", 1, func(call js.FunctionCall) (js.Value, error) {
		fd, name, err := nameOnly(call, "FormData.getAll")
		if err != nil {
			return js.Value{}, err
		}
		vals := s.fdValues(call.This)
		var out []js.Value
		for j, n := range fd.names {
			if n == name {
				out = append(out, s.index(vals, j))
			}
		}
		return r.NewArray(out...)
	}); err != nil {
		return err
	}
	if err := c.Method("has", 1, func(call js.FunctionCall) (js.Value, error) {
		fd, name, err := nameOnly(call, "FormData.has")
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(indexOf(fd.names, name) >= 0)
	}); err != nil {
		return err
	}
	if err := c.Method("forEach", 1, func(call js.FunctionCall) (js.Value, error) {
		fd, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		cb := call.Argument(0)
		if !cb.IsFunction() {
			return js.Value{}, webidl.Throw(r, "TypeError", "Failed to execute 'forEach' on 'FormData': parameter 1 is not of type 'Function'.")
		}
		for i := 0; i < len(fd.names); i++ {
			if _, err := cb.Call(call.Argument(1), s.index(s.fdValues(call.This), i), s.val(fd.names[i]), call.This); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, nil
	}); err != nil {
		return err
	}
	if s.formDataIteratorProto, err = s.iteratorProto("FormData Iterator"); err != nil {
		return err
	}
	for kind, name := range []string{"keys", "values", "entries"} {
		if err := c.Method(name, 0, func(call js.FunctionCall) (js.Value, error) {
			if _, err := this(call); err != nil {
				return js.Value{}, err
			}
			it, err := r.NewHostObject(s.formDataIteratorProto, &listIterator{kind: kind})
			if err != nil {
				return js.Value{}, err
			}
			return it, it.SetPrivate(iteratorTarget, call.This)
		}); err != nil {
			return err
		}
	}
	iterSym, err := r.Symbol("iterator")
	if err != nil {
		return err
	}
	if err := c.Alias(iterSym, "entries"); err != nil {
		return err
	}
	return webidl.DefineInspect(r, c.Proto, webidl.InspectAsGiven, func(this js.Value) (string, js.Value, error) {
		fd, ok := webidl.Data[*formData](r, this)
		if !ok {
			return "", js.Value{}, nil
		}
		o, err := r.NewObject()
		if err != nil {
			return "", js.Value{}, err
		}
		vals := s.fdValues(this)
		for i, n := range fd.names {
			v := s.index(vals, i)
			prev, err := o.Get(n)
			if err != nil {
				return "", js.Value{}, err
			}
			switch {
			case prev.IsUndefined():
				err = o.Set(n, v)
			case prev.IsArray():
				_, err = s.callMethod(prev, "push", v)
			default:
				var arr js.Value
				if arr, err = r.NewArray(prev, v); err == nil {
					err = o.Set(n, arr)
				}
			}
			if err != nil {
				return "", js.Value{}, err
			}
		}
		return "FormData", o, nil
	})
}

func indexOf(names []string, name string) int {
	for i, n := range names {
		if n == name {
			return i
		}
	}
	return -1
}

func (s *state) index(a js.Value, i int) js.Value {
	v, err := a.GetKey(s.val(i))
	if err != nil {
		return js.Value{}
	}
	return v
}

// ── multipart serialization ─────────────────────────────────────────────────────────────────────

func escapeName(str string) string {
	return strings.NewReplacer("\n", "%0A", "\r", "%0D", "\"", "%22").Replace(str)
}

func normalizeLinefeeds(v string) string {
	v = strings.ReplaceAll(v, "\r\n", "\n")
	v = strings.ReplaceAll(v, "\r", "\n")
	return strings.ReplaceAll(v, "\n", "\r\n")
}

// serializeFormData lays a FormData out as undici does: the boundary, the parts (byte chunks and
// the Files between them) as a JS array, and the length.
func (s *state) serializeFormData(fd *formData, o js.Value) (string, js.Value, int64, error) {
	r := s.r
	ent := hostos.EntropyReader(r.Host())
	if ent == nil {
		return "", js.Value{}, 0, webidl.Coded(r, "Error", "ERR_NO_CRYPTO", "Node.js is not compiled with OpenSSL crypto support")
	}
	var rb [8]byte
	if _, err := io.ReadFull(ent, rb[:]); err != nil {
		return "", js.Value{}, 0, err
	}
	n := binary.LittleEndian.Uint64(rb[:]) % 100000000000
	digits := strconv.FormatUint(n, 10)
	boundary := "----formdata-undici-0" + strings.Repeat("0", 11-len(digits)) + digits
	prefix := "--" + boundary + "\r\nContent-Disposition: form-data"
	vals := s.fdValues(o)
	var parts []js.Value
	var length int64
	chunk := func(str string) error {
		u8, err := s.uint8Array([]byte(str))
		if err != nil {
			return err
		}
		parts = append(parts, u8)
		length += int64(len(str))
		return nil
	}
	for i, name := range fd.names {
		v := s.index(vals, i)
		if v.IsString() {
			if err := chunk(prefix + "; name=\"" + escapeName(normalizeLinefeeds(name)) + "\"\r\n\r\n" + normalizeLinefeeds(webidl.ToWellFormed(v.String())) + "\r\n"); err != nil {
				return "", js.Value{}, 0, err
			}
			continue
		}
		d, _ := blob.Of(r, v)
		head := prefix + "; name=\"" + escapeName(normalizeLinefeeds(name)) + "\""
		if d.Name() != "" {
			head += "; filename=\"" + escapeName(d.Name()) + "\""
		}
		typ := d.Type()
		if typ == "" {
			typ = "application/octet-stream"
		}
		if err := chunk(head + "\r\nContent-Type: " + typ + "\r\n\r\n"); err != nil {
			return "", js.Value{}, 0, err
		}
		parts = append(parts, v)
		length += d.Size()
		if err := chunk("\r\n"); err != nil {
			return "", js.Value{}, 0, err
		}
	}
	if err := chunk("--" + boundary + "--"); err != nil {
		return "", js.Value{}, 0, err
	}
	arr, err := r.NewArray(parts...)
	return boundary, arr, length, err
}

// formDataStreamState is a multipart body's stream: the next of its parts to hand over.
type formDataStreamState struct{ next int }

var formParts = js.NewPrivate("fetch.formParts")

func (s *state) formDataStream(parts js.Value) (js.Value, error) {
	r := s.r
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	st, err := r.NewHostObject(null, &formDataStreamState{})
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetPrivate(formParts, parts); err != nil {
		return js.Value{}, err
	}
	pull, err := r.Bind(s.fns["formPull"], 1, st)
	if err != nil {
		return js.Value{}, err
	}
	return webstreams.NewByteStream(r, pull, js.Value{})
}

// formPull(state, controller) hands over the next part: a chunk, or a File's bytes.
func (s *state) formPull(call js.FunctionCall) (js.Value, error) {
	r := s.r
	stv, controller := call.Argument(0), call.Argument(1)
	st, ok := webidl.Data[*formDataStreamState](r, stv)
	if !ok {
		return js.Value{}, nil
	}
	parts, err := stv.GetPrivate(formParts)
	if err != nil {
		return js.Value{}, err
	}
	if st.next >= s.length(parts) {
		return js.Value{}, webstreams.Close(r, controller)
	}
	part := s.index(parts, st.next)
	st.next++
	if d, ok := blob.Of(r, part); ok {
		if b, ok := d.Bytes(); ok {
			if len(b) == 0 {
				return js.Value{}, nil
			}
			u8, err := s.uint8Array(append([]byte(nil), b...))
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, webstreams.Enqueue(r, controller, u8)
		}
		p, err := s.callMethod(part, "bytes")
		if err != nil {
			return js.Value{}, err
		}
		onOK, err := r.Bind(s.fns["enqueueLast"], 1, controller)
		if err != nil {
			return js.Value{}, err
		}
		return r.PromiseThen(p, onOK, js.Value{})
	}
	b, _ := r.Bytes(part)
	u8, err := s.uint8Array(append([]byte(nil), b...))
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, webstreams.Enqueue(r, controller, u8)
}

func (s *state) length(a js.Value) int {
	n, err := a.Get("length")
	if err != nil {
		return 0
	}
	f, _ := n.ToNumber()
	return int(f)
}

// ── parsing ─────────────────────────────────────────────────────────────────────────────────────

var errParse = "Failed to parse body as FormData."

// parseMultipart is undici's multipartFormDataParser.
func (s *state) parseMultipart(input []byte, mt mimeType) (js.Value, error) {
	r := s.r
	fail := func() (js.Value, error) { return js.Value{}, webidl.Throw(r, "TypeError", errParse) }
	b, ok := mt.param("boundary")
	if !ok {
		return fail()
	}
	boundary := []byte("--" + b)
	o, fd, err := s.newFormData()
	if err != nil {
		return js.Value{}, err
	}
	pos := 0
	for pos+1 < len(input) && input[pos] == '\r' && input[pos+1] == '\n' {
		pos += 2
	}
	end := len(input)
	for end >= 2 && input[end-1] == '\n' && input[end-2] == '\r' {
		end -= 2
	}
	input = input[:end]
	for {
		if !bytes.HasPrefix(input[pos:], boundary) {
			return fail()
		}
		pos += len(boundary)
		if pos == len(input)-2 && bytes.HasPrefix(input[pos:], []byte("--")) ||
			pos == len(input)-4 && bytes.HasPrefix(input[pos:], []byte("--\r\n")) {
			return o, nil
		}
		if pos+1 >= len(input) || input[pos] != '\r' || input[pos+1] != '\n' {
			return fail()
		}
		pos += 2
		h, np, ok := parseMultipartHeaders(input, pos)
		if !ok {
			return fail()
		}
		pos = np + 2
		idx := bytes.Index(input[pos:], boundary[2:])
		if idx < 0 || idx < 4 {
			return fail()
		}
		bodyBytes := input[pos : pos+idx-4]
		pos += len(bodyBytes)
		if h.encoding == "base64" {
			dec, err := base64.StdEncoding.DecodeString(string(bodyBytes))
			if err != nil {
				dec = nil
			}
			bodyBytes = dec
		}
		if pos+1 >= len(input) || input[pos] != '\r' || input[pos+1] != '\n' {
			return fail()
		}
		pos += 2
		var value js.Value
		if h.filename != nil {
			ct := "text/plain"
			if h.contentType != nil {
				ct = *h.contentType
				for i := 0; i < len(ct); i++ {
					if ct[i] >= 0x80 {
						ct = ""
						break
					}
				}
			}
			bl, err := blob.FromBytes(r, append([]byte(nil), bodyBytes...), "")
			if err != nil {
				return js.Value{}, err
			}
			parts, err := r.NewArray(bl)
			if err != nil {
				return js.Value{}, err
			}
			opts, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			if err := opts.Set("type", ct); err != nil {
				return js.Value{}, err
			}
			if value, err = r.New(s.fileCtor, parts, s.val(*h.filename), opts); err != nil {
				return js.Value{}, err
			}
		} else if value, err = r.ToValue(textcodec.DecodeUTF8(bodyBytes)); err != nil {
			return js.Value{}, err
		}
		fd.names = append(fd.names, h.name)
		if err := s.fdValues(o).SetKey(s.val(len(fd.names)-1), value); err != nil {
			return js.Value{}, err
		}
	}
}

type partHeaders struct {
	name                  string
	filename, contentType *string
	encoding              string
}

func parseMultipartHeaders(input []byte, pos int) (partHeaders, int, bool) {
	var h partHeaders
	hasName := false
	for {
		if pos+1 < len(input) && input[pos] == '\r' && input[pos+1] == '\n' {
			return h, pos, hasName
		}
		start := pos
		for pos < len(input) && input[pos] != '\n' && input[pos] != '\r' && input[pos] != ':' {
			pos++
		}
		name := strings.Trim(string(input[start:pos]), " \t")
		if !isValidHeaderName(name) {
			return h, pos, false
		}
		if pos >= len(input) || input[pos] != ':' {
			return h, pos, false
		}
		pos++
		for pos < len(input) && (input[pos] == ' ' || input[pos] == '\t') {
			pos++
		}
		switch strings.ToLower(name) {
		case "content-disposition":
			hasName, h.filename = false, nil
			if !bytes.HasPrefix(input[pos:], []byte("form-data; name=\"")) {
				return h, pos, false
			}
			pos += 17
			n, np, ok := parsePartName(input, pos)
			if !ok {
				return h, pos, false
			}
			h.name, hasName, pos = n, true, np
			if bytes.HasPrefix(input[pos:], []byte("; filename")) {
				check := pos + 10
				if check < len(input) && input[check] == '*' {
					pos++
					check++
				}
				if check+1 >= len(input) || input[check] != '=' || input[check+1] != '"' {
					return h, pos, false
				}
				pos += 12
				f, np, ok := parsePartName(input, pos)
				if !ok {
					return h, pos, false
				}
				h.filename, pos = &f, np
			}
		case "content-type", "content-transfer-encoding":
			start := pos
			for pos < len(input) && input[pos] != '\n' && input[pos] != '\r' {
				pos++
			}
			v := strings.TrimRight(string(input[start:pos]), " \t")
			if strings.EqualFold(name, "content-type") {
				h.contentType = &v
			} else {
				h.encoding = v
			}
		default:
			for pos < len(input) && input[pos] != '\n' && input[pos] != '\r' {
				pos++
			}
		}
		if pos+1 >= len(input) || input[pos] != '\r' && input[pos+1] != '\n' {
			return h, pos, false
		}
		pos += 2
	}
}

func parsePartName(input []byte, pos int) (string, int, bool) {
	start := pos
	for pos < len(input) && input[pos] != '\n' && input[pos] != '\r' && input[pos] != '"' {
		pos++
	}
	if pos >= len(input) || input[pos] != '"' {
		return "", pos, false
	}
	name := textcodec.DecodeUTF8(input[start:pos])
	name = replaceFold(name, "%0A", "\n")
	name = replaceFold(name, "%0D", "\r")
	name = strings.ReplaceAll(name, "%22", "\"")
	return name, pos + 1, true
}

// replaceFold replaces old (ASCII, any case) with new.
func replaceFold(s, old, new string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if i+len(old) <= len(s) && strings.EqualFold(s[i:i+len(old)], old) {
			b.WriteString(new)
			i += len(old)
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// parseURLEncoded is the application/x-www-form-urlencoded parser into a FormData.
func (s *state) parseURLEncoded(input []byte) (js.Value, error) {
	o, fd, err := s.newFormData()
	if err != nil {
		return js.Value{}, err
	}
	vals := s.fdValues(o)
	for _, seq := range bytes.Split(input, []byte("&")) {
		if len(seq) == 0 {
			continue
		}
		name, value := seq, []byte(nil)
		if i := bytes.IndexByte(seq, '='); i >= 0 {
			name, value = seq[:i], seq[i+1:]
		}
		n := textcodec.DecodeUTF8NoBOM(whatwgurl.PercentDecodeBytes(bytes.ReplaceAll(name, []byte("+"), []byte(" "))))
		v := textcodec.DecodeUTF8NoBOM(whatwgurl.PercentDecodeBytes(bytes.ReplaceAll(value, []byte("+"), []byte(" "))))
		fd.names = append(fd.names, n)
		if err := vals.SetKey(s.val(len(fd.names)-1), s.val(v)); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// listIterator is a FormData iterator: the entries' kind and the next index, the target a private
// value of the iterator.
type listIterator struct {
	kind  int
	index int
}

func (*listIterator) LibObject() {}

// iteratorProto makes a %...IteratorPrototype% named tag, whose next() walks a FormData's entries.
func (s *state) iteratorProto(tag string) (js.Value, error) {
	r := s.r
	base, err := iteratorPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	proto, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(base); err != nil {
		return js.Value{}, err
	}
	next, err := r.NewScopedFunction("next", func(call js.FunctionCall) (js.Value, error) {
		it, ok := webidl.Data[*listIterator](r, call.This)
		if !ok {
			return js.Value{}, webidl.Throw(r, "TypeError", "'next' called on an object that does not implement interface "+tag+".")
		}
		target, err := call.This.GetPrivate(iteratorTarget)
		if err != nil {
			return js.Value{}, err
		}
		fd, _ := webidl.Data[*formData](r, target)
		res, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if it.index >= len(fd.names) {
			if err := res.Set("value", js.Value{}); err != nil {
				return js.Value{}, err
			}
			return res, res.Set("done", true)
		}
		i := it.index
		it.index++
		name, value := s.val(fd.names[i]), s.index(s.fdValues(target), i)
		var v js.Value
		switch it.kind {
		case 0:
			v = name
		case 1:
			v = value
		default:
			if v, err = r.NewArray(name, value); err != nil {
				return js.Value{}, err
			}
		}
		if err := res.Set("value", v); err != nil {
			return js.Value{}, err
		}
		return res, res.Set("done", false)
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineDataProperty("next", next, true, true, true); err != nil {
		return js.Value{}, err
	}
	tagSym, err := r.Symbol("toStringTag")
	if err != nil {
		return js.Value{}, err
	}
	return proto, proto.DefineDataProperty(tagSym, s.val(tag), false, false, true)
}
