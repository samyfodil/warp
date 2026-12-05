package fetch

import (
	"sort"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// headerEntry is one name in a header list: its lowercase form, the case it was first given in, and
// its value (several appends joined).
type headerEntry struct {
	lower, name, value string
}

// headerList is undici's HeadersList: names in the order first added, values joined on append, and
// set-cookie's values kept apart as well. Names and values are byte strings.
type headerList struct {
	entries []headerEntry
	cookies []string
}

func (l *headerList) find(lower string) int {
	for i := range l.entries {
		if l.entries[i].lower == lower {
			return i
		}
	}
	return -1
}

func (l *headerList) contains(name string) bool { return l.find(strings.ToLower(name)) >= 0 }

func (l *headerList) get(name string) (string, bool) {
	if i := l.find(strings.ToLower(name)); i >= 0 {
		return l.entries[i].value, true
	}
	return "", false
}

func (l *headerList) append(name, value string) {
	lower := strings.ToLower(name)
	if i := l.find(lower); i >= 0 {
		delim := ", "
		if lower == "cookie" {
			delim = "; "
		}
		l.entries[i].value += delim + value
	} else {
		l.entries = append(l.entries, headerEntry{lower, name, value})
	}
	if lower == "set-cookie" {
		l.cookies = append(l.cookies, value)
	}
}

func (l *headerList) set(name, value string) {
	lower := strings.ToLower(name)
	if lower == "set-cookie" {
		l.cookies = []string{value}
	}
	if i := l.find(lower); i >= 0 {
		l.entries[i] = headerEntry{lower, name, value}
		return
	}
	l.entries = append(l.entries, headerEntry{lower, name, value})
}

func (l *headerList) delete(name string) {
	lower := strings.ToLower(name)
	if lower == "set-cookie" {
		l.cookies = nil
	}
	if i := l.find(lower); i >= 0 {
		l.entries = append(l.entries[:i], l.entries[i+1:]...)
	}
}

func (l *headerList) clone() *headerList {
	return &headerList{entries: append([]headerEntry(nil), l.entries...), cookies: append([]string(nil), l.cookies...)}
}

// sorted is "sort and combine": lowercase names in order, set-cookie's values one pair each.
func (l *headerList) sorted() [][2]string {
	names := make([][2]string, 0, len(l.entries))
	for _, e := range l.entries {
		names = append(names, [2]string{e.lower, e.value})
	}
	sort.SliceStable(names, func(i, j int) bool { return names[i][0] < names[j][0] })
	if len(l.cookies) <= 1 {
		return names
	}
	out := make([][2]string, 0, len(names)+len(l.cookies))
	for _, nv := range names {
		if nv[0] == "set-cookie" {
			for _, c := range l.cookies {
				out = append(out, [2]string{nv[0], c})
			}
			continue
		}
		out = append(out, nv)
	}
	return out
}

// Header guards.
const (
	guardNone = iota
	guardRequest
	guardRequestNoCORS
	guardResponse
	guardImmutable
)

// headers is a Headers object's Go data: its list (which a Request or Response shares) and guard.
type headers struct {
	list  *headerList
	guard int
}

func isTokenChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
}

// isValidHeaderName is a token.
func isValidHeaderName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isTokenChar(s[i]) {
			return false
		}
	}
	return true
}

func isHTTPWhitespace(c byte) bool { return c == '\n' || c == '\r' || c == '\t' || c == ' ' }

// normalizeValue strips leading and trailing HTTP whitespace.
func normalizeValue(v string) string {
	i, j := 0, len(v)
	for j > i && isHTTPWhitespace(v[j-1]) {
		j--
	}
	for j > i && isHTTPWhitespace(v[i]) {
		i++
	}
	return v[i:j]
}

// isValidHeaderValue has no NUL, CR or LF, nor leading or trailing tab or space.
func isValidHeaderValue(v string) bool {
	if v == "" {
		return true
	}
	if v[0] == '\t' || v[0] == ' ' || v[len(v)-1] == '\t' || v[len(v)-1] == ' ' {
		return false
	}
	return strings.IndexAny(v, "\x00\r\n") < 0
}

// typeError is undici's webidl exception: a TypeError "header: message".
func typeError(r *js.Runtime, header, msg string) error {
	return webidl.Throw(r, "TypeError", header+": "+msg)
}

// illegalInvocation is undici's brand-check failure, a script's TypeError with node's code.
func illegalInvocation(r *js.Runtime) error {
	e, err := webidl.ScriptError(r, "TypeError", "Illegal invocation")
	if err == nil {
		err = e.Set("code", "ERR_INVALID_THIS")
	}
	return nerrors.Throw(e, err)
}

