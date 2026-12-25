package assert

import (
	"unicode/utf16"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/assert/utils: innerOk, the check of assert.ok and assert.strict, and getErrMessage, which
// reads the failing call from the caller's source for a message.

type utilsKey struct{}

// utilsMod is internal/assert/utils in a Runtime.
type utilsMod struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames
	e *errMod

	buffer, limitWritable, override, isError, fileURLToPath js.Value
	openSync, closeSync, readSync                           js.Value
	stackFn                                                 js.Value // (_, stack) => stack
	decoder                                                 js.Value // new StringDecoder('utf8'), made on first use
	cache                                                   map[string][]uint16
	crlf                                                    bool
}

// okOptions is innerOk's options for the AssertionError.
var okOptions = goutil.NewLiteral("actual", "expected", "message", "operator", "stackStartFn")

// utilsOf is r's internal/assert/utils, loaded on first use.
func utilsOf(r *js.Runtime) (*utilsMod, error) {
	if u, ok := r.Data(utilsKey{}).(*utilsMod); ok {
		return u, nil
	}
	if _, err := builtin.Require(r, "internal/assert/utils"); err != nil {
		return nil, err
	}
	return r.Data(utilsKey{}).(*utilsMod), nil
}

func loadUtils(r *js.Runtime, module js.Value) error {
	u := &utilsMod{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/assert/utils"), cache: map[string][]uint16{}}
	var err error
	take := func(dst *js.Value, id, name string) {
		if err == nil {
			var v js.Value
			v, err = exported(r, id, name)
			err = keep(dst, v, err)
		}
	}
	take(&u.buffer, "buffer", "Buffer")
	take(&u.limitWritable, "internal/errors", "isErrorStackTraceLimitWritable")
	take(&u.override, "internal/errors", "overrideStackTrace")
	if err != nil {
		return err
	}
	if u.e, err = errModOf(r); err != nil {
		return err
	}
	take(&u.openSync, "fs", "openSync")
	take(&u.closeSync, "fs", "closeSync")
	take(&u.readSync, "fs", "readSync")
	var eol js.Value
	take(&eol, "internal/constants", "EOL")
	if err != nil {
		return err
	}
	u.crlf = goutil.Is(eol, "\r\n")
	if _, err := builtin.Require(r, "internal/bootstrap/realm"); err != nil {
		return err
	}
	take(&u.isError, "internal/util", "isError")
	take(&u.fileURLToPath, "internal/url", "fileURLToPath")
	if err != nil {
		return err
	}
	stackFn, err := r.NewScopedMethod("", 2, func(c js.FunctionCall) (js.Value, error) { return c.Argument(1), nil })
	if err := keep(&u.stackFn, stackFn, err); err != nil {
		return err
	}
	var innerOk js.Value
	innerOk, err = goutil.ScopedFunction(r, "innerOk", 4, func(c js.FunctionCall) (js.Value, error) {
		_, err := u.l.In(u.f, "innerOk", 260, 3, c.This, innerOk, func(x *goutil.Run) js.Value {
			u.ok(x, c.Argument(0), goutil.IsNumber(c.Argument(1), 0), c.Argument(2), c.Argument(3))
			return js.Value{}
		})
		return js.Value{}, err
	})
	if err := keep(&innerOk, innerOk, err); err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := exports.Set("innerOk", innerOk); err != nil {
		return err
	}
	r.SetData(utilsKey{}, u)
	return module.Set("exports", exports)
}

// innerOk is innerOk(fn, argLen, value, message), called from x's frame at line:col.
func (u *utilsMod) innerOk(x *goutil.Run, line, col int, fn js.Value, argLen int, value, message js.Value) {
	if x.Err != nil || value.ToBoolean() {
		return
	}
	x.At(line, col)
	_, err := u.l.In(u.f, "innerOk", 260, 3, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
		u.ok(y, fn, argLen == 0, value, message)
		return js.Value{}
	})
	x.Fail(err)
}

// ok is innerOk's body, in its frame; noArgs is argLen === 0.
func (u *utilsMod) ok(x *goutil.Run, fn js.Value, noArgs bool, value, message js.Value) {
	if value.ToBoolean() {
		return
	}
	generated := false
	switch {
	case noArgs:
		generated = true
		message = x.Str("No value argument passed to `assert.ok()`")
	case message.IsNullish():
		generated = true
		message = u.getErrMessage(x, message, fn)
	case x.Call(269, 16, u.isError, js.Value{}, "isError", message).ToBoolean():
		x.Fail(u.r.Throw(message))
		return
	}
	opts := x.New(okOptions, value, x.Bool(true), message, x.Str("=="), fn)
	err := u.e.newError(x, 273, 17, opts)
	x.Set(280, 26, err, "generatedMessage", x.Bool(generated))
	if x.Err == nil {
		x.Fail(u.r.Throw(err))
	}
}

