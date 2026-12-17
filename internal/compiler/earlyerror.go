package compiler

// EarlyError is a static-semantics Early Error the compiler found: Msg is the SyntaxError's message.
// errors.Is finds ErrEarlySyntax in it.
type EarlyError struct{ Msg string }

func (e *EarlyError) Error() string { return ErrEarlySyntax.Error() + ": " + e.Msg }

func (e *EarlyError) Is(target error) bool { return target == ErrEarlySyntax }
