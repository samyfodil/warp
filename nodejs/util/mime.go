package util

import (
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() { builtin.RegisterInternal("internal/mime", loadMIME) }

// node 23.11.1's lib/internal/mime.js in Go: MIMEType and MIMEParams. Parsing works on a string's
// UTF-16 code units, as node's regular expressions do; what a call throws, it throws in the frame
// node's code has, at its line and column.

// The private members of a MIMEType and of a MIMEParams. A MIMEParams' #string, the parameters it
// has yet to parse, is null once it has parsed them (node's #processed).
var (
	mimeType, mimeSubtype, mimeParameters = js.NewPrivate("MIMEType #type"), js.NewPrivate("MIMEType #subtype"), js.NewPrivate("MIMEType #parameters")
	mimeData, mimeString                  = js.NewPrivate("MIMEParams #data"), js.NewPrivate("MIMEParams #string")
)

// MIMEParams' generator methods; the one at i is at line 187+5i of node's file.
var mimeGenerators = [...]string{"entries", "keys", "values"}

// The internal fields of a MIMEParams generator: its receiver, and the iterator of the receiver's
// #data its yield* delegates to, with that iterator's next.
const (
	mgThis = goutil.GenFields + iota
	mgIter
	mgNext
	mgEnd
)

type mimeLib struct {
	r           *js.Runtime
	l           *goutil.Lib
	f           *goutil.Frames
	null        js.Value
	paramsProto js.Value
	iterate     [len(mimeGenerators)]js.Value // SafeMap.prototype's entries, keys and values
}

func loadMIME(r *js.Runtime, module js.Value) error {
	m := &mimeLib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/mime")}
	var safeMap, symbolIterator js.Value
	if err := builtin.Take(r, m.l, builtin.Prim(&safeMap, "SafeMap"), builtin.Prim(&symbolIterator, "SymbolIterator")); err != nil {
		return err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return err
	}
	m.null = null.Keep()
	safeProto, err := m.l.Get(safeMap, "prototype")
	if err != nil {
		return err
	}
	for i, name := range mimeGenerators {
		fn, err := m.l.Get(safeProto, name)
		if err != nil {
			return err
		}
		m.iterate[i] = fn.Keep()
	}
	params, err := m.paramsClass(symbolIterator)
	if err != nil {
		return err
	}
	mime, err := m.typeClass()
	if err != nil {
		return err
	}
	exports, err := m.l.Scope("MIMEParams", params, "MIMEType", mime)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// paramsClass makes MIMEParams. Its prototype's [Symbol.iterator] is its entries and its toJSON its
// toString; its static instantiateMimeParams, which node deletes once it has it, is
// instantiateParams.
func (m *mimeLib) paramsClass(symbolIterator js.Value) (js.Value, error) {
	r := m.r
	class, err := goutil.Class(r, "MIMEParams", 0, r.NewScopedFunction, m.newParams)
	if err != nil {
		return js.Value{}, err
	}
	proto, err := m.l.Get(class, "prototype")
	if err != nil {
		return js.Value{}, err
	}
	m.paramsProto = proto.Keep()
	if err := goutil.DefineMethods(r, proto,
		goutil.NewMethod("delete", "delete", 1, m.paramsDelete),
		goutil.NewMethod("get", "get", 1, m.paramsGet),
		goutil.NewMethod("has", "has", 1, m.paramsHas),
		goutil.NewMethod("set", "set", 2, m.paramsSet),
	); err != nil {
		return js.Value{}, err
	}
	for i, name := range mimeGenerators {
		g, err := goutil.GeneratorFunction(r, name, 0, mgEnd-goutil.GenFields, m.genInit, m.genStep(i))
		if err != nil {
			return js.Value{}, err
		}
		if err := proto.DefineDataProperty(name, g, true, false, true); err != nil {
			return js.Value{}, err
		}
		if i == 0 {
			if err := proto.DefineDataProperty(symbolIterator, g, true, false, true); err != nil {
				return js.Value{}, err
			}
		}
	}
	var toString js.Value
	if err := goutil.DefineMethods(r, proto, goutil.NewMethod("toString", "toString", 0, m.paramsToString).Into(&toString)); err != nil {
		return js.Value{}, err
	}
	return class, proto.DefineDataProperty("toJSON", toString, true, false, true)
}

// newParams is new MIMEParams(): no parameters.
func (m *mimeLib) newParams(c js.FunctionCall) (js.Value, error) {
	return c.This, m.initParams(c.This, m.null)
}

// initParams gives params its private members: no parameters, and str, those it is yet to parse
// (null for none).
func (m *mimeLib) initParams(params, str js.Value) error {
	data, err := m.r.NewMap()
	if err != nil {
		return err
	}
	if err := params.SetPrivate(mimeData, data); err != nil {
		return err
	}
	return params.SetPrivate(mimeString, str)
}

// instantiateParams is MIMEParams.instantiateMimeParams(str): a MIMEParams that parses str when
// first used.
func (m *mimeLib) instantiateParams(str js.Value) (js.Value, error) {
	params, err := m.r.NewObjectWithPrototype(m.paramsProto)
	if err != nil {
		return js.Value{}, err
	}
	return params, m.initParams(params, str)
}

// data is this.#parse() at line:col, then this.#data.
func (m *mimeLib) data(x *goutil.Run, line, col int, this js.Value) js.Value {
	if !x.Brand(line, col, this, mimeData, "MIMEParams") {
		return js.Value{}
	}
	return x.Do(line, col, func() (js.Value, error) { return m.parse(this) })
}

// parse is #parse() on a MIMEParams: the parameters of its #string into its #data, once. Of a name
// given more than once, the first counts; an invalid parameter is left out.
func (m *mimeLib) parse(params js.Value) (js.Value, error) {
	data, err := params.GetPrivate(mimeData)
	if err != nil {
		return js.Value{}, err
	}
	str, err := params.GetPrivate(mimeString)
	if err != nil || str.IsNull() {
		return data, err
	}
	s, err := str.Reader()
	if err != nil {
		return js.Value{}, err
	}
	err = mimeParams(s, func(p mimeParam) error {
		name, err := m.lower(s, p.name)
		if err != nil {
			return err
		}
		has, err := data.MapHas(name)
		if err != nil || has {
			return err
		}
		var value js.Value
		if p.quoted {
			value, err = m.r.BuildString(func(b *js.StringBuilder) error {
				mimeUnescape(b, s, p.value)
				if p.lone {
					b.WriteUnit('\\')
				}
				return nil
			})
		} else {
			value, err = m.r.Substring(str, p.value.lo, p.value.hi)
		}
		if err != nil {
			return err
		}
		return data.MapSet(name, value)
	})
	if err != nil {
		return js.Value{}, err
	}
	return data, params.SetPrivate(mimeString, m.null)
}

func (m *mimeLib) paramsDelete(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "delete", 143, 10, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		data := m.data(x, 143, 10, c.This)
		if x.Err == nil {
			_, err := data.MapDelete(c.Argument(0))
			x.Fail(err)
		}
		return js.Value{}
	})
}

