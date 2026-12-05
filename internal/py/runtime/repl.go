package runtime

import (
	"errors"
	"io"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	pyparser "github.com/samyfodil/warp/internal/py/parser"
)

// The interactive interpreter (docs/56 §7.61), as PyRun_InteractiveLoop runs it: sys.ps1 and
// sys.ps2 prompt on standard error, each entry is read until it is a complete statement (an open
// bracket, string, continuation or block asks for another line; a blank line ends a block), then
// compiled in 'single' mode and run in __main__, its expression values going to sys.displayhook
// and its exceptions to sys.excepthook. End of input ends it; SystemExit ends the run.

func (r *Runtime) interact() error {
	// The prompts are set when the REPL starts, as PyRun_InteractiveLoopFlags does, unless the
	// program set its own.
	sys, err := r.importModule("sys")
	if err != nil {
		return err
	}
	for name, p := range map[string]string{"ps1": ">>> ", "ps2": "... "} {
		if _, ok := r.dictGetStr(r.moduleDict(sys), name); !ok {
			s, err := r.newStr(p)
			if err != nil {
				return err
			}
			if err := r.dictSetStr(r.moduleDict(sys), name, s); err != nil {
				return err
			}
		}
	}
	in := r.replInput()
	var buf strings.Builder
	for {
		prompt := "ps1"
		if buf.Len() > 0 {
			prompt = "ps2"
		}
		if err := r.writePrompt(prompt); err != nil {
			return err
		}
		line, eof := readLine(in)
		if eof && line == "" {
			// The tokenizer's PySys_WriteStderr, through sys.stderr: \r\n on Windows.
			r.writeStderr("\n")
			return nil
		}
		buf.WriteString(line)
		if !strings.HasSuffix(line, "\n") {
			buf.WriteString("\n")
		}
		src := buf.String()
		if blankOrComment(src) {
			buf.Reset()
			continue
		}
		mod, err := pyparser.ParseInteractive(src)
		if err != nil {
			var se *pyparser.SyntaxError
			if errors.As(err, &se) && se.Incomplete && !eof {
				continue
			}
		} else if len(mod.Body) > 0 && pyparser.IsCompound(mod.Body[0]) && !endsBlank(src) && !eof {
			// A compound statement, even on one line, ends at a blank line.
			continue
		}
		buf.Reset()
		if err := r.runInteractive(src); err != nil {
			return err
		}
		if eof {
			return nil
		}
	}
}

// runInteractive compiles and runs one entry; an exception other than SystemExit is reported and
// recorded as sys.last_exc, and the loop goes on.
func (r *Runtime) runInteractive(src string) error {
	s, err := r.newStr(src)
	if err != nil {
		return err
	}
	name, err := r.newStr("<stdin>")
	if err != nil {
		return err
	}
	mode, err := r.newStr("single")
	if err != nil {
		return err
	}
	code, err := r.call(r.builtinRef("compile"), []Value{s, name, mode})
	if err == nil {
		_, err = r.call(r.builtinRef("exec"), []Value{code, Value{Kind: model.KGlobals, Payload: 0}})
	}
	pe, ok := err.(*PyError)
	if err == nil || !ok {
		return err
	}
	if pe.Type == "SystemExit" {
		return err
	}
	if exc, ok := r.caught(pe); ok {
		if sys, ok := r.modules["sys"]; ok {
			d := r.moduleDict(sys)
			for k, v := range map[string]Value{"last_exc": exc, "last_type": r.classOf(exc), "last_value": exc,
				"last_traceback": r.excField(mem.Ref(exc.Payload), excTracebackF)} {
				if err := r.dictSetStr(d, k, v); err != nil {
					return err
				}
			}
		}
	}
	r.reportUncaught(pe)
	return nil
}

// writePrompt writes str(sys.ps1) or str(sys.ps2) to standard error, as PyOS_StdioReadline does.
func (r *Runtime) writePrompt(name string) error {
	if r.opts.Err == nil {
		return nil
	}
	sys, err := r.importModule("sys")
	if err != nil {
		return err
	}
	p, ok := r.dictGetStr(r.moduleDict(sys), name)
	if !ok {
		return nil
	}
	s, err := r.toStr(p)
	if err != nil {
		return err
	}
	_, err = io.WriteString(r.opts.Err, s)
	return err
}

// replInput is descriptor 0, which the REPL reads a byte at a time so it never takes input a
// program's own reads of standard input should see.
func (r *Runtime) replInput() io.Reader {
	if d, _, err := r.fdOf(Int(0)); err == nil && d.f != nil {
		return d.f
	}
	if s, ok := r.stdStream(0).(io.Reader); ok {
		return s
	}
	return strings.NewReader("")
}

// readLine reads up to and including the next newline; eof is set when the input ended.
func readLine(in io.Reader) (string, bool) {
	var sb strings.Builder
	var b [1]byte
	for {
		n, err := in.Read(b[:])
		if n == 1 {
			sb.WriteByte(b[0])
			if b[0] == '\n' {
				return sb.String(), false
			}
		}
		if err != nil {
			return sb.String(), true
		}
	}
}

// blankOrComment reports whether src holds no statement, which the REPL skips.
func blankOrComment(src string) bool {
	for _, l := range strings.Split(src, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			return false
		}
	}
	return true
}

// endsBlank reports whether src's last line is blank: the line that ends an interactive block.
func endsBlank(src string) bool {
	body := strings.TrimSuffix(src, "\n")
	return strings.TrimSpace(body[strings.LastIndexByte(body, '\n')+1:]) == ""
}
