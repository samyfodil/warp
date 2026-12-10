package ast

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Inferred is the name V8's FuncNameInferrer gives an anonymous function: the dotted names of what it
// was assigned or passed to, as the parse of the code V8 compiles it in saw them (`o.a.b = function
// () {}` is "o.a.b"). When that code is a function V8 compiles on its own, a stack trace puts the
// function's name in front, if it starts with an uppercase letter (Of). Set reports that the inferrer
// named the function at all.
//
// It lives outside ast.go: it holds no names the walker (walk_generated.go) needs to visit.
type Inferred struct {
	Name string
	Set  bool
	// Lead counts the empty names before the first that Name starts with: V8 writes no dot around
	// those, unless a name is in front.
	Lead int32
}

// Of is the name of an anonymous function whose inferred name is inf, made in code V8 compiles as
// the function named unit (empty for a script, or for one V8 compiles with the code around it).
func (inf *Inferred) Of(unit string) string {
	if inf == nil || !inf.Set {
		return ""
	}
	if !StartsUpper(unit) {
		return inf.Name
	}
	s := unit + strings.Repeat(".", int(inf.Lead))
	if inf.Name != "" {
		s += "." + inf.Name
	}
	return s
}

// StartsUpper is V8's test for a constructor's name: its first UTF-16 unit is an uppercase letter.
func StartsUpper(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r < 0x10000 && unicode.IsUpper(r)
}