func (m *mimeLib) paramsGet(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "get", 148, 10, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		data := m.data(x, 148, 10, c.This)
		if x.Err != nil {
			return js.Value{}
		}
		has, err := data.MapHas(c.Argument(0))
		if err != nil || !has {
			x.Fail(err)
			return m.null
		}
		v, err := data.MapGet(c.Argument(0))
		x.Fail(err)
		return v
	})
}

func (m *mimeLib) paramsHas(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "has", 157, 10, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		data := m.data(x, 157, 10, c.This)
		if x.Err != nil {
			return js.Value{}
		}
		has, err := data.MapHas(c.Argument(0))
		x.Fail(err)
		return x.Bool(has)
	})
}

// paramsSet is set(name, value): both as strings, the name an HTTP token and the value of the code
// units an HTTP quoted string may hold.
func (m *mimeLib) paramsSet(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "set", 162, 10, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		data := m.data(x, 162, 10, c.This)
		name := x.ToStr(164, 5, c.Argument(0))
		value := x.ToStr(165, 5, c.Argument(1))
		n := m.reader(x, name)
		if x.Err != nil {
			return js.Value{}
		}
		if i := mimeSearch(n, mimeAll(n), mimeToken); n.Len() == 0 || i != -1 {
			m.invalid(x, 168, 13, "parameter name", name, i)
			return js.Value{}
		}
		if v := m.reader(x, value); x.Err != nil {
			return js.Value{}
		} else if i := mimeSearch(v, mimeAll(v), mimeQuoted); i != -1 {
			m.invalid(x, 178, 13, "parameter value", value, i)
			return js.Value{}
		}
		if x.Err == nil {
			x.Fail(data.MapSet(name, value))
		}
		return js.Value{}
	})
}