func argCount(r *js.Runtime, call js.FunctionCall, n int, ctx string) error {
	if len(call.Arguments) >= n {
		return nil
	}
	plural := "s"
	if n == 1 {
		plural = ""
	}
	only := ""
	if len(call.Arguments) > 0 {
		only = " only"
	}
	return typeError(r, ctx, strconv.Itoa(n)+" argument"+plural+" required, but"+only+" "+strconv.Itoa(len(call.Arguments))+" found.")
}

// byteString is undici's ByteString converter.
func (s *state) byteString(v js.Value, prefix, argument string) (string, error) {
	if v.IsSymbol() {
		return "", typeError(s.r, prefix, argument+" is a symbol, which cannot be converted to a DOMString.")
	}
	str, err := v.ToString()
	if err != nil {
		return "", err
	}
	for i, c := range []rune(str) {
		if c > 0xFF {
			return "", webidl.Throw(s.r, "TypeError", "Cannot convert argument to a ByteString because the character at index "+
				strconv.Itoa(i)+" has a value of "+strconv.Itoa(int(c))+" which is greater than 255.")
		}
	}
	return latin1(str), nil
}

// latin1 is a string of code points up to 0xFF as one byte each.
func latin1(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	b := make([]byte, 0, len(s))
	for _, c := range s {
		b = append(b, byte(c))
	}
	return string(b)
}

func (s *state) str(b string) js.Value { return s.val(webidl.Latin1ToString(b)) }

