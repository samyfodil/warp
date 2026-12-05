package url

import (
	"sort"
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/querystring"
)

// URLSearchParams and its iterator, as node's lib/internal/url.js has them. The list is the
// name/value pairs, flattened, as USVStrings; a URLSearchParams a URL made holds that URL in a
// private slot and tells it of every change.

var privContext = js.NewPrivate("#context")

type paramsData struct{ list []string }

const (
	iterKeys = iota
	iterValues
	iterEntries
)

type iterData struct {
	target *paramsData
	kind   int
	index  int
}

func (*iterData) LibObject() {}

func (m *mod) params(this js.Value) (*paramsData, error) {
	if d, ok := webidl.Data[*paramsData](m.r, this); ok {
		return d, nil
	}
	return nil, errors.InvalidThis(m.r, "URLSearchParams")
}

// modified tells the URL a URLSearchParams belongs to that it changed.
func (m *mod) modified(this js.Value) error {
	ctx, err := this.GetPrivate(privContext)
	if err != nil || !ctx.IsObject() {
		return err
	}
	return m.searchParamsModified(ctx)
}

func (m *mod) constructParams(call js.FunctionCall) (any, error) {
	r := m.r
	if err := m.markUncloneable(call.This); err != nil {
		return nil, err
	}
	d := &paramsData{}
	init := call.Argument(0)
	switch {
	case init.IsNullish():
	case init.IsObject():
		method, err := init.GetKey(m.iteratorSym)
		if err != nil {
			return nil, err
		}
		own, err := call.This.GetKey(m.iteratorSym)
		if err != nil {
			return nil, err
		}
		if src, ok := webidl.Data[*paramsData](r, init); ok && method.SameAs(own) {
			// Not in the spec: another URLSearchParams is copied without its generic iterator.
			d.list = append([]string(nil), src.list...)
			break
		}
		if !method.IsNullish() {
			if !method.IsFunction() {
				return nil, errors.Coded(r, "TypeError", "ERR_ARG_NOT_ITERABLE", "Query pairs must be iterable")
			}
			if err := m.pairsFrom(init, d); err != nil {
				return nil, err
			}
			break
		}
		if err := m.recordFrom(init, d); err != nil {
			return nil, err
		}
	default:
		s, err := init.ToString()
		if err != nil {
			return nil, err
		}
		if s = webidl.ToWellFormed(s); s != "" {
			d.list, err = m.parseParams(s)
			if err != nil {
				return nil, err
			}
		}
	}
	return d, nil
}

func (m *mod) invalidTuple() error {
	return errors.Coded(m.r, "TypeError", "ERR_INVALID_TUPLE", "Each query pair must be an iterable [name, value] tuple")
}

// pairsFrom is the sequence<sequence<USVString>> init, each pair converted as it is iterated.
func (m *mod) pairsFrom(init js.Value, d *paramsData) error {
	r := m.r
	return r.ForOf(init, func(pair js.Value) error {
		if pair.IsNullish() {
			return m.invalidTuple()
		}
		if pair.IsArray() {
			n, err := lengthOf(pair)
			if err != nil {
				return err
			}
			if n != 2 {
				return m.invalidTuple()
			}
			for _, i := range []string{"0", "1"} {
				v, err := pair.Get(i)
				if err != nil {
					return err
				}
				s, err := v.ToString()
				if err != nil {
					return err
				}
				d.list = append(d.list, webidl.ToWellFormed(s))
			}
			return nil
		}
		if !pair.IsObject() {
			return m.invalidTuple()
		}
		it, err := pair.GetKey(m.iteratorSym)
		if err != nil {
			return err
		}
		if !it.IsFunction() {
			return m.invalidTuple()
		}
		count := 0
		if err := r.ForOf(pair, func(el js.Value) error {
			count++
			s, err := el.ToString()
			if err != nil {
				return err
			}
			d.list = append(d.list, webidl.ToWellFormed(s))
			return nil
		}); err != nil {
			return err
		}
		if count != 2 {
			return m.invalidTuple()
		}
		return nil
	})
}

