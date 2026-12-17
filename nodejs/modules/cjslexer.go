package modules

import (
	"strconv"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/require"
)

const lexerScript = "node:internal/deps/cjs-module-lexer/lexer"

func init() { register("internal/deps/cjs-module-lexer/lexer", (*mod).lexerExports) }

// cjsLexer is node's internal/deps/cjs-module-lexer/lexer, its JS build: parse is require's port of
// the lexer, and init and initSync have nothing to wait for.
type cjsLexer struct {
	m       *mod
	f       *frames
	parseFn js.Value
}

func (m *mod) lexerExports() (js.Value, error) {
	r := m.r
	l := &cjsLexer{m: m, f: newFrames(r, lexerScript)}
	initPromise, err := goutil.Settle(r, js.Value{}, nil)
	if err != nil {
		return js.Value{}, err
	}
	initFn, err := r.NewMethod("", 0, func(js.FunctionCall) (js.Value, error) { return initPromise, nil })
	if err != nil {
		return js.Value{}, err
	}
	initSync, err := r.NewMethod("", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return js.Value{}, err
	}
	if l.parseFn, err = goutil.Function(r, "parseCJS", 1, l.parse); err != nil {
		return js.Value{}, err
	}
	return m.object(js.Value{}, "init", initFn, "initSync", initSync, "parse", l.parseFn)
}

// parse is parseCJS(source, name = '@'): the names source's module exports and the specifiers it
// reexports, or the error that stopped the lexer, its message ending with where, in name, it
// stopped, and its loc that place's offset.
func (l *cjsLexer) parse(c js.FunctionCall) (out js.Value, err error) {
	source, name := c.Argument(0), c.Argument(1)
	if name.IsUndefined() {
		name = l.m.str("@")
	}
	err = l.f.method("parseCJS", 43, 5, c.This, l.parseFn, func() error {
		src, ok, err := l.sourceString(source)
		if err == nil && !ok {
			src, ok, err = l.notString(source, name)
		}
		if err != nil {
			return err
		}
		exports, reexports, lerr := require.LexCommonJS(src)
		if lerr != nil {
			return l.lexError(src, name, require.TraceLexError(src))
		}
		ex, err := l.strings(exports)
		if err != nil {
			return err
		}
		re, err := l.strings(reexports)
		if err != nil {
			return err
		}
		out, err = l.m.object(js.Value{}, "exports", ex, "reexports", re)
		return err
	})
	return out, err
}

// sourceString is the source the lexer's charCodeAt reads: a string's, or a String object's.
func (l *cjsLexer) sourceString(source js.Value) (string, bool, error) {
	if source.IsString() {
		return source.String(), true, nil
	}
	if !source.IsObject() {
		return "", false, nil
	}
	prim, ok, err := l.m.r.BoxedPrimitive(source)
	if err != nil || !ok || !prim.IsString() {
		return "", false, err
	}
	return prim.String(), true, nil
}

func (l *cjsLexer) strings(list []string) (js.Value, error) {
	vals := make([]js.Value, len(list))
	for i, s := range list {
		vals[i] = l.m.str(s)
	}
	return l.m.r.NewArray(vals...)
}

// lexError throws e, made as lexer.js makes it in the frames it threw from, with parseCJS's catch
// adding where in name it stopped and its loc.
func (l *cjsLexer) lexError(src string, name js.Value, e *require.LexError) error {
	var thrown js.Value
	if err := l.inCalls(e.Calls, func() (err error) {
		thrown, err = l.makeError(e)
		return err
	}); err != nil {
		return err
	}
	return l.rethrow(thrown, name, func() (string, string, error) {
		line, col := lexPlace(wtf8.Decode(src), e.Pos)
		return strconv.Itoa(line), strconv.Itoa(col), nil
	}, e.Pos)
}

// rethrow is parseCJS's catch of thrown: e.message += `\n  at ${name}:${line}:${col}`, the line and
// col place gives, then e.loc = loc and throw e. (lexer.js is sloppy-mode code, where assigning a
// property that is not writable does nothing; here it throws.)
func (l *cjsLexer) rethrow(thrown, name js.Value, place func() (line, col string, err error), loc int) error {
	r := l.m.r
	key := l.m.str("message")
	l.f.at("parseCJS", 46, 5)
	msg, err := goutil.Get(r, thrown, key)
	if err != nil {
		return err
	}
	l.f.at("parseCJS", 46, 28)
	where, err := name.ToString()
	if err != nil {
		return err
	}
	line, col, err := place()
	if err != nil {
		return err
	}
	if msg, err = goutil.Add(r, msg, l.m.str("\n  at "+where+":"+line+":"+col)); err != nil {
		return err
	}
	l.f.at("parseCJS", 46, 5)
	if err := goutil.Set(r, thrown, key, msg); err != nil {
		return err
	}
	l.f.at("parseCJS", 47, 5)
	if err := goutil.Set(r, thrown, l.m.str("loc"), r.Number(float64(loc))); err != nil {
		return err
	}
	return r.Throw(thrown)
}

