package sourcemap

import (
	"math"
	"strings"
	"unicode/utf16"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/source_map/prepare_stack_trace: prepareStackTraceWithSourceMaps, the stack formatting
// while source maps are on, which writes each frame of a script that has a map as its original
// source's, and getSourceMapErrorSource, the original source line a fatal exception's report shows.
// The CallSites and SourceMaps are read through their methods, as node reads them.

const prepareScript = "node:internal/source_map/prepare_stack_trace"

const stackLineAt = "\n    at "

type prepareLib struct {
	c                          *cacheLib
	r                          *js.Runtime
	l                          *goutil.Lib
	f                          *goutil.Frames
	errorToString, startsWith  js.Value // primordials
	indexOf, kIsNodeError      js.Value
	readFileSync, prepare, one js.Value
}

func loadPrepare(r *js.Runtime, module js.Value) error {
	c := cacheOf(r)
	if _, err := builtin.Require(r, "internal/source_map/source_map_cache"); err != nil {
		return err
	}
	p := &prepareLib{c: c, r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, prepareScript), one: r.Number(1)}
	var setErrorSource js.Value
	if err := builtin.Take(r, p.l,
		builtin.Prim(&p.errorToString, "ErrorPrototypeToString"), builtin.Prim(&p.startsWith, "StringPrototypeStartsWith"),
		builtin.Prim(&p.indexOf, "ArrayPrototypeIndexOf"),
		builtin.Imp("fs", &p.readFileSync, "readFileSync"),
		builtin.Imp("internal/errors", &p.kIsNodeError, "kIsNodeError"),
		builtin.Bind("errors", &setErrorSource, "setGetSourceMapErrorSource"),
	); err != nil {
		return err
	}
	var errorSource js.Value
	if err := p.l.Functions(
		goutil.Declare(&p.prepare, "prepareStackTraceWithSourceMaps", 2, p.prepareJS),
		goutil.Declare(&errorSource, "getSourceMapErrorSource", 3, p.errorSourceJS),
	); err != nil {
		return err
	}
	if _, err := r.Call(setErrorSource, js.Value{}, errorSource); err != nil {
		return err
	}
	exports, err := p.l.Scope("prepareStackTraceWithSourceMaps", p.prepare)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// prepareJS is prepareStackTraceWithSourceMaps(error, trace): error's string and, for each frame,
// "\n    at " and the frame, written from its source map when its script has one.
func (p *prepareLib) prepareJS(call js.FunctionCall) (js.Value, error) {
	r := p.r
	e, trace := call.Argument(0), call.Argument(1)
	return p.l.In(p.f, "prepareStackTraceWithSourceMaps", 33, 7, call.This, p.prepare, func(x *goutil.Run) js.Value {
		isNode := x.Do(33, 7, func() (js.Value, error) {
			ok, err := e.Has(p.kIsNodeError)
			return r.Bool(ok), err
		})
		var b strings.Builder
		if isNode.ToBoolean() {
			b.WriteString(x.ToStr(34, 22, x.Get(34, 28, e, "name")).String() + " [")
			b.WriteString(x.ToStr(34, 37, x.Get(34, 43, e, "code")).String() + "]: ")
			b.WriteString(x.ToStr(34, 53, x.Get(34, 59, e, "message")).String())
		} else {
			b.WriteString(x.ToStr(36, 19, x.Prim(36, 19, p.errorToString, e)).String())
		}
		n := x.Num(39, 13, x.Length(39, 13, trace))
		if x.Err != nil || n == 0 {
			return x.Text(b.String())
		}
		var lastMap, lastFile js.Value
		for i := 0; float64(i) < n; i++ {
			site := x.GetK(45, 44, trace, r.Number(float64(i)))
			y := &goutil.Run{L: p.l, F: p.f, Name: "prepareStackTraceWithSourceMaps"}
			file := y.Invoke(49, 31, site, "getFileName", "callSite.getFileName")
			if y.Err == nil && file.IsUndefined() {
				file = y.Invoke(51, 29, site, "getEvalOrigin", "callSite.getEvalOrigin")
			}
			var sm js.Value
			if y.Err == nil {
				if same(file, lastFile) {
					sm = lastMap
				} else {
					sm = y.Do(55, 9, func() (js.Value, error) { return p.c.findSourceMapOf(file) })
				}
				lastMap, lastFile = sm, file
			}
			if y.Err == nil && sm.ToBoolean() {
				caller := y.GetK(65, 74, trace, r.Number(float64(i+1)))
				s := y.Do(65, 31, func() (js.Value, error) { return p.serialize(sm, site, caller) })
				if y.Err == nil {
					b.WriteString(stackLineAt + s.String())
					continue
				}
			}
			if y.Err != nil {
				if x.Fail(p.c.caught(y.Err)); x.Err != nil {
					return js.Value{}
				}
			}
			b.WriteString(stackLineAt + x.ToStr(70, 25, site).String())
			if x.Err != nil {
				return js.Value{}
			}
		}
		return x.Text(b.String())
	})
}

// same is a === b for a frame's file name.
func same(a, b js.Value) bool {
	if a.IsUndefined() || b.IsUndefined() {
		return a.IsUndefined() && b.IsUndefined()
	}
	return a.StrictEquals(b)
}

// serialize is serializeJSStackFrame(sm, callSite, callerCallSite): the frame as V8 writes it with
// the original source, line and column the map has for it, and the original name when it has one;
// the frame as it is when the map has no source for it.
func (p *prepareLib) serialize(sm, site, caller js.Value) (js.Value, error) {
	r := p.r
	return p.l.In(p.f, "serializeJSStackFrame", 92, 10, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		e := p.findEntry(x, 92, 10, sm, x.Invoke(92, 29, site, "getLineNumber", "callSite.getLineNumber"),
			x.Invoke(92, 59, site, "getColumnNumber", "callSite.getColumnNumber"), true)
		line := x.Do(89, 5, func() (js.Value, error) { return goutil.Destructure(r, e, "originalLine", "sm.findEntry(...)") })
		col, src := x.Get(90, 5, e, "originalColumn"), x.Get(91, 5, e, "originalSource")
		if x.Err != nil {
			return js.Value{}
		}
		if src.IsUndefined() || line.IsUndefined() || col.IsUndefined() {
			return x.ToStr(95, 13, site)
		}
		name := x.Do(97, 16, func() (js.Value, error) { return p.originalName(sm, site, caller) })
		noScheme := src
		if x.Prim(99, 5, p.startsWith, src, x.Str("file://")).ToBoolean() {
			noScheme = x.Call(100, 7, p.c.fileURLToPath, js.Value{}, "fileURLToPath", src)
		}
		fnName := x.Invoke(102, 27, site, "getFunctionName", "callSite.getFunctionName")
		if x.Err == nil && fnName.IsNullish() {
			fnName = x.Invoke(102, 58, site, "getMethodName", "callSite.getMethodName")
		}
		prefix := ""
		if x.Invoke(105, 16, site, "isAsync", "callSite.isAsync").ToBoolean() {
			prefix = "async "
		} else if x.Invoke(109, 23, site, "isConstructor", "callSite.isConstructor").ToBoolean() {
			prefix = "new "
		}
		typeName := x.Invoke(113, 29, site, "getTypeName", "callSite.getTypeName")
		if x.Err != nil {
			return js.Value{}
		}
		namePrefix := ""
		if !typeName.IsNull() && !goutil.Is(typeName, "global") {
			namePrefix = x.ToStr(114, 70, typeName).String() + "."
		}
		original := namePrefix + "<anonymous>"
		if fnName.ToBoolean() {
			original = namePrefix + x.ToStr(115, 41, fnName).String()
		}
		mapped := original
		if name.ToBoolean() && !goutil.Is(name, original) {
			mapped = x.ToStr(119, 7, name).String()
		}
		var b strings.Builder
		b.WriteString(prefix + mapped)
		hasName := name.ToBoolean() || original != ""
		if hasName {
			b.WriteString(" (")
		}
		b.WriteString(x.ToStr(124, 7, noScheme).String() + ":")
		b.WriteString(x.ToStr(124, 33, x.Add(124, 33, line, p.one)).String() + ":")
		b.WriteString(x.ToStr(125, 7, x.Add(125, 7, col, p.one)).String())
		if hasName {
			b.WriteString(")")
		}
		if x.Err != nil {
			return js.Value{}
		}
		return x.Text(b.String())
	})
}