// recordFrom is the record<USVString, USVString> init: the object's own enumerable keys, a key
// repeated after normalization keeping its first place and its last value.
func (m *mod) recordFrom(init js.Value, d *paramsData) error {
	keys, err := m.ownKeys.Call(js.Value{}, init)
	if err != nil {
		return err
	}
	all, err := m.r.Iterate(keys)
	if err != nil {
		return err
	}
	visited := map[string]int{}
	for _, key := range all {
		desc, err := m.getOwnPropertyDescriptor.Call(js.Value{}, init, key)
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
		k, err := key.ToString()
		if err != nil {
			return err
		}
		k = webidl.ToWellFormed(k)
		v, err := init.GetKey(key)
		if err != nil {
			return err
		}
		s, err := v.ToString()
		if err != nil {
			return err
		}
		s = webidl.ToWellFormed(s)
		if i, ok := visited[k]; ok {
			d.list[i] = s
			continue
		}
		d.list = append(d.list, k, s)
		visited[k] = len(d.list) - 1
	}
	return nil
}

// parseParams is the application/x-www-form-urlencoded parser over qs, a leading "?" skipped. A
// part with a valid percent-escape goes through querystring.unescape, as node calls it.
func (m *mod) parseParams(qs string) ([]string, error) {
	var out []string
	seenSep, encoded, encodeCheck := false, false, 0
	var buf strings.Builder
	i := 0
	if strings.HasPrefix(qs, "?") {
		i = 1
	}
	pairStart, lastPos := i, i
	flush := func() error {
		s := buf.String()
		buf.Reset()
		if encoded {
			var err error
			if s, err = m.unescape(s); err != nil {
				return err
			}
		}
		out = append(out, s)
		encoded, encodeCheck = false, 0
		return nil
	}
	for ; i < len(qs); i++ {
		c := qs[i]
		switch {
		case c == '&':
			if pairStart == i {
				lastPos, pairStart = i+1, i+1
				continue
			}
			buf.WriteString(qs[lastPos:i])
			if err := flush(); err != nil {
				return nil, err
			}
			if !seenSep {
				out = append(out, "")
			}
			seenSep = false
			lastPos, pairStart = i+1, i+1
			continue
		case !seenSep && c == '=':
			buf.WriteString(qs[lastPos:i])
			if err := flush(); err != nil {
				return nil, err
			}
			seenSep = true
			lastPos = i + 1
			continue
		case c == '+':
			buf.WriteString(qs[lastPos:i])
			buf.WriteByte(' ')
			lastPos = i + 1
		case !encoded:
			switch {
			case c == '%':
				encodeCheck = 1
			case encodeCheck > 0 && isHex(c):
				if encodeCheck++; encodeCheck == 3 {
					encoded = true
				}
			case encodeCheck > 0:
				encodeCheck = 0
			}
		}
	}
	if pairStart == i {
		return out, nil
	}
	buf.WriteString(qs[lastPos:])
	if err := flush(); err != nil {
		return nil, err
	}
	if !seenSep {
		out = append(out, "")
	}
	return out, nil
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func (m *mod) unescape(s string) (string, error) {
	fn, err := m.querystring.Get("unescape")
	if err != nil {
		return "", err
	}
	v, err := fn.Call(m.querystring, m.val(s))
	if err != nil {
		return "", err
	}
	return v.ToString()
}

// paramsNoEscape is the application/x-www-form-urlencoded byte serializer's unescaped set.
var paramsNoEscape = func() (t [128]bool) {
	for c := byte('0'); c <= '9'; c++ {
		t[c] = true
	}
	for c := byte('A'); c <= 'Z'; c++ {
		t[c], t[c+32] = true, true
	}
	for _, c := range "*-._" {
		t[c] = true
	}
	return
}()

func paramHex(b int) string {
	if b == 0x20 {
		return "+"
	}
	return querystring.HexTable(b)
}

// serializeParams is the application/x-www-form-urlencoded serializer.
func (m *mod) serializeParams(list []string) (string, error) {
	var b strings.Builder
	for i, s := range list {
		switch {
		case i == 0:
		case i%2 == 0:
			b.WriteByte('&')
		default:
			b.WriteByte('=')
		}
		enc, err := querystring.EncodeStr(m.r, wtf8.Decode(s), func(c uint16) bool { return c < 128 && paramsNoEscape[c] }, paramHex)
		if err != nil {
			return "", err
		}
		b.WriteString(wtf8.Encode(enc))
	}
	return b.String(), nil
}

func (m *mod) installParams() error {
	r := m.r
	ctor, proto, err := m.class("URLSearchParams", 0, func(call js.FunctionCall) (js.Value, error) {
		d, err := m.constructParams(call)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.SetHostData(call.This, d)
	})
	if err != nil {
		return err
	}
	m.paramsCtor, m.paramsProto = ctor, proto
	stringArg := func(call js.FunctionCall, i int) (string, error) {
		s, err := call.Argument(i).ToString()
		return webidl.ToWellFormed(s), err
	}
	method := func(name string, length, required int, names []string, fn func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error)) error {
		return m.method(proto, name, length, true, func(call js.FunctionCall) (js.Value, error) {
			d, err := m.params(call.This)
			if err != nil {
				return js.Value{}, err
			}
			if len(call.Arguments) < required {
				return js.Value{}, errors.MissingArgs(r, names...)
			}
			return fn(call.This, d, call)
		})
	}
	if err := m.getter(proto, "size", true, func(call js.FunctionCall) (js.Value, error) {
		d, err := m.params(call.This)
		if err != nil {
			return js.Value{}, err
		}
		return m.val(len(d.list) / 2), nil
	}); err != nil {
		return err
	}
	steps := []struct {
		name     string
		length   int
		required int
		names    []string
		fn       func(js.Value, *paramsData, js.FunctionCall) (js.Value, error)
	}{
		{"append", 2, 2, []string{"name", "value"}, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			name, err := stringArg(call, 0)
			if err != nil {
				return js.Value{}, err
			}
			value, err := stringArg(call, 1)
			if err != nil {
				return js.Value{}, err
			}
			d.list = append(d.list, name, value)
			return js.Value{}, m.modified(this)
		}},
		{"delete", 1, 1, []string{"name"}, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			name, err := stringArg(call, 0)
			if err != nil {
				return js.Value{}, err
			}
			byValue := !call.Argument(1).IsUndefined()
			var value string
			if byValue {
				if value, err = stringArg(call, 1); err != nil {
					return js.Value{}, err
				}
			}
			out := d.list[:0]
			for i := 0; i < len(d.list); i += 2 {
				if d.list[i] == name && (!byValue || d.list[i+1] == value) {
					continue
				}
				out = append(out, d.list[i], d.list[i+1])
			}
			d.list = out
			return js.Value{}, m.modified(this)
		}},
		{"get", 1, 1, []string{"name"}, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			name, err := stringArg(call, 0)
			if err != nil {
				return js.Value{}, err
			}
			for i := 0; i < len(d.list); i += 2 {
				if d.list[i] == name {
					return m.val(d.list[i+1]), nil
				}
			}
			return m.val(nil), nil
		}},
		{"getAll", 1, 1, []string{"name"}, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			name, err := stringArg(call, 0)
			if err != nil {
				return js.Value{}, err
			}
			var values []js.Value
			for i := 0; i < len(d.list); i += 2 {
				if d.list[i] == name {
					values = append(values, m.val(d.list[i+1]))
				}
			}
			return r.NewArray(values...)
		}},
		{"has", 1, 1, []string{"name"}, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			name, err := stringArg(call, 0)
			if err != nil {
				return js.Value{}, err
			}
			byValue := !call.Argument(1).IsUndefined()
			var value string
			if byValue {
				if value, err = stringArg(call, 1); err != nil {
					return js.Value{}, err
				}
			}
			for i := 0; i < len(d.list); i += 2 {
				if d.list[i] == name && (!byValue || d.list[i+1] == value) {
					return m.val(true), nil
				}
			}
			return m.val(false), nil
		}},
		{"set", 2, 2, []string{"name", "value"}, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			name, err := stringArg(call, 0)
			if err != nil {
				return js.Value{}, err
			}
			value, err := stringArg(call, 1)
			if err != nil {
				return js.Value{}, err
			}
			found := false
			out := d.list[:0]
			for i := 0; i < len(d.list); i += 2 {
				if d.list[i] == name {
					if found {
						continue
					}
					found = true
					out = append(out, name, value)
					continue
				}
				out = append(out, d.list[i], d.list[i+1])
			}
			if !found {
				out = append(out, name, value)
			}
			d.list = out
			return js.Value{}, m.modified(this)
		}},
		{"sort", 0, 0, nil, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			type pair struct{ name, value string }
			pairs := make([]pair, len(d.list)/2)
			for i := range pairs {
				pairs[i] = pair{d.list[2*i], d.list[2*i+1]}
			}
			// Stable, by code units, as node's insertion and merge sorts are.
			sort.SliceStable(pairs, func(i, j int) bool { return wtf8.Compare(pairs[i].name, pairs[j].name) < 0 })
			for i, p := range pairs {
				d.list[2*i], d.list[2*i+1] = p.name, p.value
			}
			return js.Value{}, m.modified(this)
		}},
		{"entries", 0, 0, nil, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			return m.newIterator(d, iterEntries)
		}},
		{"forEach", 1, 0, nil, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			callback := call.Argument(0)
			if err := errors.ValidateFunction(r, callback, "callback"); err != nil {
				return js.Value{}, err
			}
			// The list is read again after each call: the URL's search setter replaces it.
			for i := 0; i < len(d.list); i += 2 {
				key, value := d.list[i], d.list[i+1]
				if _, err := callback.Call(call.Argument(1), m.val(value), m.val(key), this); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		}},
		{"keys", 0, 0, nil, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			return m.newIterator(d, iterKeys)
		}},
		{"values", 0, 0, nil, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			return m.newIterator(d, iterValues)
		}},
		{"toString", 0, 0, nil, func(this js.Value, d *paramsData, call js.FunctionCall) (js.Value, error) {
			s, err := m.serializeParams(d.list)
			if err != nil {
				return js.Value{}, err
			}
			return m.val(s), nil
		}},
	}
	for _, s := range steps {
		if err := method(s.name, s.length, s.required, s.names, s.fn); err != nil {
			return err
		}
	}
	if err := m.symbolMethod(proto, m.inspectCustom, "[nodejs.util.inspect.custom]", 2, m.inspectParams); err != nil {
		return err
	}
	if err := proto.DefineDataProperty(m.toStringTag, m.val("URLSearchParams"), false, false, true); err != nil {
		return err
	}
	entries, err := proto.Get("entries")
	if err != nil {
		return err
	}
	return proto.DefineDataProperty(m.iteratorSym, entries, true, false, true)
}

