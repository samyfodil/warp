package builtin

import (
	"errors"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
)

// errorSource is node's GetErrorSource: "resource:line", the source line, and the failing token
// underlined, for a site in V8's coordinates in a script whose source starts lineOffset lines and
// (on its first line) columnOffset columns into its resource. node indexes the UTF-8 line by V8's
// UTF-16 columns, and so does this.
func errorSource(s js.SyntaxSite, lineOffset, columnOffset int) string {
	var b strings.Builder
	b.WriteString(s.Resource + ":" + strconv.Itoa(s.Line) + "\n" + s.SourceLine + "\n")
	start, end := s.StartColumn, s.EndColumn
	scriptStart := 0
	if s.Line-lineOffset == 1 {
		scriptStart = columnOffset
	}
	if start >= scriptStart {
		start -= scriptStart
		end -= scriptStart
	}
	line := s.SourceLine
	if start > end || start < 0 || end > len(line) {
		return b.String()
	}
	const underlineMax = 1020
	n := 0
	for i := 0; i < start && line[i] != 0 && n < underlineMax; i++ {
		if line[i] == '\t' {
			b.WriteByte('\t')
		} else {
			b.WriteByte(' ')
		}
		n++
	}
	for i := start; i < end && line[i] != 0 && n < underlineMax; i++ {
		b.WriteByte('^')
		n++
	}
	b.WriteByte('\n')
	return b.String()
}

// ThrowSource is node's GetErrorSource for the site of a throw: while source maps are on and s's
// script names a map, the original source's line as the lib's getSourceMapErrorSource gives it (what
// it throws is ignored, as node ignores it), else s's own (throwSiteSource).
func ThrowSource(r *js.Runtime, s js.ThrowSite) string {
	h := ErrorHooksOf(r)
	if s.SourceMappingURL == "" || !h.SourceMapsEnabled || !h.SourceMapErrorSource.IsFunction() {
		return throwSiteSource(s)
	}
	var name js.Value
	if s.Script != "" {
		v, err := r.ToValue(s.Script)
		if err != nil {
			return throwSiteSource(s)
		}
		name = v
	}
	v, err := r.Call(h.SourceMapErrorSource, js.Value{}, name, r.Number(float64(s.Line)), r.Number(float64(s.Start)))
	if err != nil || !v.IsString() {
		return throwSiteSource(s)
	}
	return v.String()
}

// throwSiteSource is node's GetErrorSource for site: "file:line\n<the line>\n", a script with no
// name named "<anonymous_script>", then the caret line, which goes under the place by its count in
// UTF-16 units with a tab where the line's byte at that index is one, and which node leaves out when
// the place is past the line's end in bytes.
func throwSiteSource(s js.ThrowSite) string {
	file := s.Script
	if file == "" {
		file = "<anonymous_script>"
	}
	var b strings.Builder
	b.WriteString(file + ":" + strconv.Itoa(s.Line) + "\n" + s.Text + "\n")
	if s.Start < 0 || s.Start+1 > len(s.Text) {
		return b.String()
	}
	for i := 0; i < s.Start && s.Text[i] != 0; i++ {
		if s.Text[i] == '\t' {
			b.WriteByte('\t')
		} else {
			b.WriteByte(' ')
		}
	}
	b.WriteString("^\n")
	return b.String()
}

// displayError is EvalMachine's displayErrors for the exception err a script's run threw: the
// arrow of its throw put above its stack (DecorateErrorStack), or the arrow it has when no site of
// its throw is known.
func displayError(r *js.Runtime, err error) error {
	var ex *js.Exception
	if !errors.As(err, &ex) {
		return err
	}
	var arrow string
	if s, ok := r.ThrowSite(ex.Value()); ok {
		arrow = ThrowSource(r, s)
	}
	if derr := decorateErrorStack(r, ex.Value(), arrow); derr != nil {
		return derr
	}
	return err
}