// inCalls runs fn in the frames of calls, outermost first.
func (l *cjsLexer) inCalls(calls []require.LexCall, fn func() error) error {
	if len(calls) == 0 {
		return fn()
	}
	c := calls[0]
	return l.f.in(c.Fn, c.Line, c.Col, func() error { return l.inCalls(calls[1:], fn) })
}

// makeError is the error lexer.js makes for e, in its frame: new Error(msg) of the global Error,
// esmSyntaxErr's given its code by Object.assign, or the ReferenceError of templateString's call of
// syntaxError.
func (l *cjsLexer) makeError(e *require.LexError) (js.Value, error) {
	r := l.m.r
	if e.Kind == require.LexUndefined {
		return r.NewError("ReferenceError", e.Msg)
	}
	ctor, err := goutil.Global(r, "Error")
	if err != nil {
		return js.Value{}, err
	}
	v, err := r.Construct(ctor, ctor, l.m.str(e.Msg))
	if err != nil || e.Kind != require.LexESMSyntax {
		return v, err
	}
	l.f.at("esmSyntaxErr", 1153, 17)
	object, err := goutil.Global(r, "Object")
	if err != nil {
		return js.Value{}, err
	}
	assign, err := goutil.Get(r, object, l.m.str("assign"))
	if err != nil {
		return js.Value{}, err
	}
	code, err := l.m.object(js.Value{}, "code", "ERR_LEXER_ESM_SYNTAX")
	if err != nil {
		return js.Value{}, err
	}
	return r.Call(assign, object, v, code)
}

// lexPlace is the line and column parseCJS reports for pos in units: source.slice(0, pos)'s lines,
// and pos less the offset of the last line feed before it.
func lexPlace(units []uint16, pos int) (line, col int) {
	line = 1
	for _, u := range units[:max(min(pos, len(units)), 0)] {
		if u == '\n' {
			line++
		}
	}
	last := -1
	for k := min(max(pos-1, 0), len(units)-1); k >= 0; k-- {
		if units[k] == '\n' {
			last = k
			break
		}
	}
	return line, pos - last
}

// notString lexes a source that is neither a string nor a String object as lexer.js does: parseSource
// reads its length and calls its charCodeAt; one that has none throws, and parseCJS's catch then
// reads where it stopped through the source's slice, split and lastIndexOf, which throws in turn for
// all but a string-like source. A source with a charCodeAt is lexed as the string it converts to
// (lexer.js reads it through its own charCodeAt, startsWith and slice). ok reports src is to be lexed.
func (l *cjsLexer) notString(source, name js.Value) (src string, ok bool, err error) {
	r := l.m.r
	key := func(s string) js.Value { return l.m.str(s) }
	err = l.f.in("parseSource", 88, 9, func() error {
		if _, err := goutil.Get(r, source, key("length")); err != nil {
			return err
		}
		l.f.at("parseSource", 92, 14)
		charCodeAt, err := goutil.Get(r, source, key("charCodeAt"))
		if err != nil {
			return err
		}
		if !charCodeAt.IsFunction() {
			return r.ThrowTypeError("source.charCodeAt is not a function")
		}
		ok = true
		return nil
	})
	if ok {
		src, err = source.ToString()
		return src, err == nil, err
	}
	thrown, isJS := goutil.Thrown(err)
	if !isJS {
		return "", false, err
	}
	return "", false, l.rethrow(thrown, name, func() (string, string, error) {
		l.f.at("parseCJS", 46, 43)
		part, err := l.invoke(source, "slice", "source.slice", r.Number(0), r.Number(-1))
		if err != nil {
			return "", "", err
		}
		l.f.at("parseCJS", 46, 57)
		lines, err := l.invoke(part, "split", "source.slice(...).split", key("\n"))
		if err != nil {
			return "", "", err
		}
		l.f.at("parseCJS", 46, 69)
		n, err := goutil.Get(r, lines, key("length"))
		if err != nil {
			return "", "", err
		}
		line, err := n.ToString()
		if err != nil {
			return "", "", err
		}
		l.f.at("parseCJS", 46, 92)
		last, err := l.invoke(source, "lastIndexOf", "source.lastIndexOf", key("\n"), r.Number(-2))
		if err != nil {
			return "", "", err
		}
		l.f.at("parseCJS", 46, 83)
		col, err := goutil.Sub(r, r.Number(-1), last)
		if err != nil {
			return "", "", err
		}
		colText, err := col.ToString()
		return line, colText, err
	}, -1)
}

// invoke is o[name](...args), which V8 calls what in the TypeError of one that is no function.
func (l *cjsLexer) invoke(o js.Value, name, what string, args ...js.Value) (js.Value, error) {
	r := l.m.r
	f, err := goutil.Get(r, o, l.m.str(name))
	if err != nil {
		return js.Value{}, err
	}
	if !f.IsFunction() {
		return js.Value{}, r.ThrowTypeError("%s is not a function", what)
	}
	return r.Call(f, o, args...)
}