// inspectParams is URLSearchParams.prototype[inspect.custom](recurseTimes, ctx).
func (m *mod) inspectParams(call js.FunctionCall) (js.Value, error) {
	d, err := m.params(call.This)
	if err != nil {
		return js.Value{}, err
	}
	recurseTimes, ctx := call.Argument(0), call.Argument(1)
	if stop, v, err := m.depthExhausted(recurseTimes, ctx); stop || err != nil {
		return v, err
	}
	innerOpts, err := m.innerOptions(recurseTimes, ctx)
	if err != nil {
		return js.Value{}, err
	}
	var output []string
	length := -2 // the separators between the entries, ", "
	for i := 0; i < len(d.list); i += 2 {
		k, err := m.inspectValue(m.val(d.list[i]), innerOpts)
		if err != nil {
			return js.Value{}, err
		}
		v, err := m.inspectValue(m.val(d.list[i+1]), innerOpts)
		if err != nil {
			return js.Value{}, err
		}
		entry := k + " => " + v
		plain, err := m.removeColors.Call(js.Value{}, m.val(entry))
		if err != nil {
			return js.Value{}, err
		}
		length += webidl.UTF16Len(plain.String()) + 2
		output = append(output, entry)
	}
	ctor, err := call.This.Get("constructor")
	if err != nil {
		return js.Value{}, err
	}
	nameV, err := ctor.Get("name")
	if err != nil {
		return js.Value{}, err
	}
	name, err := nameV.ToString()
	if err != nil {
		return js.Value{}, err
	}
	breakLength, err := ctx.Get("breakLength")
	if err != nil {
		return js.Value{}, err
	}
	if bl, err := breakLength.ToNumber(); err == nil && float64(length) > bl {
		return m.val(name + " {\n  " + strings.Join(output, ",\n  ") + " }"), nil
	}
	if len(output) > 0 {
		return m.val(name + " { " + strings.Join(output, ", ") + " }"), nil
	}
	return m.val(name + " {}"), nil
}

