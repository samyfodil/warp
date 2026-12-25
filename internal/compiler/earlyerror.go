package compiler

import "github.com/samyfodil/warp/internal/ast"

// EarlyError is a static-semantics Early Error the compiler found: Msg is the SyntaxError's message,
// and Pos to End where V8 reports it in Source, the text named Name (Pos 0 when it has no place).
// errors.Is finds ErrEarlySyntax in it.
type EarlyError struct {
	Msg          string
	Name, Source string
	Pos, End     ast.Pos
}

func (e *EarlyError) Error() string { return ErrEarlySyntax.Error() + ": " + e.Msg }

func (e *EarlyError) Is(target error) bool { return target == ErrEarlySyntax }