// findEntry is sm.findEntry(line - 1, column - 1) at line:col (column as it is unless minusCol).
func (p *prepareLib) findEntry(x *goutil.Run, at, col int, sm, line, column js.Value, minusCol bool) js.Value {
	fn := x.Get(at, col, sm, "findEntry")
	l := x.Sub(at, col, line, p.one)
	c := column
	if minusCol {
		c = x.Sub(at, col, column, p.one)
	}
	return x.CallFn(at, col, fn, sm, "sm.findEntry", l, c)
}

// originalName is getOriginalSymbolName(sourceMap, callSite, callerCallSite): the name the map has
// for the frame's function, else for the caller's call when the caller is in the same file.
func (p *prepareLib) originalName(sm, site, caller js.Value) (js.Value, error) {
	return p.l.In(p.f, "getOriginalSymbolName", 132, 36, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		enclosing := p.findEntry(x, 132, 36, sm, x.Invoke(133, 14, site, "getEnclosingLineNumber", "callSite.getEnclosingLineNumber"),
			x.Invoke(134, 14, site, "getEnclosingColumnNumber", "callSite.getEnclosingColumnNumber"), true)
		if name := x.Get(136, 22, enclosing, "name"); x.Err != nil || name.ToBoolean() {
			if x.Err != nil {
				return js.Value{}
			}
			return x.Get(136, 50, enclosing, "name")
		}
		file := x.Invoke(138, 36, site, "getFileName", "callSite.getFileName")
		if x.Err != nil || !caller.ToBoolean() || !same(file, x.Invoke(139, 56, caller, "getFileName", "callerCallSite.getFileName")) {
			return js.Value{}
		}
		e := p.findEntry(x, 140, 32, sm, x.Invoke(141, 22, caller, "getLineNumber", "callerCallSite.getLineNumber"),
			x.Invoke(142, 22, caller, "getColumnNumber", "callerCallSite.getColumnNumber"), true)
		return x.Do(140, 13, func() (js.Value, error) { return goutil.Destructure(p.r, e, "name", "sourceMap.findEntry(...)") })
	})
}