// appendExceptionLine is node's AppendExceptionLine: err gets arrow as its arrow message, unless it
// has one.
func appendExceptionLine(r *js.Runtime, err js.Value, arrow string) error {
	if !err.IsObject() {
		return nil
	}
	sym, serr := PrivateSymbol(r, "arrow_message_private_symbol")
	if serr != nil {
		return serr
	}
	if v, gerr := err.GetKey(sym); gerr != nil || v.IsString() {
		return gerr
	}
	a, aerr := r.ToValue(arrow)
	if aerr != nil {
		return aerr
	}
	return err.SetPrivateSymbol(sym, a)
}

// decorateErrorStack is node's DecorateErrorStack (src/node_errors.cc): the arrow message put above
// err's stack, once; arrow is "" when the message has no source line, which leaves err's own.
func decorateErrorStack(r *js.Runtime, err js.Value, arrow string) error {
	if !err.IsObject() {
		return nil
	}
	decorated, derr := PrivateSymbol(r, "decorated_private_symbol")
	if derr != nil {
		return derr
	}
	if v, gerr := err.GetKey(decorated); gerr != nil || v.ToBoolean() {
		return gerr
	}
	if arrow != "" {
		if aerr := appendExceptionLine(r, err, arrow); aerr != nil {
			return aerr
		}
	}
	sym, serr := PrivateSymbol(r, "arrow_message_private_symbol")
	if serr != nil {
		return serr
	}
	a, gerr := err.GetKey(sym)
	if gerr != nil || !a.IsString() {
		return gerr
	}
	stack, gerr := err.Get("stack")
	if gerr != nil || !stack.IsString() {
		return gerr
	}
	if serr := err.Set("stack", a.String()+"\n"+stack.String()); serr != nil {
		return serr
	}
	return err.SetPrivateSymbol(decorated, r.Bool(true))
}

// compileFailed is what a compile that failed with err throws in node: its SyntaxError (made here
// from a compile-only *js.SyntaxError) given the arrow of its source line. decorate puts the arrow
// above the stack as well (contextify's compiles), where a module's compile only attaches it.
func compileFailed(r *js.Runtime, err error, lineOffset, columnOffset int, decorate bool) error {
	var site js.SyntaxSite
	var ok bool
	var se *js.SyntaxError
	var ex *js.Exception
	switch {
	case errors.As(err, &se):
		if site, ok = se.Site(); ok {
			if site.Line == 1 {
				site.StartColumn += columnOffset
				site.EndColumn += columnOffset
			}
			site.Line += lineOffset
		}
		e, nerr := r.NewError("SyntaxError", se.Message())
		if nerr != nil {
			return nerr
		}
		ex = r.Throw(e)
	case errors.As(err, &ex):
		site, ok = ex.Site()
	default:
		return err
	}
	if !ok {
		return ex
	}
	arrow := errorSource(site, lineOffset, columnOffset)
	var derr error
	if decorate {
		derr = decorateErrorStack(r, ex.Value(), arrow)
	} else {
		derr = appendExceptionLine(r, ex.Value(), arrow)
	}
	if derr != nil {
		return derr
	}
	return ex
}

// FormatStackTrace is node's FormatStackTrace of frames, which PrintStackTrace writes: a line per
// frame, "    at name (script:line:col)", or "    at script:line:col" for one with no function name,
// each numbered ("1: ") in place of "    at " when numbered. The first frame of eval code is the
// last, "[eval] (script:line:col)", or "[eval]:line:col" for one with no script id.
func FormatStackTrace(frames []js.StackFrame, numbered bool) string {
	var b strings.Builder
	for i, f := range frames {
		prefix := "    at "
		if numbered {
			prefix = strconv.Itoa(i+1) + ": "
		}
		pos := ":" + strconv.Itoa(f.Line) + ":" + strconv.Itoa(f.Column)
		switch {
		case f.IsEval && f.ScriptID == 0:
			b.WriteString(prefix + "[eval]" + pos + "\n")
		case f.IsEval:
			b.WriteString(prefix + "[eval] (" + f.ScriptName + pos + ")\n")
		case f.FunctionName == "":
			b.WriteString(prefix + f.ScriptName + pos + "\n")
		default:
			b.WriteString(prefix + f.FunctionName + " (" + f.ScriptName + pos + ")\n")
		}
		if f.IsEval {
			break
		}
	}
	return b.String()
}
