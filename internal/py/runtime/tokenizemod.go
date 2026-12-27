package runtime

import (
	"io"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/pytok"
	"github.com/samyfodil/warp/internal/value"
)

// _tokenize is Python/Python-tokenize.c at v3.12.3 over internal/py/pytok, the port of
// Parser/tokenizer.c (docs/56 §7.83). A TokenizerIter keeps the tokenizer's state as bytes in its
// record (pytok.Marshal) and rebuilds it for each token, as zlib's objects keep theirs.

// The fields of a TokenizerIter's record.
const (
	tkReadline = iota
	tkState    // pytok.Marshal's bytes
	tkDone
)

var tokenizeIterParser = &clinicParser{"tokenizeriter", 1, []string{"extra_tokens", "encoding"}}

func lazyInit101() {
	cls := "_tokenize.TokenizerIter"
	ioKw(cls, "__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "TokenizerIter.__new__(): not enough arguments")
		}
		a, err := tokenizeIterParser.unpackKw(args[1:], kwn, kwv, 1, 1, 1)
		if err != nil {
			return Value{}, err
		}
		extra, err := r.truth(a[1])
		if err != nil {
			return Value{}, err
		}
		encoding, hasEncoding := "", false
		if a[2].Kind != 0 {
			u := r.unwrap(a[2])
			if u.Kind != value.KindString {
				return Value{}, raise("TypeError", "tokenizeriter() argument 'encoding' must be str, not %s", r.typeName(a[2]))
			}
			if encoding, err = r.utf8Arg(u); err != nil {
				return Value{}, err
			}
			for i := 0; i < len(encoding); i++ {
				if encoding[i] == 0 {
					return Value{}, raise("ValueError", "embedded null character")
				}
			}
			hasEncoding = true
		}
		t := pytok.FromReadline(nil, encoding, hasEncoding)
		t.Filename = "<string>"
		t.ExtraTokens = extra
		state, err := r.newBytes(string(t.Marshal()))
		if err != nil {
			return Value{}, err
		}
		r.hold(state)
		return r.ioNew(args[0], ioTokenizerIter, a[0], state, rawInt(0))
	})
	ioDef(cls, "__iter__", func(r *Runtime, args []Value) (Value, error) {
		if _, err := r.ioState(args[0], ioTokenizerIter, "__iter__"); err != nil {
			return Value{}, err
		}
		return args[0], nil
	})
	ioDef(cls, "__next__", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.ioState(args[0], ioTokenizerIter, "__next__")
		if err != nil {
			return Value{}, err
		}
		return r.tokenizerNext(st)
	})
	spec("_tokenize").consts = func(r *Runtime) ([]moduleConst, error) {
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		k, err := r.goClass("_tokenize", "TokenizerIter", typeValue(tyObject), ioMembers[cls])
		if err != nil {
			return nil, err
		}
		r.hold(k)
		r.forever(k)
		r.hostClasses[cls] = k
		r.markFinal(k, cls)
		if err := r.markNative(k); err != nil {
			return nil, err
		}
		if err := r.markNoDict(k); err != nil {
			return nil, err
		}
		return []moduleConst{{"TokenizerIter", k}}, nil
	}
}

// utf8Arg is PyUnicode_AsUTF8AndSize of str s: its UTF-8, a lone surrogate a UnicodeEncodeError.
func (r *Runtime) utf8Arg(s Value) (string, error) {
	b, err := r.encodeTo(r.m.ReadString(mem.Ref(s.Payload)), "utf-8", "strict")
	if err != nil {
		return "", err
	}
	return r.bytesOf(b), nil
}

// tokenizerNext is tokenizeriter_next.
func (r *Runtime) tokenizerNext(st mem.Ref) (Value, error) {
	t, err := pytok.Unmarshal([]byte(r.bytesOf(r.ioField(st, tkState))))
	if err != nil {
		return Value{}, err
	}
	readline := r.ioField(st, tkReadline)
	t.Readline = func() ([]byte, error) { return r.tokenizerReadline(readline, t) }
	t.Warn = func(category, msg string, lineno int) (bool, error) {
		err := r.warnExplicit(category, msg, t.Filename, lineno)
		return err != nil && r.errIs(err, category), err
	}
	var token pytok.Token
	typ := t.Get(&token)
	res, err := r.tokenizerResult(st, t, typ, &token)
	state, serr := r.newBytes(string(t.Marshal()))
	if serr != nil {
		return Value{}, serr
	}
	r.ioSetField(st, tkState, state)
	if typ == pytok.ENDMARKER {
		r.ioSetInt(st, tkDone, 1)
	}
	return res, err
}

