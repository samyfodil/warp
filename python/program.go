package python

import (
	"errors"
	"fmt"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/compiler"
	pyparser "github.com/samyfodil/warp/internal/py/parser"
	"github.com/samyfodil/warp/internal/warpfile"
)

// Program is source compiled once, to be run by any number of Runtimes: each run makes its own code
// object in its own Runtime, and only the immutable compiled form is shared.
type Program struct {
	art *bytecode.Artifact
}

// SyntaxError is Compile's error for source that does not parse or compile.
type SyntaxError struct{ Err error }

func (e *SyntaxError) Error() string { return "SyntaxError: " + e.Err.Error() }
func (e *SyntaxError) Unwrap() error { return e.Err }

// Compile compiles src, statements, as Exec would run them; name is its file name in tracebacks.
func Compile(name, src string) (*Program, error) {
	art, err := compiler.CompileUnitWith(src, name, compiler.ModeExec, "", 0, pyparser.Options{})
	if err != nil {
		return nil, &SyntaxError{err}
	}
	return &Program{art: art}, nil
}

// RunProgram runs p in __main__, as Exec runs source, without compiling it again.
func (rt *Runtime) RunProgram(p *Program) error {
	outer, err := rt.enter()
	if err != nil {
		return err
	}
	defer rt.leave(outer)
	return rt.convertErr(rt.r.ExecCompiled(p.art))
}

// ErrBytecodeVersion matches the error of LoadProgram for data written by a build whose format or
// bytecode differs; ErrBytecodeCorrupt matches one for data that is not a marshaled Program.
var (
	ErrBytecodeVersion = errors.New("python: bytecode version mismatch")
	ErrBytecodeCorrupt = errors.New("python: corrupt bytecode")
)

// Marshal serializes p for LoadProgram.
func (p *Program) Marshal() ([]byte, error) {
	return warpfile.EncodeCode(p.art)
}

// LoadProgram reads a Program written by Marshal. It never panics on bad input: a foreign format
// version or bytecode matches ErrBytecodeVersion, anything else that does not decode, or that is not
// Python, matches ErrBytecodeCorrupt.
func LoadProgram(data []byte) (*Program, error) {
	art, err := warpfile.DecodeCode(data)
	switch {
	case errors.Is(err, warpfile.ErrUnknownVersion):
		return nil, fmt.Errorf("%w: %w", ErrBytecodeVersion, err)
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrBytecodeCorrupt, err)
	case art.Lang != bytecode.LangPy:
		return nil, fmt.Errorf("%w: a %v artifact", ErrBytecodeCorrupt, art.Lang)
	}
	return &Program{art: art}, nil
}
