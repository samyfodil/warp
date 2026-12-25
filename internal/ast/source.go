package ast

import "unsafe"

// TextOffset is the offset in text of s, a slice of its memory: where a function's source text, which
// the parser slices from the program's, starts in it. It reports false for a string that is not one.
func TextOffset(text, s string) (int, bool) {
	if s == "" || text == "" {
		return 0, false
	}
	p, base := uintptr(unsafe.Pointer(unsafe.StringData(s))), uintptr(unsafe.Pointer(unsafe.StringData(text)))
	if p < base || p+uintptr(len(s)) > base+uintptr(len(text)) {
		return 0, false
	}
	return int(p - base), true
}

// Pos is a source position: the parser's 1-based byte offset into the program text (file.Idx), with
// 0 meaning unknown. Only the nodes a stack frame can be suspended at, or an error can be raised by,
// carry one; the compiler turns them into each function's pc→position side table
// (bytecode.FuncProto.Positions), which only a stack trace ever reads.
type Pos int32

// SourceInfo is the text a Program was parsed from and the name it was parsed under.
//
// It is declared here rather than in ast.go so internal/ast/gen does not see it: the generated walker
// visits every string field as a candidate identifier for capture analysis, and a whole program's
// text is not one.
type SourceInfo struct {
	Name string
	Text string
	// Parse is how the parser read Text, which a parse of it again (parser.InferNames) repeats.
	Parse ParseSpec
	// SourceURL and SourceMappingURL are the values of the last `//# sourceURL=` and
	// `//# sourceMappingURL=` magic comments in Text (V8's Script source_url and
	// source_mapping_url), empty when there is none or the last one is malformed.
	SourceURL, SourceMappingURL string
}

// ParseSpec is how a program was parsed: as a classic script, a module, eval code (StrictEval: run by
// a strict caller) or the body of a function of Params (with Extensions, see parser.ParseWrapped);
// without the syntax Without names; as V8's eager compile does, which leaves every function without
// the name V8's inferrer gives it (Eager).
type ParseSpec struct {
	Kind       SourceKind
	StrictEval bool
	Without    Syntax
	Eager      bool
	Params     []string
	Extensions int
}

// Syntax is a set of the syntax of language features a parse can be without, as V8 parses without a
// feature its flag turns off: a syntax error.
type Syntax uint8

const (
	// SyntaxUsing is explicit resource management's using and await using declarations.
	SyntaxUsing Syntax = 1 << iota
	// SyntaxImportAttributes is import attributes: a declaration's with clause and the options
	// argument of import().
	SyntaxImportAttributes
	// SyntaxRegExpModifiers is a regular expression's modifier groups, (?ims-ims:...).
	SyntaxRegExpModifiers
	// SyntaxRegExpDuplicateNamedGroups is one name on captures in different alternatives of a regular
	// expression.
	SyntaxRegExpDuplicateNamedGroups
	// SyntaxSourcePhaseImports is import source x from "m" and import.source().
	SyntaxSourcePhaseImports
	// SyntaxImportDefer is import defer * as x from "m" and import.defer().
	SyntaxImportDefer
)

type SourceKind uint8

const (
	SourceScript SourceKind = iota
	SourceModule
	SourceEval
	SourceWrapped
)
