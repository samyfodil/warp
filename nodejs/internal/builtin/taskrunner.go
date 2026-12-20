package builtin

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/hostos"
)

// Task is the command node's --run runs (src/node_task_runner.cc's ProcessRunner): File with Argv
// and Env in Dir, Verbatim on Windows.
type Task struct {
	File     string
	Argv     []string
	Env      []string
	Dir      string
	Verbatim bool
}

// FindTask is RunTask up to the spawn: the script name names in the package.json nearest h's
// working directory, with the arguments after args' first `--` appended. With no task, it returns
// what node prints on stderr before it exits with 1.
func FindTask(h *hostos.Host, name string, args []string) (*Task, string) {
	cwd, err := h.Proc.Getwd()
	if err != nil {
		return nil, "Can't find package.json for directory \n"
	}
	path, content, pathEnv, ok := findPackageJSON(h, cwd)
	if !ok {
		return nil, "Can't find package.json for directory " + cwd + "\n"
	}
	raw := []byte(content)
	if !utf8.Valid(raw) || !balancedStrings(raw) || len(bytes.TrimSpace(raw)) == 0 {
		return nil, "Can't parse " + path + "\n"
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil {
		return nil, "Can't parse " + path + "\n"
	} else if t != json.Delim('{') {
		return nil, "Root value unexpected not an object for " + path + "\n\n"
	}
	scripts, err := rawField(raw, "scripts")
	if err != nil || scripts[0] != '{' {
		return nil, "Can't find \"scripts\" field in " + path + "\n"
	}
	var command string
	value, err := rawField(scripts, name)
	if err == nil && json.Unmarshal(value, &command) != nil {
		return nil, "Script \"" + name + "\" is unexpectedly not a string for " + path + "\n\n"
	}
	if err != nil {
		var b strings.Builder
		b.WriteString("Missing script: \"" + name + "\" for " + path + "\n\nAvailable scripts are:\n")
		eachField(scripts, func(_ []byte, key string, v json.RawMessage) bool {
			var s string
			if json.Unmarshal(v, &s) == nil {
				b.WriteString("  " + key + ": " + s + "\n")
			}
			return true
		})
		return nil, b.String()
	}
	return newTask(h, path, name, command, pathEnv, positionalArgs(args)), ""
}

// newTask is ProcessRunner's constructor: the shell's command line, with each positional argument
// escaped, and the environment, PATH with pathEnv before it and the two variables naming the script
// and its package.json after it.
func newTask(h *hostos.Host, path, name, command, pathEnv string, positional []string) *Task {
	windows := h.Platform() == "windows"
	t := &Task{File: "/bin/sh", Dir: filepath.Dir(path), Verbatim: windows}
	if windows {
		t.File = "cmd.exe"
	}
	for _, kv := range h.Env.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if windows && strings.EqualFold(k, "comspec") {
			t.File = v
		}
		if strings.EqualFold(k, "path") {
			v = pathEnv + v
		}
		t.Env = append(t.Env, k+"="+v)
	}
	t.Env = append(t.Env, "NODE_RUN_SCRIPT_NAME="+name, "NODE_RUN_PACKAGE_JSON_PATH="+path)
	for _, arg := range positional {
		command += " " + escapeShell(arg, windows)
	}
	if windows && strings.HasSuffix(t.File, "cmd.exe") {
		t.Argv = []string{t.File, "/d", "/s", "/c", "\"" + command + "\""}
	} else {
		t.Argv = []string{t.File, "-c", command}
	}
	return t
}

