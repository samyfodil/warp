// Package parser turns JavaScript source into a warp AST (internal/ast). The lexer, token, file and
// unistring infrastructure is goja-derived.
package parser

import (
	"errors"
	"fmt"
	"unicode/utf16"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser/unistring"
	"github.com/samyfodil/warp/internal/regexp2"
	"github.com/samyfodil/warp/internal/regexp2/syntax"
)

// ErrUnsupported marks a construct the grammar accepts structurally but the compiler does not lower yet
// (a decorated computed/private/accessor class element). errorUnsupported reports it through self.error()
// tagged with this Cause, so errors.Is(err, ErrUnsupported) finds it.
var ErrUnsupported = errors.New("parser: unsupported syntax")

// isLegacyOctalLiteral reports whether a numeric literal's raw source opens with a leading-zero integer
// (`017`, `08`), which 12.9.3.1 makes a strict-mode SyntaxError. Only the leading DecimalIntegerLiteral
// counts: `08.5` and `09e2` are legal sloppy code and strict errors, like `08`.
func isLegacyOctalLiteral(raw string) bool {
	return len(raw) >= 2 && raw[0] == '0' && raw[1] >= '0' && raw[1] <= '9'
}

// parseSource is the shared entry point: build a parser over src, prime the token stream, parse a
// Program, and run the early-error checks common to Parse/ParseEval/ParseModule's callers.
func (self *_parser) parseSource() (*ast.Program, error) {
	self.openScope()
	defer self.closeScope()
	if self.isModule {
		self.scope.allowAwait = true
		self.scope.inAsync = true
	}
	self.fniStart(!self.isModule && !self.strictEval)
	defer self.fniEnd()
	self.next()
	program := self.parseProgram()
	if err := self.errors.Err(); err != nil {
		return nil, err
	}
	program.Source = &ast.SourceInfo{Name: self.file.Name(), Text: self.str, Parse: self.spec()}
	return program, nil
}

// spec is how this parse reads its text.
func (self *_parser) spec() ast.ParseSpec {
	s := ast.ParseSpec{NoUsing: self.noUsing, Eager: self.eagerAll}
	switch {
	case self.isModule:
		s.Kind = ast.SourceModule
	case self.eval:
		s.Kind, s.StrictEval = ast.SourceEval, self.strictEval
	}
	return s
}

// Parse parses src (UTF-8 JavaScript) under the given filename (used only for error labelling)
// and returns a warp AST.
//
// The parser can panic on some malformed input; we recover and return it as an error so a single
// bad input can never crash an embedding (or the test262 runner).
func Parse(filename, src string, opts ...Option) (prog *ast.Program, err error) {
	defer func() {
		if r := recover(); r != nil {
			prog, err = nil, fmt.Errorf("parser: recovered panic: %v", r)
		}
	}()
	p := newParser(filename, src)
	apply(p, opts)
	body, err := p.parseSource()
	if err != nil {
		return nil, err
	}
	if err := checkEarlyErrors(body.Body, p.sawSuper, p.sawPrivate); err != nil {
		return nil, err
	}
	return body, nil
}

// ParseSyntax parses src as a script, or as a module when module is set, without the early-error
// checks that follow the grammar (scopes, super, private names, strictness): for re-reading code that
// already compiled, possibly cut out of its context, such as one method of a class.
func ParseSyntax(filename, src string, module bool, opts ...Option) (prog *ast.Program, err error) {
	defer func() {
		if r := recover(); r != nil {
			prog, err = nil, fmt.Errorf("parser: recovered panic: %v", r)
		}
	}()
	p := newParser(filename, src)
	apply(p, opts)
	if module {
		p.mode = Module
		p.isModule = true
	}
	return p.parseSource()
}

