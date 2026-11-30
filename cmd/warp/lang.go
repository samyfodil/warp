package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/parser"
	pycompiler "github.com/samyfodil/warp/internal/py/compiler"
	pyparser "github.com/samyfodil/warp/internal/py/parser"
	"github.com/samyfodil/warp/internal/py/stdlib"
	"github.com/samyfodil/warp/internal/warpfile"
)

// The file extensions name a language (docs/56): source, and a compiled .warp artifact whose header
// carries the language too. The header is the authority; the extension is checked against it.
var artifactExt = map[bytecode.Lang]string{bytecode.LangJS: ".wjs", bytecode.LangPy: ".wpy"}

func isPython(path string) bool {
	ext := filepath.Ext(path)
	return ext == ".py" || ext == ".wpy"
}

// loadArtifact decodes a .wjs or .wpy file and checks its header names the language its extension
// does.
func loadArtifact(path string) (*bytecode.Artifact, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	art, err := warpfile.DecodeCode(data)
	if err != nil {
		return nil, err
	}
	if ext := filepath.Ext(path); ext != artifactExt[art.Lang] {
		return nil, fmt.Errorf("%s holds a %v artifact; its extension must be %s", path, art.Lang, artifactExt[art.Lang])
	}
	return art, nil
}

// build compiles one source file and writes its artifact to out, without running it.
func build(in, out string, asModule bool) error {
	b, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	var art *bytecode.Artifact
	if isPython(in) {
		if art, err = pycompiler.CompileWith(string(b), in, pyLoader(in)); err != nil {
			return err
		}
	} else {
		prog, perr := parser.Parse(in, string(b))
		if asModule {
			prog, perr = parser.ParseModule(in, string(b))
		}
		if perr != nil {
			return perr
		}
		if asModule {
			art, err = compiler.CompileModule(prog)
		} else {
			art, err = compiler.Compile(prog)
		}
		if err != nil {
			return err
		}
	}
	if ext := filepath.Ext(out); ext != artifactExt[art.Lang] {
		return fmt.Errorf("a %v artifact is written to a %s file, not %q", art.Lang, artifactExt[art.Lang], out)
	}
	data, err := warpfile.EncodeCode(art)
	if err != nil {
		return err
	}
	return os.WriteFile(out, data, 0o644)
}

// pyLoader finds an imported Python module beside the program, then in the frozen stdlib.
// The directory is CPython's sys.path[0] for a script, absolute with every symbolic link resolved,
// so a module's __file__ and a package's __path__ are under it as they are there.
func pyLoader(program string) pycompiler.Loader {
	dir := filepath.Dir(program)
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return func(name string) (string, string, bool) {
		for _, f := range []string{name + ".py", stdlib.FilePath(name)} {
			path := filepath.Join(dir, f)
			if b, err := os.ReadFile(path); err == nil {
				return string(b), path, true
			}
		}
		return pycompiler.FrozenLoader(name)
	}
}

// syntaxReport is CPython's report of a SyntaxError in the program it was asked to run: the file
// and line, the line's text, a caret under the offset.
func syntaxReport(path, src string, se *pyparser.SyntaxError) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "  File \"%s\", line %d\n", path, se.Line)
	if lines := strings.Split(src, "\n"); int(se.Line) >= 1 && int(se.Line) <= len(lines) {
		rtext := lines[se.Line-1]
		ltext := strings.TrimLeft(rtext, " \f")
		sb.WriteString("    " + ltext + "\n")
		if col := se.Col - 1 - (len([]rune(rtext)) - len([]rune(ltext))); se.Col > 0 && col >= 0 {
			sb.WriteString("    " + strings.Repeat(" ", col) + "^\n")
		}
	}
	sb.WriteString("SyntaxError: " + se.Msg + "\n")
	return sb.String()
}