// getErrMessage is getErrMessage(message, fn), called at 268:17: the call of fn that failed, read
// from its caller's file, cached by where it is; undefined when the file is a builtin's or the call
// cannot be read, message when the caller has no file.
func (u *utilsMod) getErrMessage(x *goutil.Run, message, fn js.Value) js.Value {
	x.At(268, 17)
	v, err := u.l.In(u.f, "getErrMessage", 159, 26, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
		return u.errMessage(y, message, fn)
	})
	x.Fail(err)
	return v
}

func (u *utilsMod) errMessage(x *goutil.Run, message, fn js.Value) js.Value {
	errorCtor := u.e.errorCtor
	tmpLimit := x.Get(159, 26, errorCtor, "stackTraceLimit")
	writable := x.Call(160, 42, u.limitWritable, js.Value{}, "isErrorStackTraceLimitWritable").ToBoolean()
	if writable {
		x.Set(163, 61, errorCtor, "stackTraceLimit", x.Number(1))
	}
	err := x.Object()
	x.Prim(167, 3, u.e.captureStackTrace, err, fn)
	if writable {
		x.Set(168, 61, errorCtor, "stackTraceLimit", tmpLimit)
	}
	x.Invoke(170, 22, u.override, "set", "overrideStackTrace.set", err, u.stackFn)
	call := x.GetK(171, 25, x.Get(171, 20, err, "stack"), x.Number(0))
	filename := x.Invoke(173, 23, call, "getFileName", "call.getFileName")
	line := x.Sub(174, 37, x.Invoke(174, 21, call, "getLineNumber", "call.getLineNumber"), x.Number(1))
	column := x.Sub(175, 39, x.Invoke(175, 21, call, "getColumnNumber", "call.getColumnNumber"), x.Number(1))
	if x.Err != nil {
		return js.Value{}
	}
	if !filename.ToBoolean() {
		return message
	}
	name := stringOf(x, 180, 21, u.e.stringFn, filename)
	id := text(nil).u(name).u(stringOf(x, 180, 32, u.e.stringFn, line)).u(stringOf(x, 180, 39, u.e.stringFn, column))
	if x.Err != nil {
		return js.Value{}
	}
	key := unitsKey(id)
	if hasPrefix(name, "node:") && builtin.Exists(string(utf16.Decode(name[5:]))) {
		u.cache[key] = nil
		return js.Value{}
	}
	if msg, ok := u.cache[key]; ok {
		if msg == nil {
			return js.Value{}
		}
		return text(msg).value(x)
	}

	// try: an exception caches undefined; finally: the limit back, the file closed.
	var fd js.Value
	msg := u.tryMessage(x, writable, filename, name, line, column, &fd)
	if x.Err != nil {
		if _, ok := x.Err.(*js.Exception); !ok {
			return js.Value{}
		}
		x.Err = nil
		msg = nil
	}
	u.cache[key] = msg
	if writable {
		x.Set(253, 63, errorCtor, "stackTraceLimit", tmpLimit)
	}
	if !fd.IsUndefined() {
		x.Call(255, 7, u.closeSync, js.Value{}, "closeSync", fd)
	}
	if msg == nil {
		return js.Value{}
	}
	return text(msg).value(x)
}

// tryMessage is getErrMessage's try block: the message, nil when the call is not found.
func (u *utilsMod) tryMessage(x *goutil.Run, writable bool, filename js.Value, name []uint16, line, column js.Value, fd *js.Value) []uint16 {
	if writable {
		x.Set(200, 63, u.e.errorCtor, "stackTraceLimit", x.Number(0))
	}
	if u.decoder.IsUndefined() {
		mod := x.Do(204, 35, func() (js.Value, error) { return builtin.Require(u.r, "string_decoder") })
		ctor := x.Get(204, 17, mod, "StringDecoder")
		d := x.Construct(205, 19, ctor, x.Str("utf8"))
		if x.Err != nil {
			return nil
		}
		u.decoder = d.Keep()
	}
	if hasPrefix(name, "file://") {
		filename = x.Call(212, 20, u.fileURLToPath, js.Value{}, "fileURLToPath", filename)
	}
	f := x.Call(215, 12, u.openSync, js.Value{}, "openSync", filename, x.Str("r"), x.Number(0o666))
	if x.Err != nil {
		return nil
	}
	*fd = f.Keep()
	start, msg, ok := u.getCode(x, *fd, toInt(line), toInt(column))
	if x.Err != nil {
		return nil
	}
	if !ok {
		x.At(217, 8)
		x.Fail(u.r.ThrowTypeError("Cannot destructure 'getCode(...)' as it is undefined."))
		return nil
	}
	x.Invoke(219, 15, u.decoder, "end", "decoder.end")
	if x.Err != nil {
		return nil
	}
	if len(split(msg, '\n')) > 1 {
		if u.crlf {
			msg = replaceCRLF(msg)
		}
		frames := split(msg, '\n')
		out := text(nil).u(frames[0])
		rest := frames[1:]
		items := make([]js.Value, len(rest))
		for i, fr := range rest {
			items[i] = text(fr).value(x)
		}
		x.Each(234, 25, items, func(item js.Value) bool {
			fr := stringOf(x, 236, 23, u.e.stringFn, item)
			pos := 0
			for pos < start && pos < len(fr) && (fr[pos] == ' ' || fr[pos] == '\t') {
				pos++
			}
			out = out.s("\n  ").u(fr[pos:])
			return true
		})
		msg = out
	}
	if x.Err != nil {
		return nil
	}
	return text(nil).s("The expression evaluated to a falsy value:\n\n  ").u(msg).s("\n")
}