// ParseEval parses src for a direct `eval(...)` call. It is like Parse but (a) skips the
// private-name early-error check — a direct eval may reference private names (`this.#x`) declared
// in an enclosing class, not visible in the eval'd source itself — and (b) takes the CALLER's
// strictness: a direct eval in strict code parses in strict mode even without its own "use strict"
// directive.
func ParseEval(filename, src string, callerStrict bool, opts ...Option) (prog *ast.Program, err error) {
	defer func() {
		if r := recover(); r != nil {
			prog, err = nil, fmt.Errorf("parser: recovered panic: %v", r)
		}
	}()
	p := newParser(filename, src)
	apply(p, opts)
	p.eval, p.strictEval = true, callerStrict
	program, err := p.parseSource()
	if err != nil {
		return nil, err
	}
	body := program.Body
	if err := checkScope(body, true); err != nil {
		return nil, err
	}
	if err := checkSuperContext(body, true, p.sawSuper); err != nil {
		return nil, err
	}
	if err := strictCheck(body, callerStrict || hasUseStrict(body)); err != nil {
		return nil, err
	}
	return program, nil
}

// ParseModule parses src as an ES module (import/export declarations and top-level await are
// allowed; the body is implicitly strict).
func ParseModule(filename, src string, opts ...Option) (prog *ast.Program, err error) {
	defer func() {
		if r := recover(); r != nil {
			prog, err = nil, fmt.Errorf("parser: recovered panic: %v", r)
		}
	}()
	p := newParser(filename, src)
	apply(p, opts)
	p.mode = Module
	p.isModule = true
	program, err := p.parseSource()
	if err != nil {
		return nil, err
	}
	body := program.Body
	if err := checkScope(body, true); err != nil {
		return nil, err
	}
	if err := checkPrivateNames(body, p.sawPrivate); err != nil {
		return nil, err
	}
	if err := checkSuperContext(body, false, p.sawSuper); err != nil {
		return nil, err
	}
	if err := strictCheck(body, true); err != nil {
		return nil, err
	}
	if err := checkModuleEarlyErrors(body); err != nil {
		return nil, err
	}
	return program, nil
}

// annexBIfClause applies B.3.4 (FunctionDeclarations in IfStatement Statement Clauses): a
// FunctionDeclaration directly in an if/else clause is treated as if it were that declaration
// inside a Block — which is what makes the name BLOCK-scoped with the ordinary Annex B B.3.3
// function-scope var alongside it.
func annexBIfClause(s ast.Stmt) ast.Stmt {
	if fd, ok := s.(*ast.FuncDecl); ok {
		return &ast.BlockStmt{Body: []ast.Stmt{fd}, IfFunction: true}
	}
	return s
}

// isLabelledFunction is IsLabelledFunction: s is a labelled statement whose item, through any further
// labels, is a function declaration (held in the block annexBIfClause wraps it in).
func isLabelledFunction(s ast.Stmt) bool {
	l, ok := s.(*ast.LabeledStmt)
	for ok {
		if b, fn := l.Body.(*ast.BlockStmt); fn && b.IfFunction {
			return true
		}
		l, ok = l.Body.(*ast.LabeledStmt)
	}
	return false
}

// disallowedBodyDecl reports a SyntaxError if s is a declaration that may not occupy a
// single-statement body position: a lexical (let/const) declaration, a class declaration, a
// 'using' declaration, or an async/generator function declaration. (A plain function declaration
// is tolerated — Annex B permits it as an if/else body in sloppy mode.)
func disallowedBodyDecl(s ast.Stmt) error {
	switch n := s.(type) {
	case *ast.FuncDecl:
		if n.IsAsync || n.IsGenerator {
			return fmt.Errorf("SyntaxError: an async or generator function declaration may not be a single-statement body")
		}
	case *ast.ClassDecl:
		return fmt.Errorf("SyntaxError: a class declaration may not be a single-statement body")
	case *ast.VarDecl:
		if n.Kind == "let" || n.Kind == "const" {
			return fmt.Errorf("SyntaxError: a lexical declaration may not be a single-statement body")
		}
	case *ast.UsingDecl:
		return fmt.Errorf("SyntaxError: a 'using' declaration may not be a single-statement body")
	}
	return nil
}

// toUTF16 converts the lexer's hybrid ASCII/UTF-16 string into clean UTF-16 code units, preserving
// lone surrogates. UTF-16-backed strings carry a leading 0xFEFF BOM marker (see
// internal/parser/unistring); ASCII strings are one byte per code unit. The result is always a
// fresh copy (AsUtf16 aliases the source string's backing memory via unsafe).
func toUTF16(s unistring.String) []uint16 {
	if b := s.AsUtf16(); b != nil {
		return append([]uint16(nil), b[1:]...) // drop the BOM marker
	}
	raw := string(s)
	out := make([]uint16, len(raw))
	for i := 0; i < len(raw); i++ {
		out[i] = uint16(raw[i])
	}
	return out
}