func (m *mimeLib) paramsToString(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "toString", 203, 10, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		data := m.data(x, 203, 10, c.This)
		if x.Err != nil {
			return js.Value{}
		}
		v, err := m.r.BuildString(func(b *js.StringBuilder) error { return writeParams(b, data, "") })
		x.Fail(err)
		return v
	})
}

// writeParams writes MIMEParams.prototype.toString's result for data, after lead when there is a
// parameter: each name=value, separated by ';', a value quoted unless it is a token.
func writeParams(b *js.StringBuilder, data js.Value, lead string) error {
	sep := lead
	for i := 0; ; {
		name, value, next, ok, err := data.MapEntryAt(i)
		if err != nil || !ok {
			return err
		}
		b.WriteString(sep)
		b.WriteValue(name)
		b.WriteString("=")
		if err := mimeEncode(b, value); err != nil {
			return err
		}
		i, sep = next, ";"
	}
}

// genInit makes a generator of a MIMEParams generator method, called on this.
func (m *mimeLib) genInit(c js.FunctionCall, g js.Value) error {
	return g.SetInternalField(mgThis, c.This)
}

// genStep is the body of the generator method mimeGenerators[kind]: this.#parse(), then yield*
// this.#data[kind](). The SafeMap iterator it delegates to has neither return nor throw: return
// ends the generator, throw is the TypeError yield* throws for an iterator with no throw method.
func (m *mimeLib) genStep(kind int) goutil.GenStep {
	name, line := mimeGenerators[kind], 188+5*kind
	return func(g js.Value, mode goutil.GenMode, v js.Value, start bool) (out js.Value, done bool, err error) {
		if mode == goutil.GenReturn {
			return goutil.GenComplete(m.r, mode, v)
		}
		this := goutil.GenField(g, mgThis)
		at, col := line+1, 23
		if start {
			at, col = line, 10
		}
		_, err = m.l.In(m.f, name, at, col, this, js.Value{}, func(x *goutil.Run) js.Value {
			if start {
				data := m.data(x, line, 10, this)
				iter := x.Call(line+1, 23, m.iterate[kind], data, "this.#data."+name)
				next := x.Get(line+1, 23, iter, "next")
				if x.Err != nil {
					return js.Value{}
				}
				x.Fail(g.SetInternalField(mgIter, iter))
				x.Fail(g.SetInternalField(mgNext, next))
				v = js.Value{}
			} else if mode == goutil.GenThrow {
				x.Do(line+1, 23, func() (js.Value, error) {
					return js.Value{}, m.r.ThrowTypeError("The iterator does not provide a 'throw' method.")
				})
				return js.Value{}
			}
			res := x.Call(line+1, 23, goutil.GenField(g, mgNext), goutil.GenField(g, mgIter), "next", v)
			d := x.Get(line+1, 23, res, "done")
			out = x.Get(line+1, 23, res, "value")
			done = d.ToBoolean()
			return js.Value{}
		})
		return out, done, err
	}
}