// getCode is getCode(fd, line, column), called at 217:36: the call at column of the 0-based line of
// the file fd, where it starts and its code; ok false when the file has no such line within the 512
// KiB it reads.
func (u *utilsMod) getCode(x *goutil.Run, fd js.Value, line, column int) (start int, code []uint16, ok bool) {
	x.At(217, 36)
	_, err := u.l.In(u.f, "getCode", 83, 3, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
		start, code, ok = u.code(y, fd, line, column)
		return js.Value{}
	})
	x.Fail(err)
	return start, code, ok && err == nil
}

func (u *utilsMod) code(x *goutil.Run, fd js.Value, line, column int) (int, []uint16, bool) {
	const bytesPerRead = 16384
	if line == 0 {
		return u.findColumn(x, 87, 12, fd, column, nil)
	}
	lines := 0
	buffer := x.Invoke(95, 23, u.buffer, "allocUnsafe", "Buffer.allocUnsafe", x.Number(bytesPerRead))
	for maxReads := 32; maxReads != 0 && x.Err == nil; maxReads-- {
		if lines >= line {
			buffer = x.Invoke(99, 45, u.buffer, "allocUnsafe", "Buffer.allocUnsafe", x.Number(bytesPerRead))
		}
		bytesRead := toInt(x.Call(100, 17, u.readSync, js.Value{}, "readSync", fd, buffer, x.Number(0), x.Number(bytesPerRead)))
		if x.Err != nil {
			break
		}
		b, _ := u.r.Bytes(buffer)
		for i := 0; i < bytesRead && i < len(b); i++ {
			if b[i] != '\n' {
				continue
			}
			if lines++; lines != line {
				continue
			}
			if bytesRead < bytesPerRead {
				s := x.Invoke(106, 35, buffer, "toString", "buffer.toString", x.Str("utf8"), x.Number(float64(i+1)), x.Number(float64(bytesRead)))
				return u.parseCode(x, stringOf(x, 106, 18, u.e.stringFn, s), column)
			}
			chunk := x.Invoke(111, 43, buffer, "slice", "buffer.slice", x.Number(float64(i+1)), x.Number(float64(bytesRead)))
			s := x.Invoke(111, 30, u.decoder, "write", "decoder.write", chunk)
			return u.findColumn(x, 112, 16, fd, column, stringOf(x, 111, 30, u.e.stringFn, s))
		}
	}
	return 0, nil, false
}

// findColumn is findColumn(fd, column, code), called at line:col: code read on until the call at
// column parses.
func (u *utilsMod) findColumn(x *goutil.Run, line, col int, fd js.Value, column int, code []uint16) (start int, msg []uint16, ok bool) {
	if x.Err != nil {
		return 0, nil, false
	}
	x.At(line, col)
	_, err := u.l.In(u.f, "findColumn", 55, 12, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
		start, msg, ok = u.column(y, fd, column, code)
		return js.Value{}
	})
	x.Fail(err)
	return start, msg, ok && err == nil
}