// errorSourceJS is getSourceMapErrorSource(fileName, lineNumber, columnNumber): the line of the
// original source a fatal exception's report shows, from the map of fileName, or undefined.
func (p *prepareLib) errorSourceJS(call js.FunctionCall) (js.Value, error) {
	r := p.r
	fileName, lineNumber, columnNumber := call.Argument(0), call.Argument(1), call.Argument(2)
	return p.l.In(p.f, "getSourceMapErrorSource", 231, 14, call.This, js.Value{}, func(x *goutil.Run) js.Value {
		sm := x.Do(231, 14, func() (js.Value, error) { return p.c.findSourceMapOf(fileName) })
		if x.Err != nil || sm.IsUndefined() {
			return js.Value{}
		}
		e := p.findEntry(x, 239, 10, sm, lineNumber, columnNumber, false)
		line := x.Do(236, 5, func() (js.Value, error) { return goutil.Destructure(r, e, "originalLine", "sm.findEntry(...)") })
		col, src := x.Get(237, 5, e, "originalColumn"), x.Get(238, 5, e, "originalSource")
		if x.Err != nil {
			return js.Value{}
		}
		return x.Do(240, 23, func() (js.Value, error) { return p.errorSource(sm, src, line, col) })
	})
}

// errorSource is getErrorSource(sourceMap, originalSourcePath, originalLine, originalColumn):
// "path:line\n<the line>\n<a caret under the column>^\n\n", or undefined without the source line.
func (p *prepareLib) errorSource(sm, path, line, col js.Value) (js.Value, error) {
	return p.l.In(p.f, "getErrorSource", 164, 5, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		noScheme := path
		if x.Prim(164, 5, p.startsWith, path, x.Str("file://")).ToBoolean() {
			noScheme = x.Call(165, 7, p.c.fileURLToPath, js.Value{}, "fileURLToPath", path)
		}
		payload := x.Get(167, 15, sm, "payload")
		source := x.Do(166, 18, func() (js.Value, error) { return p.originalSource(payload, path) })
		if x.Err != nil || !source.IsString() {
			return js.Value{}
		}
		limit := x.Add(173, 55, line, p.one)
		if x.Err != nil {
			return js.Value{}
		}
		lines := splitLines(source.String(), toUint32(limit))
		n, ok := arrayIndex(line)
		if !ok || n >= len(lines) || lines[n] == "" {
			return js.Value{}
		}
		text := lines[n]
		end := x.Add(183, 37, col, p.one)
		if x.Err != nil {
			return js.Value{}
		}
		units := wtf16(text)
		head := units[:sliceEnd(end, len(units))]
		var prefix strings.Builder
		for _, ch := range string(utf16.Decode(head)) {
			if ch == '\t' {
				prefix.WriteByte('\t')
			} else {
				prefix.WriteString(strings.Repeat(" ", util.GetStringWidth(string(ch), true)))
			}
		}
		pre := []rune(prefix.String())
		if len(pre) > 0 {
			pre = pre[:len(pre)-1]
		}
		lineNo := x.ToStr(190, 38, x.Add(190, 38, line, p.one))
		out := x.ToStr(190, 6, noScheme).String() + ":" + lineNo.String() + "\n" + text + "\n" + string(pre) + "^\n\n"
		return x.Text(out)
	})
}