func (m *mod) newIterator(target *paramsData, kind int) (js.Value, error) {
	return m.r.NewHostObject(m.iterProto, &iterData{target: target, kind: kind})
}

func (m *mod) iterator(this js.Value) (*iterData, error) {
	if d, ok := webidl.Data[*iterData](m.r, this); ok {
		return d, nil
	}
	return nil, errors.InvalidThis(m.r, "URLSearchParamsIterator")
}

func (m *mod) installIterator() error {
	r := m.r
	proto, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(m.iteratorProto); err != nil {
		return err
	}
	m.iterProto = proto
	if err := m.method(proto, "next", 0, true, func(call js.FunctionCall) (js.Value, error) {
		it, err := m.iterator(call.This)
		if err != nil {
			return js.Value{}, err
		}
		target := it.target
		res, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if it.index >= len(target.list) {
			if err := res.Set("value", js.Value{}); err != nil {
				return js.Value{}, err
			}
			return res, res.Set("done", true)
		}
		name, value := target.list[it.index], target.list[it.index+1]
		it.index += 2
		var result js.Value
		switch it.kind {
		case iterKeys:
			result = m.val(name)
		case iterValues:
			result = m.val(value)
		default:
			if result, err = r.NewArray(m.val(name), m.val(value)); err != nil {
				return js.Value{}, err
			}
		}
		if err := res.Set("value", result); err != nil {
			return js.Value{}, err
		}
		return res, res.Set("done", false)
	}); err != nil {
		return err
	}
	if err := m.symbolMethod(proto, m.inspectCustom, "[nodejs.util.inspect.custom]", 2, m.inspectIterator); err != nil {
		return err
	}
	return proto.DefineDataProperty(m.toStringTag, m.val("URLSearchParams Iterator"), false, false, true)
}