func (s *state) val(x any) js.Value {
	v, err := s.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

// appendHeader is undici's appendHeader: validate, check the guard, append.
func (s *state) appendHeader(h *headers, name, value, prefix string) error {
	value = normalizeValue(value)
	if !isValidHeaderName(name) {
		return typeError(s.r, prefix, "\""+webidl.Latin1ToString(name)+"\" is an invalid header name.")
	}
	if !isValidHeaderValue(value) {
		return typeError(s.r, prefix, "\""+webidl.Latin1ToString(value)+"\" is an invalid header value.")
	}
	if h.guard == guardImmutable {
		return webidl.Throw(s.r, "TypeError", "immutable")
	}
	h.list.append(name, value)
	return nil
}

// fill is undici's fill over a HeadersInit: a Headers, a sequence of pairs, or a record.
func (s *state) fill(h *headers, init js.Value, prefix string) error {
	r := s.r
	if !init.IsObject() {
		return typeError(r, "Headers constructor", "Argument 1 could not be converted to one of: sequence<sequence<ByteString>>, record<ByteString, ByteString>.")
	}
	if src, ok := webidl.Data[*headers](r, init); ok && s.iteratesAsEntries(init) {
		for _, e := range src.list.entries {
			if e.lower == "set-cookie" {
				for _, c := range src.list.cookies {
					if err := s.appendHeader(h, e.name, c, "Headers.append"); err != nil {
						return err
					}
				}
				continue
			}
			if err := s.appendHeader(h, e.name, e.value, "Headers.append"); err != nil {
				return err
			}
		}
		return nil
	}
	iterSym, err := r.Symbol("iterator")
	if err != nil {
		return err
	}
	method, err := init.GetKey(iterSym)
	if err != nil {
		return err
	}
	if method.IsFunction() {
		items, err := r.Iterate(init)
		if err != nil {
			return err
		}
		for i, item := range items {
			if !item.IsObject() {
				return typeError(r, prefix, "init["+strconv.Itoa(i)+"] ("+webidl.Inspect(r, item)+") is not iterable.")
			}
			pair, err := r.Iterate(item)
			if err != nil {
				return err
			}
			if len(pair) != 2 {
				return typeError(r, "Headers constructor", "expected name/value pair to be length 2, found "+strconv.Itoa(len(pair))+".")
			}
			name, err := s.byteString(pair[0], prefix, "init["+strconv.Itoa(i)+"][0]")
			if err != nil {
				return err
			}
			value, err := s.byteString(pair[1], prefix, "init["+strconv.Itoa(i)+"][1]")
			if err != nil {
				return err
			}
			if err := s.appendHeader(h, name, value, "Headers.append"); err != nil {
				return err
			}
		}
		return nil
	}
	keys, err := s.ownKeys.Call(js.Value{}, init)
	if err != nil {
		return err
	}
	ks, err := r.Iterate(keys)
	if err != nil {
		return err
	}
	for _, k := range ks {
		desc, err := s.getOwnPropertyDescriptor.Call(js.Value{}, init, k)
		if err != nil {
			return err
		}
		if desc.IsUndefined() {
			continue
		}
		enumerable, err := desc.Get("enumerable")
		if err != nil {
			return err
		}
		if !enumerable.ToBoolean() {
			continue
		}
		name, err := s.byteString(k, prefix, "Key")
		if err != nil {
			return err
		}
		v, err := init.GetKey(k)
		if err != nil {
			return err
		}
		value, err := s.byteString(v, prefix, "init["+name+"]")
		if err != nil {
			return err
		}
		if err := s.appendHeader(h, name, value, "Headers.append"); err != nil {
			return err
		}
	}
	return nil
}

// iteratesAsEntries reports whether a Headers still iterates with Headers.prototype.entries (undici
// takes its list directly then).
func (s *state) iteratesAsEntries(v js.Value) bool {
	iterSym, err := s.r.Symbol("iterator")
	if err != nil {
		return false
	}
	it, err := v.GetKey(iterSym)
	return err == nil && it.SameAs(s.headersEntries)
}

// newHeaders makes a Headers over list (shared), with guard.
func (s *state) newHeaders(list *headerList, guard int) (js.Value, error) {
	return s.headersClass.New(&headers{list: list, guard: guard})
}

type headersIterator struct {
	kind  int // 0 keys, 1 values, 2 entries
	index int
}

func (*headersIterator) LibObject() {}

var iteratorTarget = js.NewPrivate("fetch.iteratorTarget")

func (s *state) defineHeaders() error {
	r := s.r
	var err error
	if s.headersClass, err = webidl.NewScopedClassAs(r, "_Headers", "Headers", 0, func(call js.FunctionCall) (any, error) {
		h := &headers{list: &headerList{}}
		if init := call.Argument(0); !init.IsUndefined() {
			if err := s.fill(h, init, "Headers contructor"); err != nil {
				return nil, err
			}
		}
		return h, nil
	}); err != nil {
		return err
	}
	this := func(call js.FunctionCall) (*headers, error) {
		h, ok := webidl.Data[*headers](r, call.This)
		if !ok {
			return nil, illegalInvocation(r)
		}
		return h, nil
	}
	nameArg := func(call js.FunctionCall, prefix string) (*headers, string, error) {
		h, err := this(call)
		if err != nil {
			return nil, "", err
		}
		if err := argCount(r, call, 1, prefix); err != nil {
			return nil, "", err
		}
		name, err := s.byteString(call.Argument(0), prefix, "name")
		if err != nil {
			return nil, "", err
		}
		if !isValidHeaderName(name) {
			return nil, "", typeError(r, prefix, "\""+webidl.Latin1ToString(name)+"\" is an invalid header name.")
		}
		return h, name, nil
	}
	c := s.headersClass
	if err := c.Method("append", 2, func(call js.FunctionCall) (js.Value, error) {
		h, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		if err := argCount(r, call, 2, "Headers.append"); err != nil {
			return js.Value{}, err
		}
		name, err := s.byteString(call.Argument(0), "Headers.append", "name")
		if err != nil {
			return js.Value{}, err
		}
		value, err := s.byteString(call.Argument(1), "Headers.append", "value")
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, s.appendHeader(h, name, value, "Headers.append")
	}); err != nil {
		return err
	}
	if err := c.Method("delete", 1, func(call js.FunctionCall) (js.Value, error) {
		h, name, err := nameArg(call, "Headers.delete")
		if err != nil {
			return js.Value{}, err
		}
		if h.guard == guardImmutable {
			return js.Value{}, webidl.Throw(r, "TypeError", "immutable")
		}
		h.list.delete(name)
		return js.Value{}, nil
	}); err != nil {
		return err
	}
	if err := c.Method("get", 1, func(call js.FunctionCall) (js.Value, error) {
		h, name, err := nameArg(call, "Headers.get")
		if err != nil {
			return js.Value{}, err
		}
		v, ok := h.list.get(name)
		if !ok {
			return r.ToValue(nil)
		}
		return s.str(v), nil
	}); err != nil {
		return err
	}
	if err := c.Method("getSetCookie", 0, func(call js.FunctionCall) (js.Value, error) {
		h, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		vals := make([]js.Value, len(h.list.cookies))
		for i, ck := range h.list.cookies {
			vals[i] = s.str(ck)
		}
		return r.NewArray(vals...)
	}); err != nil {
		return err
	}
	if err := c.Method("has", 1, func(call js.FunctionCall) (js.Value, error) {
		h, name, err := nameArg(call, "Headers.has")
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(h.list.contains(name))
	}); err != nil {
		return err
	}
	if err := c.Method("set", 2, func(call js.FunctionCall) (js.Value, error) {
		h, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		if err := argCount(r, call, 2, "Headers.set"); err != nil {
			return js.Value{}, err
		}
		name, err := s.byteString(call.Argument(0), "Headers.set", "name")
		if err != nil {
			return js.Value{}, err
		}
		value, err := s.byteString(call.Argument(1), "Headers.set", "value")
		if err != nil {
			return js.Value{}, err
		}
		value = normalizeValue(value)
		if !isValidHeaderName(name) {
			return js.Value{}, typeError(r, "Headers.set", "\""+webidl.Latin1ToString(name)+"\" is an invalid header name.")
		}
		if !isValidHeaderValue(value) {
			return js.Value{}, typeError(r, "Headers.set", "\""+webidl.Latin1ToString(value)+"\" is an invalid header value.")
		}
		if h.guard == guardImmutable {
			return js.Value{}, webidl.Throw(r, "TypeError", "immutable")
		}
		h.list.set(name, value)
		return js.Value{}, nil
	}); err != nil {
		return err
	}
	if err := c.Method("forEach", 1, func(call js.FunctionCall) (js.Value, error) {
		h, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		cb := call.Argument(0)
		if !cb.IsFunction() {
			return js.Value{}, webidl.Throw(r, "TypeError", "Failed to execute 'forEach' on 'Headers': parameter 1 is not of type 'Function'.")
		}
		for i := 0; ; i++ {
			pairs := h.list.sorted()
			if i >= len(pairs) {
				return js.Value{}, nil
			}
			if _, err := cb.Call(call.Argument(1), s.str(pairs[i][1]), s.str(pairs[i][0]), call.This); err != nil {
				return js.Value{}, err
			}
		}
	}); err != nil {
		return err
	}
	if err := s.defineHeadersIterator(); err != nil {
		return err
	}
	for kind, name := range []string{"keys", "values", "entries"} {
		if err := c.Method(name, 0, func(call js.FunctionCall) (js.Value, error) {
			if _, err := this(call); err != nil {
				return js.Value{}, err
			}
			it, err := r.NewHostObject(s.headersIteratorProto, &headersIterator{kind: kind})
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
	if s.headersEntries, err = c.Proto.Get("entries"); err != nil {
		return err
	}
	return webidl.DefineInspect(r, c.Proto, webidl.InspectAsGiven, func(this js.Value) (string, js.Value, error) {
		h, ok := webidl.Data[*headers](r, this)
		if !ok {
			return "", js.Value{}, nil
		}
		o, err := r.NewObject()
		if err != nil {
			return "", js.Value{}, err
		}
		for _, e := range h.list.entries {
			if err := o.Set(webidl.Latin1ToString(e.name), webidl.Latin1ToString(e.value)); err != nil {
				return "", js.Value{}, err
			}
		}
		return "Headers", o, nil
	})
}

// defineHeadersIterator makes %HeadersIteratorPrototype%: next() over the target's sorted pairs, read
// afresh at each step.
func (s *state) defineHeadersIterator() error {
	r := s.r
	base, err := iteratorPrototype(r)
	if err != nil {
		return err
	}
	proto, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(base); err != nil {
		return err
	}
	next, err := r.NewScopedFunction("next", func(call js.FunctionCall) (js.Value, error) {
		it, ok := webidl.Data[*headersIterator](r, call.This)
		if !ok {
			return js.Value{}, webidl.Throw(r, "TypeError", "'next' called on an object that does not implement interface Headers Iterator.")
		}
		target, err := call.This.GetPrivate(iteratorTarget)
		if err != nil {
			return js.Value{}, err
		}
		h, _ := webidl.Data[*headers](r, target)
		pairs := h.list.sorted()
		res, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if it.index >= len(pairs) {
			if err := res.Set("value", js.Value{}); err != nil {
				return js.Value{}, err
			}
			return res, res.Set("done", true)
		}
		p := pairs[it.index]
		it.index++
		var v js.Value
		switch it.kind {
		case 0:
			v = s.str(p[0])
		case 1:
			v = s.str(p[1])
		default:
			if v, err = r.NewArray(s.str(p[0]), s.str(p[1])); err != nil {
				return js.Value{}, err
			}
		}
		if err := res.Set("value", v); err != nil {
			return js.Value{}, err
		}
		return res, res.Set("done", false)
	})
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty("next", next, true, true, true); err != nil {
		return err
	}
	tag, err := r.Symbol("toStringTag")
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty(tag, s.val("Headers Iterator"), false, false, true); err != nil {
		return err
	}
	s.headersIteratorProto = proto
	return nil
}

// iteratorPrototype is %IteratorPrototype%: an array iterator's prototype's prototype.
func iteratorPrototype(r *js.Runtime) (js.Value, error) {
	arr, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	sym, err := r.Symbol("iterator")
	if err != nil {
		return js.Value{}, err
	}
	f, err := arr.GetKey(sym)
	if err != nil {
		return js.Value{}, err
	}
	it, err := f.Call(arr)
	if err != nil {
		return js.Value{}, err
	}
	p, err := it.Prototype()
	if err != nil {
		return js.Value{}, err
	}
	return p.Prototype()
}