// toUTF16Str converts a Go (UTF-8) string to UTF-16 code units, used for a template literal's raw
// segments.
func toUTF16Str(s string) []uint16 {
	return utf16.Encode([]rune(s))
}

// moduleExportName is a ModuleExportName's StringValue, carrying the early error the arbitrary-
// module-namespace-names grammar attaches to it (16.2.3.1 Exports and 16.2.2.1 Imports, Static
// Semantics: Early Errors — "ModuleExportName : StringLiteral — It is a Syntax Error if
// IsStringWellFormedUnicode(StringValue of StringLiteral) is false").
func moduleExportName(s unistring.String) (string, error) {
	units := toUTF16(s)
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u < 0xD800 || u > 0xDFFF {
			continue
		}
		if u >= 0xDC00 || i+1 >= len(units) || units[i+1] < 0xDC00 || units[i+1] > 0xDFFF {
			return "", fmt.Errorf("SyntaxError: module export name is not well-formed Unicode (lone surrogate \\u%04X)", u)
		}
		i++
	}
	return s.String(), nil
}

// rawStringBody strips the surrounding quotes from a string literal's source text, leaving the raw
// characters with escapes NOT decoded — what the Use Strict Directive and legacy-octal-escape early
// errors have to inspect.
func rawStringBody(literal string) string {
	if len(literal) >= 2 {
		return literal[1 : len(literal)-1]
	}
	return literal
}

// validateRegExp checks a regex literal's flags and pattern at parse time, returning a SyntaxError
// (a plain error) for an invalid one. It mirrors the eval-time compile so a literal that wouldn't
// run is rejected up front (test262's regexp early-error tests are parse-phase).
func validateRegExp(pattern, flags string) error {
	opts := regexp2.RegexOptions(regexp2.ECMAScript)
	// One bit per flag letter instead of a map[rune]bool.
	const (
		flagG uint8 = 1 << iota
		flagY
		flagD
		flagU
		flagV
		flagI
		flagM
		flagS
	)
	var seen uint8
	for _, f := range flags {
		var bit uint8
		switch f {
		case 'g':
			bit = flagG
		case 'y':
			bit = flagY
		case 'd':
			bit = flagD
		case 'u':
			bit, opts = flagU, opts|regexp2.Unicode
		case 'v':
			bit, opts = flagV, opts|regexp2.UnicodeSets
		case 'i':
			bit, opts = flagI, opts|regexp2.IgnoreCase
		case 'm':
			bit, opts = flagM, opts|regexp2.Multiline
		case 's':
			bit, opts = flagS, opts|regexp2.Singleline
		default:
			return fmt.Errorf("SyntaxError: invalid regexp flag %q", f)
		}
		if seen&bit != 0 {
			return fmt.Errorf("SyntaxError: duplicate regexp flag %q", f)
		}
		seen |= bit
	}
	if seen&flagU != 0 && seen&flagV != 0 {
		return fmt.Errorf("SyntaxError: regexp flags 'u' and 'v' are incompatible")
	}
	if err := dupNamedGroups(pattern); err != nil {
		return err
	}
	if err := regexp2.ValidateECMAScript(pattern, seen&flagU != 0, seen&flagV != 0); err != nil {
		return fmt.Errorf("SyntaxError: invalid regular expression: %w", err)
	}
	// regexp2.Compile is syntax.Parse followed by syntax.Write; Write only generates bytecode that would be
	// discarded, so only Parse runs here (Write's errors are internal invariants, not pattern errors).
	if _, err := syntax.Parse(pattern, syntax.RegexOptions(opts)); err != nil {
		return fmt.Errorf("SyntaxError: invalid regular expression: %w", err)
	}
	return nil
}