// newType is new MIMEType(string).
func (m *mimeLib) newType(c js.FunctionCall) (js.Value, error) {
	this := c.This
	x := &goutil.Run{L: m.l, F: m.f, Name: "MIMEType", Ctor: true}
	err := m.f.Construct("MIMEType", 331, 5, this, func() error {
		str := x.ToStr(331, 5, c.Argument(0))
		s := m.reader(x, str)
		if x.Err != nil {
			return x.Err
		}
		typ, subtype, position, production, index := mimeTypeAndSubtype(s)
		if production != "" {
			line := 51
			if production == "subtype" {
				line = 73
			}
			x.Do(332, 18, func() (js.Value, error) {
				return js.Value{}, m.f.In("parseTypeAndSubtype", line, 11, func() error {
					return nerrors.ThrowNew(m.r, "", "ERR_INVALID_MIME_SYNTAX", production, str, float64(index))
				})
			})
			return x.Err
		}
		t, err := m.lower(s, typ)
		if err != nil {
			return err
		}
		if err := this.SetPrivate(mimeType, t); err != nil {
			return err
		}
		st, err := m.lower(s, subtype)
		if err != nil {
			return err
		}
		if err := this.SetPrivate(mimeSubtype, st); err != nil {
			return err
		}
		rest, err := m.r.Substring(str, position, s.Len())
		if err != nil {
			return err
		}
		params, err := m.instantiateParams(rest)
		if err != nil {
			return err
		}
		return this.SetPrivate(mimeParameters, params)
	})
	return this, err
}

// typeClass makes MIMEType, its prototype's toJSON its toString.
func (m *mimeLib) typeClass() (js.Value, error) {
	r := m.r
	class, err := goutil.Class(r, "MIMEType", 1, r.NewScopedFunction, m.newType)
	if err != nil {
		return js.Value{}, err
	}
	proto, err := m.l.Get(class, "prototype")
	if err != nil {
		return js.Value{}, err
	}
	for _, a := range [...]struct {
		name     string
		get, set js.Func
	}{{"type", m.getType, m.setType}, {"subtype", m.getSubtype, m.setSubtype}, {"essence", m.essence, nil}, {"params", m.getParams, nil}} {
		get, err := r.NewScopedMethod("get "+a.name, 0, a.get)
		if err != nil {
			return js.Value{}, err
		}
		var set js.Value
		if a.set != nil {
			if set, err = r.NewScopedMethod("set "+a.name, 1, a.set); err != nil {
				return js.Value{}, err
			}
		}
		if err := proto.DefineAccessorProperty(a.name, get, set, false, true); err != nil {
			return js.Value{}, err
		}
	}
	var toString js.Value
	if err := goutil.DefineMethods(r, proto, goutil.NewMethod("toString", "toString", 0, m.typeToString).Into(&toString)); err != nil {
		return js.Value{}, err
	}
	return class, proto.DefineDataProperty("toJSON", toString, true, false, true)
}

func (m *mimeLib) getType(c js.FunctionCall) (js.Value, error) {
	return m.member(c.This, mimeType, "#type", "get type", 339)
}

func (m *mimeLib) getSubtype(c js.FunctionCall) (js.Value, error) {
	return m.member(c.This, mimeSubtype, "#subtype", "get subtype", 352)
}

func (m *mimeLib) getParams(c js.FunctionCall) (js.Value, error) {
	return m.member(c.This, mimeParameters, "#parameters", "get params", 369)
}

// member is the getter's return this.#name (p) at line.
func (m *mimeLib) member(this js.Value, p js.Private, name, getter string, line int) (js.Value, error) {
	if this.IsObject() && this.HasPrivate(p) {
		return this.GetPrivate(p)
	}
	return m.l.In(m.f, getter, line, 17, this, js.Value{}, func(x *goutil.Run) js.Value {
		return x.PrivateGet(line, 17, this, p, name)
	})
}

