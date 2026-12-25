package js

import (
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/parser"
)

// SyntaxSite is where source a compile rejected is wrong, V8's Message for the SyntaxError it threw:
// the resource's name, the 1-based line (with the script's line offset), the failing token's extent
// in 0-based UTF-16 columns of the line (with the script's column offset, on its first line), and
// the line's text. A host draws the source line and its underline from it, as node does.
type SyntaxSite struct {
	Resource               string
	Line                   int
	StartColumn, EndColumn int
	SourceLine             string
}

// Site is where the source is wrong, for the SyntaxError a compile of it threw (RunScript,
// CompileFunction, NewSourceModule); false for any other exception.
func (e *Exception) Site() (SyntaxSite, bool) { return syntaxSite(e.site) }

// Message is the SyntaxError's message, V8's: the first error's text.
func (e *SyntaxError) Message() string {
	msg, _ := jsruntime.CompileErrorMessage(e.Err, 0, 0)
	return msg
}

// Site is where the source is wrong, in the source's own lines and columns; false for an early
// error that records no place.
func (e *SyntaxError) Site() (SyntaxSite, bool) {
	_, s := jsruntime.CompileErrorMessage(e.Err, 0, 0)
	return syntaxSite(s)
}

func syntaxSite(s *parser.Site) (SyntaxSite, bool) {
	if s == nil {
		return SyntaxSite{}, false
	}
	return SyntaxSite{Resource: s.Name, Line: s.Line, StartColumn: s.StartCol, EndColumn: s.EndCol, SourceLine: s.SourceLine}, true
}