func (r *Runtime) tokenizerResult(st mem.Ref, t *pytok.Tok, typ int, token *pytok.Token) (Value, error) {
	if typ == pytok.ERRORTOKEN {
		if t.Err != nil {
			return Value{}, r.tokenizerErr(t.Err)
		}
		return Value{}, r.tokenizerError(t)
	}
	if r.ioInt(st, tkDone) != 0 {
		r.ioSetInt(st, tkDone, 1)
		return Value{}, raise("StopIteration", "EOF")
	}
	str := pytok.DecodeReplace(t.Text(token))
	trailing := typ == pytok.ENDMARKER || typ == pytok.DEDENT && t.Done() == pytok.EEOF
	lineStart := t.LineStart()
	if pytok.IsStringLit(typ) {
		lineStart = t.MultiLineStart()
	}
	var line string
	if t.ExtraTokens && trailing {
		line = ""
	} else {
		size := t.Inp() - lineStart
		if size >= 1 && t.ImplicitNewline() {
			size--
		}
		line = pytok.DecodeReplace(t.Slice(lineStart, lineStart+size))
	}
	lineno := t.Lineno()
	if pytok.IsStringLit(typ) {
		lineno = t.FirstLineno()
	}
	endLineno := t.Lineno()
	col, endCol := -1, -1
	if token.Start >= 0 && token.Start >= lineStart {
		col = pytok.CharOffset([]byte(line), token.Start-lineStart)
	}
	if token.End >= 0 && token.End >= t.LineStart() {
		endCol = pytok.CharOffset(t.CStr(t.LineStart()), token.End-t.LineStart())
	}
	if t.ExtraTokens {
		if trailing {
			lineno++
			endLineno = lineno
			col, endCol = 0, 0
		}
		switch {
		case typ > pytok.DEDENT && typ < pytok.OP:
			typ = pytok.OP
		case typ == pytok.ASYNC || typ == pytok.AWAIT:
			typ = pytok.NAME
		case typ == pytok.NEWLINE:
			str = ""
			if !t.ImplicitNewline() {
				str = "\n"
				if t.StartByte() == '\r' {
					str = "\r\n"
				}
			}
			endCol++
		case typ == pytok.NL:
			if t.ImplicitNewline() {
				str = ""
			}
		}
	}
	sv, err := r.newStr(str)
	if err != nil {
		return Value{}, err
	}
	r.hold(sv)
	lv, err := r.newStr(line)
	if err != nil {
		return Value{}, err
	}
	r.hold(lv)
	start, err := r.newTuple([]Value{Int(int64(lineno)), Int(int64(col))})
	if err != nil {
		return Value{}, err
	}
	r.hold(start)
	end, err := r.newTuple([]Value{Int(int64(endLineno)), Int(int64(endCol))})
	if err != nil {
		return Value{}, err
	}
	r.hold(end)
	return r.newTuple([]Value{Int(int64(typ)), sv, start, end, lv})
}

// tokenizerReadline is tok_readline_string's call of readline: bytes decoded from the
// tokenizer's encoding with "replace", or a str, as UTF-8.
func (r *Runtime) tokenizerReadline(readline Value, t *pytok.Tok) ([]byte, error) {
	raw, err := r.call(readline, nil)
	if err != nil {
		if r.errIs(err, "StopIteration") {
			return nil, io.EOF
		}
		return nil, err
	}
	r.hold(raw)
	enc, hasEnc := t.Encoding()
	u := r.unwrap(raw)
	if hasEnc {
		if u.Kind != model.KBytes {
			return nil, raise("TypeError", "readline() returned a non-bytes object")
		}
		s, err := r.decodeFrom(r.bytesOf(u), enc, "replace")
		if err != nil {
			return nil, err
		}
		r.hold(s)
		u = r.unwrap(s)
	} else if u.Kind != value.KindString {
		return nil, raise("TypeError", "readline() returned a non-string object")
	}
	s, err := r.utf8Arg(u)
	return []byte(s), err
}

// warnExplicit is PyErr_WarnExplicitObject(category, msg, filename, lineno, NULL, NULL).
func (r *Runtime) warnExplicit(category, msg, filename string, lineno int) error {
	mark := len(r.roots)
	defer r.dropRoots(mark)
	m, err := r.newStr(msg)
	if err != nil {
		return err
	}
	r.hold(m)
	f, err := r.newStr(filename)
	if err != nil {
		return err
	}
	r.hold(f)
	return r.warnExplicitCore(typeValue(typeIDs[category]), m, f, lineno, Value{}, Value{}, Value{}, Value{})
}