func (m *mimeLib) setType(c js.FunctionCall) (js.Value, error) {
	return m.setPart(c, mimeType, "type", 343, 346, 348, 16)
}

func (m *mimeLib) setSubtype(c js.FunctionCall) (js.Value, error) {
	return m.setPart(c, mimeSubtype, "subtype", 356, 359, 361, 19)
}

// setPart is the type's or the subtype's setter (part's): v = `${v}` at line, the
// ERR_INVALID_MIME_SYNTAX of a v that is empty or no token at throwLine, then this.#part = v in
// lowercase at writeLine:writeCol.
func (m *mimeLib) setPart(c js.FunctionCall, p js.Private, part string, line, throwLine, writeLine, writeCol int) (js.Value, error) {
	return m.l.In(m.f, "set "+part, line, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		v := x.ToStr(line, 5, c.Argument(0))
		s := m.reader(x, v)
		if x.Err != nil {
			return js.Value{}
		}
		if i := mimeSearch(s, mimeAll(s), mimeToken); s.Len() == 0 || i != -1 {
			m.invalid(x, throwLine, 13, part, v, i)
			return js.Value{}
		}
		lower := x.Do(writeLine, writeCol, func() (js.Value, error) { return m.lower(s, mimeAll(s)) })
		x.PrivateSet(writeLine, writeCol, c.This, p, "#"+part, lower)
		return js.Value{}
	})
}

func (m *mimeLib) essence(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "get essence", 365, 20, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		t, st := m.typeParts(x, 365, 20, 34, c.This)
		if x.Err != nil {
			return js.Value{}
		}
		return x.Do(365, 20, func() (js.Value, error) {
			return m.r.BuildString(func(b *js.StringBuilder) error { return writeEssence(b, t, st) })
		})
	})
}

// typeParts is this.#type and this.#subtype on line, read at typeCol and subtypeCol.
func (m *mimeLib) typeParts(x *goutil.Run, line, typeCol, subtypeCol int, this js.Value) (t, st js.Value) {
	t = x.PrivateGet(line, typeCol, this, mimeType, "#type")
	st = x.PrivateGet(line, subtypeCol, this, mimeSubtype, "#subtype")
	return t, st
}

// writeEssence writes `${t}/${st}`.
func writeEssence(b *js.StringBuilder, t, st js.Value) error {
	b.WriteValue(t)
	b.WriteString("/")
	return b.WriteValue(st)
}

// typeToString is MIMEType's toString: its essence, then ';' and its parameters when it has any.
func (m *mimeLib) typeToString(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "toString", 373, 23, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		t, st := m.typeParts(x, 373, 23, 37, c.This)
		params := x.PrivateGet(374, 70, c.This, mimeParameters, "#parameters")
		return x.Do(374, 22, func() (js.Value, error) {
			data, err := m.parse(params)
			if err != nil {
				return js.Value{}, err
			}
			return m.r.BuildString(func(b *js.StringBuilder) error {
				if err := writeEssence(b, t, st); err != nil {
					return err
				}
				return writeParams(b, data, ";")
			})
		})
	})
}

// reader is a reader of the string v's code units.
func (m *mimeLib) reader(x *goutil.Run, v js.Value) js.StringReader {
	if x.Err != nil {
		return js.StringReader{}
	}
	s, err := v.Reader()
	x.Fail(err)
	return s
}

// lower is toASCIILower of the code units span of s.
func (m *mimeLib) lower(s js.StringReader, span mimeSpan) (js.Value, error) {
	return m.r.BuildString(func(b *js.StringBuilder) error {
		for i := span.lo; i < span.hi; i++ {
			c := s.At(i)
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			b.WriteUnit(c)
		}
		return nil
	})
}