// inspectIterator is the iterator's [inspect.custom](recurseTimes, ctx): what is left of it.
func (m *mod) inspectIterator(call js.FunctionCall) (js.Value, error) {
	r := m.r
	it, err := m.iterator(call.This)
	if err != nil {
		return js.Value{}, err
	}
	recurseTimes, ctx := call.Argument(0), call.Argument(1)
	if stop, v, err := m.depthExhausted(recurseTimes, ctx); stop || err != nil {
		return v, err
	}
	innerOpts, err := m.innerOptions(recurseTimes, ctx)
	if err != nil {
		return js.Value{}, err
	}
	target := it.target
	var output []js.Value
	for i := it.index; i < len(target.list); i++ {
		key := (i-it.index)%2 == 0
		switch {
		case it.kind == iterKeys && key, it.kind == iterValues && !key:
			output = append(output, m.val(target.list[i]))
		case it.kind == iterEntries && !key:
			pair, err := r.NewArray(m.val(target.list[i-1]), m.val(target.list[i]))
			if err != nil {
				return js.Value{}, err
			}
			output = append(output, pair)
		}
	}
	arr, err := r.NewArray(output...)
	if err != nil {
		return js.Value{}, err
	}
	whole, err := m.inspectValue(arr, innerOpts)
	if err != nil {
		return js.Value{}, err
	}
	strs := make([]string, len(output))
	for i, o := range output {
		if strs[i], err = m.inspectValue(o, innerOpts); err != nil {
			return js.Value{}, err
		}
	}
	var out string
	if strings.Contains(whole, "\n") {
		out = "\n  " + strings.Join(strs, ",\n  ")
	} else {
		out = " " + strings.Join(strs, ", ")
	}
	tag, err := call.This.GetKey(m.toStringTag)
	if err != nil {
		return js.Value{}, err
	}
	t, err := tag.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return m.val(t + " {" + out + " }"), nil
}

// depthExhausted is the `typeof recurseTimes === 'number' && recurseTimes < 0` branch of an
// [inspect.custom]: ctx.stylize('[Object]', 'special').
func (m *mod) depthExhausted(recurseTimes, ctx js.Value) (bool, js.Value, error) {
	if !recurseTimes.IsNumber() {
		return false, js.Value{}, nil
	}
	if n, _ := recurseTimes.ToNumber(); !(n < 0) {
		return false, js.Value{}, nil
	}
	stylize, err := ctx.Get("stylize")
	if err != nil {
		return true, js.Value{}, err
	}
	v, err := stylize.Call(ctx, m.val("[Object]"), m.val("special"))
	return true, v, err
}

// innerOptions is `{ ...ctx }` with depth one less, unless recurseTimes is null.
func (m *mod) innerOptions(recurseTimes, ctx js.Value) (js.Value, error) {
	opts, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.objectAssign.Call(js.Value{}, opts, ctx); err != nil {
		return js.Value{}, err
	}
	if !recurseTimes.IsNull() {
		n, err := recurseTimes.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		if err := opts.Set("depth", n-1); err != nil {
			return js.Value{}, err
		}
	}
	return opts, nil
}

func (m *mod) inspectValue(v, opts js.Value) (string, error) {
	s, err := m.inspect.Call(js.Value{}, v, opts)
	if err != nil {
		return "", err
	}
	return s.ToString()
}

func lengthOf(v js.Value) (int, error) {
	n, err := v.Get("length")
	if err != nil {
		return 0, err
	}
	i, err := n.ToInteger()
	return int(i), err
}
