package js

import (
	"errors"
	"fmt"
	"sync"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/warpfile"
)

// Program is a Script compiled once, to be run by any number of Runtimes, concurrently or not: each
// run builds its own module in its own Runtime, and only the immutable compiled form is shared.
type Program struct {
	name string
	art  *bytecode.Artifact
}

// SyntaxError is Compile's error for source that does not parse or fails an early error.
type SyntaxError struct{ Err error }

func (e *SyntaxError) Error() string { return "SyntaxError: " + e.Err.Error() }
func (e *SyntaxError) Unwrap() error { return e.Err }

// InternalScript is the name of a script no stack trace shows, a host's own JS helpers that stand
// for no function of its library: a frame of code compiled under it is skipped, as V8 skips the
// frames of its non-user JavaScript.
const InternalScript = jsruntime.InternalScriptName

// Compile parses and compiles src as a Script, with the syntax of every feature. name is the file
// name its stack frames report.
func Compile(name, src string) (*Program, error) { return compileScript(name, src, 0) }

// Compile is the package's Compile with the syntax r's features allow now, as V8 parses with the
// flags set when it parses: the syntax of a feature r is without (using) is a SyntaxError.
func (r *Runtime) Compile(name, src string) (*Program, error) {
	return compileScript(name, src, r.vm.DisabledFeatures())
}

func compileScript(name, src string, disabled jsruntime.Feature) (*Program, error) {
	art, err := jsruntime.CompileScriptArtifact(name, src, disabled)
	if err != nil {
		return nil, &SyntaxError{err}
	}
	return &Program{name: name, art: art}, nil
}

// CompileFunctionProgram compiles src as the body of a function of params, ahead of time, as
// CompileFunction does: running the Program (RunProgram, RunProgramFrom) gives that function. name is
// the file name its stack frames report.
func CompileFunctionProgram(name, src string, params []string) (*Program, error) {
	return compileFunctionProgram(name, src, params, 0)
}

// CompileFunctionProgram is the package's CompileFunctionProgram with the syntax r's features allow
// now (Runtime.Compile).
func (r *Runtime) CompileFunctionProgram(name, src string, params []string) (*Program, error) {
	return compileFunctionProgram(name, src, params, r.vm.DisabledFeatures())
}

func compileFunctionProgram(name, src string, params []string, disabled jsruntime.Feature) (*Program, error) {
	if name == "" {
		name = "<anonymous>"
	}
	prog, err := parser.ParseWrapped(name, src, params, 0, jsruntime.ParseOptionsWithout(disabled)...)
	if err != nil {
		return nil, &SyntaxError{err}
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		return nil, &SyntaxError{err}
	}
	return &Program{name: name, art: art}, nil
}

// CompileModule parses and compiles src as a Module, for a ModuleHost's LoadProgram. name is the
// file name its stack frames report.
func CompileModule(name, src string) (*Program, error) { return compileModule(name, src, 0) }

// CompileModule is the package's CompileModule with the syntax r's features allow now
// (Runtime.Compile).
func (r *Runtime) CompileModule(name, src string) (*Program, error) {
	return compileModule(name, src, r.vm.DisabledFeatures())
}

func compileModule(name, src string, disabled jsruntime.Feature) (*Program, error) {
	prog, err := parser.ParseModule(name, src, jsruntime.ParseOptionsWithout(disabled)...)
	if err != nil {
		return nil, &SyntaxError{err}
	}
	art, err := compiler.CompileModule(prog)
	if err != nil {
		return nil, &SyntaxError{err}
	}
	return &Program{name: name, art: art}, nil
}

// IsModule reports whether p was compiled as a Module (CompileModule), not a Script.
func (p *Program) IsModule() bool { return p.art.ModuleRecord != nil }

// Requests are the module requests of p, a Module, as Module.Requests lists a module record's: in
// source order, each specifier once, with p's name as their Referrer. A Script has none. A host
// reads them to fetch a module graph before it loads it.
func (p *Program) Requests() []ModuleRequest {
	mr := p.art.ModuleRecord
	if mr == nil {
		return nil
	}
	out := make([]ModuleRequest, len(mr.Requested))
	for i, s := range mr.Requested {
		out[i] = ModuleRequest{Referrer: p.name, Specifier: s, Attributes: mr.RequestAttrs[s]}
	}
	return out
}

