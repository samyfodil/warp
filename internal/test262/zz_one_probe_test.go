package test262

import (
	"errors"
	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"os"
	"strconv"
	"testing"
)

// Run ONE corpus file on the configured tier and print the RAW error — runOne only returns a bucket,
// so "engine_error" tells you nothing about what actually failed. ZZ_ONE=<relpath under root>.
func TestZZOne(t *testing.T) {
	rel := os.Getenv("ZZ_ONE")
	if rel == "" {
		t.Skip("set ZZ_ONE")
	}
	root := corpusRoot(t)
	raw, err := os.ReadFile(root + rel)
	if err != nil {
		t.Fatal(err)
	}
	meta := ParseMeta(string(raw))
	src := harnessIncludes(root, meta) + string(raw)
	prog, perr := parser.Parse("test.js", src)
	if perr != nil {
		t.Fatalf("parse: %v", perr)
	}
	art, cerr := compiler.Compile(prog)
	if cerr != nil {
		t.Fatalf("compile: %v", cerr)
	}
	stack := corpusStackBytes
	if s := os.Getenv("ZZ_STACK_KB"); s != "" {
		n, _ := strconv.Atoi(s)
		stack = n << 10
	}
	t.Logf("stack=%d bytes", stack)
	v := jsruntime.New(mem.New(arenaMB()<<20, stack), tierOpts()...)
	if lerr := v.LoadProgram(art); lerr != nil {
		var te *jsruntime.ThrownError
		if errors.As(lerr, &te) {
			t.Fatalf("LOAD ERROR: thrown %s (%s)", errName(v, te.Value), v.ToString(te.Value))
		}
		t.Fatalf("LOAD ERROR: %v", lerr)
	}
	if herr := installHarness(v); herr != nil {
		t.Fatalf("harness: %v", herr)
	}
	installImportResolver(v, root+rel)
	v.RegisterMainModulePath(root + rel)
	_, rerr := v.Run()
	t.Logf("RUN ERROR: %v", rerr)
	t.Logf("  type: %T", rerr)
	var te *jsruntime.ThrownError
	if errors.As(rerr, &te) {
		msg := v.ToString(te.Value)
		if m, _ := v.GetProperty(te.Value, "message"); m.IsString() {
			msg, _ = v.StringContent(m)
		}
		t.Logf("  thrown %s: %s", errName(v, te.Value), msg)
	}
}