func (u *utilsMod) column(x *goutil.Run, fd js.Value, column int, code []uint16) (int, []uint16, bool) {
	if len(code) > column+100 {
		if start, msg, ok := parseCode(code, column); ok {
			return start, msg, true
		}
		if len(code)-column > 2500 {
			return 0, nil, false
		}
	}
	bytesToRead := column - len(code) + 2500
	buffer := x.Invoke(70, 25, u.buffer, "allocUnsafe", "Buffer.allocUnsafe", x.Number(float64(bytesToRead)))
	bytesRead := toInt(x.Call(71, 21, u.readSync, js.Value{}, "readSync", fd, buffer, x.Number(0), x.Number(float64(bytesToRead))))
	chunk := x.Invoke(72, 32, buffer, "slice", "buffer.slice", x.Number(0), x.Number(float64(bytesRead)))
	s := x.Invoke(72, 19, u.decoder, "write", "decoder.write", chunk)
	code = append(code[:len(code):len(code)], stringOf(x, 72, 19, u.e.stringFn, s)...)
	if x.Err != nil {
		return 0, nil, false
	}
	if bytesRead < bytesToRead {
		return u.parseCode(x, code, column)
	}
	return u.findColumn(x, 78, 10, fd, column, code)
}

// parseCode is parseCode(code, offset) where its throw would end the read: no frame, as no JS runs.
func (u *utilsMod) parseCode(x *goutil.Run, code []uint16, offset int) (int, []uint16, bool) {
	if x.Err != nil {
		return 0, nil, false
	}
	return parseCode(code, offset)
}

// parseCode is node's parseCode(code, offset) with the parser for acorn's: from each token up to
// offset, the expression starting there, whose innermost call around offset is the one; its start
// and its code with control characters other than \t, \n and \r escaped. ok is false where node's
// throws.
func parseCode(code []uint16, offset int) (start int, msg []uint16, ok bool) {
	src, toByte, toUnit := utf8Of(code)
	limit := len(src)
	if offset < len(code) {
		limit = toByte[offset]
	}
	// TokenStarts ends at a token it cannot read, where acorn's tokenizer throws; no expression parses
	// from that token's start either, so its error changes nothing here.
	starts, _ := parser.TokenStarts(src, limit)
	for _, s := range starts {
		_, calls, err := parser.ParseExpressionAt(src, s)
		if err != nil {
			continue
		}
		for _, c := range calls {
			if cs, ce := toUnit[c.Start], toUnit[c.End]; cs <= offset && offset <= ce {
				return cs, escapeControls(code[cs:ce]), true
			}
		}
	}
	return 0, nil, false
}

// utf8Of is code as UTF-8, with each unit's byte offset and each byte's unit offset (both one past
// the end too).
func utf8Of(code []uint16) (src string, toByte, toUnit []int) {
	var b []byte
	toByte = make([]int, len(code)+1)
	toUnit = make([]int, 0, len(code)+1)
	for i := 0; i < len(code); {
		r, n := rune(code[i]), 1
		if utf16.IsSurrogate(r) && i+1 < len(code) {
			if d := utf16.DecodeRune(r, rune(code[i+1])); d != utf8.RuneError {
				r, n = d, 2
			}
		}
		at := len(b)
		toByte[i] = at
		if n == 2 {
			toByte[i+1] = at
		}
		b = utf8.AppendRune(b, r)
		for range len(b) - at {
			toUnit = append(toUnit, i)
		}
		i += n
	}
	toByte[len(code)] = len(b)
	return string(b), toByte, append(toUnit, len(code))
}

// escapeControls replaces each of [\x00-\x08\x0b\x0c\x0e-\x1f] with node's meta escape.
func escapeControls(u []uint16) []uint16 {
	var out text
	for _, c := range u {
		switch {
		case c == '\b':
			out = out.s(`\b`)
		case c == '\f':
			out = out.s(`\f`)
		case c < 0x20 && c != '\t' && c != '\n' && c != '\r':
			const hex = "0123456789abcdef"
			out = out.s(`\u00`).s(string(hex[c>>4])).s(string(hex[c&15]))
		default:
			out = append(out, c)
		}
	}
	return out
}

// replaceCRLF is RegExpPrototypeSymbolReplace(/\r\n/g, u, '\n').
func replaceCRLF(u []uint16) []uint16 {
	out := make([]uint16, 0, len(u))
	for i := 0; i < len(u); i++ {
		if u[i] == '\r' && i+1 < len(u) && u[i+1] == '\n' {
			continue
		}
		out = append(out, u[i])
	}
	return out
}

func hasPrefix(u []uint16, p string) bool {
	if len(u) < len(p) {
		return false
	}
	for i := 0; i < len(p); i++ {
		if u[i] != uint16(p[i]) {
			return false
		}
	}
	return true
}

// unitsKey is a map key that tells any two unit strings apart.
func unitsKey(u []uint16) string {
	b := make([]byte, 2*len(u))
	for i, c := range u {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	return string(b)
}

// toInt is a number as an int, 0 for NaN or a value that is no number.
func toInt(v js.Value) int {
	if !v.IsNumber() {
		return 0
	}
	f, err := v.ToNumber()
	if err != nil || f != f {
		return 0
	}
	return int(f)
}