// invalid throws new ERR_INVALID_MIME_SYNTAX(production, str, index) at line:col.
func (m *mimeLib) invalid(x *goutil.Run, line, col int, production string, str js.Value, index int) {
	x.Do(line, col, func() (js.Value, error) {
		return js.Value{}, nerrors.ThrowNew(m.r, "", "ERR_INVALID_MIME_SYNTAX", production, str, float64(index))
	})
}

// A mimeSpan is the code units [lo, hi) of a string.
type mimeSpan struct{ lo, hi int }

// mimeAll is all of s.
func mimeAll(s js.StringReader) mimeSpan { return mimeSpan{0, s.Len()} }

// mimeTypeAndSubtype is parseTypeAndSubtype(s): s's type and subtype, which go in lowercase, and
// where its parameters start; or the production that is invalid ("type" or "subtype"), with the
// index of its first code unit that is no token's (-1 for none).
func mimeTypeAndSubtype(s js.StringReader) (typ, subtype mimeSpan, position int, production string, index int) {
	position = mimeSkipSpace(s, 0)
	typeEnd := mimeIndex(s, '/', position)
	typ = mimeSpan{position, s.Len()}
	if typeEnd != -1 {
		typ.hi = typeEnd
	}
	if i := mimeSearch(s, typ, mimeToken); typ.lo == typ.hi || i != -1 || typeEnd == -1 {
		return mimeSpan{}, mimeSpan{}, 0, "type", i
	}
	subtype = mimeSpan{typeEnd + 1, s.Len()}
	position = s.Len()
	if subtypeEnd := mimeIndex(s, ';', subtype.lo); subtypeEnd != -1 {
		subtype.hi, position = subtypeEnd, subtypeEnd+1
	}
	subtype.hi = mimeTrimEnd(s, subtype)
	if i := mimeSearch(s, subtype, mimeToken); subtype.lo == subtype.hi || i != -1 {
		return mimeSpan{}, mimeSpan{}, 0, "subtype", i
	}
	return typ, subtype, position, "", -1
}

// A mimeParam is a parameter of a string: its name, which goes in lowercase, and its value, escaped
// and followed by a lone backslash (lone) when quoted.
type mimeParam struct {
	name, value  mimeSpan
	quoted, lone bool
}

// mimeParams calls fn with the parameters #parse() takes from s, in order: those whose name is a
// token and whose value the code units of an HTTP quoted string.
func mimeParams(s js.StringReader, fn func(p mimeParam) error) error {
	end := mimeTrimEnd(s, mimeAll(s))
	position := 0
	for position < end {
		position = mimeSkipSpace(s, position)
		var p mimeParam
		p.name = mimeSpan{position, mimeNameEnd(s, position)}
		position = p.name.hi
		if position < end {
			c := s.At(position)
			position++
			if c == ';' {
				continue
			}
		}
		if position >= end {
			break
		}
		if s.At(position) == '"' {
			position++
			n, inside, lone := mimeQuotedValue(s, position)
			p.value, p.quoted, p.lone = mimeSpan{position, position + inside}, true, lone
			position += n
		} else {
			p.value = mimeSpan{position, s.Len()}
			if valueEnd := mimeIndex(s, ';', position); valueEnd != -1 {
				p.value.hi = valueEnd
			}
			position = p.value.hi
			if p.value.hi = mimeTrimEnd(s, p.value); p.value.hi == p.value.lo {
				continue
			}
		}
		// Unescaping drops only backslashes, which an HTTP quoted string may hold: the escaped value
		// holds a code unit it may not when the value does.
		if p.name.hi > p.name.lo && mimeSearch(s, p.name, mimeToken) == -1 && mimeSearch(s, p.value, mimeQuoted) == -1 {
			if err := fn(p); err != nil {
				return err
			}
		}
		position++
	}
	return nil
}

