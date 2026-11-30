package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/samyfodil/warp/internal/parser"
	pyparser "github.com/samyfodil/warp/internal/py/parser"
)

const (
	langJS = iota
	langPy
	langNode
	langBuild   // warp build
	langArchive // warp app.warp
)

// pythonName is the names warp answers to as CPython: run through a link named python3, warp takes
// Python's command line.
var pythonName = regexp.MustCompile(`^python(3(\.\d+)?)?$`)

// chooseLang picks the language a command line asks for: the name warp was run as, a leading
// subcommand (py, python, js, javascript, node), else what its options and file say (detectLang).
func chooseLang(argv0 string, args []string) (int, []string) {
	switch base := strings.TrimSuffix(filepath.Base(argv0), ".exe"); {
	case pythonName.MatchString(base):
		return langPy, args
	case base == "node":
		return langNode, args
	}
	if len(args) > 0 {
		switch args[0] {
		case "py", "python":
			return langPy, args[1:]
		case "js", "javascript":
			return langJS, args[1:]
		case "node":
			return langNode, args[1:]
		case "build":
			return langBuild, args[1:]
		}
		if strings.HasSuffix(args[0], ".warp") {
			return langArchive, args
		}
	}
	return detectLang(args), args
}

// progName is the program name usage messages show.
func progName(argv0 string, lang int) string {
	base := strings.TrimSuffix(filepath.Base(argv0), ".exe")
	if lang == langPy && !pythonName.MatchString(base) {
		return base + " py"
	}
	return base
}

// jsValueFlags are warp js's flags that take a value; jsFlags all of its flags.
var (
	jsValueFlags = map[string]bool{"e": true, "tier": true, "mem": true, "o": true, "compile-cache": true}
	jsFlags      = map[string]bool{"e": true, "m": true, "print": true, "tier": true, "mem": true, "node": true, "o": true, "compile-cache": true}
)

// pyClusterChars are CPython's one-letter options; c, m, W and X take a value.
const pyClusterChars = "bBcdEhiImOPqRsSuvVWxX?"

// detectLang decides between JavaScript and Python when no subcommand names one. warp's own flags
// (-e, -print, -tier, -mem, -node, -o) are read by warp js, which runs a .py file after them as
// Python; CPython's options mean Python, and -m means Python unless a JavaScript file follows it.
// Otherwise the file decides (fileLang); with neither, JavaScript.
func detectLang(args []string) int {
	sawJS := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			if i+1 < len(args) {
				return fileLang(args[i+1])
			}
			return langJS
		case a == "-" || !strings.HasPrefix(a, "-"):
			if a == "-" || sawJS {
				return langJS
			}
			return fileLang(a)
		case a == "--version" || a == "--help-env" || a == "--help-xoptions" || a == "--help-all" ||
			strings.HasPrefix(a, "--check-hash-based-pycs"):
			return langPy
		}
		name, _, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if name == "m" {
			if i+1 < len(args) && isJSFile(args[i+1]) {
				return langJS
			}
			if i+1 < len(args) && args[i+1] != "" && !strings.HasPrefix(args[i+1], "-") {
				return langPy
			}
			continue
		}
		if jsFlags[name] {
			if jsValueFlags[name] && !hasVal {
				i++
			}
			sawJS = true
			continue
		}
		if name == "h" || name == "help" {
			return langJS
		}
		if strings.Trim(a[1:], pyClusterChars) == "" || strings.ContainsAny(a[1:2], "cWX") {
			return langPy
		}
		return langJS
	}
	return langJS
}

func isJSFile(path string) bool {
	switch filepath.Ext(path) {
	case ".js", ".mjs", ".cjs", ".wjs":
		return true
	}
	return false
}

// fileLang is the language a file is in: its extension (.py, .pyw, .wpy; .js, .mjs, .cjs, .wjs),
// else a .warp header's language, else its #! line naming python or node, else whichever of the two
// parsers alone accepts it, else JavaScript.
func fileLang(path string) int {
	switch filepath.Ext(path) {
	case ".py", ".pyw", ".wpy":
		return langPy
	case ".js", ".mjs", ".cjs", ".wjs":
		return langJS
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return langJS
	}
	if len(b) >= 12 && bytes.HasPrefix(b, []byte("WARP")) {
		if binary.LittleEndian.Uint16(b[10:12]) == 1 {
			return langPy
		}
		return langJS
	}
	if line, _, _ := bytes.Cut(b, []byte("\n")); bytes.HasPrefix(line, []byte("#!")) {
		switch {
		case bytes.Contains(line, []byte("python")):
			return langPy
		case bytes.Contains(line, []byte("node")):
			return langNode
		}
	}
	src := string(b)
	_, pyErr := pyparser.Parse(src)
	_, jsErr := parser.Parse(path, src)
	if pyErr == nil && jsErr != nil {
		return langPy
	}
	return langJS
}