// originalSource is getOriginalSource(payload, originalSourcePath): the source's sourcesContent
// entry, else for a file URL, the file's text; undefined when neither is there.
func (p *prepareLib) originalSource(payload, path js.Value) (js.Value, error) {
	return p.l.In(p.f, "getOriginalSource", 204, 5, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		index := x.Prim(204, 5, p.indexOf, x.Get(204, 39, payload, "sources"), path)
		contents := x.Get(205, 15, payload, "sourcesContent")
		if x.Err != nil {
			return js.Value{}
		}
		if !contents.IsNullish() {
			if v := x.GetK(205, 29, contents, index); x.Err != nil || v.ToBoolean() {
				return x.GetK(208, 37, contents, index)
			}
		}
		if !x.Prim(209, 14, p.startsWith, path, x.Str("file://")).ToBoolean() || x.Err != nil {
			return js.Value{}
		}
		msg := x.Add(212, 11, x.Add(212, 11, x.Str("read source of "), x.ToStr(212, 11, path)), x.Str(" from filesystem"))
		x.Do(212, 5, func() (js.Value, error) { return js.Value{}, p.c.debug.Log(msg) })
		noScheme := x.Call(213, 40, p.c.fileURLToPath, js.Value{}, "fileURLToPath", path)
		if x.Err != nil {
			return js.Value{}
		}
		y := &goutil.Run{L: p.l, F: p.f, Name: "getOriginalSource"}
		source := y.Call(215, 16, p.readFileSync, js.Value{}, "readFileSync", noScheme, y.Str("utf8"))
		if y.Err != nil {
			x.Fail(p.c.caught(y.Err))
			return js.Value{}
		}
		return source
	})
}

// splitLines is RegExpPrototypeSymbolSplit(/\r?\n/, s, limit).
func splitLines(s string, limit uint32) []string {
	var lines []string
	for uint32(len(lines)) < limit {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			return append(lines, s)
		}
		end := i
		if end > 0 && s[end-1] == '\r' {
			end--
		}
		lines, s = append(lines, s[:end]), s[i+1:]
	}
	return lines
}

// toUint32 is ToUint32 of a number.
func toUint32(v js.Value) uint32 {
	f, err := v.ToNumber()
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return uint32(int64(math.Trunc(f)))
}

// arrayIndex is v as an index of an array of strings, false for a value that names no element.
func arrayIndex(v js.Value) (int, bool) {
	if !v.IsNumber() {
		return 0, false
	}
	f, err := v.ToNumber()
	if err != nil || f < 0 || f != math.Trunc(f) || f > math.MaxInt32 {
		return 0, false
	}
	return int(f), true
}

// sliceEnd is StringPrototypeSlice's end for a string of n units.
func sliceEnd(v js.Value, n int) int {
	f, err := v.ToNumber()
	switch {
	case err != nil || math.IsNaN(f):
		return 0
	case f < 0:
		return max(n+int(math.Max(math.Trunc(f), -float64(n))), 0)
	}
	return min(int(math.Min(math.Trunc(f), float64(n))), n)
}

// wtf16 is the UTF-16 units of s, a JS string's WTF-8 bytes.
func wtf16(s string) []uint16 {
	var units []uint16
	for i := 0; i < len(s); {
		r, w := wtf8Rune(s[i:])
		i += w
		if r >= 0x10000 {
			hi, lo := utf16.EncodeRune(r)
			units = append(units, uint16(hi), uint16(lo))
			continue
		}
		units = append(units, uint16(r))
	}
	return units
}