// dupNamedGroups reports a SyntaxError when a regex pattern declares the same capture-group name
// twice in a way ECMAScript forbids. Per the duplicate-named-capturing-groups proposal (ES2025) a
// name MAY repeat across separate alternatives of a disjunction (`(?<a>x)|(?<a>y)`), but NOT within
// one alternative (`(?<a>x)(?<a>y)`).
func dupNamedGroups(pattern string) error {
	type frame struct{ branch, group map[string]bool }
	newFrame := func() *frame { return &frame{branch: map[string]bool{}, group: map[string]bool{}} }
	merge := func(dst, src map[string]bool) {
		for k := range src {
			dst[k] = true
		}
	}
	stack := []*frame{newFrame()}
	// Byte-indexed, not []rune(pattern): every delimiter looked for is ASCII and never part of a multi-byte
	// UTF-8 sequence, so byte scanning finds the same positions without decoding; slices between them stay
	// valid substrings.
	inClass := false
	for i := 0; i < len(pattern); i++ {
		switch {
		case pattern[i] == '\\':
			i++
		case inClass:
			if pattern[i] == ']' {
				inClass = false
			}
		case pattern[i] == '[':
			inClass = true
		case pattern[i] == '|':
			top := stack[len(stack)-1]
			merge(top.group, top.branch)
			top.branch = map[string]bool{}
		case pattern[i] == '(':
			if i+2 < len(pattern) && pattern[i+1] == '?' && pattern[i+2] == '<' &&
				!(i+3 < len(pattern) && (pattern[i+3] == '=' || pattern[i+3] == '!')) {
				j := i + 3
				for j < len(pattern) && pattern[j] != '>' {
					j++
				}
				name := pattern[i+3 : j]
				for _, f := range stack {
					if f.branch[name] {
						return fmt.Errorf("SyntaxError: duplicate capture group name '%s' in regular expression", name)
					}
				}
				stack[len(stack)-1].branch[name] = true
				i = j
			}
			stack = append(stack, newFrame())
		case pattern[i] == ')':
			if len(stack) > 1 {
				top := stack[len(stack)-1]
				merge(top.group, top.branch)
				stack = stack[:len(stack)-1]
				merge(stack[len(stack)-1].branch, top.group)
			}
		}
	}
	return nil
}

// Option changes what a parse accepts or what it records.
type Option func(*_parser)

// EagerCompile parses as V8 does for ScriptCompiler::kEagerCompile, which compiles every function at
// once: none keeps the name V8's FuncNameInferrer gives it (InferNames finds none).
func EagerCompile() Option { return func(p *_parser) { p.eagerAll = true } }

// FuncName is what V8's FuncNameInferrer makes of a function or a class: the name it gives it
// (Inferred, none unless Set), and whether V8 compiles the function with the code around it (Eager),
// which then gives it no name of its own, and names its body's functions as that code's.
type FuncName struct {
	ast.Inferred
	Eager bool
}

// Names is what V8's FuncNameInferrer makes of each function and class of a text, by the offset in
// the text of its source text (InferNames).
type Names map[int]FuncName

// At is what the inferrer makes of the function or class whose source text src is, a slice of text.
func (n Names) At(text, src string) (FuncName, bool) {
	off, ok := ast.TextOffset(text, src)
	if !ok {
		return FuncName{}, false
	}
	f, ok := n[off]
	return f, ok
}

// InferNames parses text again, read as spec says (ast.SourceInfo.Parse of its first parse), with V8's
// name inferrer, and returns what that makes of each function and class.
func InferNames(text string, spec ast.ParseSpec) (Names, error) {
	named := make(Names)
	if spec.Eager {
		return named, nil
	}
	opts := []Option{withNames(named)}
	if spec.NoUsing {
		opts = append(opts, WithoutUsing())
	}
	var err error
	switch spec.Kind {
	case ast.SourceModule:
		_, err = ParseModule("", text, opts...)
	case ast.SourceEval:
		_, err = ParseEval("", text, spec.StrictEval, opts...)
	case ast.SourceWrapped:
		_, err = ParseWrapped("", text, spec.Params, spec.Extensions, opts...)
	default:
		_, err = Parse("", text, opts...)
	}
	return named, err
}

// withNames runs the name inferrer, which puts what it makes of each function in named (fniEnd).
func withNames(named Names) Option {
	return func(p *_parser) { p.infer, p.named = true, named }
}

// WithoutUsing parses as an engine without explicit resource management does: `using` and
// `await using` are not declarations, so `using x = y` is a syntax error.
func WithoutUsing() Option { return func(p *_parser) { p.noUsing = true } }

func apply(p *_parser, opts []Option) {
	for _, o := range opts {
		o(p)
	}
}