// findPackageJSON is FindPackageJson: from cwd up to the root, which it does not look in, the first
// package.json that is not empty, and each node_modules/.bin directory on the way, each followed by
// the list separator.
func findPackageJSON(h *hostos.Host, cwd string) (path, content, pathEnv string, ok bool) {
	root := filepath.VolumeName(cwd) + string(filepath.Separator)
	for dir := cwd; dir != root && filepath.Dir(dir) != dir; dir = filepath.Dir(dir) {
		bin := filepath.Join(dir, "node_modules", ".bin")
		if fi, err := h.FS.Stat(bin); err == nil && fi.IsDir() {
			pathEnv += bin + string(filepath.ListSeparator)
		}
		if content == "" {
			path = filepath.Join(dir, "package.json")
			content, _ = readHostFile(h, path)
		}
	}
	return path, content, pathEnv, content != ""
}

var errNoSuchField = errors.New("no such field")

// rawField is simdjson's on-demand field lookup in the JSON object raw: the value of the first
// field whose key, as written (its escapes not processed), is key. The fields after it are not
// read.
func rawField(raw []byte, key string) (json.RawMessage, error) {
	var found json.RawMessage
	err := eachField(raw, func(rawKey []byte, _ string, v json.RawMessage) bool {
		if string(rawKey) == key {
			found = v
		}
		return found == nil
	})
	if found != nil {
		return found, nil
	}
	if err == nil {
		err = errNoSuchField
	}
	return nil, err
}

// eachField calls fn with each field of the JSON object raw in order, its key as written and
// unescaped, as simdjson's on-demand iteration reads them, until fn returns false or a field cannot
// be read.
func eachField(raw []byte, fn func(rawKey []byte, key string, v json.RawMessage) bool) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return errNoSuchField
	}
	for dec.More() {
		start := dec.InputOffset()
		t, err := dec.Token()
		if err != nil {
			return err
		}
		k := raw[start:dec.InputOffset()]
		k = k[bytes.IndexByte(k, '"')+1 : bytes.LastIndexByte(k, '"')]
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return err
		}
		if !fn(k, t.(string), v) {
			return nil
		}
	}
	return nil
}

// balancedStrings is simdjson's first stage's string check: no string is left open.
func balancedStrings(raw []byte) bool {
	in := false
	for i := 0; i < len(raw); i++ {
		switch c := raw[i]; {
		case c == '\\' && in:
			i++
		case c == '"':
			in = !in
		}
	}
	return !in
}

// positionalArgs is GetPositionalArgs: the arguments after the first `--`.
func positionalArgs(args []string) []string {
	for i, a := range args {
		if a == "--" {
			return args[i+1:]
		}
	}
	return nil
}

// shellSpecial is EscapeShell's forbidden_characters, a set to find_first_of, brackets included.
const shellSpecial = "[\t\n\r \"#$&'()*;<>?\\`|~]"

// escapeShell is EscapeShell: an argument with none of shellSpecial as it is; else, on POSIX, in
// single quotes with each one inside escaped by a backslash, and on Windows in double quotes with
// each one inside doubled; then EscapeShell's two regex replacements: a leading run of empty
// single-quoted strings that is not all of it removed, and a backslash and three quotes made a
// backslash and one.
func escapeShell(s string, windows bool) string {
	if s == "" {
		if windows {
			return `""`
		}
		return "''"
	}
	if !strings.ContainsAny(s, shellSpecial) {
		return s
	}
	var e, triple, single string
	if windows {
		e, triple, single = `"`+strings.ReplaceAll(s, `"`, `""`)+`"`, `\"""`, `\"`
	} else {
		e, triple, single = "'"+strings.ReplaceAll(s, "'", `\'`)+"'", `\'''`, `\'`
	}
	n := 0
	for strings.HasPrefix(e[2*n:], "''") {
		n++
	}
	for n > 0 && 2*n == len(e) {
		n--
	}
	return strings.ReplaceAll(e[2*n:], triple, single)
}

// RunTaskExit is the exit code node's --run ends with once the script's shell exits with code: 1 for
// a code above 0, else 0 (a signal's end among them).
func RunTaskExit(code int) int {
	if code > 0 {
		return ExitGenericUserError
	}
	return 0
}
