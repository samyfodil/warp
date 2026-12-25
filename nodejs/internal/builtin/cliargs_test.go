package builtin

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
)

// cliCase is a command line node ran, and what it made of it (testdata/cliargs.gen.js).
type cliCase struct {
	Name            string
	Args            []string
	Env             map[string]string
	Files           map[string]string
	Status          int
	Stderr          string
	Defaults        map[string]any
	Options         map[string]any
	ExecArgv        []string
	Argv            []string
	EnvVars         map[string]*string
	StackTraceLimit *float64
	GC              bool
}

type mapEnv map[string]string

func (e mapEnv) Environ() []string {
	var out []string
	for k, v := range e {
		out = append(out, k+"="+v)
	}
	return out
}

func (e mapEnv) LookupEnv(key string) (string, bool) { v, ok := e[key]; return v, ok }
func (e mapEnv) Setenv(key, value string) error      { e[key] = value; return nil }
func (e mapEnv) Unsetenv(key string) error           { delete(e, key); return nil }

// optionJSON is an option's value as node's getOptionValue gives it through JSON.
func optionJSON(v any) any {
	switch v := v.(type) {
	case HostPort:
		return map[string]any{"host": v.Host, "port": float64(v.Port)}
	case []string:
		out := []any{}
		for _, s := range v {
			out = append(out, s)
		}
		return out
	}
	return v
}

// unknownConfigOption is node's message for a config file's key it does not know: node prints the
// key's view in simdjson's string buffer as a C string, so the bytes simdjson's block copy left
// after the key follow it, as many as the CPU's vector width leaves. warp prints the key.
const unknownConfigOption = "Unknown or not allowed option "

func TestParseCommandLineAsNode(t *testing.T) {
	data, err := os.ReadFile("testdata/cliargs.node.json")
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Node  string
		Cases []cliCase
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	defaults := maps.Clone(rec.Cases[0].Defaults)
	maps.Copy(defaults, warpDefaults)
	for _, c := range rec.Cases {
		t.Run(c.Name, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range c.Files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(dir)
			h := hostos.Real()
			h.Env = mapEnv(c.Env)
			cl := ParseCommandLine(c.Args, h)

			var stderr strings.Builder
			for _, m := range cl.Messages {
				stderr.WriteString(m + "\n")
			}
			if c.Status != 0 {
				for _, e := range cl.Errors {
					stderr.WriteString("node: " + e + "\n")
				}
				if cl.ExitCode != c.Status {
					t.Errorf("exit code %d, node %d", cl.ExitCode, c.Status)
				}
				if got := stderr.String(); !sameStderr(got, c.Stderr) {
					t.Errorf("stderr\n%q\nnode's\n%q", got, c.Stderr)
				}
				return
			}
			if cl.ExitCode != 0 || len(cl.Errors) > 0 {
				t.Fatalf("exit code %d, errors %q; node ran", cl.ExitCode, cl.Errors)
			}
			if !strings.HasPrefix(c.Stderr, stderr.String()) {
				t.Errorf("messages %q, node's stderr %q", stderr.String(), c.Stderr)
			}
			if c.Defaults == nil && c.Options == nil {
				return // node ran no probe (stdin, --version)
			}
			for name, def := range defaults {
				want := def
				if v, ok := c.Options[name]; ok {
					want = v
				}
				if got := optionJSON(cl.Options.Value(name)); !reflect.DeepEqual(got, want) {
					t.Errorf("%s = %#v, node %#v", name, got, want)
				}
			}
			if !slices.Equal(cl.Options.ExecArgv, c.ExecArgv) && len(cl.Options.ExecArgv)+len(c.ExecArgv) > 0 {
				t.Errorf("execArgv %q, node %q", cl.Options.ExecArgv, c.ExecArgv)
			}
			if args := cl.Rest[min(1, len(cl.Rest)):]; !slices.Equal(args, c.Argv) && len(args)+len(c.Argv) > 0 {
				t.Errorf("rest %q, node's process.argv.slice(2) %q", cl.Rest, c.Argv)
			}
			for name, want := range c.EnvVars {
				got, ok := c.Env[name]
				if !ok {
					for _, e := range cl.Env {
						if e.Key == name {
							got, ok = e.Value, true
						}
					}
				}
				if ok != (want != nil) || ok && got != *want {
					t.Errorf("env %s = %q (%v), node %v", name, got, ok, want)
				}
			}
			limit := 10.0
			if v, ok := cl.Options.EngineFlag("stack-trace-limit").(int64); ok {
				limit = float64(v)
			}
			if c.StackTraceLimit != nil && limit != *c.StackTraceLimit {
				t.Errorf("stack-trace-limit %v, node's Error.stackTraceLimit %v", limit, *c.StackTraceLimit)
			}
			if gc, _ := cl.Options.EngineFlag("expose-gc").(bool); gc != c.GC {
				t.Errorf("expose-gc %v, node's gc %v", gc, c.GC)
			}
		})
	}
}

// sameStderr is whether warp's stderr is node's, up to the bytes node prints after an unknown config
// option's key.
func sameStderr(warp, node string) bool {
	w, n := strings.Split(warp, "\n"), strings.Split(node, "\n")
	if len(w) != len(n) {
		return false
	}
	for i := range w {
		if w[i] != n[i] && !(strings.HasPrefix(w[i], unknownConfigOption) && strings.HasPrefix(n[i], w[i])) {
			return false
		}
	}
	return true
}