// tokenizerErr is the Python exception for an error the tokenizer recorded.
func (r *Runtime) tokenizerErr(err error) error {
	switch e := err.(type) {
	case *pytok.SyntaxError:
		msg, err := r.newStr(e.Msg)
		if err != nil {
			return err
		}
		r.hold(msg)
		args := []Value{msg}
		if e.HasLocation {
			fname, err := r.newStr(e.Filename)
			if err != nil {
				return err
			}
			r.hold(fname)
			text, err := r.newStr(e.Text)
			if err != nil {
				return err
			}
			r.hold(text)
			info := []Value{fname, Int(int64(e.Lineno)), Int(int64(e.Offset)), text}
			if e.HasEnd {
				info = append(info, Int(int64(e.EndLineno)), Int(int64(e.EndOffset)))
			}
			loc, err := r.newTuple(info)
			if err != nil {
				return err
			}
			r.hold(loc)
			args = append(args, loc)
		}
		exc, err := r.newExc(typeIDs[e.Type], args)
		if err != nil {
			return err
		}
		return r.raiseValue(exc, None, false)
	case *pytok.DecodeError:
		return r.decodeError(e)
	}
	return err
}

// decodeError raises UnicodeDecodeError(encoding, object, start, end, reason).
func (r *Runtime) decodeError(d *pytok.DecodeError) error {
	object, start, end, reason := d.Object, d.Start, d.End, d.Reason
	encoding := d.Encoding
	if encoding == "" {
		encoding = "utf-8"
	}
	enc, err := r.newStr(encoding)
	if err != nil {
		return err
	}
	r.hold(enc)
	obj, err := r.newBytes(string(object))
	if err != nil {
		return err
	}
	r.hold(obj)
	why, err := r.newStr(reason)
	if err != nil {
		return err
	}
	r.hold(why)
	exc, err := r.newExc(typeIDs["UnicodeDecodeError"], []Value{enc, obj, Int(int64(start)), Int(int64(end)), why})
	if err != nil {
		return err
	}
	return r.raiseValue(exc, None, false)
}

// tokenizerError is _tokenizer_error: the exception for a done code no error came with.
func (r *Runtime) tokenizerError(t *pytok.Tok) error {
	msg, errtype := "", "SyntaxError"
	switch t.Done() {
	case pytok.ETOKEN:
		msg = "invalid token"
	case pytok.EEOF:
		m, err := r.newStr("unexpected EOF in multi-line statement")
		if err != nil {
			return err
		}
		r.hold(m)
		exc, err := r.newExc(typeIDs["SyntaxError"], []Value{m})
		if err != nil {
			return err
		}
		r.hold(exc)
		fname, err := r.newStr(t.Filename)
		if err != nil {
			return err
		}
		r.hold(fname)
		f := r.synFieldsOf(exc)
		f[2], f[3], f[5], f[6], f[1] = Int(int64(t.Lineno())), Int(int64(max(t.Inp()-t.Buf(), 0))), None, None, fname
		if err := r.setSynFields(exc, f); err != nil {
			return err
		}
		return r.raiseValue(exc, None, false)
	case pytok.EDEDENT:
		msg, errtype = "unindent does not match any outer indentation level", "IndentationError"
	case pytok.EINTR:
		return raise("KeyboardInterrupt", "")
	case pytok.ENOMEM:
		return raise("MemoryError", "")
	case pytok.ETABSPACE:
		msg, errtype = "inconsistent use of tabs and spaces in indentation", "TabError"
	case pytok.ETOODEEP:
		msg, errtype = "too many levels of indentation", "IndentationError"
	case pytok.ELINECONT:
		msg = "unexpected character after line continuation character"
	default:
		msg = "unknown tokenization error"
	}
	size := max(t.Inp()-t.Buf()-1, 0)
	errorLine := pytok.DecodeReplace(t.Slice(t.Buf(), t.Buf()+size))
	offset := pytok.CharOffset([]byte(errorLine), t.Inp()-t.Buf())
	vals := make([]Value, 0, 4)
	for _, s := range []string{msg, t.Filename, errorLine} {
		v, err := r.newStr(s)
		if err != nil {
			return err
		}
		r.hold(v)
		vals = append(vals, v)
	}
	loc, err := r.newTuple([]Value{vals[1], Int(int64(t.Lineno())), Int(int64(offset)), vals[2], None, None})
	if err != nil {
		return err
	}
	r.hold(loc)
	exc, err := r.newExc(typeIDs[errtype], []Value{vals[0], loc})
	if err != nil {
		return err
	}
	return r.raiseValue(exc, None, false)
}

func init() { lazyInits = append(lazyInits, lazyInit101) }