// mimeQuotedValue matches QUOTED_VALUE_PATTERN in s at from, what follows a value's opening quote:
// the code units it takes, those of the escaped value it holds (without the closing quote, or the
// lone backslash at the end), and whether they end with that lone backslash.
func mimeQuotedValue(s js.StringReader, from int) (n, inside int, lone bool) {
	for i := from; i < s.Len(); {
		switch s.At(i) {
		case '\\':
			if i+1 == s.Len() {
				return s.Len() - from, i - from, true
			}
			i += 2
		case '"':
			return i + 1 - from, i - from, false
		default:
			i++
		}
	}
	return s.Len() - from, s.Len() - from, false
}

// mimeUnescape writes removeBackslashes of span of s: each backslash dropped, the code unit after it
// kept as it is.
func mimeUnescape(b *js.StringBuilder, s js.StringReader, span mimeSpan) {
	i := span.lo
	for ; i < span.hi-1; i++ {
		if s.At(i) == '\\' {
			i++
		}
		b.WriteUnit(s.At(i))
	}
	if i == span.hi-1 {
		b.WriteUnit(s.At(i))
	}
}

// mimeEncode writes the value as toString does: "" for empty, as it is when a token, else quoted
// with its quotes and backslashes escaped.
func mimeEncode(b *js.StringBuilder, value js.Value) error {
	s, err := value.Reader()
	if err != nil {
		return err
	}
	if s.Len() == 0 {
		return b.WriteString(`""`)
	}
	if mimeSearch(s, mimeAll(s), mimeToken) == -1 {
		return b.WriteValue(value)
	}
	b.WriteString(`"`)
	for i := 0; i < s.Len(); i++ {
		c := s.At(i)
		if c == '"' || c == '\\' {
			b.WriteString(`\`)
		}
		b.WriteUnit(c)
	}
	return b.WriteString(`"`)
}

// mimeToken is whether c is a code point of an HTTP token (NOT_HTTP_TOKEN_CODE_POINT misses it).
func mimeToken(c uint16) bool {
	if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
		return true
	}
	return c < 0x80 && strings.IndexByte("!#$%&'*+-.^_`|~", byte(c)) >= 0
}

// mimeQuoted is whether an HTTP quoted string may hold c (NOT_HTTP_QUOTED_STRING_CODE_POINT misses
// it).
func mimeQuoted(c uint16) bool { return c == '\t' || c >= 0x20 && c <= 0x7e || c >= 0x80 && c <= 0xff }

func mimeSpace(c uint16) bool { return c == '\r' || c == '\n' || c == '\t' || c == ' ' }

// mimeSearch is the index in span of s of its first code unit that ok refuses, -1 for none: node's
// SafeStringPrototypeSearch with a NOT_ pattern.
func mimeSearch(s js.StringReader, span mimeSpan, ok func(uint16) bool) int {
	for i := span.lo; i < span.hi; i++ {
		if !ok(s.At(i)) {
			return i - span.lo
		}
	}
	return -1
}

// mimeSkipSpace is the index of the first code unit of s from from on that is no HTTP whitespace,
// s.Len() for none (END_BEGINNING_WHITESPACE).
func mimeSkipSpace(s js.StringReader, from int) int {
	i := from
	for i < s.Len() && mimeSpace(s.At(i)) {
		i++
	}
	return i
}

// mimeTrimEnd is the end of span of s without the HTTP whitespace at its end
// (START_ENDING_WHITESPACE).
func mimeTrimEnd(s js.StringReader, span mimeSpan) int {
	n := span.hi
	for n > span.lo && mimeSpace(s.At(n-1)) {
		n--
	}
	return n
}

// mimeNameEnd is the index of the first ';' or '=' of s from from on, s.Len() for none
// (EQUALS_SEMICOLON_OR_END).
func mimeNameEnd(s js.StringReader, from int) int {
	for i := from; i < s.Len(); i++ {
		if c := s.At(i); c == ';' || c == '=' {
			return i
		}
	}
	return s.Len()
}

func mimeIndex(s js.StringReader, c uint16, from int) int {
	for i := from; i < s.Len(); i++ {
		if s.At(i) == c {
			return i
		}
	}
	return -1
}
