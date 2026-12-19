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
// err's stack, once.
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
	if aerr := appendExceptionLine(r, err, arrow); aerr != nil {
		return aerr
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