// Source is the source text p was compiled from.
func (p *Program) Source() string { return p.art.Source }

// SourceURL is the value of the source's last `//# sourceURL=` comment, "" for none: V8's
// UnboundScript::GetSourceURL. A stack trace names p's code by it.
func (p *Program) SourceURL() string { return p.art.SourceURL }

// SourceMappingURL is the value of the source's last `//# sourceMappingURL=` comment, "" for none:
// V8's UnboundScript::GetSourceMappingURL.
func (p *Program) SourceMappingURL() string { return p.art.SourceMappingURL }

// RunProgram runs p as a global Script, as RunScript runs source, without parsing or compiling it
// again.
func (r *Runtime) RunProgram(p *Program) (Value, error) {
	return r.RunProgramWith(p, Value{})
}

// RunProgramWith is RunProgram for a script that carries hostDefined, as RunScriptWith.
func (r *Runtime) RunProgramWith(p *Program, hostDefined Value) (Value, error) {
	return r.RunProgramFrom(p, ScriptOrigin{Name: p.name, HostDefined: hostDefined})
}

// RunProgramFrom is RunProgram for p compiled from origin: its frames report origin's name, placed
// by its offsets, and an import() in its code tells the import() hook origin's host-defined value.
func (r *Runtime) RunProgramFrom(p *Program, origin ScriptOrigin) (_ Value, err error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	o := jsruntime.ScriptOrigin{Name: origin.Name, LineOffset: origin.LineOffset, ColumnOffset: origin.ColumnOffset}
	if origin.HostDefined.r != nil {
		if o.HostDefined, err = r.raw(origin.HostDefined); err != nil {
			return Value{}, err
		}
	}
	if p.IsModule() {
		return Value{}, fmt.Errorf("%w: %s is a Module: a ModuleHost's LoadProgram gives it to import", ErrConfig, p.name)
	}
	defer r.endFault(r.armFault(), &err)
	r.enter()
	entry := r.enterJS()
	r.scripts = append(r.scripts, origin.Name)
	res, err := r.vm.RunArtifactFrom(p.art, p, o)
	r.leaveJS(entry)
	origin.HostDefined.keepAlive()
	r.scripts = r.scripts[:len(r.scripts)-1]
	var out Value
	if err == nil {
		out, err = r.wrap(res) // before leave(): the jobs it runs may collect
	}
	if err = r.leave(err); err != nil {
		return Value{}, err
	}
	return out, nil
}

// ErrBytecodeVersion matches the error of LoadProgram for data written in another format version or
// by a build whose bytecode differs (BytecodeVersion). ErrBytecodeCorrupt matches one for data that is
// not a serialized Program or was damaged.
var (
	ErrBytecodeVersion = errors.New("js: bytecode version mismatch")
	ErrBytecodeCorrupt = errors.New("js: corrupt bytecode")
)

var (
	bytecodeVersionOnce sync.Once
	bytecodeVersion     string
)

// BytecodeVersion names the serialized form this build writes and reads: the container format and a
// fingerprint of the bytecode (the opcode set, the tables its operands index, the layout of a compiled
// program, and bytecode.Generation). A Program marshaled under one version loads only under the
// same one, so it can key a cache of marshaled Programs. The string is built once.
func BytecodeVersion() string {
	bytecodeVersionOnce.Do(func() {
		bytecodeVersion = fmt.Sprintf("warp%d-%016x", warpfile.Version, bytecode.BuildFingerprint())
	})
	return bytecodeVersion
}

// Marshal serializes p, source text included, for LoadProgram.
func (p *Program) Marshal() ([]byte, error) {
	return warpfile.EncodeCode(p.art)
}

// LoadProgram reads a Program written by Marshal. It never panics on bad input: a foreign format
// version or bytecode matches ErrBytecodeVersion, anything else that does not decode matches
// ErrBytecodeCorrupt.
func LoadProgram(data []byte) (*Program, error) {
	art, err := warpfile.DecodeCode(data)
	switch {
	case errors.Is(err, warpfile.ErrUnknownVersion):
		return nil, fmt.Errorf("%w: %w", ErrBytecodeVersion, err)
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrBytecodeCorrupt, err)
	}
	return &Program{name: art.SourceName, art: art}, nil
}
